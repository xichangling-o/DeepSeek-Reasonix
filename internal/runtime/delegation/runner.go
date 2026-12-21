package delegation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"reasonix/internal/contract/event"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/team"
	"reasonix/internal/runtime/usecap"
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
}

type Runner struct{ RunnerOptions }

func NewRunner(opts RunnerOptions) *Runner { return &Runner{opts} }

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
}

type RunOutput struct {
	Ref    string
	Answer string
	Read   []string
	Wrote  []string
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
		return RunOutput{}, fmt.Errorf("task is required")
	}
	childDepth := agent.SubagentDepth(ctx) + 1
	if childDepth > r.MaxDepth {
		return RunOutput{}, fmt.Errorf("sub-agents cannot start more sub-agents here (max_subagent_depth=%d)", r.MaxDepth)
	}
	ctx = agent.BindTaskImages(ctx, spec.Task)
	prov, price, window, modelRef, effortRef, err := r.runtimeFor(ctx, spec)
	if err != nil {
		return RunOutput{}, fmt.Errorf("sub-agent model: %w", err)
	}
	profile, hasProfile := r.profileFor(spec)
	scoped := hasProfile && len(profile.AllowedTools) > 0
	readOnly := spec.ReadOnly || agent.PlanModeFromContext(ctx) || (hasProfile && profile.ReadOnly)
	var names []string
	if scoped {
		names = narrowProfileTools(profile.AllowedTools, spec.Tools)
		// An empty intersection must never fall through to FilterRegistry's
		// "empty list = every tool" meaning; refuse instead.
		if len(names) == 0 {
			return RunOutput{}, fmt.Errorf("sub-agent has no tools available")
		}
	}
	var subReg *tool.Registry
	if readOnly {
		if !scoped {
			names = spec.Tools
			if len(names) == 0 {
				names = subagentBaseTools
			}
		}
		subReg = agent.ReadOnlySubagentToolRegistryForDepthWithRuntime(r.Registry, names, childDepth, r.MaxDepth, r.CapRuntime)
	} else if scoped {
		subReg = agent.SubagentToolRegistryForDepthWithRuntime(r.Registry, names, childDepth, r.MaxDepth, r.CapRuntime)
	} else {
		subReg = agent.SubagentToolRegistryForDepthWithRuntime(r.Registry, baseTools(spec.Tools), childDepth, r.MaxDepth, r.CapRuntime)
	}
	if subReg.Len() == 0 {
		return RunOutput{}, fmt.Errorf("sub-agent has no tools available")
	}
	attachMailboxTools(subReg, ctx)
	system := firstNonEmpty(spec.SystemPrompt, r.SystemPrompt)
	if hasProfile && strings.TrimSpace(spec.SystemPrompt) == "" && strings.TrimSpace(profile.Body) != "" {
		system = profilePrompt(profile.Body, r.WorkspaceRoot)
	}
	system = agent.ChildCompositionPrompt(ctx, system)
	run, err := r.prepare(ctx, spec, system, subReg, modelRef, effortRef)
	if err != nil {
		return RunOutput{}, err
	}
	defer run.Release()
	if err := r.applyContinuation(ctx, run, spec); err != nil {
		return RunOutput{}, err
	}
	if err := agent.BindChildComposition(ctx, run.Session, false); err != nil {
		return RunOutput{}, err
	}
	if err := r.Store.MarkRunning(run); err != nil {
		return RunOutput{}, err
	}
	opts := r.RunOptions(ctx, r.steps(spec.MaxSteps), price, window, childDepth)
	if r.Identity != nil {
		opts.ModelRef, _ = r.Identity(modelRef, effortRef)
	}
	parentID, parent, _, _ := agent.CallContext(ctx)
	childCtx := agent.WithUserImages(ctx, agent.SubagentImageCandidates(ctx))
	runChild := agent.RunSubAgentWithSession
	if readOnly {
		runChild = agent.RunReadOnlySubAgentWithSession
	}
	answer, err := runChild(childCtx, prov, subReg, run.Session, agent.SubagentImageNote(ctx)+spec.Task, opts, childSink(parentID, spec.Index, parent))
	if err != nil {
		return RunOutput{Ref: run.Ref}, joinErr(err, r.Store.SaveFailed(run))
	}
	if err := r.Store.SaveCompleted(run); err != nil {
		return RunOutput{Ref: run.Ref, Answer: answer}, err
	}
	read, wrote := touchedPaths(run.Session.Snapshot())
	return RunOutput{Ref: run.Ref, Answer: answer, Read: read, Wrote: wrote}, nil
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
}

func childSink(parentID string, index int, parent event.Sink) event.Sink {
	if parent == nil {
		return event.Discard
	}
	return childEvents{AuditForwarder: event.AuditForwarder{Inner: parent}, parentID: parentID, prefix: parentID + "/" + strconv.Itoa(index), parent: parent}
}

func (s childEvents) Emit(e event.Event) {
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
