// Package schedtools holds the model-facing schedule tools: schedule_list,
// schedule_create, schedule_update, schedule_delete, schedule_pause and
// schedule_resume. They are thin clients over tool.ScheduleHost, so the
// controller's schedule store, policy ceilings, folder trust and human
// confirmation stay the single authority.
package schedtools

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"reasonix/internal/contract/tool"
)

func host(link *tool.ScheduleLink) (tool.ScheduleHost, error) {
	if h, ok := link.Host(); ok {
		return h, nil
	}
	return nil, fmt.Errorf("schedules are not available in this session")
}

// parseAt accepts an RFC3339 timestamp or Unix seconds as a number or numeric string.
func parseAt(raw json.RawMessage) (int64, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return 0, nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, fmt.Errorf("at must be an RFC3339 time or Unix seconds: %w", err)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, nil
		}
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return 0, fmt.Errorf("at %q must be an RFC3339 timestamp (e.g. 2026-12-22T09:00:00+08:00) or Unix seconds", s)
		}
		return t.Unix(), nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("at must be an RFC3339 time or Unix seconds: %w", err)
	}
	return n, nil
}

// ListTool lists schedules and the policy ceilings.
type ListTool struct{ link *tool.ScheduleLink }

func NewListTool(link *tool.ScheduleLink) *ListTool { return &ListTool{link: link} }

func (*ListTool) Name() string { return "schedule_list" }

func (*ListTool) Description() string {
	return "List the user's scheduled automations (id, label, status, interval or one-shot time, workspace, model, prompt, budget, expiry) and the policy ceilings a new schedule must fit: minimum interval, schedule limit, per-run token/step defaults. Read-only."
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
	board, err := h.ScheduleBoardView(ctx)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(board)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// CreateTool creates a schedule after its preview confirms what will run.
type CreateTool struct{ link *tool.ScheduleLink }

func NewCreateTool(link *tool.ScheduleLink) *CreateTool { return &CreateTool{link: link} }

func (*CreateTool) Name() string { return "schedule_create" }

func (*CreateTool) Description() string {
	return "Create a scheduled automation in the user's schedule store. Give exactly one of `every_seconds` (repeating; must meet the policy minimum interval, usually 3600s) or `at` (one-shot, an RFC3339 timestamp or Unix seconds at least one minute ahead). `workspace` defaults to the session's workspace and must be one of the user's trusted projects; `model` defaults to the user's default model. The scheduled run starts a fresh session in that workspace with the prompt at each slot, under the store's fixed budget. Creating a schedule requires the user's approval card; the tool previews the first run, model and budget, then stores exactly what was previewed. Use only when the user explicitly asks for scheduled/recurring future work, and write the prompt as a complete standalone instruction."
}

func (*CreateTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "label":{"type":"string","description":"Short human label shown in the schedule list."},
  "prompt":{"type":"string","description":"Complete instruction the scheduled run sends when it fires. Must stand alone without this conversation."},
  "every_seconds":{"type":"integer","minimum":1,"description":"Repeat interval in seconds; must meet the policy minimum."},
  "at":{"oneOf":[{"type":"string"},{"type":"integer"}],"description":"One-shot trigger: RFC3339 timestamp or Unix seconds, at least 1 minute ahead. Do not combine with every_seconds."},
  "workspace":{"type":"string","description":"Trusted project folder (name or path). Omit for the session's workspace."},
  "model":{"type":"string","description":"Optional provider/model reference; omit for the user's default model."}
},
"required":["prompt"],
"additionalProperties":false
}`)
}

func (*CreateTool) ReadOnly() bool { return false }

func (t *CreateTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		Label     string          `json:"label"`
		Prompt    string          `json:"prompt"`
		EverySec  int64           `json:"every_seconds"`
		At        json.RawMessage `json:"at"`
		Workspace string          `json:"workspace"`
		Model     string          `json:"model"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("schedule_create arguments: %w", err)
	}
	atUnix, err := parseAt(p.At)
	if err != nil {
		return "", err
	}
	if (p.EverySec > 0) == (atUnix > 0) {
		return "", fmt.Errorf("schedule_create needs exactly one of every_seconds or at")
	}
	draft := tool.ScheduleDraftView{
		Label: strings.TrimSpace(p.Label), EverySec: p.EverySec, AtUnix: atUnix,
		Workspace: strings.TrimSpace(p.Workspace), Prompt: strings.TrimSpace(p.Prompt), Model: strings.TrimSpace(p.Model),
	}
	if draft.Label == "" {
		draft.Label = firstLine(draft.Prompt)
	}
	preview, err := h.SchedulePreviewView(ctx, draft)
	if err != nil {
		return "", err
	}
	item, err := h.ScheduleCreateView(ctx, draft, preview.Confirm)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{"schedule": item, "preview": preview})
	return string(out), nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	runes := []rune(s)
	if len(runes) > 48 {
		runes = runes[:48]
	}
	return string(runes)
}

// UpdateTool changes fields of an existing schedule.
type UpdateTool struct{ link *tool.ScheduleLink }

func NewUpdateTool(link *tool.ScheduleLink) *UpdateTool { return &UpdateTool{link: link} }

func (*UpdateTool) Name() string { return "schedule_update" }

func (*UpdateTool) Description() string {
	return "Change an existing schedule's label, prompt, trigger or model by id. Omit a field to keep it. `every_seconds` and `at` are mutually exclusive; keep the label and prompt consistent with the new schedule. Requires the user's approval card and the same human confirmation as creating one. Pause/resume has its own tools; deleting a schedule is schedule_delete."
}

func (*UpdateTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "id":{"type":"string","description":"Schedule id from schedule_list (sch_...)."},
  "label":{"type":"string","description":"Replacement label."},
  "prompt":{"type":"string","description":"Replacement standalone prompt."},
  "every_seconds":{"type":"integer","minimum":1,"description":"Replacement repeat interval in seconds."},
  "at":{"oneOf":[{"type":"string"},{"type":"integer"}],"description":"Replacement one-shot trigger: RFC3339 timestamp or Unix seconds."},
  "model":{"type":"string","description":"Replacement provider/model reference."}
},
"required":["id"],
"additionalProperties":false
}`)
}

func (*UpdateTool) ReadOnly() bool { return false }

func (t *UpdateTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		ID       string          `json:"id"`
		Label    *string         `json:"label"`
		Prompt   *string         `json:"prompt"`
		EverySec *int64          `json:"every_seconds"`
		At       json.RawMessage `json:"at"`
		Model    *string         `json:"model"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("schedule_update arguments: %w", err)
	}
	if strings.TrimSpace(p.ID) == "" {
		return "", fmt.Errorf("schedule_update needs an id from schedule_list")
	}
	atUnix, err := parseAt(p.At)
	if err != nil {
		return "", err
	}
	if p.EverySec != nil && atUnix > 0 {
		return "", fmt.Errorf("schedule_update: every_seconds and at are mutually exclusive")
	}
	board, err := h.ScheduleBoardView(ctx)
	if err != nil {
		return "", err
	}
	var current *tool.ScheduleItemView
	for i := range board.Schedules {
		if board.Schedules[i].ID == p.ID {
			current = &board.Schedules[i]
			break
		}
	}
	if current == nil {
		return "", fmt.Errorf("schedule %q was not found; call schedule_list for ids", p.ID)
	}
	update := tool.ScheduleUpdateView{Label: p.Label, Prompt: p.Prompt, Model: p.Model}
	if p.EverySec != nil {
		update.EverySec = p.EverySec
	} else if atUnix > 0 {
		update.AtUnix = &atUnix
	}
	// Build the merged draft to obtain the same confirmation token the host
	// recomputes when it applies the update.
	draft := tool.ScheduleDraftView{
		Label: current.Label, Workspace: current.Workspace, Prompt: current.Prompt, Model: current.Model,
		EverySec: current.EverySec, AtUnix: current.AtUnix,
	}
	if update.Label != nil {
		draft.Label = *update.Label
	}
	if update.Prompt != nil {
		draft.Prompt = *update.Prompt
	}
	if update.Model != nil {
		draft.Model = *update.Model
	}
	if update.EverySec != nil {
		draft.EverySec, draft.AtUnix = *update.EverySec, 0
	}
	if update.AtUnix != nil {
		draft.AtUnix, draft.EverySec = *update.AtUnix, 0
	}
	preview, err := h.SchedulePreviewView(ctx, draft)
	if err != nil {
		return "", err
	}
	item, err := h.ScheduleUpdateView(ctx, p.ID, update, preview.Confirm)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{"schedule": item, "preview": preview})
	return string(out), nil
}

// DeleteTool removes a schedule.
type DeleteTool struct{ link *tool.ScheduleLink }

func NewDeleteTool(link *tool.ScheduleLink) *DeleteTool { return &DeleteTool{link: link} }

func (*DeleteTool) Name() string { return "schedule_delete" }

func (*DeleteTool) Description() string {
	return "Delete a scheduled automation by id. Its past run records stay for the windows they count in. Requires the user's approval card."
}

func (*DeleteTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "id":{"type":"string","description":"Schedule id from schedule_list (sch_...)."}
},
"required":["id"],
"additionalProperties":false
}`)
}

func (*DeleteTool) ReadOnly() bool { return false }

func (t *DeleteTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("schedule_delete arguments: %w", err)
	}
	id := strings.TrimSpace(p.ID)
	if id == "" {
		return "", fmt.Errorf("schedule_delete needs an id from schedule_list")
	}
	if err := h.ScheduleDeleteView(ctx, id); err != nil {
		return "", err
	}
	return "Deleted schedule " + id + ".", nil
}

// PauseTool stops a schedule from firing until it is resumed.
type PauseTool struct{ link *tool.ScheduleLink }

func NewPauseTool(link *tool.ScheduleLink) *PauseTool { return &PauseTool{link: link} }

func (*PauseTool) Name() string { return "schedule_pause" }

func (*PauseTool) Description() string {
	return "Pause an active scheduled automation by id so it stops being claimed until resumed. Requires the user's approval card."
}

func (*PauseTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "id":{"type":"string","description":"Schedule id from schedule_list (sch_...)."}
},
"required":["id"],
"additionalProperties":false
}`)
}

func (*PauseTool) ReadOnly() bool { return false }

func (t *PauseTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("schedule_pause arguments: %w", err)
	}
	id := strings.TrimSpace(p.ID)
	if id == "" {
		return "", fmt.Errorf("schedule_pause needs an id from schedule_list")
	}
	if err := h.SchedulePauseView(ctx, id); err != nil {
		return "", err
	}
	return "Paused schedule " + id + ".", nil
}

// ResumeTool reopens a paused schedule.
type ResumeTool struct{ link *tool.ScheduleLink }

func NewResumeTool(link *tool.ScheduleLink) *ResumeTool { return &ResumeTool{link: link} }

func (*ResumeTool) Name() string { return "schedule_resume" }

func (*ResumeTool) Description() string {
	return "Resume a paused (or circuit-open) scheduled automation by id. Requires the user's approval card."
}

func (*ResumeTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "id":{"type":"string","description":"Schedule id from schedule_list (sch_...)."}
},
"required":["id"],
"additionalProperties":false
}`)
}

func (*ResumeTool) ReadOnly() bool { return false }

func (t *ResumeTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("schedule_resume arguments: %w", err)
	}
	id := strings.TrimSpace(p.ID)
	if id == "" {
		return "", fmt.Errorf("schedule_resume needs an id from schedule_list")
	}
	if err := h.ScheduleResumeView(ctx, id); err != nil {
		return "", err
	}
	return "Resumed schedule " + id + ".", nil
}
