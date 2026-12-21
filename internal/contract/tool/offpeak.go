package tool

import (
	"context"
	"sync"
)

// OffPeakTaskView is one deferred task as the model sees it.
type OffPeakTaskView struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Prompt      string `json:"prompt"`
	Workspace   string `json:"workspace,omitempty"`
	SessionPath string `json:"sessionPath,omitempty"`
	Model       string `json:"model,omitempty"`
	Status      string `json:"status"`
	CreatedAt   int64  `json:"createdAt,omitempty"`
	StartedAt   int64  `json:"startedAt,omitempty"`
	EndedAt     int64  `json:"endedAt,omitempty"`
	Error       string `json:"error,omitempty"`
	Result      string `json:"result,omitempty"`
}

// OffPeakHost is what the off-peak queue tools ask of the session that owns
// them. *control.Controller implements it over the local queue store.
type OffPeakHost interface {
	OffPeakSubmit(ctx context.Context, title, prompt, workspace, model string) (OffPeakTaskView, error)
	OffPeakList(ctx context.Context) ([]OffPeakTaskView, error)
	OffPeakCancel(ctx context.Context, id string) error
}

// OffPeakLink joins the queue tools to the controller that binds them.
type OffPeakLink struct {
	mu   sync.RWMutex
	host OffPeakHost
}

// Bind attaches the controller's queue surface.
func (l *OffPeakLink) Bind(h OffPeakHost) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.host = h
	l.mu.Unlock()
}

// Host returns the bound queue surface, if any.
func (l *OffPeakLink) Host() (OffPeakHost, bool) {
	if l == nil {
		return nil, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.host, l.host != nil
}
