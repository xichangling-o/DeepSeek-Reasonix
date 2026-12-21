package boot

import (
	"reasonix/internal/contract/config"
	"reasonix/internal/contract/tool"
	"reasonix/internal/tools/offpeak"
)

// addOffPeakTools registers the model-facing idle-time queue surface
// (honouring the [tools] enabled allow-list) and returns the link the
// controller binds to its local queue store.
func addOffPeakTools(reg *tool.Registry, cfg *config.Config) *tool.OffPeakLink {
	link := &tool.OffPeakLink{}
	for _, tl := range []tool.Tool{
		offpeak.NewSubmitTool(link),
		offpeak.NewListTool(link),
		offpeak.NewCancelTool(link),
	} {
		if toolEnabled(cfg, tl.Name()) {
			reg.Add(tl)
		}
	}
	return link
}
