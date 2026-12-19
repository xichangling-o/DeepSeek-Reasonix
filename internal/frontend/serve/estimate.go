package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"reasonix/internal/state/estimate"
)

// The telemetry walk's bounds: past them the sample set stops growing. Three
// is the estimator's own minimum for a confident band, and a few hundred
// sessions are more than any one workspace's calibration needs.
const (
	maxTelemetryFiles = 500
	maxTelemetryDepth = 6
)

// depthFromRoot counts the path's directory levels below workspace, so the
// walk's depth cap reads as "levels of session nesting", not bytes.
func depthFromRoot(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return 0
	}
	return strings.Count(filepath.ToSlash(rel), string(os.PathSeparator))
}

// The estimate routes (WS4 Phase B): a pre-task band computed from the
// workspace's own telemetry, and the calibration read-back. The computation
// writes nothing; the calibration record writes only beside the session.

func (s *Server) registerEstimateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /estimate", s.estimateTask)
	mux.HandleFunc("POST /estimate/calibrate", s.estimateCalibrate)
	mux.HandleFunc("GET /estimate/deviation", s.estimateDeviation)
}

// workspaceOf resolves the workspace root this server reads telemetry under.
func (s *Server) workspaceOf() string {
	return s.ctl().WorkspaceRoot()
}

func (s *Server) estimateTask(w http.ResponseWriter, r *http.Request) {
	var req estimate.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		badBody(w)
		return
	}
	if req.Workspace == "" {
		req.Workspace = s.workspaceOf()
	}
	samples := collectSamples(req.Workspace, req.ModelRef)
	writeJSON(w, estimate.EstimateTask(req, samples))
}

func (s *Server) estimateCalibrate(w http.ResponseWriter, r *http.Request) {
	var rec estimate.Record
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		badBody(w)
		return
	}
	sessionPath := s.ctl().SessionPath()
	if err := estimate.Calibrate(sessionPath, rec); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	median, count, err := estimate.Deviation(sessionPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"medianRelError": median, "count": count})
}

func (s *Server) estimateDeviation(w http.ResponseWriter, r *http.Request) {
	median, count, err := estimate.Deviation(s.ctl().SessionPath())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"medianRelError": median, "count": count})
}

// collectSamples reads a workspace's session telemetry side-cars into
// estimator samples. The telemetry never carries the prompt itself, so the
// prompt-character feature comes in on the request and the historical sample
// carries zero — the bucket still matches on the tokens that matter.
//
// The walk is bounded (maxTelemetryFiles, maxTelemetryDepth): a workspace with
// thousands of sessions must not turn one /estimate call into a full-disk
// scan. Sessions live in the workspace's session directory, so the depth cap
// costs nothing in practice.
func collectSamples(workspace, modelRef string) []estimate.Sample {
	var out []estimate.Sample
	if workspace == "" {
		return out
	}
	var matches []string
	_ = filepath.WalkDir(workspace, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if depthFromRoot(workspace, path) > maxTelemetryDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".telemetry.json") && strings.HasSuffix(d.Name(), ".jsonl.telemetry.json") {
			if len(matches) < maxTelemetryFiles {
				matches = append(matches, path)
			} else {
				return filepath.SkipAll
			}
		}
		return nil
	})
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var report struct {
			Usage struct {
				PromptTokens     int `json:"promptTokens"`
				CompletionTokens int `json:"completionTokens"`
				RequestCount     int `json:"requestCount"`
			} `json:"usage"`
		}
		if json.Unmarshal(data, &report) != nil {
			continue
		}
		u := report.Usage
		if u.RequestCount == 0 && u.PromptTokens == 0 {
			continue
		}
		out = append(out, estimate.Sample{
			Tokens:   u.PromptTokens + u.CompletionTokens,
			Requests: u.RequestCount,
			ModelRef: modelRefOf(path),
		})
	}
	return out
}

// modelRefOf answers "" for now: the telemetry side-car does not name the
// model that spent it. The field exists so a later write can fill it without
// a format change.
func modelRefOf(path string) string { return "" }
