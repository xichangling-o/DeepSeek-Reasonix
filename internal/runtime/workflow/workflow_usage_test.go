package workflow

import (
	"context"
	"sync"
	"testing"
	"time"

	"reasonix/internal/runtime/delegation"
)

func TestWorkflowReportsFailureClassUsageAndTimeout(t *testing.T) {
	var mu sync.Mutex
	timeouts := map[string]time.Duration{}
	runner := &fakeRunner{run: func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		mu.Lock()
		timeouts[spec.Name] = spec.Timeout
		mu.Unlock()
		if spec.Name == "slow" {
			return delegation.RunOutput{Ref: "sa_slow", Usage: delegation.EnvelopeUsage{TotalTokens: 10, WallMs: 5}},
				delegation.Refuse(delegation.FailureTimeout, context.DeadlineExceeded)
		}
		return delegation.RunOutput{
			Ref: "sa_ok", Answer: "ok",
			Usage: delegation.EnvelopeUsage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3, Requests: 1, ToolCalls: 1, WallMs: 9},
		}, nil
	}}
	def := Definition{Stages: []Stage{{
		ID: "s", OnFailure: OnFailureContinue,
		Tasks: []Task{
			{ID: "ok", Task: "do ok", TimeoutSeconds: 5},
			{ID: "slow", Task: "do slow", TimeoutSeconds: 30},
		},
	}}}
	report, err := Run(context.Background(), runner, def)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if timeouts["ok"] != 5*time.Second || timeouts["slow"] != 30*time.Second {
		t.Fatalf("timeouts = %v, want 5s and 30s", timeouts)
	}
	tasks := report.Stages[0].Tasks
	byID := map[string]TaskReport{}
	for _, task := range tasks {
		byID[task.ID] = task
	}
	slow := byID["slow"]
	if slow.Status != "failed" || slow.Failure != string(delegation.FailureTimeout) {
		t.Fatalf("slow = %+v, want failed/timeout", slow)
	}
	if slow.Usage == nil || slow.Usage.TotalTokens != 10 {
		t.Fatalf("slow usage = %+v, want measured tokens even on failure", slow.Usage)
	}
	ok := byID["ok"]
	if ok.Usage == nil || ok.Usage.TotalTokens != 3 || ok.Usage.ToolCalls != 1 {
		t.Fatalf("ok usage = %+v, want measured tokens", ok.Usage)
	}
	if report.Usage == nil {
		t.Fatal("report has no aggregate usage")
	}
	want := delegation.EnvelopeUsage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 13, Requests: 1, ToolCalls: 1, WallMs: 14}
	if *report.Usage != want {
		t.Fatalf("report usage = %+v, want %+v", *report.Usage, want)
	}
}

func TestWorkflowValidateRejectsOutOfRangeTimeout(t *testing.T) {
	for _, seconds := range []int{-1, 7201} {
		def := Definition{Stages: []Stage{{ID: "s", Tasks: []Task{{ID: "t", Task: "x", TimeoutSeconds: seconds}}}}}
		if err := Validate(def); err == nil {
			t.Fatalf("Validate accepted timeout_seconds=%d", seconds)
		}
	}
}
