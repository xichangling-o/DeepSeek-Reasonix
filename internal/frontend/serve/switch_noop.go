package serve

import (
	"strings"

	"reasonix/internal/assembly/boot"
	"reasonix/internal/contract/config"
	"reasonix/internal/session/control"
)

func runtimeTargetForModel(cur control.SessionAPI, ref string) (control.RuntimeSelection, bool) {
	cfg, err := runtimeConfig(cur)
	if err != nil {
		return control.RuntimeSelection{}, false
	}
	entry, ok := cfg.ResolveModel(strings.TrimSpace(ref))
	if !ok {
		return control.RuntimeSelection{}, false
	}
	identity := boot.ResolveProviderBuildIdentity(entry, cfg.NetworkProxySpec(), nil)
	return control.RuntimeSelection{
		ModelRef:            entry.Name + "/" + entry.Model,
		Effort:              identity.Effort,
		ProviderFingerprint: identity.Fingerprint,
	}, identity.Fingerprint != ""
}

func runtimeConfig(cur control.SessionAPI) (*config.Config, error) {
	root := ""
	if cur != nil {
		root = strings.TrimSpace(cur.WorkspaceRoot())
	}
	return config.LoadForRootReadOnly(root)
}

func runtimeSelectionMatches(cur control.SessionAPI, target control.RuntimeSelection) bool {
	matcher, ok := cur.(control.RuntimeSelectionMatcher)
	return ok && matcher.MatchesRuntimeSelection(target)
}
