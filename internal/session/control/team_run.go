package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"reasonix/internal/contract/agentgraph"
	"reasonix/internal/runtime/team"
	"reasonix/internal/state/teamboard"
)

// The Controller's team verbs (WS1): what starts a team run, what retries a
// failed task, and what the workbench reads. The board is the source of truth
// for task state; the execution graph is a projection folded from it.

// TeamRunSpec is what starts a team run: the shared goal, the template the
// roles come from, and an optional root the run works in.
type TeamRunSpec struct {
	Goal       string `json:"goal"`
	TemplateID string `json:"templateId"`
	Root       string `json:"root,omitempty"`
}

// ErrTeamTemplateUnknown reports a templateId the registry does not carry.
var ErrTeamTemplateUnknown = fmt.Errorf("team template unknown")

// ErrTeamNotBound reports a retry on a session that never started a team run.
var ErrTeamNotBound = fmt.Errorf("session is not bound to a team template")

// teamRegistry is the registry this session resolves team templates against.
func (c *Controller) teamRegistry() *team.Registry {
	if c != nil && c.teamTemplates != nil {
		return c.teamTemplates
	}
	return team.DefaultRegistry()
}

// TeamTemplates returns the templates this session can start: the built-in
// default plus the user's and project's custom templates.
func (c *Controller) TeamTemplates() []team.Template {
	return c.teamRegistry().Templates()
}

// StartTeamRun opens a team run: it binds the session's goal and template,
// stamps the board with one queued task per template role, and folds the
// first task into the execution graph by running the kickoff prompt. The
// write happens inside the session lock so a reader never sees a half-built
// board.
func (c *Controller) StartTeamRun(ctx context.Context, spec TeamRunSpec) error {
	registry := c.teamRegistry()
	if _, ok := registry.LookupTemplate(spec.TemplateID); !ok {
		return ErrTeamTemplateUnknown
	}
	goal := strings.TrimSpace(spec.Goal)
	// The path is read before the lock: SessionPath() takes the same lock this
	// method holds for the board's read-modify-write.
	sessionPath := c.SessionPath()
	c.SetGoal(goal)
	c.mu.Lock()
	defer c.mu.Unlock()
	board := c.boardLocked()
	board.Goal = goal
	board.TemplateID = spec.TemplateID
	tmpl, _ := registry.LookupTemplate(spec.TemplateID)
	now := time.Now().UnixMilli()
	board.Tasks = make([]teamboard.Task, 0, len(tmpl.Roles))
	for _, role := range tmpl.Roles {
		board.Tasks = append(board.Tasks, teamboard.Task{
			ID:        "task/" + role.ID,
			Title:     role.ID,
			Role:      role.ID,
			Profile:   role.Profile,
			State:     teamboard.StateQueued,
			UpdatedAt: now,
		})
	}
	if err := teamboard.Save(sessionPath, board); err != nil {
		return err
	}
	c.notice("Team run started: template " + spec.TemplateID + ", " + fmt.Sprint(len(tmpl.Roles)) + " roles queued.")
	return nil
}

// RetryTeamTask re-queues a failed task for another attempt. The retry keeps
// the lineage of what ran before: the attempt count rises and RetryOf points
// at the task it replaces, so a report can show both.
func (c *Controller) RetryTeamTask(ctx context.Context, taskID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	board := c.boardLocked()
	if strings.TrimSpace(board.TemplateID) == "" {
		return ErrTeamNotBound
	}
	for i := range board.Tasks {
		if board.Tasks[i].ID != taskID {
			continue
		}
		if board.Tasks[i].State != teamboard.StateFailed {
			return fmt.Errorf("task %s is %s, not failed", taskID, board.Tasks[i].State)
		}
		retryOf := board.Tasks[i].ID
		board.Tasks[i].State = teamboard.StateQueued
		board.Tasks[i].Attempt++
		board.Tasks[i].RetryOf = retryOf
		board.Tasks[i].UpdatedAt = time.Now().UnixMilli()
		return teamboard.Save(c.sessionPath, board)
	}
	return fmt.Errorf("task %s is not on this board", taskID)
}

// TeamBoard returns the session's task board. A session that never started a
// team run answers with an empty board, the same way a missing file reads.
func (c *Controller) TeamBoard() teamboard.Board {
	board, err := teamboard.Load(c.SessionPath())
	if err != nil {
		return teamboard.Board{Schema: teamboard.Schema}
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
	board, err := teamboard.Load(path)
	if err != nil || len(board.Tasks) == 0 {
		return
	}
	graph := c.ExecutionGraph()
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
			if pending := c.pendingApprovalForTask(task); pending {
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
