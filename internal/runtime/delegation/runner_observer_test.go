package delegation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/writeclaim"
	"reasonix/internal/state/checkpoint"
)

// writingTool declares its write path and writes the file, so the child's
// mutation reaches the shared checkpoint store the way a built-in write does.
type writingTool struct{}

func (writingTool) Name() string            { return "write_file" }
func (writingTool) Description() string     { return "" }
func (writingTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (writingTool) ReadOnly() bool          { return false }

func (writingTool) DeclaredWritePaths(_ context.Context, args json.RawMessage) ([]string, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, err
	}
	if p.Path == "" {
		return nil, nil
	}
	return []string{p.Path}, nil
}

func (writingTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", err
	}
	if err := os.WriteFile(p.Path, []byte(p.Content), 0o644); err != nil {
		return "", err
	}
	return "written", nil
}

func TestChildWritesUseACloneObserverAndRewindRestoresThem(t *testing.T) {
	root := testenv.TempDir(t)
	target := filepath.Join(root, "note.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := checkpoint.New(testenv.TempDir(t), root)
	if err := store.Begin(1, "turn one", 0); err != nil {
		t.Fatal(err)
	}
	parentObs := checkpoint.NewMutationObserver(checkpoint.ObserverOptions{Store: store, WriterID: "root", OwnershipTurn: 1})

	args := `{"path":` + strconv.Quote(target) + `,"content":"after\n"}`
	prov := &scriptedRunProvider{stream: func(_ context.Context, call int, _ provider.Request) (<-chan provider.Chunk, error) {
		if call == 0 {
			return chunkStream(
				provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "c1", Name: "write_file", Arguments: args}},
				provider.Chunk{Type: provider.ChunkDone},
			), nil
		}
		return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "written"}, provider.Chunk{Type: provider.ChunkDone}), nil
	}}
	reg := tool.NewRegistry()
	reg.Add(fakeTool{name: "read_file", readOnly: true})
	reg.Add(writingTool{})
	reg.Add(fakeTool{name: "bash"})

	var childObs *checkpoint.MutationObserver
	r := NewRunner(RunnerOptions{
		Registry: reg, Provider: prov, WorkspaceRoot: root, MaxDepth: 2, MaxSteps: 4,
		Store: NewSubagentStore(testenv.TempDir(t)),
		RunOptions: func(_ context.Context, steps int, price *provider.Pricing, ctxWin, childDepth int) agent.Options {
			return agent.Options{
				MaxSteps: steps, Pricing: price, ContextWindow: ctxWin, SubagentDepth: childDepth,
				WriteWorkspaceRoot: root, WriteScheduler: writeclaim.NewSubagentScheduler(4, 2),
				OnStart: func(s agent.Steerer) {
					if a, ok := s.(interface {
						MutationObserver() *checkpoint.MutationObserver
					}); ok {
						childObs = a.MutationObserver()
					}
				},
			}
		},
	})
	NewSpawner(r).SetMutationObserver(parentObs)
	ctx := agent.WithParentSession(context.Background(), "parent-session")
	out, err := r.Run(ctx, RunSpec{Title: "write", Task: "write the note"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if childObs == nil || childObs == parentObs {
		t.Fatalf("child observer = %p, want a clone of the parent's %p", childObs, parentObs)
	}
	if childObs.Store() != parentObs.Store() {
		t.Fatal("the child clone must share the parent's checkpoint store")
	}
	if got, _ := os.ReadFile(target); string(got) != "after\n" {
		t.Fatalf("file = %q, want after", got)
	}
	if len(out.Wrote) != 1 || out.Wrote[0] != target {
		t.Fatalf("wrote = %v, want %s", out.Wrote, target)
	}
	if err := store.Begin(2, "next", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RestoreCode(1); err != nil {
		t.Fatalf("RestoreCode: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "before\n" {
		t.Fatalf("after rewind file = %q, want before", got)
	}
}
