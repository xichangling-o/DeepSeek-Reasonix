package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSubagentTimeoutSettingsAreUserOwned(t *testing.T) {
	def := Default()
	if def.Agent.SubagentTimeoutSeconds != 0 || def.Agent.SubagentStallSeconds != 0 || def.ToolTimeout() != 0 {
		t.Fatalf("defaults = %d/%d/%v, want all disabled", def.Agent.SubagentTimeoutSeconds, def.Agent.SubagentStallSeconds, def.ToolTimeout())
	}
	cfg, _ := loadScoped(t, "[agent]\nsubagent_timeout_seconds = 1800\nsubagent_stall_seconds = 300\ntool_timeout_seconds = 90\n", "")
	if cfg.Agent.SubagentTimeoutSeconds != 1800 || cfg.Agent.SubagentStallSeconds != 300 || cfg.ToolTimeout() != 90*time.Second {
		t.Fatalf("loaded = %d/%d/%v, want 1800/300/90s", cfg.Agent.SubagentTimeoutSeconds, cfg.Agent.SubagentStallSeconds, cfg.ToolTimeout())
	}
	out := RenderTOMLForScope(cfg, RenderScopeUser)
	if !strings.Contains(out, "subagent_timeout_seconds = 1800") || !strings.Contains(out, "subagent_stall_seconds = 300") || !strings.Contains(out, "tool_timeout_seconds = 90") {
		t.Fatalf("rendered user config lost the timeout settings:\n%s", out)
	}

	projected, _ := loadScoped(t, "[agent]\nsubagent_timeout_seconds = 60\n", "[agent]\nsubagent_timeout_seconds = 5\nsubagent_stall_seconds = 5\ntool_timeout_seconds = 5\n")
	if projected.Agent.SubagentTimeoutSeconds != 60 || projected.Agent.SubagentStallSeconds != 0 || projected.ToolTimeout() != 0 {
		t.Fatalf("project file moved the user's limits to %d/%d/%v", projected.Agent.SubagentTimeoutSeconds, projected.Agent.SubagentStallSeconds, projected.ToolTimeout())
	}
	ignored := ignoredKeys(projected)
	for _, key := range []string{"agent.subagent_timeout_seconds", "agent.subagent_stall_seconds", "agent.tool_timeout_seconds"} {
		if !slices.Contains(ignored, key) {
			t.Fatalf("ignored = %v, want %s reported", ignored, key)
		}
	}
}
