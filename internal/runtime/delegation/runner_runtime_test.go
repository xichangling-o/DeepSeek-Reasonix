package delegation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/state/checkpoint"
)

// scriptedRunProvider answers child turns from a function and records the
// requests, so a Runner test observes exactly what the child was sent.
type scriptedRunProvider struct {
	mu       sync.Mutex
	calls    int
	requests []provider.Request
	stream   func(ctx context.Context, call int, req provider.Request) (<-chan provider.Chunk, error)
}

func (p *scriptedRunProvider) Name() string { return "scripted" }

func (p *scriptedRunProvider) Stream(ctx context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	call := p.calls
	p.calls++
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	if p.stream != nil {
		return p.stream(ctx, call, req)
	}
	return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "done"}, provider.Chunk{Type: provider.ChunkDone}), nil
}

func (p *scriptedRunProvider) request(i int) provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i < 0 || i >= len(p.requests) {
		return provider.Request{}
	}
	return p.requests[i]
}

func chunkStream(chunks ...provider.Chunk) <-chan provider.Chunk {
	ch := make(chan provider.Chunk, len(chunks))
	for _, c := range chunks {
		ch <- c
	}
	close(ch)
	return ch
}

func hangStream(ctx context.Context) (<-chan provider.Chunk, error) {
	ch := make(chan provider.Chunk)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

func runTestRunner(t *testing.T, p provider.Provider, opts RunnerOptions) *Runner {
	t.Helper()
	if opts.Registry == nil {
		reg := tool.NewRegistry()
		reg.Add(fakeTool{name: "read_file", readOnly: true})
		reg.Add(fakeTool{name: "write_file"})
		reg.Add(fakeTool{name: "bash"})
		opts.Registry = reg
	}
	if opts.Provider == nil {
		opts.Provider = p
	}
	if opts.MaxDepth == 0 {
		opts.MaxDepth = 2
	}
	if opts.RunOptions == nil {
		opts.RunOptions = func(_ context.Context, steps int, price *provider.Pricing, ctxWin, childDepth int) agent.Options {
			return agent.Options{MaxSteps: steps, Pricing: price, ContextWindow: ctxWin, SubagentDepth: childDepth}
		}
	}
	return NewRunner(opts)
}

func TestRunReportsHostMeasuredUsageAndTouchedPaths(t *testing.T) {
	p := &scriptedRunProvider{stream: func(_ context.Context, call int, _ provider.Request) (<-chan provider.Chunk, error) {
		if call == 0 {
			return chunkStream(
				provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "c1", Name: "read_file", Arguments: `{"path":"docs/a.md"}`}},
				provider.Chunk{Type: provider.ChunkUsage, Usage: &provider.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CacheHitTokens: 4}},
				provider.Chunk{Type: provider.ChunkDone},
			), nil
		}
		return chunkStream(
			provider.Chunk{Type: provider.ChunkText, Text: "found it"},
			provider.Chunk{Type: provider.ChunkUsage, Usage: &provider.Usage{PromptTokens: 20, CompletionTokens: 3, TotalTokens: 23}},
			provider.Chunk{Type: provider.ChunkDone},
		), nil
	}}
	r := runTestRunner(t, p, RunnerOptions{})
	out, err := r.Run(context.Background(), RunSpec{Title: "survey", Task: "look at docs"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.Answer, "found it") {
		t.Fatalf("answer = %q", out.Answer)
	}
	if out.Usage.TotalTokens != 38 || out.Usage.CompletionTokens != 8 || out.Usage.CacheHitTokens != 4 || out.Usage.PromptTokens <= 0 {
		t.Fatalf("usage = %+v, want 8 completion, 38 total, 4 cached tokens", out.Usage)
	}
	if out.Usage.Requests != 2 || out.Usage.ToolCalls != 1 {
		t.Fatalf("requests/toolCalls = %d/%d, want 2/1", out.Usage.Requests, out.Usage.ToolCalls)
	}
	if out.Usage.WallMs < 0 {
		t.Fatalf("wallMs = %d", out.Usage.WallMs)
	}
	if len(out.Read) != 1 || out.Read[0] != "docs/a.md" {
		t.Fatalf("read = %v, want docs/a.md", out.Read)
	}
	env := Envelope("survey", out, nil, 10)
	if env.Usage == nil || env.Usage.TotalTokens != 38 {
		t.Fatalf("envelope usage = %+v, want 38 tokens", env.Usage)
	}
}

func TestRunTimeoutIsReportedAsTimeoutClass(t *testing.T) {
	p := &scriptedRunProvider{stream: func(ctx context.Context, _ int, _ provider.Request) (<-chan provider.Chunk, error) {
		return hangStream(ctx)
	}}
	r := runTestRunner(t, p, RunnerOptions{})
	out, err := r.Run(context.Background(), RunSpec{Title: "slow", Task: "wait forever", Timeout: 40 * time.Millisecond})
	if err == nil {
		t.Fatal("Run completed a task that never answered")
	}
	if got := FailureOf(err); got != FailureTimeout {
		t.Fatalf("FailureOf = %q, want %q (err=%v)", got, FailureTimeout, err)
	}
	env := Envelope("slow", out, err, 10)
	if env.Status != RunStatusFailed || env.Failure != FailureTimeout {
		t.Fatalf("envelope = %+v, want failed/timeout", env)
	}
}

func TestRunDefaultTimeoutAppliesWhenSpecHasNone(t *testing.T) {
	p := &scriptedRunProvider{stream: func(ctx context.Context, _ int, _ provider.Request) (<-chan provider.Chunk, error) {
		return hangStream(ctx)
	}}
	r := runTestRunner(t, p, RunnerOptions{DefaultTimeout: 40 * time.Millisecond})
	_, err := r.Run(context.Background(), RunSpec{Title: "slow", Task: "wait forever"})
	if got := FailureOf(err); got != FailureTimeout {
		t.Fatalf("FailureOf = %q, want timeout", got)
	}
}

func TestRunStallWatchdogStopsAQuietChild(t *testing.T) {
	p := &scriptedRunProvider{stream: func(ctx context.Context, _ int, _ provider.Request) (<-chan provider.Chunk, error) {
		return hangStream(ctx)
	}}
	r := runTestRunner(t, p, RunnerOptions{StallTimeout: 60 * time.Millisecond})
	_, err := r.Run(context.Background(), RunSpec{Title: "quiet", Task: "say nothing"})
	if got := FailureOf(err); got != FailureTimeout {
		t.Fatalf("FailureOf = %q, want timeout for a stalled child (err=%v)", got, err)
	}
}

func TestCancelledParentStopsEverySpawnedChild(t *testing.T) {
	var started atomic.Int32
	p := &scriptedRunProvider{stream: func(ctx context.Context, _ int, _ provider.Request) (<-chan provider.Chunk, error) {
		started.Add(1)
		return hangStream(ctx)
	}}
	r := runTestRunner(t, p, RunnerOptions{})
	s := NewSpawner(r)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out string
	var execErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		out, execErr = s.Execute(ctx, json.RawMessage(`{"tasks":[{"title":"a","task":"one"},{"title":"b","task":"two"}]}`))
	}()
	deadline := time.Now().Add(2 * time.Second)
	for started.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if started.Load() < 2 {
		cancel()
		<-done
		t.Fatalf("only %d children started before cancel", started.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spawn_agents did not return after its parent context was cancelled")
	}
	if execErr != nil {
		t.Fatalf("Execute: %v", execErr)
	}
	var payload struct {
		Agents []ResultEnvelope `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("result JSON: %v", err)
	}
	if len(payload.Agents) != 2 {
		t.Fatalf("agents = %d, want 2", len(payload.Agents))
	}
	for _, env := range payload.Agents {
		if env.Failure != FailureCancelled || env.Status != RunStatusCancelled {
			t.Fatalf("agent %q = %s/%s, want cancelled/cancelled", env.Title, env.Status, env.Failure)
		}
	}
}

func TestRunSteersARunningChildByReference(t *testing.T) {
	p := &scriptedRunProvider{}
	var runner *Runner
	var ref string
	p.stream = func(_ context.Context, call int, _ provider.Request) (<-chan provider.Chunk, error) {
		if call == 0 {
			runner.mu.Lock()
			for key := range runner.steerers {
				ref = key
			}
			runner.mu.Unlock()
			if ref == "" || !runner.Steer(ref, "prefer the faster path") {
				return chunkStream(provider.Chunk{Type: provider.ChunkError, Err: errors.New("no steerer registered")}), nil
			}
			return chunkStream(
				provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash", Arguments: `{"command":"echo one"}`}},
				provider.Chunk{Type: provider.ChunkDone},
			), nil
		}
		return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "guided"}, provider.Chunk{Type: provider.ChunkDone}), nil
	}
	runner = runTestRunner(t, p, RunnerOptions{Store: NewSubagentStore(testenv.TempDir(t)), WorkspaceRoot: testenv.TempDir(t)})
	ctx := agent.WithParentSession(context.Background(), "parent-session")
	out, err := runner.Run(ctx, RunSpec{Title: "work", Task: "do it"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.Answer, "guided") {
		t.Fatalf("answer = %q", out.Answer)
	}
	if !strings.Contains(requestText(p.request(1)), "prefer the faster path") {
		t.Fatalf("second request did not carry the steer:\n%s", requestText(p.request(1)))
	}
	if runner.Steer(ref, "too late") {
		t.Fatal("a finished run still admitted guidance")
	}
}

func TestRunSteersARunningChildBySteerKey(t *testing.T) {
	p := &scriptedRunProvider{}
	var runner *Runner
	p.stream = func(_ context.Context, call int, _ provider.Request) (<-chan provider.Chunk, error) {
		if call == 0 {
			if !runner.Steer("task/coder", "focus on tests") {
				return chunkStream(provider.Chunk{Type: provider.ChunkError, Err: errors.New("no steerer registered for key")}), nil
			}
			return chunkStream(
				provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash", Arguments: `{"command":"echo one"}`}},
				provider.Chunk{Type: provider.ChunkDone},
			), nil
		}
		return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "guided by key"}, provider.Chunk{Type: provider.ChunkDone}), nil
	}
	runner = runTestRunner(t, p, RunnerOptions{Store: NewSubagentStore(testenv.TempDir(t)), WorkspaceRoot: testenv.TempDir(t)})
	ctx := agent.WithParentSession(context.Background(), "parent-session")
	var liveRef string
	out, err := runner.Run(ctx, RunSpec{Title: "work", Task: "do it", SteerKey: "task/coder", OnRef: func(ref string) { liveRef = ref }})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if liveRef == "" || liveRef != out.Ref {
		t.Fatalf("OnRef = %q, out.Ref = %q, want the live reference", liveRef, out.Ref)
	}
	if !strings.Contains(requestText(p.request(1)), "focus on tests") {
		t.Fatalf("second request did not carry the keyed steer:\n%s", requestText(p.request(1)))
	}
	if runner.Steer("task/coder", "too late") {
		t.Fatal("a finished run still admitted guidance by steer key")
	}
}

func requestText(req provider.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}

func TestRunCountsStreamingToolCallsOnce(t *testing.T) {
	p := &scriptedRunProvider{stream: func(_ context.Context, call int, _ provider.Request) (<-chan provider.Chunk, error) {
		if call == 0 {
			return chunkStream(
				provider.Chunk{Type: provider.ChunkToolCallStart, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash"}},
				provider.Chunk{Type: provider.ChunkToolCallArgsDelta, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash"}, ArgChars: 5},
				provider.Chunk{Type: provider.ChunkToolCallArgsDelta, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash"}, ArgChars: 12},
				provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "c1", Name: "bash", Arguments: `{"command":"echo one"}`}},
				provider.Chunk{Type: provider.ChunkDone},
			), nil
		}
		return chunkStream(provider.Chunk{Type: provider.ChunkText, Text: "done"}, provider.Chunk{Type: provider.ChunkDone}), nil
	}}
	r := runTestRunner(t, p, RunnerOptions{})
	out, err := r.Run(context.Background(), RunSpec{Title: "stream", Task: "run one tool"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Usage.ToolCalls != 1 {
		t.Fatalf("toolCalls = %d, want 1 despite early and progress dispatches", out.Usage.ToolCalls)
	}
}

func TestSpawnerForwardsACloneMutationObserverToChildRuns(t *testing.T) {
	p := &scriptedRunProvider{}
	var got *checkpoint.MutationObserver
	r := runTestRunner(t, p, RunnerOptions{RunOptions: func(_ context.Context, steps int, price *provider.Pricing, ctxWin, childDepth int) agent.Options {
		return agent.Options{
			MaxSteps: steps, Pricing: price, ContextWindow: ctxWin, SubagentDepth: childDepth,
			OnStart: func(s agent.Steerer) {
				if a, ok := s.(interface {
					MutationObserver() *checkpoint.MutationObserver
				}); ok {
					got = a.MutationObserver()
				}
			},
		}
	}})
	store := checkpoint.New(testenv.TempDir(t), testenv.TempDir(t))
	obs := checkpoint.NewMutationObserver(checkpoint.ObserverOptions{Store: store, WriterID: "root", OwnershipTurn: 3})
	NewSpawner(r).SetMutationObserver(obs)
	if _, err := r.Run(context.Background(), RunSpec{Title: "t", Task: "do"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got == nil || got == obs {
		t.Fatalf("child observer = %p, want a clone of the parent's %p", got, obs)
	}
	if got.Store() != obs.Store() {
		t.Fatal("the child clone must share the parent's checkpoint store")
	}
	if got.OwnershipTurn() != obs.OwnershipTurn() {
		t.Fatalf("child ownership turn = %d, want the parent's %d", got.OwnershipTurn(), obs.OwnershipTurn())
	}
}

func TestSpawnTimeoutSecondsBoundsAndReachesRunSpec(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(fakeTool{name: "read_file", readOnly: true})
	r := NewRunner(RunnerOptions{
		Registry: reg, MaxDepth: 2, MaxSteps: 2,
		RunOptions: func(_ context.Context, steps int, price *provider.Pricing, ctxWin, childDepth int) agent.Options {
			return agent.Options{MaxSteps: steps, Pricing: price, ContextWindow: ctxWin, SubagentDepth: childDepth}
		},
	})
	s := NewSpawner(r)
	if _, err := s.Execute(context.Background(), json.RawMessage(`{"tasks":[{"title":"a","task":"x","timeout_seconds":-1}]}`)); err == nil {
		t.Fatal("negative timeout_seconds was accepted")
	}
	if _, err := s.Execute(context.Background(), json.RawMessage(`{"tasks":[{"title":"a","task":"x","timeout_seconds":999999}]}`)); err == nil {
		t.Fatal("out-of-range timeout_seconds was accepted")
	}
}
