package tool

import (
	"context"
	"sync"
)

// ProjectView is one workspace the user can open sessions in.
type ProjectView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Open bool   `json:"open,omitempty"`
}

// SessionSummary is one conversation as the session tools see it. ID is the
// runtime id when the session is open and the session file path otherwise.
type SessionSummary struct {
	ID          string `json:"id"`
	RuntimeID   string `json:"runtimeId,omitempty"`
	Title       string `json:"title,omitempty"`
	Preview     string `json:"preview,omitempty"`
	Project     string `json:"project,omitempty"`
	Path        string `json:"path,omitempty"`
	Running     bool   `json:"running,omitempty"`
	ExecutionID string `json:"executionId,omitempty"`
	Turn        int    `json:"turn,omitempty"`
	Turns       int    `json:"turns,omitempty"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
	Open        bool   `json:"open,omitempty"`
}

// SessionListQuery filters session_list.
type SessionListQuery struct {
	Query    string `json:"query,omitempty"`
	Archived string `json:"archived,omitempty"` // exclude (default) | include | only
	Project  string `json:"project,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// SessionMessageView is one bounded transcript message.
type SessionMessageView struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
	Role  string `json:"role"`
	Text  string `json:"text"`
}

// SessionReadView is a session summary plus a bounded page of messages.
type SessionReadView struct {
	Session    SessionSummary       `json:"session"`
	Messages   []SessionMessageView `json:"messages"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

// SessionOperationView is the admission receipt of a create/fork/send call.
type SessionOperationView struct {
	SessionID string `json:"sessionId"`
	CommandID string `json:"commandId,omitempty"`
	Accepted  bool   `json:"accepted"`
	Queued    bool   `json:"queued,omitempty"`
	Message   string `json:"message,omitempty"`
}

// SessionWaitOp names one admitted operation to wait for.
type SessionWaitOp struct {
	SessionID string `json:"sessionId"`
	CommandID string `json:"commandId,omitempty"`
}

// SessionWaitResult is the settled state of one waited operation.
type SessionWaitResult struct {
	SessionID   string `json:"sessionId"`
	CommandID   string `json:"commandId,omitempty"`
	Status      string `json:"status"` // completed | running | not_found | error
	Running     bool   `json:"running"`
	ExecutionID string `json:"executionId,omitempty"`
	Error       string `json:"error,omitempty"`
}

// SessionHost is what the session tools ask of the session that owns them.
// *control.Controller implements it; a frontend host (serve.Hub) may override
// the cross-session verbs with the real pane graph.
type SessionHost interface {
	SessionList(ctx context.Context, q SessionListQuery) ([]SessionSummary, error)
	SessionRead(ctx context.Context, id, view, cursor string, limit int) (SessionReadView, error)
	SessionCreate(ctx context.Context, project, prompt, model string) (SessionOperationView, error)
	SessionFork(ctx context.Context, id, atMessage string) (SessionOperationView, error)
	SessionSend(ctx context.Context, id, prompt string) (SessionOperationView, error)
	SessionWait(ctx context.Context, ops []SessionWaitOp, mode string, timeoutMs int) ([]SessionWaitResult, error)
	SessionInterrupt(ctx context.Context, id, expectedExecutionID string) error
	SessionRename(ctx context.Context, id, title string) error
	SessionSetArchived(ctx context.Context, id string, archived bool) error
	SessionSetPinned(ctx context.Context, id string, pinned bool) error
	ListProjects(ctx context.Context) ([]ProjectView, error)
}

// SessionLink joins the session tools, built with the registry, to the
// controller that exists only afterwards.
type SessionLink struct {
	mu   sync.RWMutex
	host SessionHost
}

// Bind attaches the controller's session surface.
func (l *SessionLink) Bind(h SessionHost) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.host = h
	l.mu.Unlock()
}

// Host returns the bound session surface, if any.
func (l *SessionLink) Host() (SessionHost, bool) {
	if l == nil {
		return nil, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.host, l.host != nil
}
