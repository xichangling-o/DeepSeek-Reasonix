package agent

import (
	"fmt"
	"strings"
	"testing"

	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
)

func benchLongMessages(count int) []provider.Message {
	msgs := make([]provider.Message, 0, count)
	body := strings.Repeat("a plain english sentence about the work. ", 25)
	for i := 0; i < count; i++ {
		role := provider.RoleUser
		if i%2 == 1 {
			role = provider.RoleAssistant
		}
		msgs = append(msgs, provider.Message{Role: role, Content: fmt.Sprintf("turn %d: %s", i, body)})
	}
	return msgs
}

func BenchmarkBodyChainLongHistory(b *testing.B) {
	msgs := benchLongMessages(200)
	b.ReportAllocs()
	for b.Loop() {
		if len(BodyChain(msgs)) == 0 {
			b.Fatal("empty body chain")
		}
	}
}

func BenchmarkRequestCalibrationShapeLongContext(b *testing.B) {
	msgs := benchLongMessages(200)
	req := provider.Request{
		Messages: msgs,
		Tools:    []provider.ToolSchema{{Name: "read_file", Description: strings.Repeat("d", 200), Parameters: []byte(`{"type":"object"}`)}},
	}
	b.ReportAllocs()
	for b.Loop() {
		if shape := requestCalibrationShapeWithPolicy(req, provider.SharedWindowInputPolicy{}); shape.requestChars == 0 {
			b.Fatal("empty shape")
		}
	}
}

func BenchmarkFreezeProviderRequest(b *testing.B) {
	req := provider.Request{
		Messages: benchLongMessages(200),
		Tools: []provider.ToolSchema{
			{Name: "read_file", Description: "read", Parameters: []byte(`{"type":"object"}`)},
			{Name: "write_file", Description: "write", Parameters: []byte(`{"type":"object"}`)},
		},
	}
	b.ReportAllocs()
	for b.Loop() {
		if out := freezeProviderRequest(req); len(out.Messages) != len(req.Messages) {
			b.Fatal("short freeze")
		}
	}
}

func BenchmarkProviderSchemas(b *testing.B) {
	reg := tool.NewRegistry()
	for i := 0; i < 20; i++ {
		reg.Add(okTool{name: fmt.Sprintf("tool_%02d", i)})
	}
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if len(reg.ProviderSchemas(ctx)) != 20 {
			b.Fatal("missing schemas")
		}
	}
}
