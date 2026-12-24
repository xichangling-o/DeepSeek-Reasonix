package delegation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFailureOfReadsClassNotMessage(t *testing.T) {
	plain := errors.New("sub-agent timeout while reading output")
	if got := FailureOf(plain); got != FailureInternal {
		t.Fatalf("FailureOf(plain text) = %q, want %q: prose must not classify", got, FailureInternal)
	}
	if got := FailureOf(Refuse(FailureTimeout, plain)); got != FailureTimeout {
		t.Fatalf("FailureOf(stamped error) = %q, want %q", got, FailureTimeout)
	}
}

func TestFailureOfContextEndsAreIdentities(t *testing.T) {
	cases := []struct {
		err  error
		want FailureClass
	}{
		{context.Canceled, FailureCancelled},
		{context.DeadlineExceeded, FailureTimeout},
		{nil, FailureNone},
	}
	for _, tc := range cases {
		if got := FailureOf(tc.err); got != tc.want {
			t.Fatalf("FailureOf(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestRunErrorPreservesSentinel(t *testing.T) {
	wrapped := Refuse(FailureNoTask, context.Canceled)
	if !errors.Is(wrapped, context.Canceled) {
		t.Fatal("a stamped failure must keep the sentinel reachable through errors.Is")
	}
	if got := FailureOf(wrapped); got != FailureNoTask {
		t.Fatalf("class = %q, want %q when both a class and a sentinel are present", got, FailureNoTask)
	}
	if err := Refuse(FailureInternal, nil); err != nil {
		t.Fatalf("Refuse(class, nil) = %v, want nil", err)
	}
}

func TestEnvelopeCompletedTruncatesPreview(t *testing.T) {
	out := RunOutput{Ref: "sa_x", Answer: strings.Repeat("码", 20), Read: []string{"a.go"}, Wrote: []string{"b.go"}}
	env := Envelope("survey", out, nil, 5)
	if env.Status != RunStatusCompleted || env.Failure != FailureNone {
		t.Fatalf("status/failure = %q/%q, want completed/none", env.Status, env.Failure)
	}
	if env.Chars != 20 || !env.More {
		t.Fatalf("chars=%d more=%v, want 20/true", env.Chars, env.More)
	}
	if want := strings.Repeat("码", 5); env.Head != want {
		t.Fatalf("head = %q, want %q", env.Head, want)
	}
	if len(env.Read) != 1 || len(env.Wrote) != 1 {
		t.Fatalf("read/wrote = %v/%v, want the run's own paths", env.Read, env.Wrote)
	}
}

func TestEnvelopeFailedCarriesClass(t *testing.T) {
	env := Envelope("survey", RunOutput{Ref: "sa_x"}, Refuse(FailureDepthExceeded, errors.New("depth")), 10)
	if env.Status != RunStatusFailed {
		t.Fatalf("status = %q, want failed", env.Status)
	}
	if env.Failure != FailureDepthExceeded {
		t.Fatalf("failure = %q, want depth_exceeded", env.Failure)
	}
	if env.Error == "" {
		t.Fatal("a failed envelope keeps the producer's message for a human reader")
	}
	if env.Ref != "sa_x" {
		t.Fatalf("ref = %q, want the partial run's reference", env.Ref)
	}
}

func TestEnvelopeCancelledStatus(t *testing.T) {
	env := Envelope("survey", RunOutput{Ref: "sa_x"}, context.Canceled, 10)
	if env.Status != RunStatusCancelled || env.Failure != FailureCancelled {
		t.Fatalf("status/failure = %q/%q, want cancelled/cancelled", env.Status, env.Failure)
	}
}

func TestUnprovenWritesReportsUnobserved(t *testing.T) {
	env := ResultEnvelope{Wrote: []string{"a.go", "b.go", "c.go"}}
	got := env.UnprovenWrites([]string{"a.go", "c.go"})
	if len(got) != 1 || got[0] != "b.go" {
		t.Fatalf("unproven = %v, want [b.go]", got)
	}
	if got := env.UnprovenWrites([]string{"a.go", "b.go", "c.go"}); len(got) != 0 {
		t.Fatalf("unproven = %v, want none when every write was observed", got)
	}
	if got := (&ResultEnvelope{}).UnprovenWrites([]string{"a.go"}); got != nil {
		t.Fatalf("unproven = %v, want nil for a read-only run", got)
	}
}

func TestEnvelopeBoundsItsErrorAndPathLists(t *testing.T) {
	longPath := strings.Repeat("p", envelopePathRunes+50)
	out := RunOutput{
		Answer: "ok",
		Read:   []string{longPath, "b.go"},
		Wrote:  []string{longPath},
	}
	env := Envelope("t", out, errors.New(strings.Repeat("x", envelopeErrorRunes+100)), 10)
	if got := utf8.RuneCountInString(env.Error); got != envelopeErrorRunes {
		t.Fatalf("error runes = %d, want %d", got, envelopeErrorRunes)
	}
	if !strings.HasSuffix(env.Error, "…") {
		t.Fatalf("error = %q, want a marked truncation", env.Error[len(env.Error)-4:])
	}
	if len(env.Read) != 2 || utf8.RuneCountInString(env.Read[0]) != envelopePathRunes {
		t.Fatalf("read = %v, want a bounded first path", env.Read)
	}
	if !strings.HasSuffix(env.Read[0], "…") {
		t.Fatal("a truncated path must be marked with an ellipsis")
	}
}

func TestEnvelopeCarriesHostUsageOnlyWhenMeasured(t *testing.T) {
	empty := Envelope("t", RunOutput{Answer: "ok"}, nil, 10)
	if empty.Usage != nil {
		t.Fatalf("usage = %+v, want nil when nothing was measured", empty.Usage)
	}
	used := Envelope("t", RunOutput{Answer: "ok", Usage: EnvelopeUsage{TotalTokens: 12, ToolCalls: 2, WallMs: 30}}, nil, 10)
	if used.Usage == nil || used.Usage.TotalTokens != 12 || used.Usage.ToolCalls != 2 || used.Usage.WallMs != 30 {
		t.Fatalf("usage = %+v, want the run's measurement", used.Usage)
	}
}

func TestEnvelopeUsageAddSumsEveryField(t *testing.T) {
	a := EnvelopeUsage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3, CacheHitTokens: 4, Requests: 5, ToolCalls: 6, WallMs: 7}
	b := EnvelopeUsage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, CacheHitTokens: 40, Requests: 50, ToolCalls: 60, WallMs: 70}
	got := a.Add(b)
	want := EnvelopeUsage{PromptTokens: 11, CompletionTokens: 22, TotalTokens: 33, CacheHitTokens: 44, Requests: 55, ToolCalls: 66, WallMs: 77}
	if got != want {
		t.Fatalf("Add = %+v, want %+v", got, want)
	}
	if !(EnvelopeUsage{}).IsZero() {
		t.Fatal("the zero usage must report zero")
	}
}

func TestNewFailureClassesKeepTheirIdentity(t *testing.T) {
	for _, class := range []FailureClass{FailureContinuation, FailureStore} {
		if got := FailureOf(Refuse(class, errors.New("cause"))); got != class {
			t.Fatalf("FailureOf(%q) = %q", class, got)
		}
	}
}
