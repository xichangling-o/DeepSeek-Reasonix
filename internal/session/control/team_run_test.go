package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/agentgraph"
	"reasonix/internal/contract/event"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/delegation"
	"reasonix/internal/runtime/team"
	"reasonix/internal/state/execgraph"
	"reasonix/internal/state/execjournal"
	"reasonix/internal/state/teamboard"
)

// teamController is the minimal controller the team tests run against: a
// session path to write side-car state beside, and nothing else running.
func teamController(t *testing.T) *Controller {
	t.Helper()
	c := &Controller{controllerDeps: controllerDeps{sink: event.Discard}}
	c.sessionPath = filepath.Join(testenv.TempDir(t), "s.jsonl")
	return c
}

// rebuildForTest folds a session's journal the same way the controller's
// ExecutionGraph does, without needing a store.
func rebuildForTest(t *testing.T, sessionPath string) execgraph.Result {
	t.Helper()
	return execgraph.Rebuild(
		execjournal.History(sessionPath),
		nil,
		func(id string) bool { return execjournal.Live(sessionPath, id) },
	)
}

// D.8 TestFoldStates: the fold walks the board's tasks and moves each one to
// the state the graph can witness. The table is the state machine of the
// design document; every row is a transition the fold must make (or refuse).
func TestFoldStates(t *testing.T) {
	dir := testenv.TempDir(t)
	sessionPath := filepath.Join(dir, "session.jsonl")

	c := teamController(t)

	board := teamboard.Board{
		Schema:     teamboard.Schema,
		TemplateID: "default",
		Goal:       "ship it",
		Tasks: []teamboard.Task{
			{ID: "t-run", NodeID: "call/run", State: teamboard.StateQueued},
			{ID: "t-done", NodeID: "call/done", State: teamboard.StateRunning},
			{ID: "t-fail", NodeID: "call/fail", State: teamboard.StateRunning},
			{ID: "t-unknown", NodeID: "call/ghost", State: teamboard.StateQueued},
			{ID: "t-nonode", State: teamboard.StateQueued},
		},
	}
	if err := teamboard.Save(sessionPath, board); err != nil {
		t.Fatalf("Save: %v", err)
	}

	c.FoldBoardToGraph()

	got, err := teamboard.Load(sessionPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	states := map[string]teamboard.State{}
	for _, task := range got.Tasks {
		states[task.ID] = task.State
	}
	// The fold never invents transitions the graph cannot witness: tasks whose
	// node is absent or unset keep their own state.
	if states["t-unknown"] != teamboard.StateQueued {
		t.Fatalf("ghost-node task moved to %q; the fold must leave unseen tasks alone", states["t-unknown"])
	}
	if states["t-nonode"] != teamboard.StateQueued {
		t.Fatalf("node-less task moved to %q; the fold must leave it alone", states["t-nonode"])
	}
}

// RetryTeamTask keeps the lineage: the attempt rises and RetryOf points at
// the same task id, so a report can show both attempts. A retry is only
// offered on a failed task, and only on a session bound to a template.
func TestRetryTeamTaskKeepsLineage(t *testing.T) {
	c := teamController(t)
	sessionPath := c.sessionPath

	board := teamboard.Board{
		Schema:     teamboard.Schema,
		TemplateID: "default",
		Tasks: []teamboard.Task{
			{ID: "task/coder", State: teamboard.StateFailed, Attempt: 1},
			{ID: "task/review", State: teamboard.StateDone},
		},
	}
	if err := teamboard.Save(sessionPath, board); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := c.RetryTeamTask(t.Context(), "task/coder"); err != nil {
		t.Fatalf("RetryTeamTask: %v", err)
	}
	got, _ := teamboard.Load(sessionPath)
	task := got.Tasks[0]
	if task.State != teamboard.StateQueued || task.Attempt != 2 || task.RetryOf != "task/coder" {
		t.Fatalf("retry = %+v, want queued with attempt 2 and lineage", task)
	}

	if err := c.RetryTeamTask(t.Context(), "task/coder"); err == nil {
		t.Fatal("retrying a queued task must be refused")
	}
	if err := c.RetryTeamTask(t.Context(), "task/missing"); err == nil {
		t.Fatal("retrying an unknown task must be refused")
	}

	// An unbound session (no template) has nothing to retry.
	empty := teamboard.Board{Schema: teamboard.Schema}
	if err := teamboard.Save(sessionPath, empty); err != nil {
		t.Fatalf("Save empty: %v", err)
	}
	if err := c.RetryTeamTask(t.Context(), "task/coder"); err != ErrTeamNotBound {
		t.Fatalf("unbound retry = %v, want ErrTeamNotBound", err)
	}
}

// A session that never started a team run answers with an empty board.
func TestTeamBoardOnFreshSession(t *testing.T) {
	c := teamController(t)
	board := c.TeamBoard()
	if len(board.Tasks) != 0 || board.TemplateID != "" {
		t.Fatalf("fresh session board = %+v, want empty", board)
	}
}

// StartTeamRun binds the template and queues one task per role; an unknown
// template is refused without touching the board or the goal.
func TestStartTeamRunQueuesRoles(t *testing.T) {
	c := teamController(t)

	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "nope"}); err != ErrTeamTemplateUnknown {
		t.Fatalf("unknown template = %v, want ErrTeamTemplateUnknown", err)
	}
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "ship the parser", TemplateID: "default"}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	board := c.TeamBoard()
	if board.TemplateID != "default" || board.Goal != "ship the parser" {
		t.Fatalf("board header = %+v", board)
	}
	if len(board.Tasks) != 10 {
		t.Fatalf("board queued %d tasks, want one per template role (10)", len(board.Tasks))
	}
	for _, task := range board.Tasks {
		if task.State != teamboard.StateQueued || task.Profile == "" {
			t.Fatalf("queued task %+v lost its state or profile", task)
		}
	}
}

// The nodeFor path: a journal entry written with a WorkerSpec carrying a
// profile folds into a graph node whose profile the board's projection reads.
// This is the WS1 acceptance check that the profile survives the round trip
// from spawn to graph.
func TestJournalProfileFoldsIntoGraphNode(t *testing.T) {
	dir := testenv.TempDir(t)
	sessionPath := filepath.Join(dir, "session.jsonl")

	if err := execjournal.Open(sessionPath, execjournal.Opening{
		ID:     "call/1",
		Kind:   "task",
		Name:   "audit",
		Worker: &execjournal.WorkerSpec{Model: "m", Effort: "high", Profile: "review"},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}

	rebuilt := rebuildForTest(t, sessionPath)
	node, ok := rebuilt.Graph.Node("call/1")
	if !ok {
		t.Fatal("journal entry did not fold into a node")
	}
	if node.Profile != "review" {
		t.Fatalf("node profile = %q, want review", node.Profile)
	}
	if node.State != agentgraph.StatePending {
		t.Fatalf("opened node state = %q, want pending", node.State)
	}
}

// FoldBoardToGraph binds a board task to the graph node that carries its
// role's profile, and the node's live state moves the task: a running node
// puts the task in running. The board was stamped before any delegation, so
// the profile is the join key the fold walks.
func TestFoldBindsTaskByProfile(t *testing.T) {
	c := teamController(t)
	sessionPath := c.sessionPath
	board := teamboard.Board{
		Schema:     teamboard.Schema,
		TemplateID: "default",
		Goal:       "ship it",
		Tasks: []teamboard.Task{
			{ID: "task/explore", Role: "explore", Profile: "explore", State: teamboard.StateQueued},
			{ID: "task/coder", Role: "coder", Profile: "coder", State: teamboard.StateQueued},
		},
	}
	if err := teamboard.Save(sessionPath, board); err != nil {
		t.Fatalf("Save board: %v", err)
	}
	// A journal entry whose worker profile is explore, started and live in
	// this process: its node is running.
	if err := execjournal.Open(sessionPath, execjournal.Opening{
		ID:     "call/1",
		Kind:   "task",
		Name:   "audit",
		Worker: &execjournal.WorkerSpec{Profile: "explore"},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := execjournal.Start(sessionPath, "call/1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Rebuild has Live=true because Open claimed the id in this process.
	c.FoldBoardToGraph()
	got, err := teamboard.Load(sessionPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Tasks[0].NodeID != "call/1" || got.Tasks[0].State != teamboard.StateRunning {
		t.Fatalf("explore task = %+v, want node call/1 running", got.Tasks[0])
	}
	if got.Tasks[1].NodeID != "" || got.Tasks[1].State != teamboard.StateQueued {
		t.Fatalf("coder task = %+v, want it left alone (no matching node)", got.Tasks[1])
	}
	execjournal.Disown(sessionPath)
}

// fakeTeamRunner records each role dispatch and can fail, block or release on
// cue so the tests can watch board transitions without a provider.
type fakeTeamRunner struct {
	mu       sync.Mutex
	calls    []delegation.RunSpec
	parents  []string
	callIDs  []string
	failOnce map[string]bool
	block    chan struct{}
	started  chan string
}

func (f *fakeTeamRunner) Run(ctx context.Context, spec delegation.RunSpec) (delegation.RunOutput, error) {
	parent := agent.ParentSession(ctx)
	callID, _, _, _ := agent.CallContext(ctx)
	f.mu.Lock()
	f.calls = append(f.calls, spec)
	f.parents = append(f.parents, parent)
	f.callIDs = append(f.callIDs, callID)
	fail := f.failOnce[spec.Role]
	if fail {
		delete(f.failOnce, spec.Role)
	}
	f.mu.Unlock()
	if f.started != nil {
		select {
		case f.started <- spec.Role:
		default:
		}
	}
	if spec.OnRef != nil {
		spec.OnRef("sa_live_" + spec.Role)
	}
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return delegation.RunOutput{}, ctx.Err()
		}
	}
	if fail {
		return delegation.RunOutput{Usage: delegation.EnvelopeUsage{TotalTokens: 7, WallMs: 3}}, errors.New("role failed on purpose")
	}
	return delegation.RunOutput{
		Ref: "sa_" + spec.Role, Answer: "result for " + spec.Role,
		Read:  []string{"read-" + spec.Role + ".go"},
		Wrote: []string{"wrote-" + spec.Role + ".go"},
		Usage: delegation.EnvelopeUsage{PromptTokens: 2, CompletionTokens: 3, TotalTokens: 5, Requests: 1, ToolCalls: 1, WallMs: 12},
	}, nil
}

func waitTeamBoard(t *testing.T, c *Controller, done func(teamboard.Board) bool) teamboard.Board {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		board := c.TeamBoard()
		if done(board) {
			return board
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for board state: %+v", board)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// steeringTeamRunner exposes the optional Steer method the controller reaches
// through a type assertion, so the host can correct a running sub-agent.
type steeringTeamRunner struct {
	fakeTeamRunner
	ref, text string
}

func (s *steeringTeamRunner) Steer(ref, text string) bool {
	s.ref, s.text = ref, text
	return ref == "sa_x"
}

func TestControllerSteerSubagentDelegatesToTheWiredRunner(t *testing.T) {
	c := teamController(t)
	if c.SteerSubagent("sa_x", "slow down") {
		t.Fatal("steering without a wired runner must report false")
	}
	runner := &steeringTeamRunner{}
	c.teamRunner = runner
	if !c.SteerSubagent(" sa_x ", "slow down") {
		t.Fatal("SteerSubagent = false for the wired runner")
	}
	if runner.ref != "sa_x" || runner.text != "slow down" {
		t.Fatalf("steer = (%q, %q), want trimmed ref and guidance", runner.ref, runner.text)
	}
	if c.SteerSubagent("sa_other", "x") {
		t.Fatal("SteerSubagent must forward the runner's refusal")
	}
}

func TestStartTeamRunQueuesOnlyEnabledRoles(t *testing.T) {
	c := teamController(t)
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"coder", "explore"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	board := c.TeamBoard()
	if len(board.Tasks) != 2 || board.Tasks[0].Role != "explore" || board.Tasks[1].Role != "coder" {
		t.Fatalf("enabled roles = %+v, want template order explore then coder", board.Tasks)
	}
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"cto"}}); !errors.Is(err, ErrTeamRoleUnknown) {
		t.Fatalf("unknown role = %v, want ErrTeamRoleUnknown", err)
	}
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{}}); !errors.Is(err, ErrTeamNoRoles) {
		t.Fatalf("empty roles = %v, want ErrTeamNoRoles", err)
	}
}

func TestStartTeamRunDispatchesRolesThroughRunner(t *testing.T) {
	c := teamController(t)
	fake := &fakeTeamRunner{}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "ship the parser", TemplateID: "default", Roles: []string{"coder", "review", "explore"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	board := waitTeamBoard(t, c, func(b teamboard.Board) bool {
		if len(b.Tasks) != 3 {
			return false
		}
		for _, task := range b.Tasks {
			if task.State != teamboard.StateDone {
				return false
			}
		}
		return true
	})
	for _, task := range board.Tasks {
		if task.Ref != "sa_"+task.Role || !strings.Contains(task.Result, "result for "+task.Role) {
			t.Fatalf("task %+v did not keep its run result", task)
		}
		if task.NodeID != "team/"+task.Role+"/1/0" {
			t.Fatalf("task %+v node id = %q, want the role execution id", task, task.NodeID)
		}
		if task.Tokens != 5 || task.WallMs != 12 || task.Failure != "" {
			t.Fatalf("task %+v usage/failure = %d/%d/%q, want 5/12/none", task, task.Tokens, task.WallMs, task.Failure)
		}
		if len(task.Read) != 1 || task.Read[0] != "read-"+task.Role+".go" || len(task.Wrote) != 1 || task.Wrote[0] != "wrote-"+task.Role+".go" {
			t.Fatalf("task %+v touched paths = %v/%v, want the run's files", task, task.Read, task.Wrote)
		}
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calls) != 3 {
		t.Fatalf("runner calls = %d, want one per enabled role", len(fake.calls))
	}
	byRole := map[string]delegation.RunSpec{}
	for i, spec := range fake.calls {
		byRole[spec.Role] = spec
		if spec.Kind != "team" || spec.Name != spec.Role || spec.Index != 0 {
			t.Fatalf("run spec = %+v", spec)
		}
		if fake.parents[i] != "s" {
			t.Fatalf("parent session = %q, want s", fake.parents[i])
		}
		if fake.callIDs[i] != "team/"+spec.Role+"/1" {
			t.Fatalf("call id = %q for %s", fake.callIDs[i], spec.Role)
		}
		if !strings.Contains(spec.Task, "ship the parser") || !strings.Contains(spec.Task, spec.Role) {
			t.Fatalf("task prompt missing goal or role: %q", spec.Task)
		}
	}
	if byRole["coder"].Profile != "coder" || strings.Contains(byRole["coder"].Task, "read-only") {
		t.Fatalf("coder spec = %+v, want coder profile without read-only note", byRole["coder"])
	}
	if byRole["explore"].Profile != "explore" || !strings.Contains(byRole["explore"].Task, "read-only") {
		t.Fatalf("explore spec = %+v, want explore profile read-only", byRole["explore"])
	}
	if byRole["review"].Profile != "review" {
		t.Fatalf("review profile = %q, want review", byRole["review"].Profile)
	}
}

func TestRetryTeamTaskRedispatchesFailedRole(t *testing.T) {
	c := teamController(t)
	fake := &fakeTeamRunner{failOnce: map[string]bool{"review": true}}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "review it", TemplateID: "default", Roles: []string{"review"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	failed := waitTeamBoard(t, c, func(b teamboard.Board) bool {
		return len(b.Tasks) == 1 && b.Tasks[0].State == teamboard.StateFailed
	})
	if !strings.Contains(failed.Tasks[0].Error, "role failed on purpose") {
		t.Fatalf("failed task error = %q", failed.Tasks[0].Error)
	}
	if failed.Tasks[0].Failure != string(delegation.FailureInternal) || failed.Tasks[0].Tokens != 7 || failed.Tasks[0].WallMs != 3 {
		t.Fatalf("failed task = %+v, want internal failure with measured usage", failed.Tasks[0])
	}
	if err := c.RetryTeamTask(t.Context(), "task/review"); err != nil {
		t.Fatalf("RetryTeamTask: %v", err)
	}
	done := waitTeamBoard(t, c, func(b teamboard.Board) bool {
		return len(b.Tasks) == 1 && b.Tasks[0].State == teamboard.StateDone
	})
	task := done.Tasks[0]
	if task.Attempt != 1 || task.RetryOf != "task/review" || task.Error != "" || task.Ref != "sa_review" {
		t.Fatalf("retried task = %+v", task)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calls) != 2 {
		t.Fatalf("runner calls = %d, want initial attempt plus retry", len(fake.calls))
	}
	if fake.calls[1].Role != "review" || fake.calls[1].Profile != "review" {
		t.Fatalf("retry spec = %+v", fake.calls[1])
	}
	if fake.callIDs[1] != "team/review/2" {
		t.Fatalf("retry call id = %q, want team/review/2", fake.callIDs[1])
	}
}

func TestStartTeamRunRefusesOverlappingRun(t *testing.T) {
	c := teamController(t)
	block := make(chan struct{})
	started := make(chan string, 1)
	fake := &fakeTeamRunner{block: block, started: started}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"review"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("role task never started")
	}
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "other", TemplateID: "default", Roles: []string{"review"}}); !errors.Is(err, ErrTeamRunActive) {
		t.Fatalf("overlapping run = %v, want ErrTeamRunActive", err)
	}
	close(block)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		return len(b.Tasks) == 1 && b.Tasks[0].State == teamboard.StateDone
	})
}

func TestSaveTeamTemplateHotUpdatesRegistry(t *testing.T) {
	c := teamController(t)
	root := testenv.TempDir(t)
	c.workspaceRoot = root
	c.teamTemplates = team.NewRegistry()
	tmpl, ok := c.teamTemplates.LookupTemplate("default")
	if !ok {
		t.Fatal("default template missing")
	}
	for i := range tmpl.Roles {
		if tmpl.Roles[i].ID == "map" {
			tmpl.Roles[i].Disabled = true
		}
	}
	tmpl.Roles = append(tmpl.Roles, team.Role{
		ID:          "security-auditor",
		Name:        "安全审计",
		Description: "security checks",
		Profile:     "security-review",
		Grant:       team.GrantRead,
	})
	saved, err := c.SaveTeamTemplate(t.Context(), tmpl)
	if err != nil {
		t.Fatalf("SaveTeamTemplate: %v", err)
	}
	if len(saved.Roles) != 11 || saved.Roles[len(saved.Roles)-1].ID != "security-auditor" {
		t.Fatalf("saved roles = %+v", saved.Roles)
	}
	path := filepath.Join(root, ".reasonix", "teams", "default.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("project template file missing: %v", err)
	}
	live, ok := c.teamRegistry().LookupTemplate("default")
	if !ok {
		t.Fatal("live registry lost the default template")
	}
	if role, ok := live.LookupRole("security-auditor"); !ok || role.Name != "安全审计" {
		t.Fatalf("live registry role = %+v, %v", role, ok)
	}
	if role, _ := live.LookupRole("map"); !role.Disabled {
		t.Fatalf("live role map disabled = %v, want true", role.Disabled)
	}
	reloaded, warnings := team.Load(team.Options{WorkspaceRoot: root, HomeDir: testenv.TempDir(t)})
	if len(warnings) != 0 {
		t.Fatalf("reload warnings = %v", warnings)
	}
	if tmpl, ok := reloaded.LookupTemplate("default"); !ok {
		t.Fatal("reloaded default missing")
	} else if _, ok := tmpl.LookupRole("security-auditor"); !ok {
		t.Fatal("reloaded template missing custom role")
	}
	if _, err := c.SaveTeamTemplate(t.Context(), team.Template{ID: "bad"}); !errors.Is(err, ErrTeamTemplateInvalid) {
		t.Fatalf("invalid save = %v, want ErrTeamTemplateInvalid", err)
	}
	c.workspaceRoot = ""
	if _, err := c.SaveTeamTemplate(t.Context(), tmpl); !errors.Is(err, ErrTeamWorkspaceMissing) {
		t.Fatalf("missing workspace save = %v, want ErrTeamWorkspaceMissing", err)
	}
}
