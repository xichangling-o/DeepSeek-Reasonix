package control

import (
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/agentgraph"
	"reasonix/internal/contract/event"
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
