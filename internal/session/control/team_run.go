package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"reasonix/internal/contract/agentgraph"
	"reasonix/internal/contract/event"
	"reasonix/internal/ext/extension"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/delegation"
	"reasonix/internal/runtime/team"
	"reasonix/internal/state/teamboard"
)

// The Controller's team verbs: start a run, retry a failed task, read the board.
// Every enabled role becomes a board task executed through the shared delegation
// runner with that role's profile and grant.

// TeamRunSpec is what starts a team run: the shared goal, the template the
// roles come from, the roles enabled for this run (nil keeps the template's
// enabled set), and an optional root the run works in.
type TeamRunSpec struct {
	Goal       string   `json:"goal"`
	TemplateID string   `json:"templateId"`
	Roles      []string `json:"roles,omitempty"`
	Root       string   `json:"root,omitempty"`
}

// TeamRunner is the delegation surface a team run drives. *delegation.Runner
// implements it; tests substitute a fake to observe role assignment.
type TeamRunner interface {
	Run(ctx context.Context, spec delegation.RunSpec) (delegation.RunOutput, error)
}

// Team template errors. Each maps to a coded refusal at the HTTP boundary.
var (
	// ErrTeamTemplateUnknown reports a templateId the registry does not carry.
	ErrTeamTemplateUnknown = errors.New("team template unknown")
	// ErrTeamRoleUnknown reports an enabled role id outside the template.
	ErrTeamRoleUnknown = errors.New("team role unknown")
	// ErrTeamNoRoles reports a start with no enabled roles.
	ErrTeamNoRoles = errors.New("team run has no enabled roles")
	// ErrTeamRunActive reports a second run while one is still executing.
	ErrTeamRunActive = errors.New("a team run is already active in this session")
	// ErrTeamTemplateInvalid reports a template the validator refused.
	ErrTeamTemplateInvalid = errors.New("team template is invalid")
	// ErrTeamWorkspaceMissing reports a template save with no workspace root.
	ErrTeamWorkspaceMissing = errors.New("a workspace root is required to save a team template")
	// ErrTeamNotBound reports a retry on a session that never started a team run.
	ErrTeamNotBound = errors.New("session is not bound to a team template")
	// ErrTeamTaskUnknown reports a retry on a task id the board does not carry.
	ErrTeamTaskUnknown = errors.New("team task is not on this board")
	// ErrTeamTaskNotFailed reports a retry on a task that is not failed.
	ErrTeamTaskNotFailed = errors.New("team task is not failed")
	// ErrTeamTaskNotRunning reports steering or stopping a task with no live run.
	ErrTeamTaskNotRunning = errors.New("team task is not running")
	// ErrTeamSteerEmpty reports an empty steering message.
	ErrTeamSteerEmpty = errors.New("team steering message is empty")
)

// teamRunState tracks the team executions this controller still owns, so a
// second start is refused and Close can cancel them with the session.
type teamRunState struct {
	mu      sync.Mutex
	active  int
	seq     int
	cancels map[int]context.CancelFunc
	tasks   map[string]*taskCancel
	closed  bool
}

func (s *teamRunState) begin(base context.Context, exclusive bool) (int, context.Context, context.CancelFunc, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || (exclusive && s.active > 0) {
		return 0, nil, nil, false
	}
	s.seq++
	id := s.seq
	ctx, cancel := context.WithCancel(base)
	if s.cancels == nil {
		s.cancels = map[int]context.CancelFunc{}
	}
	s.cancels[id] = cancel
	s.active++
	return id, ctx, cancel, true
}

func (s *teamRunState) end(id int, cancel context.CancelFunc) {
	s.mu.Lock()
	if _, ok := s.cancels[id]; ok {
		delete(s.cancels, id)
		s.active--
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cancelActive cancels running team work without sealing the state for a later
// run, which is what a session switch needs.
func (s *teamRunState) cancelActive() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, cancel := range s.cancels {
		cancels = append(cancels, cancel)
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// cancelAll seals the state and cancels every live run, used by Close.
func (s *teamRunState) cancelAll() {
	s.mu.Lock()
	s.closed = true
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, cancel := range s.cancels {
		cancels = append(cancels, cancel)
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// teamRegistry is the registry this session resolves team templates against.
func (c *Controller) teamRegistry() *team.Registry {
	if c != nil && c.teamTemplates != nil {
		return c.teamTemplates
	}
	return team.DefaultRegistry()
}

func teamRegistryOrDefault(r *team.Registry) *team.Registry {
	if r != nil {
		return r
	}
	return team.NewRegistry()
}

// TeamTemplates returns the templates this session can start: the built-in
// default plus the user's and project's custom templates.
func (c *Controller) TeamTemplates() []team.Template {
	return c.teamRegistry().Templates()
}

// TeamProfiles returns the capability templates a custom role can align to.
func (c *Controller) TeamProfiles() []team.ProfileOption {
	return team.Profiles()
}

// SaveTeamTemplate validates and persists a template to the workspace's project
// scope, then hot-updates the shared registry so the next run and the next
// spawn_agents role lookup see it without rebuilding the session.
func (c *Controller) SaveTeamTemplate(_ context.Context, tmpl team.Template) (team.Template, error) {
	root := strings.TrimSpace(c.WorkspaceRoot())
	if root == "" {
		return team.Template{}, ErrTeamWorkspaceMissing
	}
	if err := team.Validate(tmpl); err != nil {
		return team.Template{}, fmt.Errorf("%w: %v", ErrTeamTemplateInvalid, err)
	}
	saved, err := team.SaveProjectTemplate(root, tmpl)
	if err != nil {
		return team.Template{}, err
	}
	if _, err := c.teamRegistry().UpsertTemplate(saved); err != nil {
		return team.Template{}, fmt.Errorf("%w: %v", ErrTeamTemplateInvalid, err)
	}
	return saved, nil
}

// selectTeamRoles resolves the enabled roles for one run, preserving template
// order. A nil requested list uses the template's enabled roles; an explicit
// list (including an empty one) is validated against the template.
func selectTeamRoles(tmpl team.Template, requested []string) ([]team.Role, error) {
	if requested == nil {
		roles := tmpl.EnabledRoles()
		if len(roles) == 0 {
			return nil, ErrTeamNoRoles
		}
		return roles, nil
	}
	if len(requested) == 0 {
		return nil, ErrTeamNoRoles
	}
	wanted := make(map[string]bool, len(requested))
	for _, id := range requested {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := tmpl.LookupRole(id); !ok {
			return nil, fmt.Errorf("%w: %s", ErrTeamRoleUnknown, id)
		}
		wanted[id] = true
	}
	roles := make([]team.Role, 0, len(wanted))
	for _, role := range tmpl.Roles {
		if wanted[role.ID] {
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		return nil, ErrTeamNoRoles
	}
	return roles, nil
}

// StartTeamRun opens a team run: it binds the session's goal and template,
// stamps the board with one queued task per enabled role, and dispatches those
// tasks through the delegation runner. The HTTP caller returns as soon as the
// board is saved; the role tasks run in the background and update the board.
func (c *Controller) StartTeamRun(ctx context.Context, spec TeamRunSpec) error {
	registry := c.teamRegistry()
	tmpl, ok := registry.LookupTemplate(spec.TemplateID)
	if !ok {
		return ErrTeamTemplateUnknown
	}
	roles, err := selectTeamRoles(tmpl, spec.Roles)
	if err != nil {
		return err
	}
	goal := strings.TrimSpace(spec.Goal)
	// SessionPath takes c.mu, so read it before the board write lock.
	sessionPath := c.SessionPath()
	parentSession := c.parentSessionID()
	now := time.Now().UnixMilli()

	var runID int
	var runCtx context.Context
	var cancel context.CancelFunc
	if c.teamRunner != nil {
		base := extension.ContextWithRuntimeOwner(context.Background(), c.RuntimeOwner())
		id, rctx, cn, ok := c.teamRun.begin(base, true)
		if !ok {
			return ErrTeamRunActive
		}
		runID, runCtx, cancel = id, rctx, cn
	}
	release := func() {
		if c.teamRunner != nil {
			c.teamRun.end(runID, cancel)
		}
	}

	c.SetGoal(goal)
	c.mu.Lock()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		board = teamboard.Board{Schema: teamboard.Schema}
	}
	board.Goal = goal
	board.TemplateID = spec.TemplateID
	board.Tasks = make([]teamboard.Task, 0, len(roles))
	for _, role := range roles {
		board.Tasks = append(board.Tasks, teamboard.Task{
			ID:        "task/" + role.ID,
			Title:     teamRoleTitle(role),
			Role:      role.ID,
			Profile:   role.Profile,
			State:     teamboard.StateQueued,
			UpdatedAt: now,
		})
	}
	err = teamboard.Save(sessionPath, board)
	tasks := append([]teamboard.Task(nil), board.Tasks...)
	c.mu.Unlock()
	if err != nil {
		release()
		return err
	}
	c.notice(fmt.Sprintf("Team run started: template %s, %d roles queued.", spec.TemplateID, len(roles)))
	if c.teamRunner == nil {
		return nil
	}
	go func() {
		defer release()
		c.executeTeamRun(runCtx, sessionPath, parentSession, goal, roles, tasks)
	}()
	return nil
}

// RetryTeamTask re-queues a failed task for another attempt. The retry keeps
// the lineage of what ran before: the attempt count rises and RetryOf points
// at the task it replaces, so a report can show both. With a delegation runner
// wired, the retried role is dispatched again and the board follows it.
func (c *Controller) RetryTeamTask(ctx context.Context, taskID string) error {
	registry := c.teamRegistry()
	sessionPath := c.SessionPath()
	parentSession := c.parentSessionID()

	c.mu.Lock()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		board = teamboard.Board{Schema: teamboard.Schema}
	}
	if strings.TrimSpace(board.TemplateID) == "" {
		c.mu.Unlock()
		return ErrTeamNotBound
	}
	index := -1
	for i := range board.Tasks {
		if board.Tasks[i].ID == taskID {
			index = i
			break
		}
	}
	if index < 0 {
		c.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrTeamTaskUnknown, taskID)
	}
	if board.Tasks[index].State != teamboard.StateFailed {
		state := board.Tasks[index].State
		c.mu.Unlock()
		return fmt.Errorf("%w: %s is %s", ErrTeamTaskNotFailed, taskID, state)
	}
	tmpl, ok := registry.LookupTemplate(board.TemplateID)
	if !ok {
		c.mu.Unlock()
		return ErrTeamTemplateUnknown
	}
	roleID := strings.TrimSpace(board.Tasks[index].Role)
	if roleID == "" {
		roleID = strings.TrimPrefix(board.Tasks[index].ID, "task/")
	}
	role, ok := tmpl.LookupRole(roleID)
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrTeamRoleUnknown, roleID)
	}
	retryOf := board.Tasks[index].ID
	board.Tasks[index].State = teamboard.StateQueued
	board.Tasks[index].Attempt++
	board.Tasks[index].RetryOf = retryOf
	board.Tasks[index].Error = ""
	board.Tasks[index].UpdatedAt = time.Now().UnixMilli()
	task := board.Tasks[index]
	goal := board.Goal
	peers := teamBoardPeers(board, role.ID)

	var runID int
	var runCtx context.Context
	var cancel context.CancelFunc
	if c.teamRunner != nil {
		base := extension.ContextWithRuntimeOwner(context.Background(), c.RuntimeOwner())
		id, rctx, cn, ok := c.teamRun.begin(base, true)
		if !ok {
			c.mu.Unlock()
			return ErrTeamRunActive
		}
		runID, runCtx, cancel = id, rctx, cn
	}
	err = teamboard.Save(sessionPath, board)
	c.mu.Unlock()
	if err != nil {
		if c.teamRunner != nil {
			c.teamRun.end(runID, cancel)
		}
		return err
	}
	if c.teamRunner == nil {
		return nil
	}
	mailbox := newTeamMailbox(tmpl.Roles)
	go func() {
		defer c.teamRun.end(runID, cancel)
		c.executeTeamRole(runCtx, sessionPath, parentSession, goal, role, task, mailbox, peers)
		c.recordTeamMessages(sessionPath, mailbox.Drain("parent"))
	}()
	return nil
}

// executeTeamRun dispatches every enabled role. Write-granted roles run first
// and one at a time so two writers cannot race the same workspace; read-granted
// roles then run concurrently, seeing the post-write tree.
func (c *Controller) executeTeamRun(ctx context.Context, sessionPath, parentSession, goal string, roles []team.Role, tasks []teamboard.Task) {
	byRole := make(map[string]teamboard.Task, len(tasks))
	for _, task := range tasks {
		byRole[task.Role] = task
	}
	writes := make([]team.Role, 0, len(roles))
	reads := make([]team.Role, 0, len(roles))
	for _, role := range roles {
		if role.Grant == team.GrantWrite {
			writes = append(writes, role)
		} else {
			reads = append(reads, role)
		}
	}
	mailbox := newTeamMailbox(roles)
	for _, role := range writes {
		if ctx.Err() != nil {
			c.failQueuedTeamTasks(sessionPath, ctx.Err())
			return
		}
		c.executeTeamRole(ctx, sessionPath, parentSession, goal, role, byRole[role.ID], mailbox, teamRolePeers(roles, role.ID))
	}
	var wg sync.WaitGroup
	for _, role := range reads {
		if ctx.Err() != nil {
			break
		}
		role := role
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.executeTeamRole(ctx, sessionPath, parentSession, goal, role, byRole[role.ID], mailbox, teamRolePeers(roles, role.ID))
		}()
	}
	wg.Wait()
	c.recordTeamMessages(sessionPath, mailbox.Drain("parent"))
	if ctx.Err() != nil {
		c.failQueuedTeamTasks(sessionPath, ctx.Err())
	}
	c.finishTeamGoal(sessionPath, goal)
}

// executeTeamRole runs one role's task through the delegation runner and keeps
// the board task's state, node, reference, result and error in step.
func (c *Controller) executeTeamRole(ctx context.Context, sessionPath, parentSession, goal string, role team.Role, task teamboard.Task, mailbox *delegation.Mailbox, peers []string) {
	if c.teamRunner == nil {
		return
	}
	taskID := task.ID
	if taskID == "" {
		taskID = "task/" + role.ID
	}
	attempt := task.Attempt
	callID := fmt.Sprintf("team/%s/%d", role.ID, attempt+1)
	nodeID := callID + "/0"

	if err := ctx.Err(); err != nil {
		_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
			t.State = teamboard.StateFailed
			t.Failure = string(delegation.FailureCancelled)
			t.Error = "team run cancelled: " + err.Error()
		})
		return
	}
	taskCtx, cancelTask := context.WithCancel(ctx)
	untrackTask := c.teamRun.trackTask(taskID, cancelTask)
	defer func() {
		untrackTask()
		cancelTask()
	}()
	_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
		t.State = teamboard.StateRunning
		t.NodeID = nodeID
		t.Ref = ""
		t.Result = ""
		t.Error = ""
		t.Failure = ""
		t.Read, t.Wrote = nil, nil
		t.Tokens, t.WallMs = 0, 0
	})

	sink := event.Sink(event.Discard)
	if c.sink != nil {
		sink = teamUsageSink{AuditForwarder: event.AuditForwarder{Inner: c.sink}}
	}
	runCtx := agent.WithParentSession(taskCtx, parentSession)
	if mailbox != nil {
		runCtx = delegation.WithMailbox(runCtx, mailbox, role.ID)
	}
	runCtx = agent.WithToolCallContext(runCtx, callID, sink, c, false)
	out, err := c.teamRunner.Run(runCtx, delegation.RunSpec{
		Title:    teamRoleTitle(role),
		Task:     teamRoleTaskPrompt(goal, role, peers),
		Kind:     "team",
		Name:     role.ID,
		Role:     role.ID,
		Profile:  role.Profile,
		ReadOnly: role.Grant != team.GrantWrite,
		Index:    0,
		SteerKey: taskID,
		OnRef:    func(ref string) { _ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) { t.Ref = ref }) },
	})
	env := delegation.Envelope(teamRoleTitle(role), out, err, 0)
	if err != nil {
		msg := strings.TrimSpace(env.Error)
		if ctx.Err() != nil {
			msg = "team run cancelled: " + ctx.Err().Error()
		} else if taskCtx.Err() != nil {
			msg = "stopped by user"
		}
		_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
			t.State = teamboard.StateFailed
			t.Error = truncateTeamText(msg, 1000)
			applyTeamEnvelope(t, env)
		})
		c.finishTeamGoal(sessionPath, goal)
		return
	}
	result := truncateTeamText(strings.TrimSpace(out.Answer), 2000)
	_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
		t.State = teamboard.StateDone
		t.Ref = env.Ref
		t.Result = result
		t.Error = ""
		applyTeamEnvelope(t, env)
	})
	c.finishTeamGoal(sessionPath, goal)
}

// SteerSubagent sends mid-run guidance to a running team or spawned sub-agent
// by its sa_... reference or steer key, when the runner supports steering.
func (c *Controller) SteerSubagent(ref, text string) bool {
	c.mu.Lock()
	r := c.teamRunner
	c.mu.Unlock()
	if s, ok := r.(interface{ Steer(string, string) bool }); ok {
		return s.Steer(strings.TrimSpace(ref), text)
	}
	return false
}

// finishTeamGoal settles the session's goal once every board task has left
// queued/running: complete when all succeeded, blocked when any failed.
func (c *Controller) finishTeamGoal(sessionPath, goal string) {
	if strings.TrimSpace(sessionPath) == "" || strings.TrimSpace(goal) == "" {
		return
	}
	board, err := teamboard.Load(sessionPath)
	if err != nil || len(board.Tasks) == 0 {
		return
	}
	allDone := true
	for _, task := range board.Tasks {
		switch task.State {
		case teamboard.StateQueued, teamboard.StateRunning:
			return
		case teamboard.StateDone:
		default:
			allDone = false
		}
	}
	if strings.TrimSpace(c.Goal()) != strings.TrimSpace(goal) || c.GoalStatus() != GoalStatusRunning {
		return
	}
	status := GoalStatusComplete
	if !allDone {
		status = GoalStatusBlocked
	}
	path, data, ok := c.goals.stop(status, c.goalTodos())
	c.persistGoalState(path, data, ok)
}

// teamUsageSink forwards only usage to the session stream: a team role's tool
// events have no parent card in the transcript, so they are dropped while their
// spend still counts.
type teamUsageSink struct {
	event.AuditForwarder
}

func (s teamUsageSink) Emit(e event.Event) {
	if e.Kind == event.Usage && s.Inner != nil {
		s.Inner.Emit(e)
	}
}

// patchTeamTask applies one mutation to a board task under the session lock,
// keeping the board's read-modify-write serialized with other writers.
func (c *Controller) patchTeamTask(sessionPath, taskID string, mutate func(*teamboard.Task)) error {
	if strings.TrimSpace(sessionPath) == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return err
	}
	for i := range board.Tasks {
		if board.Tasks[i].ID != taskID {
			continue
		}
		mutate(&board.Tasks[i])
		board.Tasks[i].UpdatedAt = time.Now().UnixMilli()
		return teamboard.Save(sessionPath, board)
	}
	return fmt.Errorf("task %s is not on this board", taskID)
}

// failQueuedTeamTasks closes tasks that never started when a run is cancelled.
func (c *Controller) failQueuedTeamTasks(sessionPath string, cause error) {
	if strings.TrimSpace(sessionPath) == "" {
		return
	}
	reason := "team run cancelled"
	if cause != nil {
		reason += ": " + cause.Error()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return
	}
	changed := false
	for i := range board.Tasks {
		if board.Tasks[i].State != teamboard.StateQueued {
			continue
		}
		board.Tasks[i].State = teamboard.StateFailed
		board.Tasks[i].Failure = string(delegation.FailureCancelled)
		board.Tasks[i].Error = reason
		board.Tasks[i].UpdatedAt = time.Now().UnixMilli()
		changed = true
	}
	if changed {
		_ = teamboard.Save(sessionPath, board)
	}
}

func teamRoleTitle(role team.Role) string {
	if name := strings.TrimSpace(role.Name); name != "" {
		return name
	}
	return role.ID
}

func teamRoleTaskPrompt(goal string, role team.Role, peers []string) string {
	var b strings.Builder
	b.WriteString("Team goal:\n")
	b.WriteString(goal)
	b.WriteString("\n\nYour role: ")
	b.WriteString(teamRoleTitle(role))
	b.WriteString(" (")
	b.WriteString(role.ID)
	b.WriteString(")")
	if desc := strings.TrimSpace(role.Description); desc != "" {
		b.WriteString("\nRole responsibility: ")
		b.WriteString(desc)
	}
	if len(peers) > 0 {
		b.WriteString("\nTeammates you can message with send_subagent_message: ")
		b.WriteString(strings.Join(peers, ", "))
		b.WriteString(". Address the coordinator as \"parent\".")
	}
	b.WriteString("\n\nComplete the part of the team goal that belongs to this role. Return a concise, evidence-backed result the coordinator can merge with the other roles' results.")
	if role.Grant != team.GrantWrite {
		b.WriteString(" This role is read-only: do not modify workspace files.")
	}
	return b.String()
}

func truncateTeamText(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// TeamBoard returns the session's task board. A session that never started a
// team run answers with an empty board, the same way a missing file reads.
func (c *Controller) TeamBoard() teamboard.Board {
	board, err := teamboard.Load(c.SessionPath())
	if err != nil {
		return teamboard.Board{Schema: teamboard.Schema, Tasks: []teamboard.Task{}}
	}
	return board
}

// boardLocked loads the board for a write. Callers hold c.mu, which is what
// makes the read-modify-write of the board a single serialized step inside
// the session. The path is read off the field, not SessionPath(): the accessor
// takes the same lock the caller already holds.
func (c *Controller) boardLocked() teamboard.Board {
	board, err := teamboard.Load(c.sessionPath)
	if err != nil {
		return teamboard.Board{Schema: teamboard.Schema}
	}
	return board
}

// FoldBoardToGraph is the D.8 fold: the board is the source of truth and the
// execution graph is the projection, so a refresh reads the graph and rewrites
// the board states that follow from it — running / review (done + pending
// approval) / done / failed. A task whose node has not appeared yet keeps its
// own state: the fold never invents transitions the graph cannot witness.
func (c *Controller) FoldBoardToGraph() {
	path := c.SessionPath()
	if strings.TrimSpace(path) == "" {
		return
	}
	graph := c.ExecutionGraph()
	pending := c.PendingPrompt()
	c.mu.Lock()
	defer c.mu.Unlock()
	board, err := teamboard.Load(path)
	if err != nil || len(board.Tasks) == 0 {
		return
	}
	taken := map[string]bool{}
	for _, task := range board.Tasks {
		if task.NodeID != "" {
			taken[task.NodeID] = true
		}
	}
	changed := false
	for i := range board.Tasks {
		task := &board.Tasks[i]
		if bindTaskNode(graph.Graph.Nodes, task, taken) {
			task.UpdatedAt = time.Now().UnixMilli()
			changed = true
		}
		if task.NodeID == "" {
			continue
		}
		node, ok := graph.Graph.Node(task.NodeID)
		if !ok {
			continue
		}
		next := task.State
		switch node.State {
		case agentgraph.StateRunning:
			next = teamboard.StateRunning
		case agentgraph.StateCompleted, agentgraph.StateAdopted:
			// A completed node whose checks are not yet cleared is in review;
			// when the completion gate's checks are all discharged it is done.
			if pending {
				next = teamboard.StateReview
			} else {
				next = teamboard.StateDone
			}
		case agentgraph.StateFailed:
			next = teamboard.StateFailed
		}
		if next != task.State {
			task.State = next
			task.UpdatedAt = time.Now().UnixMilli()
			changed = true
		}
	}
	if changed {
		_ = teamboard.Save(path, board)
	}
}

// bindTaskNode pairs a task with the graph node that carries its role's
// profile. The board is stamped before any delegation exists, so a task with
// no NodeID adopts the newest unclaimed node whose profile matches — the
// profile is what the kernel assigned through spawn_agents' role mapping.
func bindTaskNode(nodes []agentgraph.Node, task *teamboard.Task, taken map[string]bool) bool {
	if task.NodeID != "" {
		return false
	}
	want := task.Profile
	if want == "" {
		want = task.Role
	}
	if want == "" {
		return false
	}
	var best *agentgraph.Node
	for i := range nodes {
		node := &nodes[i]
		if taken[node.ID] || node.Profile != want {
			continue
		}
		if best == nil || nodeOlder(best, node) {
			best = node
		}
	}
	if best == nil {
		return false
	}
	task.NodeID = best.ID
	taken[best.ID] = true
	return true
}

// nodeOlder reports whether a is older than b by the stamps the graph carries.
func nodeOlder(a, b *agentgraph.Node) bool {
	if a.StartedAt != b.StartedAt {
		return a.StartedAt < b.StartedAt
	}
	if a.QueuedAt != b.QueuedAt {
		return a.QueuedAt < b.QueuedAt
	}
	return a.ID < b.ID
}

// pendingApprovalForTask reports whether the session currently holds a pending
// approval, plan decision or ask that belongs to this task's turn. The fold
// does not attribute every pending item to every task: only a task whose node
// completed can be waiting on review, so the check is only reached there.
func (c *Controller) pendingApprovalForTask(task *teamboard.Task) bool {
	return c.PendingPrompt()
}
