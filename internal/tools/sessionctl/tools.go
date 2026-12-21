// Package sessionctl holds the model-facing session orchestration tools:
// discover projects and sessions, read a bounded transcript, create, fork,
// send to, wait for, interrupt, rename, archive and pin sessions. They are
// thin clients over tool.SessionHost so the host owns pane identity, trust,
// permissions and execution state.
package sessionctl

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"reasonix/internal/contract/tool"
)

func host(link *tool.SessionLink) (tool.SessionHost, error) {
	if h, ok := link.Host(); ok {
		return h, nil
	}
	return nil, fmt.Errorf("session orchestration is not available in this session")
}

func marshal(v any) (string, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ListProjectsTool lists the user's projects.
type ListProjectsTool struct{ link *tool.SessionLink }

func NewListProjectsTool(link *tool.SessionLink) *ListProjectsTool {
	return &ListProjectsTool{link: link}
}

func (*ListProjectsTool) Name() string { return "list_projects" }

func (*ListProjectsTool) Description() string {
	return "List the user's projects (folders) with their path and whether a pane is open in each. Use the returned id or path as `project` in session_create and as the `project` filter in session_list. Read-only."
}

func (*ListProjectsTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (*ListProjectsTool) ReadOnly() bool { return true }

func (*ListProjectsTool) PlanModeSafe() bool { return true }

func (t *ListProjectsTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	projects, err := h.ListProjects(ctx)
	if err != nil {
		return "", err
	}
	return marshal(map[string]any{"projects": projects})
}

// ListTool lists sessions across projects.
type ListTool struct{ link *tool.SessionLink }

func NewListTool(link *tool.SessionLink) *ListTool { return &ListTool{link: link} }

func (*ListTool) Name() string { return "session_list" }

func (*ListTool) Description() string {
	return "List sessions by case-insensitive title/preview substring, across the user's projects. Each row carries `id` (the handle every other session_* tool accepts), title, project, path, whether it is open/running, its executionId, and archived/pinned flags. Archived sessions are excluded by default; pass archived=\"include\" or \"only\" only when the user asked about archived sessions. Read-only: it does not resume or navigate."
}

func (*ListTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "query":{"type":"string","description":"Case-insensitive substring matched against title and preview."},
  "archived":{"type":"string","enum":["exclude","include","only"],"description":"Archived filter; default exclude."},
  "project":{"type":"string","description":"Project path or folder name from list_projects."},
  "limit":{"type":"integer","minimum":1,"maximum":200,"description":"Maximum rows (default 50)."}
},
"additionalProperties":false
}`)
}

func (*ListTool) ReadOnly() bool { return true }

func (*ListTool) PlanModeSafe() bool { return true }

func (t *ListTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		Query    string `json:"query"`
		Archived string `json:"archived"`
		Project  string `json:"project"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_list arguments: %w", err)
	}
	sessions, err := h.SessionList(ctx, tool.SessionListQuery{Query: p.Query, Archived: p.Archived, Project: p.Project, Limit: p.Limit})
	if err != nil {
		return "", err
	}
	if sessions == nil {
		sessions = []tool.SessionSummary{}
	}
	return marshal(map[string]any{"sessions": sessions})
}

// ReadTool reads a session's summary or bounded messages.
type ReadTool struct{ link *tool.SessionLink }

func NewReadTool(link *tool.SessionLink) *ReadTool { return &ReadTool{link: link} }

func (*ReadTool) Name() string { return "session_read" }

func (*ReadTool) Description() string {
	return "Read one session's summary or a bounded page of its user/assistant messages, by `id` from session_list (or \"current\" for this session). view=\"summary\" returns metadata only; view=\"messages\" (default) returns up to `limit` messages with an index and id each and a nextCursor for the next page. Read-only: it does not execute, resume or mark anything read."
}

func (*ReadTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list, or \"current\"."},
  "view":{"type":"string","enum":["summary","messages"],"description":"summary or messages (default)."},
  "cursor":{"type":"string","description":"nextCursor from the previous page of this same call."},
  "limit":{"type":"integer","minimum":1,"maximum":200,"description":"Maximum messages per page (default 50)."}
},
"required":["session_id"],
"additionalProperties":false
}`)
}

func (*ReadTool) ReadOnly() bool { return true }

func (*ReadTool) PlanModeSafe() bool { return true }

func (t *ReadTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		View      string `json:"view"`
		Cursor    string `json:"cursor"`
		Limit     int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_read arguments: %w", err)
	}
	id := strings.TrimSpace(p.SessionID)
	if id == "" {
		return "", fmt.Errorf("session_read needs a session_id from session_list or \"current\"")
	}
	view := p.View
	if view == "" {
		view = "messages"
	}
	read, err := h.SessionRead(ctx, id, view, p.Cursor, p.Limit)
	if err != nil {
		return "", err
	}
	if read.Messages == nil {
		read.Messages = []tool.SessionMessageView{}
	}
	return marshal(read)
}

// CreateTool creates a session in a project and submits its first prompt.
type CreateTool struct{ link *tool.SessionLink }

func NewCreateTool(link *tool.SessionLink) *CreateTool { return &CreateTool{link: link} }

func (*CreateTool) Name() string { return "session_create" }

func (*CreateTool) Description() string {
	return "Create a new session in one of the user's projects and submit its first prompt. `project` is a project id/path from list_projects (or folder name); `model` is an optional ref from list_models; omit it for the default model. Returns the new sessionId and an admission receipt — accepted/queued means admitted, not finished; use session_wait to wait for it and surface needs_attention to the user. Only create work the user or an existing delegation authorised; the new session keeps its own permissions and this tool never approves its later requests."
}

func (*CreateTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "project":{"type":"string","description":"Project id/path from list_projects, or its folder name."},
  "prompt":{"type":"string","description":"Complete first prompt for the new session."},
  "model":{"type":"string","description":"Optional provider/model ref from list_models."}
},
"required":["project","prompt"],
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
		Project string `json:"project"`
		Prompt  string `json:"prompt"`
		Model   string `json:"model"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_create arguments: %w", err)
	}
	if strings.TrimSpace(p.Project) == "" || strings.TrimSpace(p.Prompt) == "" {
		return "", fmt.Errorf("session_create needs project and prompt")
	}
	op, err := h.SessionCreate(ctx, strings.TrimSpace(p.Project), p.Prompt, strings.TrimSpace(p.Model))
	if err != nil {
		return "", err
	}
	return marshal(op)
}

// ForkTool forks a session at a turn boundary or at its tip.
type ForkTool struct{ link *tool.SessionLink }

func NewForkTool(link *tool.SessionLink) *ForkTool { return &ForkTool{link: link} }

func (*ForkTool) Name() string { return "session_fork" }

func (*ForkTool) Description() string {
	return "Fork an existing session into a new session at a stable boundary. `at_message` selects the cut: a turn number (\"turn:2\" from session_read's summary.turn) or empty for the current tip. Does not copy running tools, approvals or pending inputs, and does not change workspace files. Returns the new sessionId."
}

func (*ForkTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list, or \"current\"."},
  "at_message":{"type":"string","description":"Turn number as \"turn:N\", or omit for the current tip."}
},
"required":["session_id"],
"additionalProperties":false
}`)
}

func (*ForkTool) ReadOnly() bool { return false }

func (t *ForkTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		AtMessage string `json:"at_message"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_fork arguments: %w", err)
	}
	if strings.TrimSpace(p.SessionID) == "" {
		return "", fmt.Errorf("session_fork needs a session_id from session_list")
	}
	op, err := h.SessionFork(ctx, strings.TrimSpace(p.SessionID), strings.TrimSpace(p.AtMessage))
	if err != nil {
		return "", err
	}
	return marshal(op)
}

// SendTool submits input to another session.
type SendTool struct{ link *tool.SessionLink }

func NewSendTool(link *tool.SessionLink) *SendTool { return &SendTool{link: link} }

func (*SendTool) Name() string { return "session_send" }

func (*SendTool) Description() string {
	return "Submit a prompt to an existing session by id. A busy session queues it. The target keeps its own model, mode and permissions; this tool never approves its later permission requests. Accepted or queued means admitted, not completed: wait with session_wait and surface needs_attention to the user. Use only for work the user or an existing delegation authorised."
}

func (*SendTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list."},
  "prompt":{"type":"string","description":"Prompt to submit."}
},
"required":["session_id","prompt"],
"additionalProperties":false
}`)
}

func (*SendTool) ReadOnly() bool { return false }

func (t *SendTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		Prompt    string `json:"prompt"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_send arguments: %w", err)
	}
	if strings.TrimSpace(p.SessionID) == "" || strings.TrimSpace(p.Prompt) == "" {
		return "", fmt.Errorf("session_send needs session_id and prompt")
	}
	op, err := h.SessionSend(ctx, strings.TrimSpace(p.SessionID), p.Prompt)
	if err != nil {
		return "", err
	}
	return marshal(op)
}

// WaitTool waits for admitted session operations to settle.
type WaitTool struct{ link *tool.SessionLink }

func NewWaitTool(link *tool.SessionLink) *WaitTool { return &WaitTool{link: link} }

func (*WaitTool) Name() string { return "session_wait" }

func (*WaitTool) Description() string {
	return "Wait until the given admitted operations settle (mode=all, default) or any one settles (mode=any), up to timeout_ms (default 30000, max 300000). timeout_ms=0 queries now. Each result reports status (completed | running | not_found), running and the session's executionId. Cancelling the wait does not stop target execution; never wait for your own session."
}

func (*WaitTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "operations":{
    "type":"array","minItems":1,"maxItems":50,
    "items":{"type":"object","properties":{
      "session_id":{"type":"string","description":"Session id from session_list or an operation result."},
      "command_id":{"type":"string","description":"Optional commandId from the create/send receipt."}
    },"required":["session_id"],"additionalProperties":false}
  },
  "mode":{"type":"string","enum":["any","all"],"description":"Wait for any or all operations; default all."},
  "timeout_ms":{"type":"integer","minimum":0,"maximum":300000,"description":"Wait cap in milliseconds; default 30000."}
},
"required":["operations"],
"additionalProperties":false
}`)
}

func (*WaitTool) ReadOnly() bool { return true }

func (*WaitTool) PlanModeSafe() bool { return true }

func (t *WaitTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		Operations []struct {
			SessionID string `json:"session_id"`
			CommandID string `json:"command_id"`
		} `json:"operations"`
		Mode      string `json:"mode"`
		TimeoutMs *int   `json:"timeout_ms"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_wait arguments: %w", err)
	}
	if len(p.Operations) == 0 {
		return "", fmt.Errorf("session_wait needs at least one operation")
	}
	ops := make([]tool.SessionWaitOp, 0, len(p.Operations))
	for _, op := range p.Operations {
		if strings.TrimSpace(op.SessionID) == "" {
			return "", fmt.Errorf("session_wait: every operation needs a session_id")
		}
		ops = append(ops, tool.SessionWaitOp{SessionID: strings.TrimSpace(op.SessionID), CommandID: strings.TrimSpace(op.CommandID)})
	}
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		mode = "all"
	}
	if mode != "any" && mode != "all" {
		return "", fmt.Errorf("session_wait: mode must be any or all")
	}
	timeout := 30000
	if p.TimeoutMs != nil {
		timeout = *p.TimeoutMs
	}
	results, err := h.SessionWait(ctx, ops, mode, timeout)
	if err != nil {
		return "", err
	}
	return marshal(map[string]any{"results": results})
}

// InterruptTool interrupts a running session.
type InterruptTool struct{ link *tool.SessionLink }

func NewInterruptTool(link *tool.SessionLink) *InterruptTool { return &InterruptTool{link: link} }

func (*InterruptTool) Name() string { return "session_interrupt" }

func (*InterruptTool) Description() string {
	return "Interrupt a running session's current execution. Pass expected_execution_id from session_list or session_wait to refuse interrupting a changed execution; omit only when the session is known idle-free to cancel. Session history is retained."
}

func (*InterruptTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list."},
  "expected_execution_id":{"type":"string","description":"The executionId reported by session_list or session_wait."}
},
"required":["session_id"],
"additionalProperties":false
}`)
}

func (*InterruptTool) ReadOnly() bool { return false }

func (t *InterruptTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID           string `json:"session_id"`
		ExpectedExecutionID string `json:"expected_execution_id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_interrupt arguments: %w", err)
	}
	id := strings.TrimSpace(p.SessionID)
	if id == "" {
		return "", fmt.Errorf("session_interrupt needs a session_id from session_list")
	}
	if err := h.SessionInterrupt(ctx, id, strings.TrimSpace(p.ExpectedExecutionID)); err != nil {
		return "", err
	}
	return "Interrupted session " + id + ".", nil
}

// RenameTool renames a session.
type RenameTool struct{ link *tool.SessionLink }

func NewRenameTool(link *tool.SessionLink) *RenameTool { return &RenameTool{link: link} }

func (*RenameTool) Name() string { return "session_rename" }

func (*RenameTool) Description() string {
	return "Set a session's title by id. The title is stored as the user's explicit title and shown in session lists."
}

func (*RenameTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list."},
  "title":{"type":"string","description":"New title."}
},
"required":["session_id","title"],
"additionalProperties":false
}`)
}

func (*RenameTool) ReadOnly() bool { return false }

func (t *RenameTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		Title     string `json:"title"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_rename arguments: %w", err)
	}
	if strings.TrimSpace(p.SessionID) == "" || strings.TrimSpace(p.Title) == "" {
		return "", fmt.Errorf("session_rename needs session_id and title")
	}
	if err := h.SessionRename(ctx, strings.TrimSpace(p.SessionID), strings.TrimSpace(p.Title)); err != nil {
		return "", err
	}
	return "Renamed session " + p.SessionID + ".", nil
}

// ArchiveTool archives or restores a session.
type ArchiveTool struct{ link *tool.SessionLink }

func NewArchiveTool(link *tool.SessionLink) *ArchiveTool { return &ArchiveTool{link: link} }

func (*ArchiveTool) Name() string { return "session_archive" }

func (*ArchiveTool) Description() string {
	return "Archive or restore a session by id. Archiving removes it from the everyday list without deleting it and does not interrupt execution."
}

func (*ArchiveTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list."},
  "archived":{"type":"boolean","description":"true archives; false restores."}
},
"required":["session_id","archived"],
"additionalProperties":false
}`)
}

func (*ArchiveTool) ReadOnly() bool { return false }

func (t *ArchiveTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		Archived  *bool  `json:"archived"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_archive arguments: %w", err)
	}
	if strings.TrimSpace(p.SessionID) == "" || p.Archived == nil {
		return "", fmt.Errorf("session_archive needs session_id and archived")
	}
	if err := h.SessionSetArchived(ctx, strings.TrimSpace(p.SessionID), *p.Archived); err != nil {
		return "", err
	}
	return fmt.Sprintf("Set session %s archived=%v.", p.SessionID, *p.Archived), nil
}

// PinTool pins or unpins a session.
type PinTool struct{ link *tool.SessionLink }

func NewPinTool(link *tool.SessionLink) *PinTool { return &PinTool{link: link} }

func (*PinTool) Name() string { return "session_pin" }

func (*PinTool) Description() string {
	return "Pin or unpin a session by id. A pinned session is kept by the user's 'keep this' flag so automatic archiving never touches it; the pin never blocks a run."
}

func (*PinTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "session_id":{"type":"string","description":"Session id from session_list."},
  "pinned":{"type":"boolean","description":"true pins; false unpins."}
},
"required":["session_id","pinned"],
"additionalProperties":false
}`)
}

func (*PinTool) ReadOnly() bool { return false }

func (t *PinTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	h, err := host(t.link)
	if err != nil {
		return "", err
	}
	var p struct {
		SessionID string `json:"session_id"`
		Pinned    *bool  `json:"pinned"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("session_pin arguments: %w", err)
	}
	if strings.TrimSpace(p.SessionID) == "" || p.Pinned == nil {
		return "", fmt.Errorf("session_pin needs session_id and pinned")
	}
	if err := h.SessionSetPinned(ctx, strings.TrimSpace(p.SessionID), *p.Pinned); err != nil {
		return "", err
	}
	return fmt.Sprintf("Set session %s pinned=%v.", p.SessionID, *p.Pinned), nil
}
