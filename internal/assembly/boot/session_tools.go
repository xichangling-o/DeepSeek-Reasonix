package boot

import (
	"reasonix/internal/contract/config"
	"reasonix/internal/contract/tool"
	"reasonix/internal/tools/sessionctl"
)

// addSessionTools registers the model-facing session orchestration surface
// (honouring the [tools] enabled allow-list) and returns the link the
// controller binds to its session host.
func addSessionTools(reg *tool.Registry, cfg *config.Config) *tool.SessionLink {
	link := &tool.SessionLink{}
	for _, tl := range []tool.Tool{
		sessionctl.NewListProjectsTool(link),
		sessionctl.NewListTool(link),
		sessionctl.NewReadTool(link),
		sessionctl.NewCreateTool(link),
		sessionctl.NewForkTool(link),
		sessionctl.NewSendTool(link),
		sessionctl.NewWaitTool(link),
		sessionctl.NewInterruptTool(link),
		sessionctl.NewRenameTool(link),
		sessionctl.NewArchiveTool(link),
		sessionctl.NewPinTool(link),
	} {
		if toolEnabled(cfg, tl.Name()) {
			reg.Add(tl)
		}
	}
	return link
}
