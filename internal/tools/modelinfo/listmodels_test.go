package modelinfo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/contract/provider"
)

func TestEntriesFromCatalogMarksCurrentAndDefault(t *testing.T) {
	entries := EntriesFromCatalog([]provider.Descriptor{
		{Ref: "z/model-b", Model: "model-b", Efforts: []string{"low", "high"}, DefaultEffort: "low"},
		{Ref: "a/model-a", Model: "model-a", Default: true, Vision: true, Reasoning: true, Efforts: []string{"max"}, ContextWindow: 128000},
	}, "a/model-a")
	if len(entries) != 2 || entries[0].Ref != "a/model-a" || entries[1].Ref != "z/model-b" {
		t.Fatalf("entries = %+v, want sorted by ref", entries)
	}
	if !entries[0].Current || !entries[0].Default || !entries[0].Vision || entries[0].ContextWindow != 128000 {
		t.Fatalf("current entry = %+v", entries[0])
	}
	if entries[1].Current || len(entries[1].Efforts) != 2 || entries[1].DefaultEffort != "low" {
		t.Fatalf("other entry = %+v", entries[1])
	}
}

func TestListModelsToolExecute(t *testing.T) {
	tl := NewListModelsTool(func() []Entry {
		return []Entry{{Ref: "a/m", Current: true, Efforts: []string{"high"}}}
	})
	if !tl.ReadOnly() || tl.Name() != "list_models" {
		t.Fatalf("tool identity/read-only = %s/%v", tl.Name(), tl.ReadOnly())
	}
	out, err := tl.Execute(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"current":"a/m"`) || !strings.Contains(out, `"efforts":["high"]`) {
		t.Fatalf("output = %s", out)
	}
	empty := NewListModelsTool(nil)
	out, err = empty.Execute(context.Background(), json.RawMessage(`{}`))
	if err != nil || !strings.Contains(out, `"models":[]`) {
		t.Fatalf("nil catalog output = %s err=%v", out, err)
	}
}
