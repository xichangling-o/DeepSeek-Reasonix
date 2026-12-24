package delegation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/writeclaim"
)

func assertSpawnSerialized(t *testing.T, scheduler *writeclaim.SubagentScheduler, strict bool) {
	t.Helper()
	gate := make(chan struct{})
	entered := make(chan struct{}, 4)
	p := &scriptedRunProvider{stream: func(ctx context.Context, _ int, _ provider.Request) (<-chan provider.Chunk, error) {
		entered <- struct{}{}
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "done"}, provider.Chunk{Type: provider.ChunkDone}), nil
	}}
	r := runTestRunner(t, p, RunnerOptions{
		Scheduler: scheduler, SubagentClaimsStrict: strict, WorkspaceRoot: testenv.TempDir(t),
	})
	s := NewSpawner(r)
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := s.Execute(context.Background(), json.RawMessage(`{"tasks":[{"title":"a","task":"one"},{"title":"b","task":"two"}]}`))
		done <- result{out, err}
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first task never started")
	}
	select {
	case <-entered:
		t.Fatal("second writer started while the first held the session's writer claim")
	case <-time.After(150 * time.Millisecond):
	}
	close(gate)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("queued task never started after the first released")
	}
	var res result
	select {
	case res = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spawn did not finish")
	}
	if res.err != nil {
		t.Fatalf("Execute: %v", res.err)
	}
	var payload struct {
		Agents []ResultEnvelope `json:"agents"`
	}
	if err := json.Unmarshal([]byte(res.out), &payload); err != nil {
		t.Fatal(err)
	}
	for _, env := range payload.Agents {
		if env.Status != RunStatusCompleted {
			t.Fatalf("agent %q = %s (%s)", env.Title, env.Status, env.Failure)
		}
	}
}

func TestSpawnQueuesBeyondTheSessionSlotLimit(t *testing.T) {
	assertSpawnSerialized(t, writeclaim.NewSubagentScheduler(1, 1), false)
}

func TestStrictWriteClaimsQueueWriters(t *testing.T) {
	assertSpawnSerialized(t, writeclaim.NewSubagentScheduler(4, 4), true)
}

type conflictWriteTool struct {
	mu      sync.Mutex
	calls   int
	entered chan struct{}
	release chan struct{}
}

func (*conflictWriteTool) Name() string            { return "write_file" }
func (*conflictWriteTool) Description() string     { return "" }
func (*conflictWriteTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (*conflictWriteTool) ReadOnly() bool          { return false }

func (*conflictWriteTool) DeclaredWritePaths(_ context.Context, args json.RawMessage) ([]string, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, err
	}
	return []string{p.Path}, nil
}

func (w *conflictWriteTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	w.mu.Lock()
	w.calls++
	first := w.calls == 1
	w.mu.Unlock()
	if first {
		close(w.entered)
		select {
		case <-w.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "written", nil
}

func TestParallelChildrenCannotWriteTheSamePathAtOnce(t *testing.T) {
	root := testenv.TempDir(t)
	target := filepath.Join(root, "shared.txt")
	writer := &conflictWriteTool{entered: make(chan struct{}), release: make(chan struct{})}
	reg := tool.NewRegistry()
	reg.Add(fakeTool{name: "read_file", readOnly: true})
	reg.Add(fakeTool{name: "bash"})
	reg.Add(writer)

	var calls atomic.Int32
	args := `{"path":` + strconv.Quote(target) + `}`
	p := &scriptedRunProvider{stream: func(_ context.Context, _ int, req provider.Request) (<-chan provider.Chunk, error) {
		calls.Add(1)
		if last := req.Messages[len(req.Messages)-1]; last.Role == provider.RoleTool {
			return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "done"}, provider.Chunk{Type: provider.ChunkDone}), nil
		}
		return chunkStream(
			provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "w1", Name: "write_file", Arguments: args}},
			provider.Chunk{Type: provider.ChunkDone},
		), nil
	}}
	r := runTestRunner(t, p, RunnerOptions{
		Registry: reg, WorkspaceRoot: root, Scheduler: writeclaim.NewSubagentScheduler(4, 4),
	})
	s := NewSpawner(r)
	var out string
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		out, err = s.Execute(context.Background(), json.RawMessage(`{"tasks":[{"title":"a","task":"one"},{"title":"b","task":"two"}]}`))
	}()
	select {
	case <-writer.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the first write never started")
	}
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() < 3 {
		t.Fatalf("second child did not receive the busy-path refusal; model calls = %d", calls.Load())
	}
	close(writer.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spawn did not finish")
	}
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	writer.mu.Lock()
	executed := writer.calls
	writer.mu.Unlock()
	if executed != 1 {
		t.Fatalf("write tool executed %d times, want 1 (the overlapping write must be refused)", executed)
	}
	p.mu.Lock()
	busyReported := false
	for _, req := range p.requests {
		for _, m := range req.Messages {
			if m.Role == provider.RoleTool && strings.Contains(m.Content, "in use by another run") {
				busyReported = true
			}
		}
	}
	p.mu.Unlock()
	if !busyReported {
		t.Fatalf("the refused child never received the busy-path result; spawn result: %s", out)
	}
}
