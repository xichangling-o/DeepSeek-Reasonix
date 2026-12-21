package boot

import (
	"reasonix/internal/contract/config"
	"reasonix/internal/contract/tool"
	"reasonix/internal/tools/schedtools"
)

// addScheduleTools registers the model-facing schedule surface (honouring the
// [tools] enabled allow-list) and returns the link the controller binds.
func addScheduleTools(reg *tool.Registry, cfg *config.Config) *tool.ScheduleLink {
	link := &tool.ScheduleLink{}
	for _, tl := range []tool.Tool{
		schedtools.NewListTool(link),
		schedtools.NewCreateTool(link),
		schedtools.NewUpdateTool(link),
		schedtools.NewDeleteTool(link),
		schedtools.NewPauseTool(link),
		schedtools.NewResumeTool(link),
	} {
		if toolEnabled(cfg, tl.Name()) {
			reg.Add(tl)
		}
	}
	return link
}
