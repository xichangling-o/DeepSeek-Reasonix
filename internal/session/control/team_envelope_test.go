package control

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"reasonix/internal/runtime/delegation"
	"reasonix/internal/state/teamboard"
)

func TestApplyTeamEnvelopeCapsBoardPathsAndKeepsUsage(t *testing.T) {
	paths := make([]string, teamBoardPathLimit+5)
	for i := range paths {
		paths[i] = strings.Repeat("p", teamBoardPathRunes+30) + strconv.Itoa(i)
	}
	var task teamboard.Task
	applyTeamEnvelope(&task, delegation.ResultEnvelope{
		Failure: delegation.FailureTimeout,
		Read:    paths,
		Wrote:   []string{paths[0]},
		Usage:   &delegation.EnvelopeUsage{TotalTokens: 9, WallMs: 4},
	})
	if len(task.Read) != teamBoardPathLimit {
		t.Fatalf("board read paths = %d, want capped at %d", len(task.Read), teamBoardPathLimit)
	}
	for _, p := range task.Read {
		if n := utf8.RuneCountInString(p); n > teamBoardPathRunes+1 || !strings.HasSuffix(p, "…") {
			t.Fatalf("board path = %q (%d runes), want a marked bound", p, n)
		}
	}
	if len(task.Wrote) != 1 || utf8.RuneCountInString(task.Wrote[0]) > teamBoardPathRunes+1 {
		t.Fatalf("board wrote = %v, want one bounded path", task.Wrote)
	}
	if task.Failure != string(delegation.FailureTimeout) || task.Tokens != 9 || task.WallMs != 4 {
		t.Fatalf("task = %+v, want failure and measured usage copied", task)
	}
}
