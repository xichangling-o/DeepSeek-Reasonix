package delegation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"reasonix/internal/contract/event"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/team"
	"reasonix/internal/runtime/usecap"
	"reasonix/internal/runtime/writeclaim"
	"reasonix/internal/state/checkpoint"
	"reasonix/internal/state/execjournal"
	"reasonix/internal/state/teamboard"
)

type RunnerOptions struct {
	Registry      *tool.Registry
	Provider      provider.Provider
	Price         *provider.Pricing
	ContextWindow int
	CapRuntime    *usecap.MCPCapabilityRuntime
	Store         *SubagentStore
	WorkspaceRoot string
	MaxDepth      int
	MaxSteps      int
	SystemPrompt  string
	Resolve       func(modelRef, effort string) (provider.Provider, *provider.Pricing, int, error)
	Identity      func(modelRef, effort string) (string, string)
	RunOptions    func(ctx context.Context, steps int, price *provider.Pricing, ctxWin, childDepth int) agent.Options
	// ProfileLookup resolves a kernel-assigned role profile (the builtin skill a
	// team role aligns to) to its prompt, tool scope and read-only boundary.
	ProfileLookup ProfileLookup
	// Templates is the session's team template registry (built-in plus the
	// user's and project's custom templates). Nil uses the built-in registry.
	Templates *team.Registry
	// DefaultTimeout bounds one sub-agent run when its spec names none.
	DefaultTimeout time.Duration
	// StallTimeout stops a run that emits no event for this long; zero disables it.
	StallTimeout time.Duration
	// Scheduler bounds concurrent children and keeps their write claims apart.
	// Nil disables admission control (tests, unassembled callers).
	Scheduler *writeclaim.SubagentScheduler
	// SubagentClaimsStrict makes a writer claim the whole workspace up front,
	// serializing writers instead of claiming each written path on demand.
	SubagentClaimsStrict bool
}

// Runner executes sub-agent runs and owns the host-side state they attach to:
// the running steerers the host can address by ref and the checkpoint observer
// inherited from the parent session.
type Runner struct {
	RunnerOptions
	mu       sync.Mutex
	steerers map[string]*steerHandle
	observer *checkpoint.MutationObserver
}

type steerHandle struct{ s agent.Steerer }

func NewRunner(opts RunnerOptions) *Runner { return &Runner{RunnerOptions: opts} }

// SetMutationObserver gives every later child run the host's checkpoint
// observer, so a child's writes enter the same rewind history as its parent's.
func (r *Runner) SetMutationObserver(obs *checkpoint.MutationObserver) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.observer = obs
	r.mu.Unlock()
}

func (r *Runner) mutationObserver() *checkpoint.MutationObserver {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.observer
}

func (r *Runner) setSteerer(keys []string, s agent.Steerer) func() {
	if r == nil || s == nil {
		return func() {}
	}
	h := &steerHandle{s: s}
	r.mu.Lock()
	if r.steerers == nil {
		r.steerers = map[string]*steerHandle{}
	}
	added := make([]string, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		r.steerers[key] = h
		added = append(added, key)
	}
	r.mu.Unlock()
	if len(added) == 0 {
		return func() {}
	}
	return func() {
		r.mu.Lock()
		for _, key := range added {
			if r.steerers[key] == h {
				delete(r.steerers, key)
			}
		}
		r.mu.Unlock()
	}
}

func (r *Runner) steererFor(ref string) agent.Steerer {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	h := r.steerers[strings.TrimSpace(ref)]
	r.mu.Unlock()
	if h == nil {
		return nil
	}
	return h.s
}

// Steer sends user guidance to a running sub-agent by its sa_... reference.
// It reports false when that run is no longer executing.
func (r *Runner) Steer(ref, text string) bool {
	s := r.steererFor(ref)
	return s != nil && s.Steer(text)
}

// SteerHostNotice sends runtime-authored guidance to a running sub-agent.
func (r *Runner) SteerHostNotice(ref, text string) bool {
	s := r.steererFor(ref)
	return s != nil && s.SteerHostNotice(text)
}

// templateRegistry is the registry this runner resolves roles against.
func (r *Runner) templateRegistry() *team.Registry {
	if r != nil && r.Templates != nil {
		return r.Templates
	}
	return team.DefaultRegistry()
}

// MapRole resolves a team role id to the profile the kernel assigns it and
// reports whether the role belongs to the session's bound template. It is the
// delegation surface the workflow runtime drives.
func (r *Runner) MapRole(ctx context.Context, role string) (string, bool) {
	return mapProfile(ctx, r, role)
}

func (r *Runner) SetCapabilityRuntime(rt *usecap.MCPCapabilityRuntime) {
	if r != nil {
		r.CapRuntime = rt
	}
}

type RunSpec struct {
	Title        string
	Task         string
	Kind         string
	Name         string
	SystemPrompt string
	Tools        []string
	Model        string
	Effort       string
	MaxSteps     int
	Index        int
	ReadOnly     bool
	// Role is the role id the model named; Profile is what the kernel resolved
	// for it. The kernel assigns the profile, the model only names the role.
	Role    string
	Profile string
	// ContinueFrom and ForkFrom resume a persisted sub-agent transcript by its
	// sa_... reference: the prior conversation is carried into this run so the
	// child keeps its context. Both are mutually exclusive.
	ContinueFrom string
	ForkFrom     string
	// Timeout bounds this run; zero uses RunnerOptions.DefaultTimeout.
	Timeout time.Duration
	// SteerKey is an optional host address for steering this live run in
	// addition to its sa_... reference (team tasks pass their board task id).
	SteerKey string
	// OnRef is called once the run's sa_... reference exists, before the child
	// starts, so a host can show the live reference on a running card.
	OnRef func(ref string)
}

type RunOutput struct {
	Ref    string
	Answer string
	Read   []string
	Wrote  []string
	Usage  EnvelopeUsage
}

func (r *Runner) steps(own int) int {
	steps := r.MaxSteps
	if steps > 0 {
		if steps /= 2; steps < 5 {
			steps = 5
		}
	}
	if own > 0 && (steps <= 0 || own < steps) {
		return own
	}
	return steps
}

func (r *Runner) runtimeFor(ctx context.Context, spec RunSpec) (provider.Provider, *provider.Pricing, int, string, string, error) {
	modelRef, effortRef := agent.VisionRefFor(ctx, spec.Model), agent.VisionEffortFor(ctx, spec.Model, spec.Effort)
	if modelRef == "" && effortRef == "" || r.Resolve == nil {
		return r.Provider, r.Price, r.ContextWindow, modelRef, effortRef, nil
	}
	prov, price, window, err := r.Resolve(modelRef, effortRef)
	if err != nil {
		return nil, nil, 0, "", "", err
	}
	return prov, price, window, modelRef, effortRef, nil
}

func (r *Runner) Run(ctx context.Context, spec RunSpec) (RunOutput, error) {
	if strings.TrimSpace(spec.Task) == "" {
		return RunOutput{}, Refuse(FailureNoTask, errors.New("task is required"))
	}
	childDepth := agent.SubagentDepth(ctx) + 1
	if childDepth > r.MaxDepth {
		return RunOutput{}, Refuse(FailureDepthExceeded, fmt.Errorf("sub-agents cannot start more sub-agents here (max_subagent_depth=%d)", r.MaxDepth))
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = r.DefaultTimeout
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if timeout > 0 {
		var cancelTimeout context.CancelFunc
		runCtx, cancelTimeout = context.WithTimeout(runCtx, timeout)
		defer cancelTimeout()
	}
	ctx = runCtx
	ctx = agent.BindTaskImages(ctx, spec.Task)
	prov, price, window, modelRef, effortRef, err := r.runtimeFor(ctx, spec)
	if err != nil {
		return RunOutput{}, Refuse(FailureModel, fmt.Errorf("sub-agent model: %w", err))
	}
	profile, hasProfile := r.profileFor(spec)
	subReg, readOnly, err := r.childRegistry(ctx, spec, profile, hasProfile, childDepth)
	if err != nil {
		return RunOutput{}, err
	}
	claim, err := r.slotClaim(readOnly)
	if err != nil {
		return RunOutput{}, Refuse(FailureStore, fmt.Errorf("sub-agent write claim: %w", err))
	}
	releaseSlot, err := r.Scheduler.Acquire(ctx, writeclaim.AcquireRequest{Writer: !readOnly, WritePaths: claim, Label: spec.Title})
	if err != nil {
		return RunOutput{}, Refuse(FailureOf(err), fmt.Errorf("sub-agent slot: %w", err))
	}
	defer releaseSlot()
	if !readOnly {
		ctx = writeclaim.WithSubagentWriteGrant(ctx, writeclaim.NewWriteGrant(claim))
	}
	attachMailboxTools(subReg, ctx)
	system := firstNonEmpty(spec.SystemPrompt, r.SystemPrompt)
	if hasProfile && strings.TrimSpace(spec.SystemPrompt) == "" && strings.TrimSpace(profile.Body) != "" {
		system = profilePrompt(profile.Body, r.WorkspaceRoot)
	}
	system = agent.ChildCompositionPrompt(ctx, system)
	run, err := r.prepare(ctx, spec, system, subReg, modelRef, effortRef)
	if err != nil {
		return RunOutput{}, Refuse(FailureStore, err)
	}
	defer run.Release()
	if spec.OnRef != nil && run.Ref != "" {
		spec.OnRef(run.Ref)
	}
	if err := r.applyContinuation(ctx, run, spec); err != nil {
		return RunOutput{}, Refuse(FailureContinuation, err)
	}
	if err := agent.BindChildComposition(ctx, run.Session, false); err != nil {
		return RunOutput{}, Refuse(FailureInternal, err)
	}
	if err := r.Store.MarkRunning(run); err != nil {
		return RunOutput{}, Refuse(FailureStore, err)
	}
	if r.RunOptions == nil {
		return RunOutput{}, Refuse(FailureInternal, errors.New("sub-agent run options are not configured"))
	}
	opts := r.RunOptions(ctx, r.steps(spec.MaxSteps), price, window, childDepth)
	if r.Identity != nil {
		opts.ModelRef, _ = r.Identity(modelRef, effortRef)
	}
	if opts.WriteScheduler == nil {
		opts.WriteScheduler = r.Scheduler
	}
	if strings.TrimSpace(opts.WriteWorkspaceRoot) == "" {
		opts.WriteWorkspaceRoot = r.WorkspaceRoot
	}
	if opts.MutationObserver == nil {
		if base := r.mutationObserver(); base != nil {
			opts.MutationObserver = base.CloneForSubagent(childWriterID(run.Ref), base.OwnershipTurn(), false)
		}
	}
	unregister := func() {}
	defer func() { unregister() }()
	prevOnStart := opts.OnStart
	opts.OnStart = func(s agent.Steerer) {
		if prevOnStart != nil {
			prevOnStart(s)
		}
		unregister = r.setSteerer([]string{run.Ref, spec.SteerKey}, s)
	}
	parentID, parent, _, _ := agent.CallContext(ctx)
	childCtx := agent.WithUserImages(ctx, agent.SubagentImageCandidates(ctx))
	runChild := agent.RunSubAgentWithSession
	if readOnly {
		runChild = agent.RunReadOnlySubAgentWithSession
	}
	metrics := newRunMetrics(r.StallTimeout > 0)
	watchdog := startStallWatchdog(ctx, r.StallTimeout, metrics, cancel)
	defer watchdog.stop()
	started := time.Now()
	answer, err := runChild(childCtx, prov, subReg, run.Session, agent.SubagentImageNote(ctx)+spec.Task, opts, childSink(parentID, spec.Index, parent, metrics))
	usage := metrics.snapshot(time.Since(started))
	if err != nil {
		err = classifyRunError(ctx, err, watchdog.stalled.Load())
		return RunOutput{Ref: run.Ref, Usage: usage}, joinErr(err, r.Store.SaveFailed(run))
	}
	if err := r.Store.SaveCompleted(run); err != nil {
		return RunOutput{Ref: run.Ref, Answer: answer, Usage: usage}, Refuse(FailureStore, err)
	}
	read, wrote := touchedPaths(run.Session.Snapshot())
	return RunOutput{Ref: run.Ref, Answer: answer, Read: read, Wrote: wrote, Usage: usage}, nil
}

// slotClaim is the write claim a run holds in the session scheduler: none for
// a read-only child, a whole-workspace claim for a writer, optimistic unless
// strict claims were configured.
func (r *Runner) slotClaim(readOnly bool) (writeclaim.WritePathSet, error) {
	if readOnly {
		return writeclaim.WritePathSet{}, nil
	}
	if strings.TrimSpace(r.WorkspaceRoot) == "" {
		return writeclaim.WritePathSet{WholeWorkspace: true, Optimistic: !r.SubagentClaimsStrict}, nil
	}
	if r.SubagentClaimsStrict {
		return writeclaim.WholeWorkspaceWriteClaim(r.WorkspaceRoot)
	}
	return writeclaim.OptimisticWorkspaceWriteClaim(r.WorkspaceRoot)
}

// childRegistry builds the tool registry one child run sees: a profile's
// narrowed scope, the base trio for an unscoped worker, read-only when plan
// mode or the profile demands it.
func (r *Runner) childRegistry(ctx context.Context, spec RunSpec, profile ProfileDefinition, hasProfile bool, childDepth int) (*tool.Registry, bool, error) {
	scoped := hasProfile && len(profile.AllowedTools) > 0
	readOnly := spec.ReadOnly || agent.PlanModeFromContext(ctx) || (hasProfile && profile.ReadOnly)
	var names []string
	if scoped {
		names = narrowProfileTools(profile.AllowedTools, spec.Tools)
		// An empty intersection must never fall through to FilterRegistry's
		// "empty list = every tool" meaning; refuse instead.
		if len(names) == 0 {
			return nil, readOnly, Refuse(FailureNoTools, errors.New("sub-agent has no tools available"))
		}
	}
	var subReg *tool.Registry
	switch {
	case readOnly:
		if !scoped {
			names = spec.Tools
			if len(names) == 0 {
				names = subagentBaseTools
			}
		}
		subReg = agent.ReadOnlySubagentToolRegistryForDepthWithRuntime(r.Registry, names, childDepth, r.MaxDepth, r.CapRuntime)
	case scoped:
		subReg = agent.SubagentToolRegistryForDepthWithRuntime(r.Registry, names, childDepth, r.MaxDepth, r.CapRuntime)
	default:
		subReg = agent.SubagentToolRegistryForDepthWithRuntime(r.Registry, baseTools(spec.Tools), childDepth, r.MaxDepth, r.CapRuntime)
	}
	if subReg.Len() == 0 {
		return nil, readOnly, Refuse(FailureNoTools, errors.New("sub-agent has no tools available"))
	}
	return subReg, readOnly, nil
}

func (r *Runner) prepare(ctx context.Context, spec RunSpec, system string, subReg *tool.Registry, modelRef, effortRef string) (*SubagentRun, error) {
	parentSession := strings.TrimSpace(agent.ParentSession(ctx))
	if r.Store == nil || parentSession == "" {
		return EphemeralSubagentRun(system), nil
	}
	parentID, _, _, _ := agent.CallContext(ctx)
	model, effort := modelRef, effortRef
	if r.Identity != nil {
		model, effort = r.Identity(modelRef, effortRef)
	}
	run, err := r.Store.PrepareFresh(SubagentSpec{
		Kind:             firstNonEmpty(spec.Kind, "task"),
		Name:             firstNonEmpty(spec.Name, spec.Title, "task"),
		WorkspaceRoot:    r.WorkspaceRoot,
		ParentSession:    parentSession,
		ParentToolCallID: parentID,
		ParentTurn:       TurnIdentity(ctx),
		SystemPrompt:     system,
		ExecutionID:      executionFor(parentID, spec.Index),
		Registry:         subReg,
		ToolContext:      childToolIdentityContext(ctx),
		Model:            model,
		Effort:           effort,
		Profile:          spec.Profile,
		Role:             spec.Role,
	})
	if err != nil {
		return nil, err
	}
	// Recorded before it can run, so the graph carries this run's profile. A
	// failed journal write does not block the run: the journal is the proof,
	// the run is the work.
	if sessionPath, ok := r.Store.ParentSessionPath(parentSession); ok && sessionPath != "" {
		spec.Role = strings.TrimSpace(spec.Role)
		_ = execjournal.Open(sessionPath, execjournal.Opening{
			ID:     run.Meta.ExecutionID,
			Group:  parentID,
			Turn:   TurnIdentity(ctx),
			Kind:   firstNonEmpty(spec.Kind, "task"),
			Name:   firstNonEmpty(spec.Name, spec.Title, "task"),
			Grant:  r.templateRegistry().GrantFor(TeamTemplateID(ctx, r), spec.Role),
			Worker: &execjournal.WorkerSpec{Model: model, Effort: effort, Profile: spec.Profile},
		})
	}
	return run, nil
}

// applyContinuation seeds a continued or forked child with the prior
// transcript named by its sa_... reference, keeping the new system prompt.
func (r *Runner) applyContinuation(ctx context.Context, run *SubagentRun, spec RunSpec) error {
	if strings.TrimSpace(spec.ContinueFrom) != "" && strings.TrimSpace(spec.ForkFrom) != "" {
		return fmt.Errorf("continue_from and fork_from are mutually exclusive; pass only one")
	}
	priorRef := firstNonEmpty(strings.TrimSpace(spec.ContinueFrom), strings.TrimSpace(spec.ForkFrom))
	if priorRef == "" {
		return nil
	}
	parentSession := strings.TrimSpace(agent.ParentSession(ctx))
	if r.Store == nil || parentSession == "" {
		return fmt.Errorf("continuing sub-agent %q needs a persisted parent session and transcript store", priorRef)
	}
	prior, err := r.Store.ContinueMessages(priorRef, parentSession, r.WorkspaceRoot)
	if err != nil {
		return err
	}
	systemMsgs := run.Session.Snapshot()
	merged := make([]provider.Message, 0, len(prior)+1)
	if len(systemMsgs) > 0 && systemMsgs[0].Role == provider.RoleSystem {
		merged = append(merged, systemMsgs[0])
	}
	merged = append(merged, prior...)
	run.Session = run.Session.CloneWithMessages(merged)
	run.ForkedFrom = priorRef
	return nil
}

// TeamTemplateID is the template this session's team board is bound to. A
// session with no board, or a board that never chose a template, uses the
// registry's default template: role resolution stays total, and every role
// still maps to a real profile rather than collapsing to the default.
func TeamTemplateID(ctx context.Context, r *Runner) string {
	if r == nil {
		return ""
	}
	parentSession := strings.TrimSpace(agent.ParentSession(ctx))
	if r.Store == nil || parentSession == "" {
		return ""
	}
	sessionPath, ok := r.Store.ParentSessionPath(parentSession)
	if !ok || sessionPath == "" {
		return ""
	}
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return ""
	}
	return firstNonEmpty(strings.TrimSpace(board.TemplateID), team.DefaultTemplateID)
}

var subagentBaseTools = []string{"read_file", "write_file", "bash"}

func baseTools(allowed []string) []string {
	if len(allowed) == 0 {
		return subagentBaseTools
	}
	var out []string
	for _, name := range subagentBaseTools {
		if slices.Contains(allowed, name) {
			out = append(out, name)
		}
	}
	return out
}

func executionFor(parentID string, index int) string {
	if parentID == "" {
		return "exec-" + strconv.Itoa(index)
	}
	return parentID + "/" + strconv.Itoa(index)
}

func joinErr(err, other error) error {
	if other == nil {
		return err
	}
	return errors.Join(err, other)
}

type childEvents struct {
	event.AuditForwarder
	parentID string
	prefix   string
	parent   event.Sink
	metrics  *runMetrics
}

func childSink(parentID string, index int, parent event.Sink, metrics *runMetrics) event.Sink {
	if parent == nil {
		parent = event.Discard
	}
	return childEvents{
		AuditForwarder: event.AuditForwarder{Inner: parent},
		parentID:       parentID,
		prefix:         parentID + "/" + strconv.Itoa(index),
		parent:         parent,
		metrics:        metrics,
	}
}

func (s childEvents) Emit(e event.Event) {
	if s.metrics != nil {
		s.metrics.observe(e)
	}
	switch e.Kind {
	case event.ToolDispatch, event.ToolResult, event.ToolProgress:
		e.Tool.ParentID = s.parentID
		e.Tool.ID = namespaceToolID(s.prefix, e.Tool.ID)
		e.Source = event.UsageSourceSubagent
		s.parent.Emit(e)
	case event.Usage:
		if e.UsageSource == "" {
			e.UsageSource = event.UsageSourceSubagent
		}
		s.parent.Emit(e)
	}
}

// runMetrics observes one child's event stream: provider usage and tool calls
// for its envelope, and the last event time for the stall watchdog. It records
// before the forwarding filter drops presentation events.
type runMetrics struct {
	mu     sync.Mutex
	usage  EnvelopeUsage
	last   atomic.Int64
	active atomic.Bool
}

func newRunMetrics(watch bool) *runMetrics {
	m := &runMetrics{}
	m.active.Store(watch)
	m.last.Store(time.Now().UnixNano())
	return m
}

func (m *runMetrics) observe(e event.Event) {
	if m == nil {
		return
	}
	if m.active.Load() {
		m.last.Store(time.Now().UnixNano())
	}
	switch e.Kind {
	case event.Usage:
		m.mu.Lock()
		m.usage.add(e.Usage)
		m.mu.Unlock()
	case event.ToolDispatch:
		if e.Tool.Partial || e.Tool.Refreshed {
			return
		}
		m.mu.Lock()
		m.usage.ToolCalls++
		m.mu.Unlock()
	}
}

// childWriterID names a child's writer identity in the shared checkpoint
// observer, so its mutations are attributed to that run rather than "root".
func childWriterID(ref string) string {
	if strings.TrimSpace(ref) == "" {
		return "subagent"
	}
	return "subagent:" + ref
}

func (m *runMetrics) snapshot(wall time.Duration) EnvelopeUsage {
	if m == nil {
		return EnvelopeUsage{WallMs: wall.Milliseconds()}
	}
	m.mu.Lock()
	u := m.usage
	m.mu.Unlock()
	u.WallMs = wall.Milliseconds()
	return u
}

// stallWatchdog cancels a child whose event stream goes quiet for the
// configured window. It runs only when a stall window is set.
type stallWatchdog struct {
	stalled atomic.Bool
	stop    func()
}

func startStallWatchdog(ctx context.Context, stall time.Duration, m *runMetrics, cancel context.CancelFunc) *stallWatchdog {
	w := &stallWatchdog{stop: func() {}}
	if stall <= 0 || cancel == nil || m == nil {
		return w
	}
	m.active.Store(true)
	m.last.Store(time.Now().UnixNano())
	interval := stall / 4
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	if interval > time.Second {
		interval = time.Second
	}
	done := make(chan struct{})
	var once sync.Once
	w.stop = func() { once.Do(func() { close(done) }) }
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if time.Since(time.Unix(0, m.last.Load())) >= stall {
					w.stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return w
}

// classifyRunError keeps the failure class the run's own context decided: a
// timeout or cancellation is matched by errors.Is, and a stalled child is a
// timeout even though its context reports a plain cancellation.
func classifyRunError(ctx context.Context, err error, stalled bool) error {
	if err == nil {
		return nil
	}
	if stalled {
		return Refuse(FailureTimeout, err)
	}
	if FailureOf(err) != FailureInternal {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Refuse(FailureOf(ctxErr), err)
	}
	return err
}
