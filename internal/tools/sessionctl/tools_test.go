package sessionctl

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/contract/tool"
)

type fakeHost struct {
	projects  []tool.ProjectView
	sessions  []tool.SessionSummary
	read      tool.SessionReadView
	op        tool.SessionOperationView
	waited    []tool.SessionWaitResult
	interrupt []string
	renamed   []string
	archived  []string
	pinned    []string
	err       error
}

func (f *fakeHost) ListProjects(context.Context) ([]tool.ProjectView, error) {
	return f.projects, f.err
}
func (f *fakeHost) SessionList(context.Context, tool.SessionListQuery) ([]tool.SessionSummary, error) {
	return f.sessions, f.err
}
func (f *fakeHost) SessionRead(context.Context, string, string, string, int) (tool.SessionReadView, error) {
	return f.read, f.err
}
func (f *fakeHost) SessionCreate(context.Context, string, string, string) (tool.SessionOperationView, error) {
	return f.op, f.err
}
func (f *fakeHost) SessionFork(context.Context, string, string) (tool.SessionOperationView, error) {
	return f.op, f.err
}
func (f *fakeHost) SessionSend(context.Context, string, string) (tool.SessionOperationView, error) {
	return f.op, f.err
}
func (f *fakeHost) SessionWait(context.Context, []tool.SessionWaitOp, string, int) ([]tool.SessionWaitResult, error) {
	return f.waited, f.err
}
func (f *fakeHost) SessionInterrupt(_ context.Context, id, expected string) error {
	f.interrupt = append(f.interrupt, id+"|"+expected)
	return f.err
}
func (f *fakeHost) SessionRename(_ context.Context, id, title string) error {
	f.renamed = append(f.renamed, id+"|"+title)
	return f.err
}
func (f *fakeHost) SessionSetArchived(_ context.Context, id string, archived bool) error {
	if archived {
		f.archived = append(f.archived, id+"|true")
	} else {
		f.archived = append(f.archived, id+"|false")
	}
	return f.err
}
func (f *fakeHost) SessionSetPinned(_ context.Context, id string, pinned bool) error {
	if pinned {
		f.pinned = append(f.pinned, id+"|true")
	} else {
		f.pinned = append(f.pinned, id+"|false")
	}
	return f.err
}

func linked(h *fakeHost) *tool.SessionLink {
	link := &tool.SessionLink{}
	link.Bind(h)
	return link
}

func TestSessionToolsCallHost(t *testing.T) {
	h := &fakeHost{
		projects: []tool.ProjectView{{ID: "/p", Name: "p", Path: "/p", Open: true}},
		sessions: []tool.SessionSummary{{ID: "sess_1", Title: "demo", Running: true}},
		read:     tool.SessionReadView{Session: tool.SessionSummary{ID: "sess_1"}, Messages: []tool.SessionMessageView{{Index: 0, ID: "m0", Role: "user", Text: "hi"}}},
		op:       tool.SessionOperationView{SessionID: "sess_2", CommandID: "cmd_1", Accepted: true},
		waited:   []tool.SessionWaitResult{{SessionID: "sess_2", Status: "completed"}},
	}
	ctx := context.Background()
	link := linked(h)
	checks := []struct {
		tool tool.Tool
		args string
		want string
	}{
		{NewListProjectsTool(link), `{}`, `"/p"`},
		{NewListTool(link), `{"query":"demo","archived":"include","limit":10}`, `"sess_1"`},
		{NewReadTool(link), `{"session_id":"sess_1"}`, `"m0"`},
		{NewCreateTool(link), `{"project":"/p","prompt":"do it","model":"m/x"}`, `"sess_2"`},
		{NewForkTool(link), `{"session_id":"sess_1","at_message":"turn:2"}`, `"sess_2"`},
		{NewSendTool(link), `{"session_id":"sess_1","prompt":"again"}`, `"cmd_1"`},
		{NewWaitTool(link), `{"operations":[{"session_id":"sess_2","command_id":"cmd_1"}]}`, `"completed"`},
		{NewInterruptTool(link), `{"session_id":"sess_1","expected_execution_id":"turn-3"}`, "Interrupted"},
		{NewRenameTool(link), `{"session_id":"sess_1","title":"new"}`, "Renamed"},
		{NewArchiveTool(link), `{"session_id":"sess_1","archived":true}`, "archived=true"},
		{NewPinTool(link), `{"session_id":"sess_1","pinned":false}`, "pinned=false"},
	}
	for _, c := range checks {
		out, err := c.tool.Execute(ctx, json.RawMessage(c.args))
		if err != nil {
			t.Errorf("%s: %v", c.tool.Name(), err)
			continue
		}
		if !strings.Contains(out, c.want) {
			t.Errorf("%s output = %s, want %s", c.tool.Name(), out, c.want)
		}
	}
	if len(h.interrupt) != 1 || h.interrupt[0] != "sess_1|turn-3" {
		t.Errorf("interrupt calls = %v", h.interrupt)
	}
	if len(h.renamed) != 1 || h.renamed[0] != "sess_1|new" {
		t.Errorf("rename calls = %v", h.renamed)
	}
	if len(h.archived) != 1 || h.archived[0] != "sess_1|true" {
		t.Errorf("archive calls = %v", h.archived)
	}
	if len(h.pinned) != 1 || h.pinned[0] != "sess_1|false" {
		t.Errorf("pin calls = %v", h.pinned)
	}
}

func TestSessionToolsValidateArguments(t *testing.T) {
	h := &fakeHost{}
	ctx := context.Background()
	link := linked(h)
	cases := []struct {
		tool tool.Tool
		args string
	}{
		{NewReadTool(link), `{}`},
		{NewCreateTool(link), `{"project":"/p"}`},
		{NewForkTool(link), `{}`},
		{NewSendTool(link), `{"session_id":"s"}`},
		{NewWaitTool(link), `{"operations":[]}`},
		{NewWaitTool(link), `{"operations":[{"session_id":"s"}],"mode":"weird"}`},
		{NewInterruptTool(link), `{}`},
		{NewRenameTool(link), `{"session_id":"s"}`},
		{NewArchiveTool(link), `{"session_id":"s"}`},
		{NewPinTool(link), `{"session_id":"s"}`},
	}
	for _, c := range cases {
		if _, err := c.tool.Execute(ctx, json.RawMessage(c.args)); err == nil {
			t.Errorf("%s accepted invalid args %s", c.tool.Name(), c.args)
		}
	}
}

func TestUnboundLinkRefusesSessionTools(t *testing.T) {
	_, err := NewListTool(&tool.SessionLink{}).Execute(context.Background(), json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("unbound link error = %v", err)
	}
}
