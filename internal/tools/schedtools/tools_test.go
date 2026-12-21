package schedtools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/contract/tool"
)

type fakeHost struct {
	board    tool.ScheduleBoardView
	preview  tool.SchedulePreviewView
	previews []tool.ScheduleDraftView
	created  []tool.ScheduleDraftView
	updates  []struct {
		id     string
		update tool.ScheduleUpdateView
		conf   string
	}
	deleted []string
	paused  []string
	resumed []string
	err     error
}

func (f *fakeHost) ScheduleBoardView(context.Context) (tool.ScheduleBoardView, error) {
	return f.board, f.err
}
func (f *fakeHost) SchedulePreviewView(_ context.Context, d tool.ScheduleDraftView) (tool.SchedulePreviewView, error) {
	f.previews = append(f.previews, d)
	p := f.preview
	if p.Confirm == "" {
		p.Confirm = "confirm-token"
	}
	return p, f.err
}
func (f *fakeHost) ScheduleCreateView(_ context.Context, d tool.ScheduleDraftView, confirm string) (tool.ScheduleItemView, error) {
	if confirm != "confirm-token" && f.preview.Confirm == "" {
		return tool.ScheduleItemView{}, f.err
	}
	f.created = append(f.created, d)
	return tool.ScheduleItemView{ID: "sch_new", Label: d.Label, Status: "active", EverySec: d.EverySec}, f.err
}
func (f *fakeHost) ScheduleUpdateView(_ context.Context, id string, u tool.ScheduleUpdateView, confirm string) (tool.ScheduleItemView, error) {
	f.updates = append(f.updates, struct {
		id     string
		update tool.ScheduleUpdateView
		conf   string
	}{id, u, confirm})
	return tool.ScheduleItemView{ID: id, Status: "active"}, f.err
}
func (f *fakeHost) ScheduleDeleteView(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.err
}
func (f *fakeHost) SchedulePauseView(_ context.Context, id string) error {
	f.paused = append(f.paused, id)
	return f.err
}
func (f *fakeHost) ScheduleResumeView(_ context.Context, id string) error {
	f.resumed = append(f.resumed, id)
	return f.err
}

func linkWith(h *fakeHost) *tool.ScheduleLink {
	link := &tool.ScheduleLink{}
	link.Bind(h)
	return link
}

func TestListReturnsBoard(t *testing.T) {
	h := &fakeHost{board: tool.ScheduleBoardView{
		PausedAll: true, MinIntervalMin: 60, MaxSchedules: 8,
		Schedules: []tool.ScheduleItemView{{ID: "sch_1", Label: "daily", Status: "active", EverySec: 86400}},
	}}
	out, err := NewListTool(linkWith(h)).Execute(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"sch_1"`) || !strings.Contains(out, `"pausedAll":true`) {
		t.Fatalf("list output = %s", out)
	}
}

func TestCreatePreviewsThenCreates(t *testing.T) {
	h := &fakeHost{preview: tool.SchedulePreviewView{FirstRunUnix: 123, Workspace: "/w", Model: "deepseek/deepseek-chat", Confirm: "confirm-token"}}
	tl := NewCreateTool(linkWith(h))
	out, err := tl.Execute(context.Background(), json.RawMessage(`{"prompt":"summarize TODOs\nsecond line","every_seconds":3600,"workspace":"/w"}`))
	if err != nil {
		t.Fatalf("schedule_create: %v", err)
	}
	if len(h.previews) != 1 || len(h.created) != 1 {
		t.Fatalf("previews=%d created=%d", len(h.previews), len(h.created))
	}
	draft := h.created[0]
	if draft.EverySec != 3600 || draft.Workspace != "/w" || draft.Label != "summarize TODOs" {
		t.Fatalf("created draft = %+v", draft)
	}
	if !strings.Contains(out, `"sch_new"`) && !strings.Contains(out, `"ID":"sch_new"`) && !strings.Contains(out, `"id":"sch_new"`) {
		t.Fatalf("create output = %s", out)
	}
}

func TestCreateRequiresExactlyOneTrigger(t *testing.T) {
	h := &fakeHost{}
	tl := NewCreateTool(linkWith(h))
	for _, args := range []string{
		`{"prompt":"x"}`,
		`{"prompt":"x","every_seconds":3600,"at":"2030-01-02T09:00:00+08:00"}`,
		`{"prompt":"x","at":"tomorrow"}`,
	} {
		if _, err := tl.Execute(context.Background(), json.RawMessage(args)); err == nil {
			t.Errorf("schedule_create accepted invalid args %s", args)
		}
	}
	h2 := &fakeHost{}
	atTool := NewCreateTool(linkWith(h2))
	if _, err := atTool.Execute(context.Background(), json.RawMessage(`{"prompt":"x","at":"2030-01-02T09:00:00+08:00"}`)); err != nil {
		t.Fatalf("at create: %v", err)
	}
	if len(h2.created) != 1 || h2.created[0].AtUnix == 0 || h2.created[0].EverySec != 0 {
		t.Fatalf("at draft = %+v", h2.created)
	}
}

func TestUpdateMergesCurrentAndConfirms(t *testing.T) {
	h := &fakeHost{
		board: tool.ScheduleBoardView{Schedules: []tool.ScheduleItemView{{
			ID: "sch_1", Label: "old", Prompt: "old prompt", Workspace: "/w", Model: "deepseek/deepseek-chat", EverySec: 3600, Status: "active",
		}}},
		preview: tool.SchedulePreviewView{Confirm: "confirm-token"},
	}
	tl := NewUpdateTool(linkWith(h))
	if _, err := tl.Execute(context.Background(), json.RawMessage(`{"id":"sch_1","prompt":"new prompt","every_seconds":7200}`)); err != nil {
		t.Fatalf("schedule_update: %v", err)
	}
	if len(h.previews) != 1 || len(h.updates) != 1 {
		t.Fatalf("previews=%d updates=%d", len(h.previews), len(h.updates))
	}
	merged := h.previews[0]
	if merged.Label != "old" || merged.Prompt != "new prompt" || merged.EverySec != 7200 || merged.AtUnix != 0 || merged.Model != "deepseek/deepseek-chat" {
		t.Fatalf("merged preview draft = %+v", merged)
	}
	if h.updates[0].id != "sch_1" || h.updates[0].conf != "confirm-token" || h.updates[0].update.Prompt == nil || *h.updates[0].update.Prompt != "new prompt" {
		t.Fatalf("update call = %+v", h.updates[0])
	}
	if _, err := tl.Execute(context.Background(), json.RawMessage(`{"id":"nope","prompt":"x"}`)); err == nil {
		t.Fatal("schedule_update accepted an unknown id")
	}
	if _, err := tl.Execute(context.Background(), json.RawMessage(`{"id":"sch_1","every_seconds":60,"at":"2030-01-02T09:00:00Z"}`)); err == nil {
		t.Fatal("schedule_update accepted both triggers")
	}
}

func TestDeletePauseResume(t *testing.T) {
	h := &fakeHost{}
	if _, err := NewDeleteTool(linkWith(h)).Execute(context.Background(), json.RawMessage(`{"id":"sch_1"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPauseTool(linkWith(h)).Execute(context.Background(), json.RawMessage(`{"id":"sch_1"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewResumeTool(linkWith(h)).Execute(context.Background(), json.RawMessage(`{"id":"sch_1"}`)); err != nil {
		t.Fatal(err)
	}
	if len(h.deleted) != 1 || h.deleted[0] != "sch_1" || len(h.paused) != 1 || len(h.resumed) != 1 {
		t.Fatalf("deleted=%v paused=%v resumed=%v", h.deleted, h.paused, h.resumed)
	}
}

func TestUnboundLinkRefuses(t *testing.T) {
	_, err := NewListTool(&tool.ScheduleLink{}).Execute(context.Background(), json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("unbound link error = %v", err)
	}
}
