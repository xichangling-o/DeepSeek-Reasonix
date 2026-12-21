// Package offpeak holds the model-facing idle-time task queue tools:
// offpeak_submit, offpeak_list and offpeak_cancel. A submitted task runs
// unattended in the same session once that session finishes a turn and is
// idle; it is not clock-scheduled (schedule_create is for that).
package offpeak

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"reasonix/internal/contract/tool"
)

func host(link *tool.OffPeakLink) (tool.OffPeakHost, error) {
	if h, ok := link.Host(); ok {
		return h, nil
	}
	return nil, fmt.Errorf("the off-peak queue is not available in this session")
}

// SubmitTool defers a task to run when the session is idle.
type SubmitTool struct{ link *tool.OffPeakLink }

func NewSubmitTool(link *tool.OffPeakLink) *SubmitTool { return &SubmitTool{link: link} }

func (*SubmitTool) Name() string { return "offpeak_submit" }

func (*SubmitTool) Description() string {
	return "Queue a task to run unattended in THIS session when it becomes idle after a turn, at no interactive-attention cost. Use only when the user explicitly asks for idle/off-peak/deferred execution; for clock-scheduled or recurring work use schedule_create instead. The prompt must stand alone (nobody can answer questions during the run) and state the expected deliverable. The task keeps this session's history and runs under its normal permissions. Requires the user's approval card."
}

func (*SubmitTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "title":{"type":"string","description":"Short label for the queue list (defaults to the first line of the prompt)."},
  "prompt":{"type":"string","description":"Complete standalone instruction; it runs with this session's conversation history available. State the expected deliverable."},
  "workspace":{"type":"string","description":"Optional workspace folder; omit for this session's workspace."},
  "model":{"type":"string","description":"Optional provider/model reference from list_models; omit for the session's model."}
},
"required":["prompt"],
"additionalProperties":false
}`)
}

func (*SubmitTool) ReadOnly() bool { return false }

func (t *SubmitTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		Title     string `json:"title"`
		Prompt    string `json:"prompt"`
		Workspace string `json:"workspace"`
		Model     string `json:"model"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("offpeak_submit arguments: %w", err)
	}
	if strings.TrimSpace(p.Prompt) == "" {
		return "", fmt.Errorf("offpeak_submit needs prompt text")
	}
	task, err := h.OffPeakSubmit(ctx, p.Title, p.Prompt, p.Workspace, p.Model)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{"task": task})
	return string(out), nil
}

// ListTool lists queued and recent off-peak tasks.
type ListTool struct{ link *tool.OffPeakLink }

func NewListTool(link *tool.OffPeakLink) *ListTool { return &ListTool{link: link} }

func (*ListTool) Name() string { return "offpeak_list" }

func (*ListTool) Description() string {
	return "List the local off-peak/idle task queue: each task's id, title, status (queued | running | completed | failed | cancelled), prompt, timestamps, and result or error. Read-only."
}

func (*ListTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (*ListTool) ReadOnly() bool { return true }

func (*ListTool) PlanModeSafe() bool { return true }

func (t *ListTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	tasks, err := h.OffPeakList(ctx)
	if err != nil {
		return "", err
	}
	if tasks == nil {
		tasks = []tool.OffPeakTaskView{}
	}
	out, _ := json.Marshal(map[string]any{"tasks": tasks})
	return string(out), nil
}

// CancelTool cancels a queued task.
type CancelTool struct{ link *tool.OffPeakLink }

func NewCancelTool(link *tool.OffPeakLink) *CancelTool { return &CancelTool{link: link} }

func (*CancelTool) Name() string { return "offpeak_cancel" }

func (*CancelTool) Description() string {
	return "Cancel a queued off-peak task by id from offpeak_list. Only a task still in status queued can be cancelled; a running or settled task is refused."
}

func (*CancelTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "id":{"type":"string","description":"Task id from offpeak_list (opq_...)."}
},
"required":["id"],
"additionalProperties":false
}`)
}

func (*CancelTool) ReadOnly() bool { return false }

func (t *CancelTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("offpeak_cancel arguments: %w", err)
	}
	if strings.TrimSpace(p.ID) == "" {
		return "", fmt.Errorf("offpeak_cancel needs an id from offpeak_list")
	}
	if err := h.OffPeakCancel(ctx, strings.TrimSpace(p.ID)); err != nil {
		return "", err
	}
	return "Cancelled off-peak task " + p.ID + ".", nil
}
