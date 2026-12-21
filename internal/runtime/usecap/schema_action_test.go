package usecap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/capability"
)

type schemaProbeTool struct{}

func (schemaProbeTool) Name() string        { return "probe" }
func (schemaProbeTool) Description() string { return "probe tool" }
func (schemaProbeTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}},"required":["x"]}`)
}
func (schemaProbeTool) ReadOnly() bool { return true }
func (schemaProbeTool) Execute(context.Context, json.RawMessage) (string, error) {
	return "", nil
}

func TestSchemaActionLoadsToolSchemaWithoutExecuting(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(schemaProbeTool{})
	catalog := func() capability.Catalog {
		return capability.BuildCatalog(capability.CatalogOptions{Tools: reg.AllContractEntries()})
	}
	tl := NewUseCapabilityTool(context.Background(), nil, nil, reg, capability.NewLedger(), nil, catalog)
	resolved, err := tl.ResolveCall(context.Background(), json.RawMessage(`{"action":"schema","capability_id":"tool:probe"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !resolved.SkipExecute || !resolved.ReadOnly {
		t.Fatalf("resolved = %+v, want a read-only catalog result", resolved)
	}
	if !strings.Contains(resolved.Result, `"input_schema"`) || !strings.Contains(resolved.Result, `"x"`) {
		t.Fatalf("schema result = %s", resolved.Result)
	}
	if _, err := tl.ResolveCall(context.Background(), json.RawMessage(`{"action":"schema"}`)); err == nil {
		t.Fatal("schema without capability_id was accepted")
	}
	if _, err := tl.ResolveCall(context.Background(), json.RawMessage(`{"action":"schema","capability_id":"tool:missing"}`)); err == nil {
		t.Fatal("schema for an unknown capability was accepted")
	}
}
