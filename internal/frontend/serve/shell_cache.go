package serve

import (
	"reasonix/internal/contract/config"
	"reasonix/internal/safety/sandbox"
)

// resolvedShellCache is one root's discovered interpreter, keyed by the
// signature of the config files discovery reads its settings from.
type resolvedShellCache struct {
	sig   string
	shell sandbox.Shell
}

// rootShell answers with the interpreter discovered for this root earlier, when
// the config files its discovery reads have not moved since. Discovery proves
// candidates by launching them, a cost every session open in the same root
// would otherwise pay again.
func (h *Hub) rootShell(root string) *sandbox.Shell {
	sig := pathsSignature(config.UserConfigPath(), config.ProjectConfigPath(root))
	if entry, ok := h.shells.Load(root); ok {
		if e := entry.(resolvedShellCache); e.sig == sig {
			return &e.shell
		}
	}
	return nil
}

// rememberShell keeps what discovery settled for a root, keyed by the config
// signature at store time.
func (h *Hub) rememberShell(root string, shell sandbox.Shell) {
	h.shells.Store(root, resolvedShellCache{
		sig:   pathsSignature(config.UserConfigPath(), config.ProjectConfigPath(root)),
		shell: shell,
	})
}
