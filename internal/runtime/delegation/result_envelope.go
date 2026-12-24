package delegation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"reasonix/internal/contract/provider"
)

// RunStatus is how a sub-agent run ended, as the host observed it. A parent
// that reads only prose cannot tell a finished answer from a silent failure.
type RunStatus string

const (
	RunStatusCompleted RunStatus = "completed"
	RunStatusFailed    RunStatus = "failed"
	RunStatusCancelled RunStatus = "cancelled"
)

// FailureClass names why a run produced no answer. Whoever first knows the
// cause sets it, and readers never recover it by matching an error message.
type FailureClass string

const (
	FailureNone          FailureClass = ""
	FailureNoTask        FailureClass = "no_task"
	FailureDepthExceeded FailureClass = "depth_exceeded"
	FailureNoTools       FailureClass = "no_tools"
	FailureModel         FailureClass = "model_unresolved"
	FailureTimeout       FailureClass = "timeout"
	FailureCancelled     FailureClass = "cancelled"
	FailureContinuation  FailureClass = "continuation_invalid"
	FailureStore         FailureClass = "store"
	FailureInternal      FailureClass = "internal"
)

// RunError carries a failure class beside the cause it wraps, so the class
// survives wrapping and errors.Is still reaches the sentinel underneath.
type RunError struct {
	Class FailureClass
	Err   error
}

func (e *RunError) Error() string { return fmt.Sprintf("sub-agent %s: %v", e.Class, e.Err) }

func (e *RunError) Unwrap() error { return e.Err }

// Refuse stamps a cause with the class decided where the cause is known: a
// depth limit, an empty tool scope and an unresolvable model are three
// different things for a parent to do next, and only the producer knows which.
func Refuse(class FailureClass, err error) error {
	if err == nil {
		return nil
	}
	return &RunError{Class: class, Err: err}
}

// FailureOf reads the class the error carries. Context ends are identities
// too, so they are matched with errors.Is rather than by their wording.
func FailureOf(err error) FailureClass {
	if err == nil {
		return FailureNone
	}
	var runErr *RunError
	if errors.As(err, &runErr) {
		return runErr.Class
	}
	switch {
	case errors.Is(err, context.Canceled):
		return FailureCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return FailureTimeout
	default:
		return FailureInternal
	}
}

// EnvelopeUsage is the host-measured spend and effort of one run: what the
// child's provider calls reported, what it called, and how long it ran.
// Every field is a sum the host observed, never what the child claimed.
type EnvelopeUsage struct {
	PromptTokens     int   `json:"promptTokens,omitempty"`
	CompletionTokens int   `json:"completionTokens,omitempty"`
	TotalTokens      int   `json:"totalTokens,omitempty"`
	CacheHitTokens   int   `json:"cacheHitTokens,omitempty"`
	Requests         int   `json:"requests,omitempty"`
	ToolCalls        int   `json:"toolCalls,omitempty"`
	WallMs           int64 `json:"wallMs,omitempty"`
}

// IsZero reports whether the host observed no work at all.
func (u EnvelopeUsage) IsZero() bool {
	return u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 &&
		u.CacheHitTokens == 0 && u.Requests == 0 && u.ToolCalls == 0 && u.WallMs == 0
}

// Add sums two measurements into a new value; callers aggregate without
// sharing a pointer across runs.
func (u EnvelopeUsage) Add(o EnvelopeUsage) EnvelopeUsage {
	return EnvelopeUsage{
		PromptTokens:     u.PromptTokens + o.PromptTokens,
		CompletionTokens: u.CompletionTokens + o.CompletionTokens,
		TotalTokens:      u.TotalTokens + o.TotalTokens,
		CacheHitTokens:   u.CacheHitTokens + o.CacheHitTokens,
		Requests:         u.Requests + o.Requests,
		ToolCalls:        u.ToolCalls + o.ToolCalls,
		WallMs:           u.WallMs + o.WallMs,
	}
}

// add folds one provider usage report into the running total.
func (u *EnvelopeUsage) add(usage *provider.Usage) {
	if u == nil || usage == nil {
		return
	}
	u.PromptTokens += usage.PromptTokens
	u.CompletionTokens += usage.CompletionTokens
	total := usage.TotalTokens
	if total == 0 {
		total = usage.PromptTokens + usage.CompletionTokens
	}
	u.TotalTokens += total
	u.CacheHitTokens += usage.CacheHitTokens
	requests := usage.RequestCount
	if requests <= 0 {
		requests = 1
	}
	u.Requests += requests
}

// ResultEnvelope is one sub-agent result as the host observed it: how the run
// ended, which transcript holds the rest, what it touched, what it cost, and a
// bounded preview. It restates nothing the child claimed about itself.
type ResultEnvelope struct {
	Title       string         `json:"title"`
	Ref         string         `json:"ref,omitempty"`
	Status      RunStatus      `json:"status"`
	Failure     FailureClass   `json:"failure,omitempty"`
	Chars       int            `json:"chars"`
	Head        string         `json:"head,omitempty"`
	More        bool           `json:"more,omitempty"`
	Read        []string       `json:"read,omitempty"`
	Wrote       []string       `json:"wrote,omitempty"`
	Unproven    []string       `json:"unproven,omitempty"`
	Usage       *EnvelopeUsage `json:"usage,omitempty"`
	Role        string         `json:"role,omitempty"`
	Profile     string         `json:"profile,omitempty"`
	RoleInvalid bool           `json:"roleInvalid,omitempty"`
	Error       string         `json:"error,omitempty"`
}

// Bounds that keep one envelope's JSON small enough for a parent tool result
// regardless of what the child produced or how it failed.
const (
	envelopeErrorRunes = 600
	envelopePathRunes  = 240
	envelopePathCount  = maxTouchedPaths
)

// Envelope builds the record from the run's own output and error, so the
// preview stays a projection of the answer and the class stays the one the
// runner decided.
func Envelope(title string, out RunOutput, err error, head int) ResultEnvelope {
	answer := strings.TrimSpace(out.Answer)
	env := ResultEnvelope{
		Title:  title,
		Ref:    out.Ref,
		Status: RunStatusCompleted,
		Chars:  utf8.RuneCountInString(answer),
		Read:   boundPaths(out.Read),
		Wrote:  boundPaths(out.Wrote),
	}
	if !out.Usage.IsZero() {
		usage := out.Usage
		env.Usage = &usage
	}
	if head > 0 {
		env.Head = truncateRunes(answer, head)
		env.More = env.Chars > head
	}
	if err != nil {
		env.Status = RunStatusFailed
		env.Failure = FailureOf(err)
		env.Error = boundRunes(err.Error(), envelopeErrorRunes)
		if env.Failure == FailureCancelled {
			env.Status = RunStatusCancelled
		}
	}
	return env
}

// boundRunes trims s to limit runes and marks a cut with an ellipsis, so a
// truncated message or path never reads as the complete value.
func boundRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return string([]rune(s)[:limit-1]) + "…"
}

// boundPaths keeps the file lists inside the envelope budget, trimming overlong
// paths on a rune boundary so the JSON stays valid UTF-8.
func boundPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	n := min(len(paths), envelopePathCount)
	out := make([]string, 0, n)
	for _, p := range paths[:n] {
		out = append(out, boundRunes(p, envelopePathRunes))
	}
	return out
}

// UnprovenWrites reports paths a run wrote that no later observation confirmed.
// The claim lease owns confirmation, so an empty result means unobserved here,
// never "nothing was written".
func (e *ResultEnvelope) UnprovenWrites(observed []string) []string {
	if len(e.Wrote) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(observed))
	for _, path := range observed {
		seen[path] = true
	}
	out := make([]string, 0, len(e.Wrote))
	for _, path := range e.Wrote {
		if !seen[path] {
			out = append(out, path)
		}
	}
	return out
}
