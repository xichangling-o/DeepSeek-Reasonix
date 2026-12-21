package boot

import (
	"context"
	"testing"

	"reasonix/internal/contract/event"
)

// TestBuildRegistersOrchestrationTools pins that the new model-facing surfaces
// (workflow, schedules, session orchestration, model listing, off-peak queue)
// reach the provider-visible tool contract through a real build.
func TestBuildRegistersOrchestrationTools(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	writeFile(t, dir, "reasonix.toml", `
default_model = "test-model"

[agent]
system_prompt = "BASE"

[environment]
enabled = false

[[providers]]
name = "test-model"
kind = "openai"
base_url = "https://example.invalid"
model = "x"
api_key_env = "REASONIX_TEST_KEY_UNSET"
`)
	approveWorkspace(t, dir)
	ctrl, err := Build(context.Background(), Options{Home: "", WorkspaceRoot: dir, Sink: event.Discard})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	defer ctrl.Close()
	// New tools stay deferred (hidden from the provider schema and reached
	// through use_capability), so the catalog — not the visible surface — is
	// what must carry them.
	names := map[string]bool{}
	for _, e := range ctrl.AllToolContractEntries() {
		names[e.Name] = true
	}
	for _, want := range []string{
		"workflow_run", "workflow_save", "workflow_list",
		"schedule_list", "schedule_create", "schedule_update", "schedule_delete", "schedule_pause", "schedule_resume",
		"session_list", "session_read", "session_create", "session_fork", "session_send",
		"session_wait", "session_interrupt", "session_rename", "session_archive", "session_pin",
		"list_projects", "list_models",
		"offpeak_submit", "offpeak_list", "offpeak_cancel",
	} {
		if !names[want] {
			t.Errorf("provider tool contract is missing %q", want)
		}
	}
}
