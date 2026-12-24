package control

import (
	"reasonix/internal/runtime/delegation"
	"reasonix/internal/state/teamboard"
)

// Board tasks keep a bounded slice of touched paths: the full lists stay in
// each child's transcript reference, and the sidecar is reread on every patch.
const (
	teamBoardPathLimit = 10
	teamBoardPathRunes = 120
)

// applyTeamEnvelope copies the host-derived outcome fields into a board task:
// failure class, touched paths and measured usage all come from the envelope.
func applyTeamEnvelope(t *teamboard.Task, env delegation.ResultEnvelope) {
	t.Failure = string(env.Failure)
	t.Read, t.Wrote = teamBoardPaths(env.Read), teamBoardPaths(env.Wrote)
	if env.Usage != nil {
		t.Tokens = env.Usage.TotalTokens
		t.WallMs = env.Usage.WallMs
	} else {
		t.Tokens, t.WallMs = 0, 0
	}
}

func teamBoardPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	n := min(len(paths), teamBoardPathLimit)
	out := make([]string, 0, n)
	for _, p := range paths[:n] {
		out = append(out, truncateTeamText(p, teamBoardPathRunes))
	}
	return out
}
