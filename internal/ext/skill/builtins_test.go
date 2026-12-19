package skill

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"reasonix/internal/contract/tool"
)

type builtinTestTool struct {
	name     string
	readOnly bool
}

func (t builtinTestTool) Name() string        { return t.name }
func (t builtinTestTool) Description() string { return t.name }
func (t builtinTestTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object"}`)
}
func (t builtinTestTool) Execute(context.Context, json.RawMessage) (string, error) {
	return "", nil
}
func (t builtinTestTool) ReadOnly() bool { return t.readOnly }

// TestBuiltinReviewSkillsDeclareReadOnly pins the tool-boundary contract behind
// the review/security-review "Read-only" promise: runners select the read-only
// subagent registry from this flag, so losing it silently re-opens writer bash.
func TestBuiltinReviewSkillsDeclareReadOnly(t *testing.T) {
	want := map[string]bool{
		"explore":         false,
		"research":        false,
		"review":          true,
		"security-review": true,
	}
	for _, sk := range builtinSkills() {
		expected, tracked := want[sk.Name]
		if !tracked {
			continue
		}
		if sk.ReadOnly != expected {
			t.Errorf("builtin %q ReadOnly = %v, want %v", sk.Name, sk.ReadOnly, expected)
		}
	}
}

func TestCodeGraphReadToolsRequireKnownNameAndReadOnly(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(builtinTestTool{name: "mcp__codegraph__symbols", readOnly: true})
	reg.Add(builtinTestTool{name: "codegraph_search", readOnly: true})
	reg.Add(builtinTestTool{name: "mcp__codegraph__write_index", readOnly: false})
	reg.Add(builtinTestTool{name: "mcp__other__codegraph_search", readOnly: true})

	got := CodeGraphReadTools(reg)
	want := []string{"codegraph_search", "mcp__codegraph__symbols"}
	if len(got) != len(want) {
		t.Fatalf("CodeGraphReadTools = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("CodeGraphReadTools = %v, want %v", got, want)
		}
	}
}

func TestBuiltinSkillsIncludeCodeGraphHintAndToolsWhenDiscovered(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Add(builtinTestTool{name: "mcp__codegraph__symbols", readOnly: true})

	var explore Skill
	for _, sk := range builtinSkills() {
		if sk.Name == "explore" {
			explore = sk
			break
		}
	}
	if explore.Name == "" {
		t.Fatal("explore skill not found")
	}
	if strings.Contains(explore.Body, "Optional installed code graph MCP tools") {
		t.Fatalf("base explore body should not include session-specific codegraph hint:\n%s", explore.Body)
	}
	for _, name := range explore.AllowedTools {
		if name == "mcp__codegraph__symbols" {
			t.Fatalf("base explore allowed tools = %v, should not include session-specific codegraph tool", explore.AllowedTools)
		}
	}

	explore = WithCodeGraphTools(explore, CodeGraphReadTools(reg))
	if !strings.Contains(explore.Body, "Optional installed code graph MCP tools") {
		t.Fatalf("explore body missing optional codegraph hint:\n%s", explore.Body)
	}
	for _, want := range []string{
		"use LSP for language semantics",
		"use code graph tools first for call graph, impact analysis, and architecture relationships",
		"use code_index only as the built-in outline/definition-candidate fallback",
	} {
		if !strings.Contains(explore.Body, want) {
			t.Fatalf("explore body missing priority hint %q:\n%s", want, explore.Body)
		}
	}
	found := slices.Contains(explore.AllowedTools, "mcp__codegraph__symbols")
	if !found {
		t.Fatalf("explore allowed tools = %v, want codegraph tool", explore.AllowedTools)
	}
}

func TestWithCodeGraphToolsOnlyTouchesCodeReadingBuiltins(t *testing.T) {
	initSkill := Skill{Name: "init", Scope: ScopeBuiltin, Body: "body", AllowedTools: []string{"read_file"}}
	got := WithCodeGraphTools(initSkill, []string{"mcp__codegraph__symbols"})
	if strings.Contains(got.Body, "Optional installed code graph MCP tools") {
		t.Fatalf("init skill should not receive codegraph hint:\n%s", got.Body)
	}
	if len(got.AllowedTools) != 1 || got.AllowedTools[0] != "read_file" {
		t.Fatalf("init allowed tools = %v, want unchanged", got.AllowedTools)
	}
}

func TestWithCodeGraphToolsSkipsUserSkillOverrides(t *testing.T) {
	sk := Skill{Name: "explore", Scope: ScopeProject, Body: "user body", AllowedTools: []string{"read_file"}}
	got := WithCodeGraphTools(sk, []string{"mcp__codegraph__symbols"})
	if strings.Contains(got.Body, "Optional installed code graph MCP tools") {
		t.Fatalf("project skill override should not receive codegraph hint:\n%s", got.Body)
	}
	if len(got.AllowedTools) != 1 || got.AllowedTools[0] != "read_file" {
		t.Fatalf("project skill override allowed tools = %v, want unchanged", got.AllowedTools)
	}
}

func TestWithCodeGraphToolsIsIdempotent(t *testing.T) {
	sk := Skill{Name: "explore", Scope: ScopeBuiltin, Body: "body", AllowedTools: []string{"read_file"}}
	sk = WithCodeGraphTools(sk, []string{"mcp__codegraph__symbols"})
	sk = WithCodeGraphTools(sk, []string{"mcp__codegraph__symbols"})
	if got := strings.Count(sk.Body, optionalCodeGraphHint); got != 1 {
		t.Fatalf("codegraph hint count = %d, want 1; body:\n%s", got, sk.Body)
	}
	count := 0
	for _, name := range sk.AllowedTools {
		if name == "mcp__codegraph__symbols" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("codegraph tool count = %d, want 1; allowed=%v", count, sk.AllowedTools)
	}
}

// The bodies name a version control only through the Workspace fact the host
// supplies. An unconditional `git status` here is the review telling a
// Perforce or jj workspace to run a command that cannot work there.
func TestReviewBodiesDeferDiscoveryToTheWorkspaceFact(t *testing.T) {
	for name, body := range map[string]string{
		"review":          builtinReviewBody,
		"security-review": builtinSecurityReviewBody,
	} {
		if !strings.Contains(body, "Workspace section") {
			t.Errorf("%s body does not defer to the Workspace fact", name)
		}
		if !strings.Contains(body, `Under "none"`) {
			t.Errorf("%s body has no answer for a workspace with no version control", name)
		}
	}
}

// TestBuiltinRoleSkillsDeclareToolBoundaries pins the contract for the team
// role skills: plan/write-up run against the read-only registry; coder and
// refactor get the write trio; verify can run test commands but never gets a
// writer tool.
func TestBuiltinRoleSkillsDeclareToolBoundaries(t *testing.T) {
	byName := map[string]Skill{}
	for _, sk := range builtinSkills() {
		byName[sk.Name] = sk
	}
	type contract struct {
		readOnly bool
		runAs    RunAs
		has      []string
		hasNot   []string
	}
	cases := map[string]contract{
		"plan":     {readOnly: true, runAs: RunSubagent, has: []string{"read_file", "grep", "code_index"}, hasNot: []string{"bash", "write_file", "edit_file"}},
		"coder":    {readOnly: false, runAs: RunSubagent, has: []string{"read_file", "write_file", "bash"}},
		"refactor": {readOnly: false, runAs: RunSubagent, has: []string{"read_file", "write_file", "bash"}},
		"write-up": {readOnly: true, runAs: RunSubagent, has: []string{"read_file", "grep", "bash"}, hasNot: []string{"write_file", "edit_file"}},
		"verify":   {readOnly: false, runAs: RunSubagent, has: []string{"read_file", "bash"}, hasNot: []string{"write_file", "edit_file", "multi_edit"}},
	}
	for name, want := range cases {
		sk, ok := byName[name]
		if !ok {
			t.Fatalf("builtin %q missing", name)
		}
		if sk.Description == "" || sk.Body == "" {
			t.Errorf("%s has an empty description or body", name)
		}
		if sk.Scope != ScopeBuiltin || sk.RunAs != want.runAs {
			t.Errorf("%s scope/runAs = %q/%q, want builtin/subagent", name, sk.Scope, sk.RunAs)
		}
		if sk.ReadOnly != want.readOnly {
			t.Errorf("%s ReadOnly = %v, want %v", name, sk.ReadOnly, want.readOnly)
		}
		for _, tool := range want.has {
			if !slices.Contains(sk.AllowedTools, tool) {
				t.Errorf("%s AllowedTools = %v, missing %q", name, sk.AllowedTools, tool)
			}
		}
		for _, tool := range want.hasNot {
			if slices.Contains(sk.AllowedTools, tool) {
				t.Errorf("%s AllowedTools = %v, must not include %q", name, sk.AllowedTools, tool)
			}
		}
	}
}

func TestVerifyBodyMirrorsHostChecklistDetection(t *testing.T) {
	for _, want := range []string{
		"go test ./...",
		"package.json",
		"tsconfig.json",
		"tsc --noEmit",
		"pyproject.toml",
		"pytest",
		"Cargo.toml",
		"cargo test",
		"declared checklist",
	} {
		if !strings.Contains(builtinVerifyBody, want) {
			t.Errorf("verify body missing %q", want)
		}
	}
}
