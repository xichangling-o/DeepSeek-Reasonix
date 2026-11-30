package serve

import (
	"net/http"
	"net/http/pprof"
	"os"
)

// registerDebugRoutes mounts Go's pprof handlers when the process was started
// with REASONIX_DEBUG_PPROF=1. Off by default: the profiles expose internals,
// and this server runs on loopback for a desktop user, not an operator.
func (s *Server) registerDebugRoutes(mux *http.ServeMux) {
	if os.Getenv("REASONIX_DEBUG_PPROF") != "1" {
		return
	}
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
}
