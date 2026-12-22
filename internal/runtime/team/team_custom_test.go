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

func TestSaveProjectTemplateRoundTripsCustomRolesAndDisabledFlags(t *testing.T) {
	root := testenv.TempDir(t)
	tmpl := Template{ID: DefaultTemplateID, Roles: []Role{
		{ID: "explore", Profile: "explore", Grant: GrantRead},
		{ID: "audit", Name: "安全审计", Description: "security checks", Profile: "security-review", Grant: GrantRead, Disabled: true},
	}}
	saved, err := SaveProjectTemplate(root, tmpl)
	if err != nil {
		t.Fatalf("SaveProjectTemplate: %v", err)
	}
	if len(saved.Roles) != 2 || saved.Roles[1].Name != "安全审计" {
		t.Fatalf("saved = %+v", saved)
	}
	path := filepath.Join(root, ".reasonix", "teams", "default.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("project template missing: %v", err)
	}
	reg, warnings := Load(Options{WorkspaceRoot: root, HomeDir: testenv.TempDir(t)})
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	loaded, ok := reg.LookupTemplate(DefaultTemplateID)
	if !ok || len(loaded.Roles) != 2 {
		t.Fatalf("loaded = %+v, %v", loaded, ok)
	}
	role, ok := loaded.LookupRole("audit")
	if !ok || role.Name != "安全审计" || !role.Disabled || role.Profile != "security-review" {
		t.Fatalf("custom role = %+v, %v", role, ok)
	}
	enabled := loaded.EnabledRoles()
	if len(enabled) != 1 || enabled[0].ID != "explore" {
		t.Fatalf("enabled roles = %+v, want only explore", enabled)
	}
}

func TestSaveProjectTemplateRefusesMissingWorkspaceAndInvalidTemplate(t *testing.T) {
	if _, err := SaveProjectTemplate("", Template{ID: "t", Roles: []Role{{ID: "a", Profile: "p"}}}); err == nil {
		t.Fatal("missing workspace root was accepted")
	}
	if _, err := SaveProjectTemplate(testenv.TempDir(t), Template{ID: "t"}); err == nil {
		t.Fatal("template without roles was accepted")
	}
}

func TestRegistryUpsertHotUpdatesLookups(t *testing.T) {
	reg := NewRegistry()
	if _, ok := reg.LookupTemplate("ops"); ok {
		t.Fatal("fresh registry unexpectedly has ops")
	}
	updated, err := reg.UpsertTemplate(Template{ID: "ops", Roles: []Role{{ID: "triage", Name: "Triage", Profile: "diagnose", Grant: GrantRead}}})
	if err != nil {
		t.Fatalf("UpsertTemplate: %v", err)
	}
	if updated.Roles[0].Grant != GrantRead || updated.Roles[0].Name != "Triage" {
		t.Fatalf("normalized template = %+v", updated)
	}
	got, ok := reg.LookupTemplate("ops")
	if !ok || len(got.Roles) != 1 || got.Roles[0].Profile != "diagnose" {
		t.Fatalf("LookupTemplate after upsert = %+v, %v", got, ok)
	}
	if _, err := reg.UpsertTemplate(Template{ID: "bad"}); err == nil {
		t.Fatal("invalid template was accepted by UpsertTemplate")
	}
}

func TestProfilesListCoversCustomRoleChoices(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Profiles() {
		if p.ID == "" || seen[p.ID] {
			t.Fatalf("profile option invalid or duplicated: %+v", p)
		}
		seen[p.ID] = true
	}
	for _, want := range []string{"explore", "review", "test", "locate", "research", "plan", "write-up", "verify", "coder", "refactor", "diagnose", "security-review", DefaultProfile} {
		if !seen[want] {
			t.Fatalf("Profiles() missing %q", want)
		}
	}
}
