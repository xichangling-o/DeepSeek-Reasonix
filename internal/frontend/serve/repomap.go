package serve

import (
	"net/http"

	"reasonix/internal/state/repomap"
)

// The repository-map routes (WS3 Phase B): read the cached map, rebuild it,
// and answer an impact query. The map is a read-side projection; building it
// writes only its cache.

func (s *Server) registerRepomapRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /repomap", s.repomapGet)
	mux.HandleFunc("POST /repomap/refresh", s.repomapRefresh)
	mux.HandleFunc("GET /repomap/impact", s.repomapImpact)
}

func (s *Server) repomapGet(w http.ResponseWriter, r *http.Request) {
	root := s.ctl().WorkspaceRoot()
	if m, ok := repomap.LoadCache(root); ok {
		writeJSON(w, m)
		return
	}
	m, err := repomap.Build(root, repomap.Options{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = repomap.SaveCache(root, m)
	writeJSON(w, m)
}

func (s *Server) repomapRefresh(w http.ResponseWriter, r *http.Request) {
	root := s.ctl().WorkspaceRoot()
	m, err := repomap.Build(root, repomap.Options{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := repomap.SaveCache(root, m); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, m)
}

func (s *Server) repomapImpact(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		missingField(w, "path")
		return
	}
	root := s.ctl().WorkspaceRoot()
	m, ok := repomap.LoadCache(root)
	if !ok {
		built, err := repomap.Build(root, repomap.Options{})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		m = built
		_ = repomap.SaveCache(root, m)
	}
	writeJSON(w, repomap.QueryImpact(m, path))
}
