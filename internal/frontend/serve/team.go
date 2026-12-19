package serve

import (
	"encoding/json"
	"net/http"
	"strings"

	"reasonix/internal/session/control"
	"reasonix/internal/state/teamboard"
)

// The Team workbench routes (WS1 Phase B): start a run, retry a failed task,
// and read the board. They style themselves on /goal — small bodies, kernel
// verbs, no new permission model.

func (s *Server) registerTeamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /team/run", s.teamRun)
	mux.HandleFunc("POST /team/retry", s.teamRetry)
	mux.HandleFunc("GET /team/report", s.teamBoard)
	mux.HandleFunc("POST /team/fold", s.teamFold)
}

func (s *Server) teamRun(w http.ResponseWriter, r *http.Request) {
	var spec control.TeamRunSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		badBody(w)
		return
	}
	if strings.TrimSpace(spec.TemplateID) == "" {
		missingField(w, "templateId")
		return
	}
	if err := s.ctl().StartTeamRun(r.Context(), spec); err != nil {
		if err == control.ErrTeamTemplateUnknown {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamRetry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TaskID == "" {
		missingField(w, "taskId")
		return
	}
	if err := s.ctl().RetryTeamTask(r.Context(), body.TaskID); err != nil {
		if err == control.ErrTeamNotBound {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamBoard(w http.ResponseWriter, r *http.Request) {
	board := s.ctl().TeamBoard()
	if board.Schema == 0 {
		board.Schema = teamboard.Schema
	}
	writeJSON(w, board)
}

func (s *Server) teamFold(w http.ResponseWriter, r *http.Request) {
	s.ctl().FoldBoardToGraph()
	s.teamBoard(w, r)
}
