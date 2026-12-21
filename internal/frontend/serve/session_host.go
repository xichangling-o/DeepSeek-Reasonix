package serve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"reasonix/internal/contract/tool"
	"reasonix/internal/session/control"
	"reasonix/internal/state/sessionstore"
)

// hubSessionHost is the Hub's implementation of the model-facing session
// orchestration verbs. It is bound to every local runtime's controller so the
// session tools act on the same pane graph the user sees.
type hubSessionHost struct {
	h    *Hub
	self *Runtime
}

func (s *hubSessionHost) controllerOf(rt *Runtime) *control.Controller {
	if rt == nil || rt.Server == nil {
		return nil
	}
	c, _ := rt.Server.Controller().(*control.Controller)
	return c
}

// hubSessionExecutionID names the running execution for wait/interrupt
// coordination without calling Controller.Turn directly: the history length
// changes as each execution lands, and RuntimeStatus is the shared status
// contract every frontend already drives.
func hubSessionExecutionID(c *control.Controller) string {
	if c == nil || !c.RuntimeStatus().Running {
		return ""
	}
	return "exec-" + strconv.Itoa(len(c.History()))
}

func newSessionCommandID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "cmd_unknown"
	}
	return "cmd_" + hex.EncodeToString(b[:])
}

func hubSessionClampLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

func hubSessionSummary(path, project string) tool.SessionSummary {
	preview, turns := sessionstore.SessionPreview(path)
	title, archived, pinned := preview, false, false
	if meta, ok, err := sessionstore.LoadBranchMeta(path); err == nil && ok {
		if strings.TrimSpace(meta.CustomTitle) != "" {
			title = strings.TrimSpace(meta.CustomTitle)
		}
		archived, pinned = meta.Archived, meta.Pinned
	}
	return tool.SessionSummary{
		ID: path, Title: title, Preview: preview, Project: project, Path: path,
		Turns: turns, Archived: archived, Pinned: pinned,
	}
}

func hubSessionMatches(s tool.SessionSummary, query, archived string) bool {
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

func hubSessionProjectMatches(root, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	if filepath.Clean(root) == filepath.Clean(want) {
		return true
	}
	return strings.EqualFold(filepath.Base(root), want)
}

// ListProjects implements tool.SessionHost.
func (s *hubSessionHost) ListProjects(context.Context) ([]tool.ProjectView, error) {
	out := []tool.ProjectView{}
	seen := map[string]bool{}
	for _, ref := range s.h.roots() {
		dir := strings.TrimSpace(ref.dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, tool.ProjectView{ID: dir, Name: filepath.Base(dir), Path: dir, Open: s.h.rootPanes(dir) > 0})
	}
	return out, nil
}

// SessionList implements tool.SessionHost across every known workspace.
func (s *hubSessionHost) SessionList(_ context.Context, q tool.SessionListQuery) ([]tool.SessionSummary, error) {
	limit := hubSessionClampLimit(q.Limit, 50, 200)
	query := strings.ToLower(strings.TrimSpace(q.Query))
	archived := strings.ToLower(strings.TrimSpace(q.Archived))
	project := strings.TrimSpace(q.Project)
	openByPath := map[string]*Runtime{}
	for _, rt := range s.h.localRuntimes() {
		c := s.controllerOf(rt)
		if c == nil || c.SessionPath() == "" {
			continue
		}
		openByPath[sessionstore.CanonicalSessionPath(c.SessionPath())] = rt
	}
	seen := map[string]bool{}
	out := []tool.SessionSummary{}
	roots := s.h.sessionRoots()
	for _, ref := range roots {
		if project != "" && !hubSessionProjectMatches(ref.dir, project) {
			continue
		}
		order, err := sessionstore.ListSessionOrder(SessionDirFor(ref.dir))
		if err != nil {
			continue
		}
		for _, si := range order {
			canon := sessionstore.CanonicalSessionPath(si.Path)
			if seen[canon] {
				continue
			}
			summary := hubSessionSummary(si.Path, ref.dir)
			summary.UpdatedAt = si.LastActivityAt.UnixMilli()
			if rt := openByPath[canon]; rt != nil {
				c := s.controllerOf(rt)
				summary.Open = true
				summary.RuntimeID = rt.ID
				summary.ID = rt.ID
				summary.Running = c.RuntimeStatus().Running
				summary.ExecutionID = hubSessionExecutionID(c)
			}
			if !hubSessionMatches(summary, query, archived) {
				continue
			}
			seen[canon] = true
			out = append(out, summary)
		}
	}
	// Open panes with no transcript yet still belong in the list.
	for _, rt := range s.h.localRuntimes() {
		c := s.controllerOf(rt)
		if c == nil {
			continue
		}
		canon := sessionstore.CanonicalSessionPath(c.SessionPath())
		if canon != "" && seen[canon] {
			continue
		}
		if project != "" && !hubSessionProjectMatches(c.WorkspaceRoot(), project) {
			continue
		}
		summary := tool.SessionSummary{
			ID: rt.ID, RuntimeID: rt.ID, Project: c.WorkspaceRoot(), Path: c.SessionPath(),
			Open: true, Title: c.Label(), Running: c.RuntimeStatus().Running,
		}
		summary.ExecutionID = hubSessionExecutionID(c)
		if !hubSessionMatches(summary, query, archived) {
			continue
		}
		if canon != "" {
			seen[canon] = true
		}
		out = append(out, summary)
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

// resolveRuntime maps a session id to a live runtime, opening a saved session
// when the id names a transcript the user's project list knows.
func (s *hubSessionHost) resolveRuntime(ctx context.Context, id string) (*Runtime, *control.Controller, error) {
	id = strings.TrimSpace(id)
	if id == "" || id == "current" {
		c := s.controllerOf(s.self)
		if c == nil {
			return nil, nil, fmt.Errorf("this session has no controller")
		}
		return s.self, c, nil
	}
	if rt := s.h.runtimeByID(id); rt != nil {
		if c := s.controllerOf(rt); c != nil {
			return rt, c, nil
		}
	}
	canon := sessionstore.CanonicalSessionPath(id)
	for _, rt := range s.h.localRuntimes() {
		c := s.controllerOf(rt)
		if c != nil && c.SessionPath() != "" && sessionstore.CanonicalSessionPath(c.SessionPath()) == canon {
			return rt, c, nil
		}
	}
	listed := s.h.listedSessionPaths()
	path, ok := listed[canon]
	if !ok {
		return nil, nil, fmt.Errorf("session %q was not found; call session_list for ids", id)
	}
	root := s.h.listedSessionRoot(path, "")
	if root == "" {
		return nil, nil, fmt.Errorf("session %q has no known project root", id)
	}
	rt, err := s.h.openBound(ctx, OpenRequest{Root: root, SessionPath: path}, nil)
	if err != nil {
		return nil, nil, err
	}
	c := s.controllerOf(rt)
	if c == nil {
		return nil, nil, fmt.Errorf("session %q could not be opened in this process", id)
	}
	return rt, c, nil
}

// SessionRead implements tool.SessionHost.
func (s *hubSessionHost) SessionRead(ctx context.Context, id, view, cursor string, limit int) (tool.SessionReadView, error) {
	limit = hubSessionClampLimit(limit, 50, 200)
	id = strings.TrimSpace(id)
	var (
		rt   *Runtime
		c    *control.Controller
		path string
	)
	if id == "" || id == "current" || s.h.runtimeByID(id) != nil {
		r, ctrl, err := s.resolveRuntime(ctx, id)
		if err != nil {
			return tool.SessionReadView{}, err
		}
		rt, c = r, ctrl
		path = c.SessionPath()
	} else {
		// A saved session path: read without opening a pane.
		listed := s.h.listedSessionPaths()
		if p, ok := listed[sessionstore.CanonicalSessionPath(id)]; ok {
			path = p
		} else if p, ok := listed[sessionstore.CanonicalSessionPath(filepath.Clean(id))]; ok {
			path = p
		} else {
			// Fall back to a live pane matched by canonical path.
			for _, r := range s.h.localRuntimes() {
				ctrl := s.controllerOf(r)
				if ctrl != nil && ctrl.SessionPath() != "" && sessionstore.CanonicalSessionPath(ctrl.SessionPath()) == sessionstore.CanonicalSessionPath(id) {
					rt, c, path = r, ctrl, ctrl.SessionPath()
					break
				}
			}
		}
		if path == "" {
			return tool.SessionReadView{}, fmt.Errorf("session %q was not found; call session_list for ids", id)
		}
	}
	var summary tool.SessionSummary
	var msgs [][2]string
	if c != nil {
		root := c.WorkspaceRoot()
		summary = hubSessionSummary(path, root)
		if summary.Title == "" {
			summary.Title = c.Label()
		}
		summary.Open = true
		summary.RuntimeID = rt.ID
		summary.ID = rt.ID
		summary.Running = c.RuntimeStatus().Running
		summary.ExecutionID = hubSessionExecutionID(c)
		for _, m := range c.History() {
			msgs = append(msgs, [2]string{string(m.Role), m.Content})
		}
	} else {
		root := s.h.listedSessionRoot(path, "")
		summary = hubSessionSummary(path, root)
		sess, err := sessionstore.LoadSession(path)
		if err != nil {
			return tool.SessionReadView{}, fmt.Errorf("session %q: %w", id, err)
		}
		for _, m := range sess.Snapshot() {
			msgs = append(msgs, [2]string{string(m.Role), m.Content})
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
		role := strings.ToLower(strings.TrimSpace(msgs[i][0]))
		if role != "user" && role != "assistant" {
			continue
		}
		out.Messages = append(out.Messages, tool.SessionMessageView{
			Index: i, ID: "m" + strconv.Itoa(i), Role: role, Text: hubSessionTrim(msgs[i][1], 2000),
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

func hubSessionTrim(s string, n int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// SessionCreate implements tool.SessionHost.
func (s *hubSessionHost) SessionCreate(ctx context.Context, project, prompt, model string) (tool.SessionOperationView, error) {
	root := s.self.Root
	if strings.TrimSpace(project) != "" {
		resolved, err := resolveDispatchProject(project, s.h.knownRoots())
		if err != nil {
			return tool.SessionOperationView{}, err
		}
		root = resolved
	}
	rt, err := s.h.openBound(ctx, OpenRequest{Root: root, Model: strings.TrimSpace(model)}, nil)
	if err != nil {
		return tool.SessionOperationView{}, err
	}
	c := s.controllerOf(rt)
	if c == nil {
		return tool.SessionOperationView{}, fmt.Errorf("the new session could not be opened in this process")
	}
	queued := c.RuntimeStatus().Running
	c.SubmitHTTPFormat(prompt, "")
	return tool.SessionOperationView{SessionID: rt.ID, CommandID: newSessionCommandID(), Accepted: true, Queued: queued}, nil
}

// SessionFork implements tool.SessionHost.
func (s *hubSessionHost) SessionFork(ctx context.Context, id, atMessage string) (tool.SessionOperationView, error) {
	_, c, err := s.resolveRuntime(ctx, id)
	if err != nil {
		return tool.SessionOperationView{}, err
	}
	var turn *int
	if at := strings.TrimSpace(atMessage); at != "" {
		at = strings.TrimPrefix(at, "turn:")
		n, err := strconv.Atoi(at)
		if err != nil || n <= 0 {
			return tool.SessionOperationView{}, fmt.Errorf("session_fork: at_message must be a turn number (\"turn:N\") or empty for the tip")
		}
		turn = &n
	}
	path, err := c.ForkAt(turn, "")
	if err != nil {
		return tool.SessionOperationView{}, err
	}
	return tool.SessionOperationView{SessionID: path, Accepted: true, Message: "forked into a new session file; use this sessionId to send or read it"}, nil
}

// SessionSend implements tool.SessionHost.
func (s *hubSessionHost) SessionSend(ctx context.Context, id, prompt string) (tool.SessionOperationView, error) {
	rt, c, err := s.resolveRuntime(ctx, id)
	if err != nil {
		return tool.SessionOperationView{}, err
	}
	queued := c.RuntimeStatus().Running
	c.SubmitHTTPFormat(prompt, "")
	return tool.SessionOperationView{SessionID: rt.ID, CommandID: newSessionCommandID(), Accepted: true, Queued: queued}, nil
}

// SessionWait implements tool.SessionHost.
func (s *hubSessionHost) SessionWait(ctx context.Context, ops []tool.SessionWaitOp, mode string, timeoutMs int) ([]tool.SessionWaitResult, error) {
	timeout := timeoutMs
	if timeout < 0 {
		timeout = 0
	}
	if timeout > 300000 {
		timeout = 300000
	}
	deadline := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	for {
		results := make([]tool.SessionWaitResult, 0, len(ops))
		allSettled, anySettled := true, false
		for _, op := range ops {
			res := tool.SessionWaitResult{SessionID: op.SessionID, CommandID: op.CommandID}
			rt := s.h.runtimeByID(op.SessionID)
			if rt == nil {
				// Match an open pane by canonical session path.
				for _, r := range s.h.localRuntimes() {
					c := s.controllerOf(r)
					if c != nil && c.SessionPath() != "" && sessionstore.CanonicalSessionPath(c.SessionPath()) == sessionstore.CanonicalSessionPath(op.SessionID) {
						rt = r
						break
					}
				}
			}
			if rt == nil {
				res.Status = "not_found"
				allSettled = false
				results = append(results, res)
				continue
			}
			c := s.controllerOf(rt)
			if c == nil {
				res.Status = "error"
				res.Error = "controller unavailable"
				results = append(results, res)
				continue
			}
			running := c.RuntimeStatus().Running
			res.Running = running
			res.Status = "completed"
			if running {
				res.Status = "running"
				res.ExecutionID = hubSessionExecutionID(c)
				allSettled = false
			} else {
				anySettled = true
			}
			results = append(results, res)
		}
		done := allSettled
		if strings.EqualFold(strings.TrimSpace(mode), "any") {
			done = anySettled
		}
		if done || !time.Now().Before(deadline) || ctx.Err() != nil {
			return results, nil
		}
		select {
		case <-ctx.Done():
			return results, nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// SessionInterrupt implements tool.SessionHost.
func (s *hubSessionHost) SessionInterrupt(ctx context.Context, id, expectedExecutionID string) error {
	_, c, err := s.resolveRuntime(ctx, id)
	if err != nil {
		return err
	}
	if !c.RuntimeStatus().Running {
		return fmt.Errorf("session %s is not running", id)
	}
	expected := strings.TrimSpace(expectedExecutionID)
	if expected != "" {
		got := hubSessionExecutionID(c)
		if got != expected {
			return fmt.Errorf("session_interrupt: session is running %s, not %s", got, expected)
		}
	}
	c.Cancel()
	return nil
}

func (s *hubSessionHost) sessionPathFor(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("session id is required")
	}
	if rt := s.h.runtimeByID(id); rt != nil {
		if c := s.controllerOf(rt); c != nil && c.SessionPath() != "" {
			return c.SessionPath(), nil
		}
	}
	listed := s.h.listedSessionPaths()
	if p, ok := listed[sessionstore.CanonicalSessionPath(id)]; ok {
		return p, nil
	}
	for _, r := range s.h.localRuntimes() {
		c := s.controllerOf(r)
		if c != nil && c.SessionPath() != "" && sessionstore.CanonicalSessionPath(c.SessionPath()) == sessionstore.CanonicalSessionPath(id) {
			return c.SessionPath(), nil
		}
	}
	return "", fmt.Errorf("session %q was not found; call session_list for ids", id)
}

// SessionRename implements tool.SessionHost.
func (s *hubSessionHost) SessionRename(_ context.Context, id, title string) error {
	path, err := s.sessionPathFor(id)
	if err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("session_rename: title must not be empty")
	}
	if err := sessionstore.RenameSession(path, title); err != nil {
		return err
	}
	_ = s.h.titleCacheFor(filepath.Dir(path)).putExplicit(filepath.Base(path), title)
	s.h.treeChanged()
	return nil
}

// SessionSetArchived implements tool.SessionHost.
func (s *hubSessionHost) SessionSetArchived(_ context.Context, id string, archived bool) error {
	path, err := s.sessionPathFor(id)
	if err != nil {
		return err
	}
	if err := sessionstore.SetSessionArchived(path, archived); err != nil {
		return err
	}
	s.h.treeChanged()
	return nil
}

// SessionSetPinned implements tool.SessionHost.
func (s *hubSessionHost) SessionSetPinned(_ context.Context, id string, pinned bool) error {
	path, err := s.sessionPathFor(id)
	if err != nil {
		return err
	}
	if err := sessionstore.SetSessionPinned(path, pinned); err != nil {
		return err
	}
	s.h.treeChanged()
	return nil
}
