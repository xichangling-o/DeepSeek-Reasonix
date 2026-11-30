package serve

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"reasonix/internal/contract/config"
	"reasonix/internal/ext/pluginpkg"
	"reasonix/internal/session/control"
)

// The MCP listing's rebuild walks config, activation decisions and per-server
// sidecars on disk — work that competes with a running turn's own writes and
// shows up as seconds-long reads. A signature of everything the view derives
// from gates a cached copy instead; a stale copy is answered at once and
// rebuilt in the background, so the read never waits on the disk walk.
const mcpCacheStaleAge = 15 * time.Second

type mcpListCache struct {
	mu         sync.Mutex
	sig        string
	built      bool
	refreshing bool
	servers    []mcpEntry
	scope      control.CapabilityScope
	at         time.Time
}

// mcpSignature folds everything the listing derives from into one change
// signal: the user config, the project config, the activation store and the
// installed plugin packages on disk, plus the live host state in memory. A
// surface-ready event moves only the host side, a settings edit only the file
// side — either way the signature moves and the view rebuilds.
func (s *Server) mcpSignature() string {
	home := config.RootDir(config.RootHome)
	sig := pathsSignature(config.UserConfigPath(), config.ProjectConfigPath(s.ctl().WorkspaceRoot()),
		config.DefaultActivationStore().Path(), pluginpkg.PluginsDir(home), home+"/plugin-packages.json")
	ctl := s.ctl()
	var b strings.Builder
	if host := ctl.Host(); host != nil {
		for _, srv := range host.Servers() {
			fmt.Fprintf(&b, "s:%s:%d:%d;", srv.Name, srv.Tools, len(srv.ToolList))
		}
		for _, name := range host.ConnectingServers() {
			b.WriteString("c:" + name + ";")
		}
		for _, f := range host.Failures() {
			fmt.Fprintf(&b, "f:%s:%s;", f.Name, f.Error)
		}
	}
	return sig + b.String()
}
