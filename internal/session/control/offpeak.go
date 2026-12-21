package control

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"reasonix/internal/contract/event"
	"reasonix/internal/contract/tool"
	"reasonix/internal/state/offpeak"
)

// The off-peak queue is the local idle-time task surface: the user explicitly
// defers work, the queue stores it for the session that submitted it, and the
// controller starts the next task when that session is idle after a turn.

func (c *Controller) offpeakStore() (*offpeak.Store, error) {
	if c == nil || strings.TrimSpace(c.offpeakDir) == "" {
		return nil, fmt.Errorf("off-peak queue is not configured for this session")
	}
	return offpeak.Open(c.offpeakDir)
}

func offPeakView(t offpeak.Task) tool.OffPeakTaskView {
	v := tool.OffPeakTaskView{
		ID: t.ID, Title: t.Title, Prompt: t.Prompt, Workspace: t.Workspace, SessionPath: t.SessionPath,
		Model: t.Model, Status: string(t.Status), Error: t.Error, Result: t.Result,
	}
	if !t.CreatedAt.IsZero() {
		v.CreatedAt = t.CreatedAt.UnixMilli()
	}
	if !t.StartedAt.IsZero() {
		v.StartedAt = t.StartedAt.UnixMilli()
	}
	if !t.EndedAt.IsZero() {
		v.EndedAt = t.EndedAt.UnixMilli()
	}
	return v
}

// OffPeakSubmit implements tool.OffPeakHost.
func (c *Controller) OffPeakSubmit(ctx context.Context, title, prompt, workspace, model string) (tool.OffPeakTaskView, error) {
	store, err := c.offpeakStore()
	if err != nil {
		return tool.OffPeakTaskView{}, err
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = c.WorkspaceRoot()
	}
	task, err := store.Enqueue(ctx, offpeak.Task{
		Title: title, Prompt: prompt, Workspace: ws, SessionPath: c.SessionPath(), Model: strings.TrimSpace(model),
	})
	if err != nil {
		return tool.OffPeakTaskView{}, err
	}
	return offPeakView(task), nil
}

// OffPeakList implements tool.OffPeakHost.
func (c *Controller) OffPeakList(ctx context.Context) ([]tool.OffPeakTaskView, error) {
	store, err := c.offpeakStore()
	if err != nil {
		return nil, err
	}
	tasks, err := store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]tool.OffPeakTaskView, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, offPeakView(t))
	}
	return out, nil
}

// OffPeakCancel implements tool.OffPeakHost.
func (c *Controller) OffPeakCancel(ctx context.Context, id string) error {
	store, err := c.offpeakStore()
	if err != nil {
		return err
	}
	return store.Cancel(ctx, id)
}

// pumpOffPeakQueue claims and starts the next queued task that belongs to this
// session once the controller is idle. Called from the guarded-turn completion
// path after the turn gate is released, so a chained run starts the next task
// when the previous one settles.
func (c *Controller) pumpOffPeakQueue() {
	if c == nil || strings.TrimSpace(c.offpeakDir) == "" {
		return
	}
	if c.Running() {
		return
	}
	// Most sessions never use the queue: skip opening (and creating) the store
	// directory until a manifest exists.
	if _, err := os.Stat(filepath.Join(c.offpeakDir, "queue.json")); err != nil {
		return
	}
	store, err := c.offpeakStore()
	if err != nil {
		return
	}
	task, ok, err := store.ClaimNext(context.Background(), c.SessionPath(), c.WorkspaceRoot())
	if err != nil || !ok {
		return
	}
	title := task.Title
	if title == "" {
		title = task.ID
	}
	c.sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelInfo, Text: "Running queued off-peak task: " + title})
	res := c.runGuarded(func(ctx context.Context) error {
		err := c.runTurnLoop(ctx, orchestratedTurn{input: task.Prompt, raw: task.Prompt, display: task.Prompt, synthetic: true, opensTurn: true})
		status, result, errMsg := offpeak.StatusCompleted, "", ""
		if err != nil {
			status, errMsg = offpeak.StatusFailed, err.Error()
		} else if history := c.History(); len(history) > 0 {
			for i := len(history) - 1; i >= 0; i-- {
				if history[i].Role == "assistant" {
					result = history[i].Content
					break
				}
			}
		}
		if settleErr := store.Settle(context.Background(), task.ID, status, result, errMsg); settleErr != nil {
			c.notice("off-peak task " + task.ID + ": " + settleErr.Error())
		}
		return err
	})
	if res != turnStarted {
		_ = store.Settle(context.Background(), task.ID, offpeak.StatusFailed, "", "the session was not idle, so the queued task was not started")
	}
}
