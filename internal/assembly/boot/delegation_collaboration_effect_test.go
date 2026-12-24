package boot

import (
	"encoding/json"
	"strings"
	"testing"
)

// The model-visible collaboration contract, through the real assembly:
// delegation stays reachable through use_capability's deferred index and the
// tool result the parent reads carries each child's host-observed status.
func TestEffectSpawnAdvertisesTimeoutAndReturnsHostStatus(t *testing.T) {
	p, _ := runScriptedSkillTurnWith(t, "spawn-collab-effect", []scriptedCall{
		{"spawn_agents", `{"tasks":[{"title":"alpha","task":"check alpha","timeout_seconds":30},{"title":"beta","task":"check beta"}]}`},
	}, "delegate", nil, nil)

	reqs := p.requests()
	if len(reqs) == 0 {
		t.Fatal("no parent request was recorded")
	}
	found := false
	for _, schema := range reqs[0].Tools {
		if schema.Name == "use_capability" && strings.Contains(schema.Description, "task:subagent") {
			found = true
		}
	}
	if !found {
		t.Fatal("use_capability does not index the task:subagent delegation capability")
	}

	result := p.resultOf(0)
	var payload struct {
		Agents []struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(result), &payload); err != nil {
		t.Fatalf("spawn result is not JSON: %v\n%s", err, result)
	}
	if len(payload.Agents) != 2 {
		t.Fatalf("agents = %+v, want alpha and beta", payload.Agents)
	}
	for _, agent := range payload.Agents {
		if agent.Status != "completed" {
			t.Fatalf("agent %q status = %q, want host-observed completed", agent.Title, agent.Status)
		}
	}
}
