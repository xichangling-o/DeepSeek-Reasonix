package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"reasonix/internal/assembly/boot"
	"reasonix/internal/contract/config"
	"reasonix/internal/session/control"
	"reasonix/internal/state/sessionstore"
)

// switchStages logs the sequential stretches of a model switch at INFO, so the
// wall time the selector waits is attributable from the log alone. The boot
// phases inside the build step are reported separately.
type switchStages struct {
	root string
	at   time.Time
}

// mark closes the stretch that ended here and names it.
func (s switchStages) mark(stage string) {
	slog.Info("serve: model switch stage", "root", s.root, "stage", stage, "elapsed", time.Since(s.at).Round(time.Millisecond).String())
	s.at = time.Now()
}

// resolvedModelTarget is one ref's runtime selection as the config answered it,
// keyed by the signature of the config files it was read from.
type resolvedModelTarget struct {
	sig    string
	target control.RuntimeSelection
}

// modelTargetFor answers the selection a switch to ref would build. A memoized
// answer valid for the current config signature spares the config reads the
// noop check otherwise pays on every request, repeat switches included.
func (s *Server) modelTargetFor(cur control.SessionAPI, ref string) (control.RuntimeSelection, bool) {
	root := ""
	if cur != nil {
		root = strings.TrimSpace(cur.WorkspaceRoot())
	}
	sig := pathsSignature(config.UserConfigPath(), config.ProjectConfigPath(root))
	if v, ok := s.modelTargets.Load(ref); ok {
		if t, ok := v.(resolvedModelTarget); ok {
			if t.sig == sig {
				return t.target, true
			}
			// The signature moved: name the files that did, so a memo that
			// never survives a switch is attributable from the log alone.
			slog.Info("serve: model target memo invalidated", "ref", ref, "old", t.sig, "new", sig)
		}
	}
	target, ok := runtimeTargetForModel(cur, ref)
	if ok {
		s.modelTargets.Store(ref, resolvedModelTarget{sig: sig, target: target})
	}
	return target, ok
}

// switchModelRequested is the user-facing model switch. A request that already
// names the running model returns before the busy guard and before any rebuild;
// internal callers that must refresh the same model keep using switchModel.
func (s *Server) switchModelRequested(ctx context.Context, ref string) error {
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	cur := s.ctl()
	root := ""
	if cur != nil {
		root = cur.WorkspaceRoot()
	}
	st := switchStages{root: root, at: time.Now()}
	ref = strings.TrimSpace(ref)
	// The memo answers a repeat switch without reading the config; a miss or a
	// mismatch resolves through the config as before.
	target, resolved := s.modelTargetFor(cur, ref)
	if resolved && runtimeSelectionMatches(cur, target) {
		st.mark("preflight")
		return nil
	}
	// A ref the memo carries was answers-validated when it was stored under
	// this config signature; only a fresh ref owes the check.
	if !resolved {
		if cfg, err := runtimeConfig(cur); err == nil {
			if err := cfg.RequireAnswers(ref, config.AnswersChat); err != nil {
				s.modelTargets.Delete(ref)
				return err
			}
		}
	}
	st.mark("preflight")
	return s.switchModelLocked(ctx, ref)
}

// switchModel rebuilds the controller with a new model, carrying over the
// conversation history. Heavy steps — snapshot, build, and the old
// controller's Close (up to 15s) — run off s.mu; bindMu serializes the switch
// against every other session-path-changing entry point (/resume, /new, /fork).
func (s *Server) switchModel(ctx context.Context, ref string) error {
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	return s.switchModelLocked(ctx, ref)
}

// switchModelLocked performs switchModel while bindMu is held by the caller.
// Provider setup uses this form so credential persistence and the controller
// rebuild are one ordered operation relative to every session/model rebind.
func (s *Server) switchModelLocked(ctx context.Context, ref string) error {
	// Snapshot the current controller under a short read of s.mu only.
	cur := s.ctl()
	if err := modelSwitchRefusal(cur); err != nil {
		return err
	}
	st := switchStages{root: cur.WorkspaceRoot(), at: time.Now()}

	// Off-lock: snapshot, carry history, and build the replacement. None of these
	// touch s.mu, so concurrent handlers keep reading the live controller.
	if err := cur.Snapshot(); err != nil {
		slog.Warn("serve: snapshot before model switch", "err", err)
	}
	st.mark("snapshot")
	// Capture the continue path and history only after Snapshot: a conflict can
	// retarget cur to a recovery branch, and a pre-snapshot capture would bind
	// the rebuilt controller back to the original file, re-conflicting later.
	prevPath := cur.SessionPath()
	migration := boot.CaptureRuntimeMigration(cur)

	newCtrl, err := s.build(ctx, ref)
	if err != nil {
		return fmt.Errorf("switch model: %w", err)
	}
	st.mark("build")
	// Run/RunGraceful only wire the initial controller; every replacement must
	// receive the same frontend hooks or the ask tool falls back to headless mode.
	newCtrl.EnableInteractiveApproval()
	prevCtrl, _ := cur.(*control.Controller)
	// A replacement that adopted the job manager must not close it on any exit.
	discard := func() {
		if newCtrl.SharesJobsWith(prevCtrl) {
			newCtrl.CloseSharingJobs()
			return
		}
		newCtrl.Close()
	}
	// One definition of what survives a rebuild, shared with boot.Rebuild: the
	// conversation on its existing file, the fresh system contract spliced over
	// the carried one, session authorizations, and the axes a switch must not reset.
	if err := boot.ApplyRuntimeMigration(newCtrl, prevCtrl, migration); err != nil {
		discard()
		return fmt.Errorf("switch model: %w", err)
	}
	st.mark("migrate")
	newPath := newCtrl.SessionPath()
	newCtrl.SetOnSessionRecovered(sessionLeaseRecoveryHandler(s.leases))
	// Persist before publishing the replacement: a failed write leaves cur and
	// the on-disk transcript coherent and lets the caller retry, while publishing
	// first would report a switch whose refreshed system contract disappears.
	if err := s.rebindSessionLeaseFor(newPath, newCtrl); err != nil {
		discard()
		if errors.Is(err, sessionstore.ErrSessionLeaseHeld) {
			return fmt.Errorf("switch model: %s", sessionInUseError(err))
		}
		return fmt.Errorf("switch model: unable to secure replacement session")
	}
	if newPath != "" {
		if err := newCtrl.Snapshot(); err != nil {
			if oldCtrl, ok := cur.(*control.Controller); ok {
				_ = s.rebindSessionLeaseFor(prevPath, oldCtrl)
			}
			discard()
			return fmt.Errorf("switch model: snapshot adopted history: %w", err)
		}
	}
	activePath := newCtrl.SessionPath()
	if err := s.rebindSessionLeaseFor(activePath, newCtrl); err != nil {
		discard()
		if errors.Is(err, sessionstore.ErrSessionLeaseHeld) {
			return fmt.Errorf("switch model: %s", sessionInUseError(err))
		}
		slog.Error("serve: bind replacement session lease", "err", err)
		return fmt.Errorf("switch model: unable to secure replacement session")
	}
	st.mark("lease")

	if err := s.publishController(cur, newCtrl); err != nil {
		oldCtrl, _ := cur.(*control.Controller)
		if restoreErr := s.rebindSessionLeaseFor(cur.SessionPath(), oldCtrl); restoreErr != nil {
			err = errors.Join(err, restoreErr)
		}
		discard()
		return fmt.Errorf("switch model: %w", err)
	}
	st.mark("publish")
	s.nameWorkspaceHolder(newCtrl)
	s.refreshProviderSetup(currentModelRef(newCtrl))
	if err := s.initTitleProvider(); err != nil {
		slog.Warn("title provider could not refresh", "err", err)
	}
	st.mark("title")

	// Off-lock: tear down the old controller. Close can block up to 15s.
	if newCtrl.SharesJobsWith(prevCtrl) {
		newCtrl.TakeOverJobs()
		prevCtrl.CloseHandingOffJobs()
		st.mark("close")
		return nil
	}
	cur.Close()
	st.mark("close")
	return nil
}
