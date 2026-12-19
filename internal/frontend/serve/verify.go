package serve

import (
	"encoding/json"
	"net/http"
	"strings"

	"reasonix/internal/state/instruction"
	"reasonix/internal/state/verify"
)

// The verification routes (WS2 Phase B): what the plan would run, and what a
// declared section carries. Both are reads; running checks happens through
// the session's own tools under the session's own approvals.

func (s *Server) registerVerifyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /verify/plan", s.verifyPlan)
	mux.HandleFunc("POST /verify/declared", s.verifyDeclared)
}

func (s *Server) verifyPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Workspace string            `json:"workspace,omitempty"`
		Declared  []declaredDocBody `json:"declared,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	root := body.Workspace
	if strings.TrimSpace(root) == "" {
		root = s.ctl().WorkspaceRoot()
	}
	plan, err := verify.Detect(r.Context(), root)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	plan = verify.Merge(plan, declaredChecks(body.Declared))
	writeJSON(w, plan)
}

// declaredDocBody is one project document's declared section, as a caller
// that has already read the files hands it over.
type declaredDocBody struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func declaredChecks(docs []declaredDocBody) []instruction.VerifyCheck {
	var out []instruction.Document
	for _, d := range docs {
		out = append(out, instruction.Document{Path: d.Path, Body: d.Content})
	}
	return instruction.ExtractHostChecks(out)
}

func (s *Server) verifyDeclared(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Docs []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"docs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	var docs []instruction.Document
	for _, d := range body.Docs {
		docs = append(docs, instruction.Document{Path: d.Path, Body: d.Content})
	}
	checks := instruction.ExtractHostChecks(docs)
	writeJSON(w, map[string]any{"checks": checks})
}
