package delegation

import (
	"slices"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
)

func TestProfileForSkipsDefaultWorkerAndNeedsLookup(t *testing.T) {
	calls := 0
	lookup := func(name string) (ProfileDefinition, bool) {
		calls++
		return ProfileDefinition{Name: name, Body: "body " + name}, name == "plan"
	}
	r := NewRunner(RunnerOptions{ProfileLookup: lookup})
	for _, spec := range []RunSpec{{}, {Profile: "worker"}, {Profile: " worker "}} {
		if _, ok := r.profileFor(spec); ok {
			t.Fatalf("profileFor(%+v) loaded a skill for the default worker", spec)
		}
	}
	if calls != 0 {
		t.Fatalf("lookup called %d times for default/empty profiles, want 0", calls)
	}
	got, ok := r.profileFor(RunSpec{Profile: "plan"})
	if !ok || got.Name != "plan" {
		t.Fatalf("profileFor(plan) = %+v,%v, want plan,true", got, ok)
	}
	if _, ok := NewRunner(RunnerOptions{}).profileFor(RunSpec{Profile: "plan"}); ok {
		t.Fatal("a nil ProfileLookup resolved a profile")
	}
}

func TestNarrowProfileToolsNarrowsToTheSkillScope(t *testing.T) {
	allowed := []string{"read_file", "ls", "grep"}
	if got := narrowProfileTools(allowed, nil); !slices.Equal(got, allowed) {
		t.Fatalf("narrowing(missing) = %v, want %v", got, allowed)
	}
	if got := narrowProfileTools(allowed, []string{"read_file", "write_file"}); !slices.Equal(got, []string{"read_file"}) {
		t.Fatalf("narrowing(read_file, write_file) = %v, want [read_file]", got)
	}
	if got := narrowProfileTools(allowed, []string{"write_file"}); len(got) != 0 {
		t.Fatalf("narrowing(outside scope) = %v, want empty", got)
	}
}

func TestProfilePromptAppendsWorkspaceFacts(t *testing.T) {
	got := profilePrompt("BODY", testenv.TempDir(t))
	if !strings.HasPrefix(got, "BODY") {
		t.Fatalf("prompt = %q, want body first", got)
	}
	if !strings.Contains(got, "## Workspace") || !strings.Contains(got, "Version control:") {
		t.Fatalf("prompt missing workspace facts: %q", got)
	}
}
