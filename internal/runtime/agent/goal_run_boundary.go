package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"reasonix/internal/contract/provider"
	"reasonix/internal/safety/evidence"
	"reasonix/internal/state/instruction"
)

// maxStepsPause is a resumable stop after a positive model-round budget.
type maxStepsPause struct {
	steps     int
	key       string
	hostOwned bool
}

func (e *maxStepsPause) Error() string {
	return fmt.Sprintf("paused after %d tool-call rounds (%s) — the work so far is saved; send another message to continue, or set %s higher or to 0 for no limit", e.steps, e.key, e.key)
}

func IsToolLoopPause(err error) bool {
	var maxPause *maxStepsPause
	var budgetPause *taskBudgetPause
	return errors.As(err, &maxPause) || errors.As(err, &budgetPause)
}

// HostProgressSignatures exposes successful evidence identities to the Goal FSM.
func (a *Agent) HostProgressSignatures() []string {
	if a == nil || a.task.ledger == nil {
		return nil
	}
	return a.task.ledger.SuccessfulProgressSignaturesSince(0)
}

// HostObligations is the WS2 cross-package channel (AGENT_EVOLUTION_V2 3.3.3):
// the verification obligations still owed at the end of a turn, read off the
// same ledger the recovery gate writes, against the contract the declared
// checks form. No checklist means nil — the completion gate stays out of the
// decision for sessions that have none.
func (a *Agent) HostObligations(declared []instruction.VerifyCheck) []evidence.Obligation {
	if a == nil || a.task.ledger == nil || len(declared) == 0 {
		return nil
	}
	commands := make([]string, 0, len(declared))
	for _, c := range declared {
		if cmd := strings.TrimSpace(c.Command); cmd != "" {
			commands = append(commands, cmd)
		}
	}
	if len(commands) == 0 {
		return nil
	}
	contract := evidence.ContractFromChecks(commands)
	return a.task.ledger.Obligations(contract)
}

// DeclaredChecks is the declared-checks half of the same channel: the
// checklist this session carries, for the completion gate's checksCount.
func (a *Agent) DeclaredChecks() []instruction.VerifyCheck {
	if a == nil {
		return nil
	}
	a.task.declaredMu.Lock()
	defer a.task.declaredMu.Unlock()
	return append([]instruction.VerifyCheck(nil), a.task.declaredChecks...)
}

// StoreDeclaredChecks carries a session's checklist into the agent, where
// DeclaredChecks reads it back. The controller calls this when the session's
// check plan is built.
func (a *Agent) StoreDeclaredChecks(checks []instruction.VerifyCheck) {
	if a == nil {
		return
	}
	a.task.declaredMu.Lock()
	a.task.declaredChecks = append([]instruction.VerifyCheck(nil), checks...)
	a.task.declaredMu.Unlock()
}

func (a *Agent) stopUnexecutedBoundaryCalls(ctx context.Context, state *turnRuntime, calls []provider.ToolCall, usage *provider.Usage) (error, bool) {
	switch {
	case state.graceRound:
		a.pairUnexecutedGraceCalls(calls, "blocked: the tool-call round budget is exhausted; no more tools will run in this turn")
		return a.gracePause(ctx, state), true
	default:
		return nil, false
	}
}

// resetTurnEvidence clears the ledger and the task budget together: a fresh
// ledger is what "a new task" means here, and a continuation keeps both.
func (a *Agent) resetTurnEvidence() {
	a.task.restartLedger()
}
