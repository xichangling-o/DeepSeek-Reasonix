package team

import (
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/ext/skill"
)

func TestRoleIDsCarryEveryRegisteredRole(t *testing.T) {
	ids := RoleIDs()
	want := []string{"analyze", "coder", "explore", "map", "plan", "refactor", "review", "tester", "verify", "write-up"}
	if len(ids) != len(want) {
		t.Fatalf("role ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("role ids = %v, want %v", ids, want)
		}
	}
}

func TestTemplateRegistryCarriesTenProfiles(t *testing.T) {
	// The design document fixes ten worker profiles (AGENT_EVOLUTION_V2 2.3.1)
	// and the registry is the kernel-side single source of truth, so this test
	// is the drift guard.
	tmpl, ok := LookupTemplate("default")
	if !ok {
		t.Fatal("default template missing")
	}
	if len(tmpl.Roles) != 10 {
		t.Fatalf("default template carries %d roles, want 10", len(tmpl.Roles))
	}
	seen := map[string]bool{}
	for _, r := range tmpl.Roles {
		if seen[r.Profile] {
			t.Fatalf("profile %q appears twice in the registry", r.Profile)
		}
		seen[r.Profile] = true
		if r.Profile == "" || r.ID == "" {
			t.Fatalf("role %+v has an empty id or profile", r)
		}
	}
	for _, want := range []string{"explore", "review", "test", "locate", "research", "plan", "write-up", "verify", "coder", "refactor"} {
		if !seen[want] {
			t.Fatalf("profile %q missing from the registry", want)
		}
	}
}

func TestResolveMapsRoleToProfile(t *testing.T) {
	if got, ok := Resolve("default", "review"); !ok || got != "review" {
		t.Fatalf("Resolve(review) = %q,%v, want review,true", got, ok)
	}
	// Semantic alignment: the role keeps its template-side name while its
	// profile resolves to the builtin skill it maps to.
	for role, want := range map[string]string{"tester": "test", "map": "locate", "analyze": "research"} {
		if got, ok := Resolve("default", role); !ok || got != want {
			t.Fatalf("Resolve(%s) = %q,%v, want %s,true", role, got, ok, want)
		}
	}
}

func TestTemplateProfilesResolveToBuiltinSkills(t *testing.T) {
	store := skill.New(skill.Options{HomeDir: testenv.TempDir(t)})
	for _, role := range defaultTemplate.Roles {
		sk, ok := store.Read(role.Profile)
		if !ok {
			t.Fatalf("role %q profile %q has no builtin skill", role.ID, role.Profile)
		}
		if sk.Scope != skill.ScopeBuiltin {
			t.Fatalf("role %q profile %q resolved to %q, want builtin", role.ID, role.Profile, sk.Scope)
		}
	}
	for _, role := range []string{"plan", "coder", "refactor", "write-up", "verify"} {
		sk, ok := store.Read(role)
		if !ok || sk.RunAs != skill.RunSubagent {
			t.Fatalf("role %q skill runAs = %q, want subagent", role, sk.RunAs)
		}
	}
}

func TestResolveFallsBackForUnknownTemplateOrRole(t *testing.T) {
	if _, ok := Resolve("nope", "review"); ok {
		t.Fatal("unknown template resolved a role")
	}
	if _, ok := Resolve("default", "cto"); ok {
		t.Fatal("role outside the template resolved")
	}
	if got := ProfileFor("default", "cto"); got != DefaultProfile {
		t.Fatalf("out-of-template role resolved to %q, want %q", got, DefaultProfile)
	}
	if got := ProfileFor("", ""); got != DefaultProfile {
		t.Fatalf("empty template and role resolved to %q, want %q", got, DefaultProfile)
	}
	if got := ProfileFor("nope", "review"); got != DefaultProfile {
		t.Fatalf("unknown template resolved to %q, want %q", got, DefaultProfile)
	}
}

func TestGrantFor(t *testing.T) {
	if got := GrantFor("default", "coder"); got != GrantWrite {
		t.Fatalf("coder grant = %q, want write", got)
	}
	if got := GrantFor("default", "review"); got != GrantRead {
		t.Fatalf("review grant = %q, want read", got)
	}
	if got := GrantFor("default", "cto"); got != GrantRead {
		t.Fatalf("unregistered role grant = %q, want read", got)
	}
}
