package team

import (
	"os"
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
)

func writeTeamFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesGlobalProjectAndBuiltins(t *testing.T) {
	home, root := testenv.TempDir(t), testenv.TempDir(t)
	writeTeamFile(t, filepath.Join(home, "teams"), "ops.json", `{
		"id":"ops",
		"roles":[{"id":"triage","profile":"diagnose","grant":"read"}]
	}`)
	writeTeamFile(t, filepath.Join(root, ".reasonix", "teams"), "ops.json", `{
		"id":"ops",
		"roles":[{"id":"triage","profile":"review","grant":"write","writes":"logs only"}]
	}`)
	writeTeamFile(t, filepath.Join(root, ".reasonix", "teams"), "bad.json", `{"id":"bad","roles":[{"id":"x","profile":""}]}`)
	writeTeamFile(t, filepath.Join(root, ".reasonix", "teams"), "notes.txt", `ignored`)

	reg, warnings := Load(Options{WorkspaceRoot: root, HomeDir: home})
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one for bad.json", warnings)
	}
	if _, ok := reg.LookupTemplate(DefaultTemplateID); !ok {
		t.Fatal("built-in default template was lost")
	}
	tmpl, ok := reg.LookupTemplate("ops")
	if !ok {
		t.Fatal("custom template ops was not loaded")
	}
	if len(tmpl.Roles) != 1 || tmpl.Roles[0].Profile != "review" {
		t.Fatalf("project template should shadow global: %+v", tmpl)
	}
	if got := reg.GrantFor("ops", "triage"); got != GrantWrite {
		t.Fatalf("grant = %q, want write", got)
	}
	if got, ok := reg.Resolve("ops", "triage"); !ok || got != "review" {
		t.Fatalf("Resolve(ops, triage) = %q,%v", got, ok)
	}
	ids := reg.RoleIDs()
	found := false
	for _, id := range ids {
		if id == "triage" {
			found = true
		}
	}
	if !found {
		t.Fatalf("RoleIDs = %v, want custom role triage", ids)
	}
	// Built-in default roles survive alongside the custom template.
	if got := reg.ProfileFor("default", "tester"); got != "test" {
		t.Fatalf("default role tester profile = %q", got)
	}
}

func TestLoadHandlesArrayAndEmptyDirectories(t *testing.T) {
	home, root := testenv.TempDir(t), testenv.TempDir(t)
	writeTeamFile(t, filepath.Join(home, "teams"), "pack.json", `[
		{"id":"pack-a","roles":[{"id":"r1","profile":"explore"}]},
		{"id":"pack-b","roles":[{"id":"r2","profile":"plan","grant":"read"}]}
	]`)
	reg, warnings := Load(Options{WorkspaceRoot: root, HomeDir: home})
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if _, ok := reg.LookupTemplate("pack-a"); !ok {
		t.Fatal("pack-a missing")
	}
	if _, ok := reg.LookupTemplate("pack-b"); !ok {
		t.Fatal("pack-b missing")
	}
}

func TestValidateRejectsMalformedTemplates(t *testing.T) {
	cases := map[string]Template{
		"no id":           {Roles: []Role{{ID: "a", Profile: "p"}}},
		"bad id":          {ID: "has space", Roles: []Role{{ID: "a", Profile: "p"}}},
		"no roles":        {ID: "t"},
		"no role profile": {ID: "t", Roles: []Role{{ID: "a"}}},
		"duplicate role":  {ID: "t", Roles: []Role{{ID: "a", Profile: "p"}, {ID: "a", Profile: "q"}}},
		"bad grant":       {ID: "t", Roles: []Role{{ID: "a", Profile: "p", Grant: "admin"}}},
	}
	for name, tmpl := range cases {
		if err := Validate(tmpl); err == nil {
			t.Errorf("%s: Validate accepted an invalid template", name)
		}
	}
	ok := Template{ID: "t", Roles: []Role{{ID: "a", Profile: "p"}}}
	if err := Validate(ok); err != nil {
		t.Fatalf("Validate(valid) = %v", err)
	}
}
