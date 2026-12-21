package tool

import (
	"context"
	"sync"
)

// ScheduleDraftView is what a schedule tool asks the host to preview or create.
// EverySec and AtUnix are mutually exclusive; both zero is invalid. An empty
// Workspace means the session's own workspace.
type ScheduleDraftView struct {
	Label     string `json:"label,omitempty"`
	EverySec  int64  `json:"everySec,omitempty"`
	AtUnix    int64  `json:"atUnix,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Model     string `json:"model,omitempty"`
}

// ScheduleUpdateView changes an existing schedule; nil fields keep their value.
type ScheduleUpdateView struct {
	Label    *string `json:"label,omitempty"`
	EverySec *int64  `json:"everySec,omitempty"`
	AtUnix   *int64  `json:"atUnix,omitempty"`
	Prompt   *string `json:"prompt,omitempty"`
	Model    *string `json:"model,omitempty"`
}

// ScheduleItemView is one stored schedule as the model sees it.
type ScheduleItemView struct {
	ID                  string `json:"id"`
	Label               string `json:"label,omitempty"`
	Status              string `json:"status"`
	PausedReason        string `json:"pausedReason,omitempty"`
	EverySec            int64  `json:"everySec,omitempty"`
	AtUnix              int64  `json:"atUnix,omitempty"`
	Workspace           string `json:"workspace"`
	Model               string `json:"model"`
	Prompt              string `json:"prompt"`
	PerRunTokens        int64  `json:"perRunTokens"`
	LifetimeTokens      int64  `json:"lifetimeTokens"`
	SpentLifetimeTokens int64  `json:"spentLifetimeTokens"`
	ConsecutiveFailures int    `json:"consecutiveFailures,omitempty"`
	ExpiresAtUnix       int64  `json:"expiresAtUnix"`
}

// SchedulePreviewView is what the human approves before a schedule is created
// or changed: first run, folder, model, and budgets.
type SchedulePreviewView struct {
	FirstRunUnix  int64  `json:"firstRunUnix"`
	Workspace     string `json:"workspace"`
	Model         string `json:"model"`
	Prompt        string `json:"prompt"`
	PerRunTokens  int64  `json:"perRunTokens"`
	PerRunSteps   int64  `json:"perRunSteps"`
	PerRunWallSec int64  `json:"perRunWallSec"`
	PerDayMax     int64  `json:"perDayMax"`
	Lifetime      int64  `json:"lifetimeTokens"`
	ExpiresAtUnix int64  `json:"expiresAtUnix"`
	Confirm       string `json:"confirm"`
}

// ScheduleBoardView is the schedule list plus the policy ceilings the model
// should know before creating one.
type ScheduleBoardView struct {
	PausedAll         bool               `json:"pausedAll"`
	PausedReason      string             `json:"pausedReason,omitempty"`
	Schedules         []ScheduleItemView `json:"schedules"`
	MinIntervalMin    int64              `json:"minIntervalMinutes"`
	MaxSchedules      int64              `json:"maxSchedules"`
	MaxRunsPerDay     int64              `json:"maxRunsPerScheduleDay"`
	MaxRunsGlobalDay  int64              `json:"maxRunsGlobalDay"`
	GlobalTokensDay   int64              `json:"globalTokensDay"`
	DefaultPerRunTok  int64              `json:"defaultPerRunTokens"`
	DefaultPerRunStep int64              `json:"defaultPerRunSteps"`
	DefaultExpiryDays int64              `json:"defaultExpiryDays"`
}

// ScheduleHost is what the schedule tools ask of the session that owns them.
// *control.Controller implements it; the link keeps the tools decoupled from
// the controller the way PeerLink does.
type ScheduleHost interface {
	ScheduleBoardView(ctx context.Context) (ScheduleBoardView, error)
	SchedulePreviewView(ctx context.Context, draft ScheduleDraftView) (SchedulePreviewView, error)
	ScheduleCreateView(ctx context.Context, draft ScheduleDraftView, confirm string) (ScheduleItemView, error)
	ScheduleUpdateView(ctx context.Context, id string, update ScheduleUpdateView, confirm string) (ScheduleItemView, error)
	ScheduleDeleteView(ctx context.Context, id string) error
	SchedulePauseView(ctx context.Context, id string) error
	ScheduleResumeView(ctx context.Context, id string) error
}

// ScheduleLink joins the schedule tools, built with the registry, to the
// controller that exists only afterwards. Until the controller binds it the
// tools answer that no session is listening.
type ScheduleLink struct {
	mu   sync.RWMutex
	host ScheduleHost
}

// Bind attaches the controller's schedule surface.
func (l *ScheduleLink) Bind(h ScheduleHost) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.host = h
	l.mu.Unlock()
}

// Host returns the bound schedule surface, if any.
func (l *ScheduleLink) Host() (ScheduleHost, bool) {
	if l == nil {
		return nil, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.host, l.host != nil
}
