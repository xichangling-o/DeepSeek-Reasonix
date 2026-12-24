package config

import "time"

// ToolTimeout is the generic cap on one tool execution; 0 disables it.
// Bash and direct MCP tools keep their own timeouts.
func (c *Config) ToolTimeout() time.Duration {
	if c == nil || c.Agent.ToolTimeoutSeconds <= 0 {
		return 0
	}
	return time.Duration(c.Agent.ToolTimeoutSeconds) * time.Second
}
