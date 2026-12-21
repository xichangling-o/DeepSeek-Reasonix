package boot

import (
	"reasonix/internal/contract/config"
	"reasonix/internal/contract/tool"
	"reasonix/internal/runtime/delegation"
	"reasonix/internal/runtime/workflow"
)

func addDelegationTools(reg *tool.Registry, runner *delegation.Runner, store *delegation.SubagentStore, root, home string, cfg *config.Config) {
	reg.Add(delegation.NewSpawner(runner))
	reg.Add(delegation.NewSubagentResultTool(store, root))
	for _, tl := range []tool.Tool{
		workflow.NewRunTool(runner, root, home),
		workflow.NewSaveTool(root, home),
		workflow.NewListTool(root, home),
	} {
		if toolEnabled(cfg, tl.Name()) {
			reg.Add(tl)
		}
	}
}
