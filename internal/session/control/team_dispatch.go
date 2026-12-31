package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"reasonix/internal/contract/event"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/delegation"
	"reasonix/internal/state/teamboard"
)

// Dispatching board tasks: the shared run spine every team task goes through,
// plus the run's unified delivery step — one summary pass that merges the
// roles' results into a single final report on the board.

// Summary delivery: after a run's roles have all left the board, one read-only
// write-up pass merges their results into a single report the reader can
// consume without opening each card. The kernel owns this task — it is not a
// template role, it cannot be retried by hand, and its failure never blocks
// the goal, because the per-role results still stand.
const (
	summaryRoleID = "summary"
	// teamSummaryProfile is the capability the delivery pass runs under.
	teamSummaryProfile = "write-up"
	// teamSummarySectionRunes bounds one role's result inside the summary
	// prompt; the board keeps the full text regardless.
	teamSummarySectionRunes = 6000
)

// executeTeamSummary is the unified delivery step at the end of a team run: it
// stamps the board with the delivery task and dispatches the write-up pass
// over every done role's result. A run where nothing succeeded adds nothing.
func (c *Controller) executeTeamSummary(ctx context.Context, sessionPath, parentSession, goal string) {
	if c.teamRunner == nil {
		return
	}
	c.mu.Lock()
	board, err := teamboard.Load(sessionPath)
	sections := make([]string, 0, len(board.Tasks))
	for _, task := range board.Tasks {
		if task.Role == summaryRoleID || task.State != teamboard.StateDone || strings.TrimSpace(task.Result) == "" {
			continue
		}
		sections = append(sections, "### "+teamSummaryHeading(task)+"\n"+truncateTeamText(task.Result, teamSummarySectionRunes))
	}
	if err == nil && len(sections) > 0 {
		board.Tasks = append(board.Tasks, teamboard.Task{
			ID:        "task/" + summaryRoleID,
			Title:     summaryRoleID,
			Role:      summaryRoleID,
			Profile:   teamSummaryProfile,
			State:     teamboard.StateQueued,
			UpdatedAt: time.Now().UnixMilli(),
		})
		err = teamboard.Save(sessionPath, board)
	}
	c.mu.Unlock()
	if err != nil || len(sections) == 0 {
		return
	}
	c.dispatchTeamTask(ctx, sessionPath, parentSession, teamboard.Task{ID: "task/" + summaryRoleID}, delegation.RunSpec{
		Title:    summaryRoleID,
		Task:     teamSummaryPrompt(goal, sections),
		Kind:     "team",
		Name:     summaryRoleID,
		Role:     summaryRoleID,
		Profile:  teamSummaryProfile,
		ReadOnly: true,
		SteerKey: "task/" + summaryRoleID,
	}, nil)
	c.finishTeamGoal(sessionPath, goal)
}

// dispatchTeamTask is the shared spine of every board task run: cancellation,
// task tracking, the running patch, the delegation call and the done/failed
// patches. Role tasks and the summary delivery differ only in their spec.
func (c *Controller) dispatchTeamTask(ctx context.Context, sessionPath, parentSession string, task teamboard.Task, spec delegation.RunSpec, mailbox *delegation.Mailbox) {
	taskID := task.ID
	if taskID == "" {
		taskID = "task/" + spec.Role
	}
	attempt := task.Attempt
	callID := fmt.Sprintf("team/%s/%d", spec.Role, attempt+1)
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
		runCtx = delegation.WithMailbox(runCtx, mailbox, spec.Role)
	}
	runCtx = agent.WithToolCallContext(runCtx, callID, sink, c, false)
	spec.OnRef = func(ref string) { _ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) { t.Ref = ref }) }
	out, err := c.teamRunner.Run(runCtx, spec)
	env := delegation.Envelope(spec.Title, out, err, 0)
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
		return
	}
	// The board keeps the role's answer in full; the workbench folds the
	// display, so length costs storage, not clarity.
	result := strings.TrimSpace(out.Answer)
	_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
		t.State = teamboard.StateDone
		t.Ref = env.Ref
		t.Result = result
		t.Error = ""
		applyTeamEnvelope(t, env)
	})
}

func teamSummaryHeading(task teamboard.Task) string {
	if title := strings.TrimSpace(task.Title); title != "" && title != task.Role {
		return title
	}
	return task.Role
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

func teamSummaryPrompt(goal string, sections []string) string {
	var b strings.Builder
	b.WriteString("Team goal:\n")
	b.WriteString(goal)
	b.WriteString("\n\nEvery role below has finished its part of the goal. Merge their results into ONE unified final report for the reader: what was delivered, the key outcomes with their evidence (files, checks, numbers), and anything still open. Synthesize; do not enumerate the roles or paste their notes back.\n\nRole results:\n")
	for _, section := range sections {
		b.WriteString(section)
		b.WriteString("\n\n")
	}
	return b.String()
}
