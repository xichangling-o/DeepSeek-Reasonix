package offpeak

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/contract/tool"
)

type fakeHost struct {
	tasks   []tool.OffPeakTaskView
	submits []string
	cancels []string
	err     error
}

func (f *fakeHost) OffPeakSubmit(_ context.Context, title, prompt, workspace, model string) (tool.OffPeakTaskView, error) {
	f.submits = append(f.submits, title+"|"+prompt+"|"+workspace+"|"+model)
	return tool.OffPeakTaskView{ID: "opq_1", Title: title, Prompt: prompt, Status: "queued"}, f.err
}
func (f *fakeHost) OffPeakList(context.Context) ([]tool.OffPeakTaskView, error) {
	return f.tasks, f.err
}
func (f *fakeHost) OffPeakCancel(_ context.Context, id string) error {
	f.cancels = append(f.cancels, id)
	return f.err
}

func linked(h *fakeHost) *tool.OffPeakLink {
	link := &tool.OffPeakLink{}
	link.Bind(h)
	return link
}

func TestOffPeakTools(t *testing.T) {
	h := &fakeHost{tasks: []tool.OffPeakTaskView{{ID: "opq_1", Title: "nightly", Status: "queued"}}}
	ctx := context.Background()
	out, err := NewSubmitTool(linked(h)).Execute(ctx, json.RawMessage(`{"title":"nightly","prompt":"do it","workspace":"/w","model":"m/x"}`))
	if err != nil || !strings.Contains(out, "opq_1") {
		t.Fatalf("submit = %s err=%v", out, err)
	}
	if len(h.submits) != 1 || h.submits[0] != "nightly|do it|/w|m/x" {
		t.Fatalf("submits = %v", h.submits)
	}
	if _, err := NewSubmitTool(linked(h)).Execute(ctx, json.RawMessage(`{"prompt":"  "}`)); err == nil {
		t.Fatal("submit accepted an empty prompt")
	}
	out, err = NewListTool(linked(h)).Execute(ctx, json.RawMessage(`{}`))
	if err != nil || !strings.Contains(out, `"opq_1"`) {
		t.Fatalf("list = %s err=%v", out, err)
	}
	if _, err := NewCancelTool(linked(h)).Execute(ctx, json.RawMessage(`{"id":"opq_1"}`)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if len(h.cancels) != 1 || h.cancels[0] != "opq_1" {
		t.Fatalf("cancels = %v", h.cancels)
	}
	if _, err := NewCancelTool(linked(h)).Execute(ctx, json.RawMessage(`{}`)); err == nil {
		t.Fatal("cancel accepted an empty id")
	}
}

func TestOffPeakUnboundLinkRefuses(t *testing.T) {
	_, err := NewListTool(&tool.OffPeakLink{}).Execute(context.Background(), json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("unbound link error = %v", err)
	}
}
