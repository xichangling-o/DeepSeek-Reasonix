package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"reasonix/internal/contract/event"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/state/sessionstore"
)

type waitingTool struct{}

func (waitingTool) Name() string            { return "slow_tool" }
func (waitingTool) Description() string     { return "" }
func (waitingTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (waitingTool) ReadOnly() bool          { return true }

func (waitingTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestGenericToolTimeoutStopsAHungTool(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(waitingTool{})
	prov := &scriptedProvider{name: "p", turns: [][]provider.Chunk{
		{toolCallChunk("c1", "slow_tool", `{}`), {Type: provider.ChunkDone}},
		{{Type: provider.ChunkText, Text: "done"}, {Type: provider.ChunkDone}},
	}}
	a := New(prov, reg, sessionstore.NewSession(""), Options{ToolTimeout: 40 * time.Millisecond}, event.Discard)
	start := time.Now()
	if err := a.Run(context.Background(), "go"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hung tool was not stopped promptly (%s)", elapsed)
	}
	if got := lastRequestText(prov); !strings.Contains(got, "tool execution timed out") {
		t.Fatalf("model never learned the tool timed out:\n%s", got)
	}
}

func TestGenericToolTimeoutSkipsToolsWithOwnTimeouts(t *testing.T) {
	for name, want := range map[string]bool{
		"bash":                           false,
		tool.MCPNamePrefix + "srv__call": false,
		"slow_tool":                      true,
		"use_capability":                 true,
	} {
		if got := genericToolTimeoutApplies(name); got != want {
			t.Fatalf("genericToolTimeoutApplies(%q) = %v, want %v", name, got, want)
		}
	}
}
