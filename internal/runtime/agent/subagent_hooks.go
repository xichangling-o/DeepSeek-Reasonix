package agent

// hooksSubagentCall reports whether a tool call dispatches delegated sub-agents
// for the SubagentStart/SubagentStop hook bracket. `task` stays for legacy
// aliases; spawn_agents and workflow_run are the current dispatch tools.
func hooksSubagentCall(name, args string) bool {
	switch name {
	case "task":
		return !isBackgroundTaskCall(args)
	case "spawn_agents", "workflow_run":
		return true
	default:
		return false
	}
}
