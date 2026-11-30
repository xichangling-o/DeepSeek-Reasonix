package sessionstore

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"reasonix/internal/base/fileutil"
	"reasonix/internal/contract/provider"
)

// rewriteEventRecord lands a full-rewrite save: new snapshots, intentional
// history rewrites, and damage repairs. The event log mutates first so a crash
// between the two writes leaves the newer transcript authoritative.
func (s *Session) rewriteEventRecord(path string, msgs []provider.Message, digest [sha256.Size]byte, decision snapshotWriteDecision, mode sessionSaveMode, probe sessionEventLogProbe, contentBytes int64, version uint64, rewriteVersion int, baseRevision int64) error {
	repairLog := decision.repairLog
	reason := "save"
	switch mode {
	case sessionSaveSnapshot:
		reason = "snapshot"
	case sessionSaveRewrite:
		reason = "rewrite"
	case sessionSaveRewriteCompact:
		reason = "rewrite-compact"
	}
	if repairLog {
		reason = "repair"
	}
	logSize := sessionEventLogSize(path)
	lastReplace := inheritedLastReplace(path)
	switch {
	case !probe.native:
		// A foreign file (legacy import leftover) squats the native log path.
		// Never write into or over it — the session stays checkpoint-only.
	case mode == sessionSaveRewriteCompact:
		// Maintenance rewrites compact even a short log so redacted or otherwise
		// removed bytes do not remain recoverable in historical WAL records.
		if err := compactSessionEventLog(path, msgs, digest, baseRevision, reason); err != nil {
			return err
		}
		lastReplace = 0
	case repairLog, compositionRemoved(probe.schemaVersion, msgs), sessionEventLogOversized(logSize, contentBytes, msgs):
		if err := compactSessionEventLog(path, msgs, digest, baseRevision, reason); err != nil {
			return err
		}
		lastReplace = 0
	default:
		if err := appendSessionReplaceEvent(path, msgs, digest, baseRevision, reason); err != nil {
			return err
		}
		// The replace record was appended at the former log end.
		lastReplace = logSize
	}
	keepSupersededTranscript(path, decision.supersedes)
	if err := writeSessionMessages(path, msgs); err != nil {
		return err
	}
	revision, err := recordSessionContentRevision(path, digest, baseRevision)
	if err != nil {
		return err
	}
	if probe.native {
		if err := writeSessionEventIndex(path, msgs, digest, revision, lastReplace); err != nil {
			// See the append path above: index loss must not fail a save whose
			// transcript and revision already landed.
			slog.Warn("session: keeping save after event index write failure", "path", path, "err", err)
		}
	}
	if err := refreshSessionDisplayIndex(path, msgs, digest, revision, -1); err != nil {
		// Warn-only like the event index above: the display index is a pure
		// derived sidecar and must never fail a save.
		slog.Warn("session: keeping save after display index write failure", "path", path, "err", err)
	}
	s.markPersistedWithListing(path, digest, version, revision, rewriteVersion, msgs)
	return nil
}

func writeSessionMessages(path string, msgs []provider.Message) error {
	if err := refuseDegradedCheckpointRewrite(path, msgs); err != nil {
		return err
	}
	// Write to a sibling tmp file then rename, so a crash mid-write can't
	// leave a partial JSONL that won't reload. The fsync guards the anchor
	// against power loss — it is the fallback when the event log is damaged.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".session.*.tmp")
	if err != nil {
		return fmt.Errorf("create session tmp: %w", err)
	}
	tmpPath := tmp.Name()
	enc := json.NewEncoder(tmp)
	for _, m := range msgs {
		if err := enc.Encode(m); err != nil {
			tmp.Close()
			os.Remove(tmpPath)
			return fmt.Errorf("encode message: %w", err)
		}
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := fileutil.ReplaceFile(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

// appendEventRecord lands an append-shaped save on the event log and its
// sidecars. lastReplace inherits the previous index unless this save wrote a
// replace of its own.
func (s *Session) appendEventRecord(path string, msgs []provider.Message, digest [sha256.Size]byte, decision snapshotWriteDecision, contentBytes int64, version uint64, rewriteVersion int) error {
	logSize := sessionEventLogSize(path)
	displayModelCurrent := false
	lastReplace := inheritedLastReplace(path)
	var err error
	switch {
	case logSize == 0:
		if err := appendSessionReplaceEvent(path, msgs, digest, decision.revision, "snapshot"); err != nil {
			return err
		}
		lastReplace = 0
		displayModelCurrent, err = appendSessionDisplayReadModel(path, msgs, decision.appendFrom, decision.revision)
	case sessionEventLogOversized(logSize, contentBytes, msgs):
		// Fold history into one replace event and refresh the random-read
		// model atomically. Normal appends keep it current below too.
		if err := compactSessionEventLog(path, msgs, digest, decision.revision, "compact"); err != nil {
			return err
		}
		lastReplace = 0
		if err := writeSessionMessages(path, msgs); err != nil {
			return err
		}
		displayModelCurrent = true
	default:
		if err := appendSessionAppendEvent(path, decision.appendFrom, msgs[decision.appendFrom:], digest, decision.revision); err != nil {
			return err
		}
		displayModelCurrent, err = appendSessionDisplayReadModel(path, msgs, decision.appendFrom, decision.revision)
	}
	if err != nil {
		slog.Warn("session: keeping save after display read-model append failure", "path", path, "err", err)
	}
	// A declined in-place append must not leave the checkpoint describing
	// the transcript from before this save; republishing it also re-arms
	// the append fast path for every later save.
	displayModelCurrent, indexFrom := settleDisplayReadModel(path, msgs, displayModelCurrent, decision.appendFrom)
	revision, err := recordSessionContentRevision(path, digest, decision.revision)
	if err != nil {
		return err
	}
	if err := writeSessionEventIndex(path, msgs, digest, revision, lastReplace); err != nil {
		// Index loss must not fail a save whose transcript and revision
		// already landed: skipping markPersisted would leave the in-memory
		// baseline misreading the next save as a stale-runtime conflict.
		slog.Warn("session: keeping save after event index write failure", "path", path, "err", err)
	}
	if displayModelCurrent {
		if err := refreshSessionDisplayIndex(path, msgs, digest, revision, indexFrom); err != nil {
			// The append boundary lets the refresh extend the previous index
			// instead of re-encoding the whole transcript.
			slog.Warn("session: keeping save after display index write failure", "path", path, "err", err)
		}
	}
	s.markPersistedWithListing(path, digest, version, revision, rewriteVersion, msgs)
	return nil
}
