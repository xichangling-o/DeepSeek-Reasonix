package boot

import (
	"slices"

	"reasonix/internal/contract/config"
)

// toolEnabled reports whether a constructed tool may be registered under the
// user's [tools] enabled allow-list. An empty list enables every tool.
func toolEnabled(cfg *config.Config, name string) bool {
	return cfg == nil || len(cfg.Tools.Enabled) == 0 || slices.Contains(cfg.Tools.Enabled, name)
}
