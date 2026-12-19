package boot

import (
	"slices"
	"strings"
	"testing"

	"reasonix/internal/contract/provider"
)

func spawnRoleTurn(t *testing.T, kind, role string) *scriptedCallProvider {
	t.Helper()
	task := `{"tasks":[{"title":"work","task":"do the work"`
	if role != "" {
		task += `,"role":"` + role + `"`
	}
	task += `}]}`
	p, _ := runScriptedSkillTurnWith(t, kind, []scriptedCall{
		{"spawn_agents", task},
	}, "delegate", nil, nil)
	return p
}

// childRequest finds the sub-agent's sampling request: the parent carries the
// configured BASE system prompt, the child carries the role skill's body.
func childRequest(t *testing.T, p *scriptedCallProvider) provider.Request {
	t.Helper()
	p.mu.Lock()
	reqs := append([]provider.Request(nil), p.reqs...)
	p.mu.Unlock()
	for _, req := range reqs {
		if len(req.Tools) > 0 && !strings.Contains(systemOf(req), "BASE") {
			return req
		}
	}
	t.Fatalf("no child request among %d requests", len(reqs))
	return provider.Request{}
}

func TestEffectSpawnRoleAutomaticallyLoadsTheRoleSkill(t *testing.T) {
	cases := []struct {
		name        string
		role        string
		prompt      string
		wantTools   []string
		banTools    []string
		description string
	}{
		{
			name:        "plan reads only",
			role:        "plan",
			prompt:      "You are running as a planning subagent",
			wantTools:   []string{"read_file", "ls", "glob", "grep", "code_index"},
			banTools:    []string{"bash", "write_file", "edit_file"},
			description: "plan",
		},
		{
			name:        "coder gets the write trio",
			role:        "coder",
			prompt:      "You are running as a coding subagent",
			wantTools:   []string{"read_file", "write_file", "bash"},
			description: "coder",
		},
		{
			name:        "verify cannot write files",
			role:        "verify",
			prompt:      "You are running as a verification subagent",
			wantTools:   []string{"read_file", "bash"},
			banTools:    []string{"write_file", "edit_file", "multi_edit"},
			description: "verify",
		},
		{
			name:        "write-up stays read-only",
			role:        "write-up",
			prompt:      "You are running as a write-up subagent",
			wantTools:   []string{"read_file", "grep", "bash", "use_capability"},
			banTools:    []string{"write_file", "edit_file"},
			description: "writeup",
		},
		{
			name:        "inline test skill still loads for tester",
			role:        "tester",
			prompt:      "Run the project's test suite",
			wantTools:   []string{"read_file", "write_file", "bash"},
			description: "test",
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := spawnRoleTurn(t, "teamrole-effect-"+tc.description+string(rune('a'+i)), tc.role)
			req := childRequest(t, p)
			sys := systemOf(req)
			if !strings.Contains(sys, tc.prompt) {
				t.Fatalf("child system prompt missing %q:\n%s", tc.prompt, sys)
			}
			if !strings.Contains(sys, "## Workspace") {
				t.Fatalf("child system prompt missing the Workspace facts:\n%s", sys)
			}
			names := toolSchemaNames(req.Tools)
			for _, want := range tc.wantTools {
				if !slices.Contains(names, want) {
					t.Errorf("child tools = %v, missing %q", names, want)
				}
			}
			for _, ban := range tc.banTools {
				if slices.Contains(names, ban) {
					t.Errorf("child tools = %v, must not include %q", names, ban)
				}
			}
		})
	}
}

// A plain spawn (no role) keeps the generic worker prompt and the base trio;
// no builtin role skill leaks into it.
func TestEffectSpawnWithoutRoleKeepsGenericWorker(t *testing.T) {
	p := spawnRoleTurn(t, "teamrole-effect-norole", "")
	req := childRequest(t, p)
	sys := systemOf(req)
	for _, marker := range []string{
		"You are running as a planning subagent",
		"You are running as a coding subagent",
		"You are running as a verification subagent",
		"You are running as a write-up subagent",
		"Run the project's test suite",
	} {
		if strings.Contains(sys, marker) {
			t.Errorf("plain worker inherited role skill text %q", marker)
		}
	}
	names := toolSchemaNames(req.Tools)
	for _, want := range []string{"read_file", "write_file", "bash"} {
		if !slices.Contains(names, want) {
			t.Errorf("plain worker tools = %v, missing %q", names, want)
		}
	}
}

// A project skill named after a role overrides the builtin for that role,
// including its allowlist.
func TestEffectSpawnRoleHonorsAProjectSkillOverride(t *testing.T) {
	override := "---\nname: plan\ndescription: custom plan\nrunAs: subagent\nallowed-tools: read_file, grep\nread-only: true\n---\nCUSTOM PLAN BODY\n"
	p, _ := runScriptedSkillTurnWith(t, "teamrole-effect-override", []scriptedCall{
		{"spawn_agents", `{"tasks":[{"title":"work","task":"plan it","role":"plan"}]}`},
	}, "delegate", map[string]string{"plan": override}, nil)
	req := childRequest(t, p)
	if !strings.Contains(systemOf(req), "CUSTOM PLAN BODY") {
		t.Fatalf("child system prompt did not use the project plan skill:\n%s", systemOf(req))
	}
	names := toolSchemaNames(req.Tools)
	if !slices.Contains(names, "read_file") || !slices.Contains(names, "grep") {
		t.Fatalf("override tools = %v, want read_file and grep", names)
	}
	for _, ban := range []string{"ls", "glob", "code_index", "bash", "write_file"} {
		if slices.Contains(names, ban) {
			t.Errorf("override tools = %v, must not include %q", names, ban)
		}
	}
}
