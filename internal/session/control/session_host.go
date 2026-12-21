package control

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"reasonix/internal/contract/tool"
	"reasonix/internal/state/sessionstore"
)

// SetSessionHost installs the host's session graph on this controller. The
// frontend supplies the cross-session verbs (create, fork, send, wait,
// interrupt); without one the controller answers only local verbs.
func (c *Controller) SetSessionHost(h tool.SessionHost) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.sessionHost = h
	c.mu.Unlock()
}

func (c *Controller) hostSession() tool.SessionHost {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionHost
}

// ForkAt copies the conversation at turn (nil = the current tip) into a new
// session file and returns that file's path.
func (c *Controller) ForkAt(turn *int, name string) (string, error) {
	return c.branchAt(turn, name, nil)
}

// executionID names the active execution for wait/interrupt coordination. It
// is derived from the finished-turn count, the same source the turn telemetry
// uses, so list, wait and interrupt agree on one identity.
func (c *Controller) executionID() string {
	if !c.Running() {
		return ""
	}
	return "turn-" + strconv.Itoa(c.Turn())
}

const (
	sessionReadDefaultLimit = 50
	sessionReadMaxLimit     = 200
	sessionReadMessageRunes = 2000
)

func clampSessionLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

func (c *Controller) localSessionSummary(path string) tool.SessionSummary {
	preview, turns := sessionstore.SessionPreview(path)
	title, archived, pinned := preview, false, false
	if meta, ok, err := sessionstore.LoadBranchMeta(path); err == nil && ok {
		if strings.TrimSpace(meta.CustomTitle) != "" {
			title = strings.TrimSpace(meta.CustomTitle)
		}
		archived, pinned = meta.Archived, meta.Pinned
	}
	open := path != "" && sessionstore.CanonicalSessionPath(path) == sessionstore.CanonicalSessionPath(c.SessionPath())
	summary := tool.SessionSummary{
		ID: path, Title: title, Preview: preview, Project: c.WorkspaceRoot(), Path: path,
		Turns: turns, Archived: archived, Pinned: pinned, Open: open,
	}
	if open {
		summary.ID = c.SessionPath()
		summary.RuntimeID = "current"
		summary.Running = c.Running()
		summary.ExecutionID = c.executionID()
		summary.Turn = c.Turn()
	}
	return summary
}

// SessionList implements tool.SessionHost. Without a host override it lists
// the current workspace's saved sessions plus the live one.
func (c *Controller) SessionList(ctx context.Context, q tool.SessionListQuery) ([]tool.SessionSummary, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionList(ctx, q)
	}
	limit := clampSessionLimit(q.Limit, 50, 200)
	archived := strings.ToLower(strings.TrimSpace(q.Archived))
	query := strings.ToLower(strings.TrimSpace(q.Query))
	project := strings.TrimSpace(q.Project)
	out := make([]tool.SessionSummary, 0)
	if dir := strings.TrimSpace(c.SessionDir()); dir != "" {
		order, err := sessionstore.ListSessionOrder(dir)
		if err != nil {
			return nil, err
		}
		for _, si := range order {
			summary := c.localSessionSummary(si.Path)
			summary.UpdatedAt = si.LastActivityAt.UnixMilli()
			if !sessionMatches(summary, query, archived) {
				continue
			}
			if project != "" && !sessionProjectMatches(summary.Project, project) {
				continue
			}
			out = append(out, summary)
		}
	}
	// A live session that has said something but has no transcript yet still
	// belongs in the list, the same way the tree lists open panes.
	if c.SessionPath() != "" && c.executor != nil && c.executor.Session().HasContent() {
		summary := c.localSessionSummary(c.SessionPath())
		found := false
		for _, s := range out {
			if sessionstore.CanonicalSessionPath(s.Path) == sessionstore.CanonicalSessionPath(summary.Path) {
				found = true
				break
			}
		}
		if !found && sessionMatches(summary, query, archived) && (project == "" || sessionProjectMatches(summary.Project, project)) {
			out = append(out, summary)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Open != out[j].Open {
			return out[i].Open
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func sessionMatches(s tool.SessionSummary, query, archived string) bool {
	switch archived {
	case "only":
		if !s.Archived {
			return false
		}
	case "include":
	default:
		if s.Archived {
			return false
		}
	}
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(s.Title), query) || strings.Contains(strings.ToLower(s.Preview), query)
}

func sessionProjectMatches(projectRoot, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	if filepath.Clean(projectRoot) == filepath.Clean(want) {
		return true
	}
	return strings.EqualFold(filepath.Base(projectRoot), want)
}

// SessionRead implements tool.SessionHost. Without a host override it reads
// the current session's live history or a session file under this controller's
// session directory.
func (c *Controller) SessionRead(ctx context.Context, id, view, cursor string, limit int) (tool.SessionReadView, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionRead(ctx, id, view, cursor, limit)
	}
	limit = clampSessionLimit(limit, sessionReadDefaultLimit, sessionReadMaxLimit)
	id = strings.TrimSpace(id)
	var (
		summary tool.SessionSummary
		msgs    []providerMessage
	)
	if id == "" || id == "current" || (c.SessionPath() != "" && sessionstore.CanonicalSessionPath(id) == sessionstore.CanonicalSessionPath(c.SessionPath())) {
		summary = c.localSessionSummary(c.SessionPath())
		summary.ID = "current"
		summary.RuntimeID = "current"
		summary.Open = true
		summary.Running = c.Running()
		summary.ExecutionID = c.executionID()
		summary.Turn = c.Turn()
		for _, m := range c.History() {
			msgs = append(msgs, providerMessage{role: string(m.Role), text: m.Content})
		}
	} else {
		path, err := c.sessionPathUnderDir(id)
		if err != nil {
			return tool.SessionReadView{}, err
		}
		sess, err := sessionstore.LoadSession(path)
		if err != nil {
			return tool.SessionReadView{}, fmt.Errorf("session %q: %w", id, err)
		}
		summary = c.localSessionSummary(path)
		for _, m := range sess.Snapshot() {
			msgs = append(msgs, providerMessage{role: string(m.Role), text: m.Content})
		}
	}
	out := tool.SessionReadView{Session: summary, Messages: []tool.SessionMessageView{}}
	if strings.EqualFold(strings.TrimSpace(view), "summary") {
		return out, nil
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(strings.TrimSpace(cursor))
		if err != nil || n < 0 {
			return tool.SessionReadView{}, fmt.Errorf("session_read: cursor must be a message index from a previous page")
		}
		start = n
	}
	for i := start; i < len(msgs) && len(out.Messages) < limit; i++ {
		role := strings.ToLower(strings.TrimSpace(msgs[i].role))
		if role != "user" && role != "assistant" {
			continue
		}
		out.Messages = append(out.Messages, tool.SessionMessageView{
			Index: i, ID: "m" + strconv.Itoa(i), Role: role, Text: trimRunes(strings.TrimSpace(msgs[i].text), sessionReadMessageRunes),
		})
	}
	if len(out.Messages) > 0 {
		last := out.Messages[len(out.Messages)-1].Index
		if last+1 < len(msgs) {
			out.NextCursor = strconv.Itoa(last + 1)
		}
	}
	return out, nil
}

type providerMessage struct{ role, text string }

// sessionPathUnderDir maps a session reference to a path inside this
// controller's session directory, refusing anything outside it.
func (c *Controller) sessionPathUnderDir(id string) (string, error) {
	if id == "current" || (c.SessionPath() != "" && sessionstore.CanonicalSessionPath(id) == sessionstore.CanonicalSessionPath(c.SessionPath())) {
		if c.SessionPath() == "" {
			return "", fmt.Errorf("this session has no persisted path yet")
		}
		return c.SessionPath(), nil
	}
	dir := c.SessionDir()
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("sessions are not persisted here")
	}
	candidate := id
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(dir, filepath.Base(candidate))
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("session %q: %w", id, err)
	}
	rel, err := filepath.Rel(filepath.Clean(dir), abs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("session %q is outside this workspace's session directory", id)
	}
	return abs, nil
}

// unavailableSessionVerb names a cross-session verb when no host is bound.
func unavailableSessionVerb(verb string) error {
	return fmt.Errorf("session.host_unavailable: %s needs a host window (Reasonix Studio or the web UI); this frontend manages only the current session", verb)
}

// SessionCreate implements tool.SessionHost.
func (c *Controller) SessionCreate(ctx context.Context, project, prompt, model string) (tool.SessionOperationView, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionCreate(ctx, project, prompt, model)
	}
	return tool.SessionOperationView{}, unavailableSessionVerb("session_create")
}

// SessionFork implements tool.SessionHost. Without a host it can fork the
// current session at a turn boundary (or at the tip).
func (c *Controller) SessionFork(ctx context.Context, id, atMessage string) (tool.SessionOperationView, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionFork(ctx, id, atMessage)
	}
	current := id == "" || id == "current" || (c.SessionPath() != "" && sessionstore.CanonicalSessionPath(id) == sessionstore.CanonicalSessionPath(c.SessionPath()))
	if !current {
		return tool.SessionOperationView{}, unavailableSessionVerb("session_fork for another session")
	}
	var turn *int
	if at := strings.TrimSpace(atMessage); at != "" {
		at = strings.TrimPrefix(at, "turn:")
		n, err := strconv.Atoi(at)
		if err != nil || n <= 0 {
			return tool.SessionOperationView{}, fmt.Errorf("session_fork: at_message must be a turn number (for example turn:2) or empty for the current tip")
		}
		turn = &n
	}
	path, err := c.ForkAt(turn, "")
	if err != nil {
		return tool.SessionOperationView{}, err
	}
	return tool.SessionOperationView{SessionID: path, Accepted: true, Message: "forked the current session into a new session file"}, nil
}

// SessionSend implements tool.SessionHost.
func (c *Controller) SessionSend(ctx context.Context, id, prompt string) (tool.SessionOperationView, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionSend(ctx, id, prompt)
	}
	return tool.SessionOperationView{}, unavailableSessionVerb("session_send")
}

// SessionWait implements tool.SessionHost.
func (c *Controller) SessionWait(ctx context.Context, ops []tool.SessionWaitOp, mode string, timeoutMs int) ([]tool.SessionWaitResult, error) {
	if h := c.hostSession(); h != nil {
		return h.SessionWait(ctx, ops, mode, timeoutMs)
	}
	out := make([]tool.SessionWaitResult, 0, len(ops))
	for _, op := range ops {
		res := tool.SessionWaitResult{SessionID: op.SessionID, CommandID: op.CommandID, Status: "not_found"}
		if op.SessionID == "current" || (c.SessionPath() != "" && sessionstore.CanonicalSessionPath(op.SessionID) == sessionstore.CanonicalSessionPath(c.SessionPath())) {
			running := c.Running()
			res.Running = running
			res.ExecutionID = c.executionID()
			res.Status = "completed"
			if running {
				res.Status = "running"
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// SessionInterrupt implements tool.SessionHost.
func (c *Controller) SessionInterrupt(ctx context.Context, id, expectedExecutionID string) error {
	if h := c.hostSession(); h != nil {
		return h.SessionInterrupt(ctx, id, expectedExecutionID)
	}
	current := id == "" || id == "current" || (c.SessionPath() != "" && sessionstore.CanonicalSessionPath(id) == sessionstore.CanonicalSessionPath(c.SessionPath()))
	if !current {
		return unavailableSessionVerb("session_interrupt for another session")
	}
	expected := strings.TrimSpace(expectedExecutionID)
	if expected != "" {
		if got := c.executionID(); got != "" && got != expected {
			return fmt.Errorf("session_interrupt: session is running %s, not %s", got, expected)
		}
	}
	c.Cancel()
	return nil
}

// SessionRename implements tool.SessionHost.
func (c *Controller) SessionRename(ctx context.Context, id, title string) error {
	if h := c.hostSession(); h != nil {
		return h.SessionRename(ctx, id, title)
	}
	path, err := c.sessionPathUnderDir(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("session_rename: title must not be empty")
	}
	return sessionstore.RenameSession(path, strings.TrimSpace(title))
}

// SessionSetArchived implements tool.SessionHost.
func (c *Controller) SessionSetArchived(ctx context.Context, id string, archived bool) error {
	if h := c.hostSession(); h != nil {
		return h.SessionSetArchived(ctx, id, archived)
	}
	path, err := c.sessionPathUnderDir(id)
	if err != nil {
		return err
	}
	return sessionstore.SetSessionArchived(path, archived)
}

// SessionSetPinned implements tool.SessionHost.
func (c *Controller) SessionSetPinned(ctx context.Context, id string, pinned bool) error {
	if h := c.hostSession(); h != nil {
		return h.SessionSetPinned(ctx, id, pinned)
	}
	path, err := c.sessionPathUnderDir(id)
	if err != nil {
		return err
	}
	return sessionstore.SetSessionPinned(path, pinned)
}

// ListProjects implements tool.SessionHost.
func (c *Controller) ListProjects(ctx context.Context) ([]tool.ProjectView, error) {
	if h := c.hostSession(); h != nil {
		return h.ListProjects(ctx)
	}
	root := c.WorkspaceRoot()
	if strings.TrimSpace(root) == "" {
		return []tool.ProjectView{}, nil
	}
	return []tool.ProjectView{{ID: root, Name: filepath.Base(root), Path: root, Open: true}}, nil
}

func trimRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}
