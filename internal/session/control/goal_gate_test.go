package control

import (
	"strings"
	"testing"

	"reasonix/internal/safety/evidence"
)

// D.9 goal_gate_test.go: the WS2 completion gate, table-driven. Each row is
// one of the four verdicts the design fixes (AGENT_EVOLUTION_V2 3.6):
// todo 未清 → 否；无清单 → 是且记 verify_unavailable；有清单有义务 → 否并给
// Discharge；有清单义务已清 → 是。
func TestCompletionGateVerdicts(t *testing.T) {
	owed := []evidence.Obligation{
		{ID: "ob/1", Kind: evidence.ObligationMissingProjectCheck, Discharge: "go test ./..."},
	}
	cases := []struct {
		name                   string
		todosIncomplete        bool
		checksCount            int
		obligations            []evidence.Obligation
		wantAllowed            bool
		wantUnavailable        bool
		wantDischargeInRefusal bool
	}{
		{"todos incomplete refuses first", true, 0, nil, false, false, false},
		{"no checklist passes and marks unavailable", false, 0, nil, true, true, false},
		{"checklist with owed obligations refuses", false, 1, owed, false, false, true},
		{"checklist fully discharged passes", false, 1, nil, true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := goalAdvanceInput{checksCount: tc.checksCount, obligations: tc.obligations}
			if tc.todosIncomplete {
				// One todo still open: formatIncompleteTodos answers non-empty.
				in.todos = []evidence.TodoItem{{Content: "write it", Status: "in_progress"}}
			}
			allowed, reason := completionAllowed(in)
			if allowed != tc.wantAllowed {
				t.Fatalf("allowed = %v, want %v (reason %q)", allowed, tc.wantAllowed, reason)
			}
			if tc.wantUnavailable && reason != verifyUnavailableMarker {
				t.Fatalf("no-checklist case recorded %q, want %q", reason, verifyUnavailableMarker)
			}
			if tc.wantDischargeInRefusal && !strings.Contains(reason, "Discharge: run go test ./...") {
				t.Fatalf("refusal reason %q does not carry the discharge command", reason)
			}
		})
	}
}

// gateMachine is a goal machine with a running goal, the state advance()
// needs to actually judge a turn.
func gateMachine() *goalMachine {
	return &goalMachine{goal: "ship it", status: GoalStatusRunning, turnsLimit: unlimitedGoalTurns}
}

// D.9 TestCompleteRequiresDischarge: a complete claim with a checklist and an
// owed obligation must not complete, and the intercept the model receives
// names the command to run.
func TestCompleteRequiresDischarge(t *testing.T) {
	g := gateMachine()
	owed := []evidence.Obligation{
		{ID: "ob/1", Kind: evidence.ObligationMissingProjectCheck, Discharge: "go test ./..."},
	}
	in := goalAdvanceInput{
		report:      &goalTurnReport{status: GoalStatusComplete},
		checksCount: 1,
		obligations: owed,
	}
	res := g.advance(in)
	if res.notice == goalCompleteNotice {
		t.Fatal("a complete claim with an owed obligation completed")
	}
	if !res.cont {
		// The refusal itself continues the loop: the intercept is the next turn.
		t.Fatal("refused completion stopped the loop instead of continuing")
	}
	found := false
	for _, text := range []string{res.intercept, res.interceptNotice} {
		if strings.Contains(text, "Discharge: run go test ./...") {
			found = true
		}
	}
	if !found {
		t.Fatalf("refusal did not carry the discharge command; intercept=%q notice=%q", res.intercept, res.interceptNotice)
	}
}

// D.9 TestNoChecksCompatible: no checklist means the pre-WS2 verdict stands —
// a todo-clean complete claim completes exactly as it did before the gate.
func TestNoChecksCompatible(t *testing.T) {
	g := gateMachine()
	in := goalAdvanceInput{
		report: &goalTurnReport{status: GoalStatusComplete},
	}
	res := g.advance(in)
	if res.notice != goalCompleteNotice {
		t.Fatalf("no-checklist completion changed behavior: notice=%q", res.notice)
	}
}

// A checklist whose obligations are all discharged completes.
func TestCompleteWithDischargedChecklist(t *testing.T) {
	g := gateMachine()
	in := goalAdvanceInput{
		report:      &goalTurnReport{status: GoalStatusComplete},
		checksCount: 1,
	}
	res := g.advance(in)
	if res.notice != goalCompleteNotice {
		t.Fatalf("discharged checklist did not complete: notice=%q", res.notice)
	}
}
