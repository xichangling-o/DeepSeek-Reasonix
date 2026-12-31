package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"reasonix/internal/runtime/team"
	"reasonix/internal/session/control"
	"reasonix/internal/state/teamboard"
)

// The Team workbench routes (WS1 Phase B): start a run, retry a failed task,
// read and save templates, and read the board. They style themselves on /goal
// — small bodies, kernel verbs, no new permission model.

func (s *Server) registerTeamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /team/run", s.teamRun)
	mux.HandleFunc("POST /team/retry", s.teamRetry)
	mux.HandleFunc("POST /team/steer", s.teamSteer)
	mux.HandleFunc("POST /team/stop", s.teamStop)
	mux.HandleFunc("GET /team/report", s.teamBoard)
	mux.HandleFunc("GET /team/templates", s.teamTemplates)
	mux.HandleFunc("PUT /team/templates/{id}", s.teamSaveTemplate)
	mux.HandleFunc("POST /team/fold", s.teamFold)
}

// teamTemplates lists the built-in default template plus the user's and
// project's custom templates, plus the capability templates a custom role can
// align to.
func (s *Server) teamTemplates(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"templates": s.ctl().TeamTemplates(),
		"profiles":  s.ctl().TeamProfiles(),
	})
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
		if !teamRefusal(w, err) {
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamSaveTemplate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var tmpl team.Template
	if err := json.NewDecoder(r.Body).Decode(&tmpl); err != nil {
		badBody(w)
		return
	}
	if strings.TrimSpace(tmpl.ID) == "" {
		tmpl.ID = id
	}
	if tmpl.ID != id {
		refuse(w, http.StatusBadRequest, "team.template_invalid", "template id must match the path", map[string]any{"id": id})
		return
	}
	saved, err := s.ctl().SaveTeamTemplate(r.Context(), tmpl)
	if err != nil {
		if !teamRefusal(w, err) {
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	writeJSON(w, saved)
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
		if !teamRefusal(w, err) {
			writeErr(w, http.StatusBadRequest, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamSteer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TaskID string `json:"taskId"`
		Text   string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	if strings.TrimSpace(body.TaskID) == "" {
		missingField(w, "taskId")
		return
	}
	if err := s.ctl().SteerTeamTask(body.TaskID, body.Text); err != nil {
		if !teamRefusal(w, err) {
			writeErr(w, http.StatusBadRequest, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamStop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.TaskID) == "" {
		missingField(w, "taskId")
		return
	}
	if err := s.ctl().StopTeamTask(body.TaskID); err != nil {
		if !teamRefusal(w, err) {
			writeErr(w, http.StatusBadRequest, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamRefusal maps the controller's team sentinels to dotted refusal codes.
func teamRefusal(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, control.ErrTeamTemplateUnknown):
		refuse(w, http.StatusBadRequest, "team.template_unknown", err.Error(), nil)
	case errors.Is(err, control.ErrTeamRoleUnknown):
		role := strings.TrimPrefix(err.Error(), control.ErrTeamRoleUnknown.Error()+": ")
		refuse(w, http.StatusBadRequest, "team.role_unknown", err.Error(), map[string]any{"role": role})
	case errors.Is(err, control.ErrTeamNoRoles):
		refuse(w, http.StatusBadRequest, "team.no_roles", err.Error(), nil)
	case errors.Is(err, control.ErrTeamRunActive):
		refuse(w, http.StatusConflict, "team.run_active", err.Error(), nil)
	case errors.Is(err, control.ErrTeamTemplateInvalid):
		refuse(w, http.StatusBadRequest, "team.template_invalid", err.Error(), nil)
	case errors.Is(err, control.ErrTeamWorkspaceMissing):
		refuse(w, http.StatusBadRequest, "team.workspace_missing", err.Error(), nil)
	case errors.Is(err, control.ErrTeamNotBound):
		refuse(w, http.StatusConflict, "team.not_bound", err.Error(), nil)
	case errors.Is(err, control.ErrTeamTaskUnknown):
		refuse(w, http.StatusBadRequest, "team.task_unknown", err.Error(), nil)
	case errors.Is(err, control.ErrTeamTaskNotFailed):
		refuse(w, http.StatusBadRequest, "team.task_not_failed", err.Error(), nil)
	case errors.Is(err, control.ErrTeamTaskNotRunning):
		refuse(w, http.StatusConflict, "team.task_not_running", err.Error(), nil)
	case errors.Is(err, control.ErrTeamSteerEmpty):
		refuse(w, http.StatusBadRequest, "team.steer_empty", err.Error(), nil)
	case errors.Is(err, control.ErrTeamSummaryFixed):
		refuse(w, http.StatusBadRequest, "team.summary_fixed", err.Error(), nil)
	default:
		return false
	}
	return true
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
