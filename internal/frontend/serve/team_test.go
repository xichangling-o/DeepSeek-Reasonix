package serve

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/config"
	"reasonix/internal/runtime/team"
	"reasonix/internal/session/control"
	"reasonix/internal/state/teamboard"
)

func teamServer(t *testing.T) (*httptest.Server, *control.Controller) {
	t.Helper()
	ctrl := control.New(control.Options{})
	t.Cleanup(ctrl.Close)
	ctrl.SetSessionPath(filepath.Join(testenv.TempDir(t), "s.jsonl"))
	s := New(ctrl, NewBroadcaster(), config.ServeConfig{})
	srv := httptest.NewServer(operatorHandler(s))
	t.Cleanup(srv.Close)
	return srv, ctrl
}

// The team routes bind the template, queue the roles, and answer the board
// the frontend reads (WS1 Phase B).
func TestTeamRunRetryReport(t *testing.T) {
	srv, _ := teamServer(t)

	// Unknown template -> 400 (D.3 ErrTeamTemplateUnknown).
	resp, err := http.Post(srv.URL+"/team/run", "application/json",
		strings.NewReader(`{"goal":"g","templateId":"nope"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown template = %d, want 400", resp.StatusCode)
	}

	// A real template starts the run and queues one task per role.
	resp, err = http.Post(srv.URL+"/team/run", "application/json",
		strings.NewReader(`{"goal":"ship it","templateId":"default"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("team/run = %d, want 204", resp.StatusCode)
	}

	// GET /team/report answers the board with the schema stamp.
	resp, err = http.Get(srv.URL + "/team/report")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var board teamboard.Board
	if err := json.NewDecoder(resp.Body).Decode(&board); err != nil {
		t.Fatalf("board decode: %v", err)
	}
	if board.TemplateID != "default" || len(board.Tasks) != 10 {
		t.Fatalf("board = %+v, want the default template with ten roles", board)
	}

	// Retrying a task that is not failed -> 400.
	resp, err = http.Post(srv.URL+"/team/retry", "application/json",
		strings.NewReader(`{"taskId":"`+board.Tasks[0].ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("retry of a queued task = %d, want 400", resp.StatusCode)
	}

	// A session that never started a run has nothing to retry -> 409
	// (D.3 ErrTeamNotBound).
	srv2, _ := teamServer(t)
	resp, err = http.Post(srv2.URL+"/team/retry", "application/json",
		strings.NewReader(`{"taskId":"task/coder"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("unbound retry = %d, want 409", resp.StatusCode)
	}
}

// The verify plan route derives the workspace's checklist (WS2 Phase B).
func TestVerifyPlanRoute(t *testing.T) {
	srv, ctrl := teamServer(t)

	resp, err := http.Post(srv.URL+"/verify/plan", "application/json",
		strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify/plan = %d, want 200", resp.StatusCode)
	}
	var plan struct {
		Root   string `json:"root"`
		Checks []struct {
			Command string `json:"command"`
			Kind    string `json:"kind"`
		} `json:"checks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&plan); err != nil {
		t.Fatalf("plan decode: %v", err)
	}
	if plan.Root != ctrl.WorkspaceRoot() {
		t.Fatalf("plan root = %q, want the workspace %q", plan.Root, ctrl.WorkspaceRoot())
	}
}

// The declared route folds a "Reasonix host checks" section through the same
// parser the boot prompt uses.
func TestVerifyDeclaredRoute(t *testing.T) {
	srv, _ := teamServer(t)

	resp, err := http.Post(srv.URL+"/verify/declared", "application/json",
		strings.NewReader(`{"docs":[{"path":"AGENTS.md","content":"## Reasonix host checks\n- verify: go test ./...\n"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Checks []struct {
			Command string `json:"Command"`
		} `json:"checks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("declared decode: %v", err)
	}
	if len(out.Checks) != 1 || out.Checks[0].Command != "go test ./..." {
		t.Fatalf("declared = %+v, want one go test ./... check", out.Checks)
	}
}

// The estimate route answers a band even with no telemetry: a cold start is a
// low-confidence empty band, not an error (WS4 Phase B).
func TestEstimateRouteColdStart(t *testing.T) {
	srv, _ := teamServer(t)

	resp, err := http.Post(srv.URL+"/estimate", "application/json",
		strings.NewReader(`{"promptChars":1200}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estimate = %d, want 200", resp.StatusCode)
	}
	var est struct {
		Confidence     string `json:"confidence"`
		CostIncomplete bool   `json:"costIncomplete"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&est); err != nil {
		t.Fatalf("estimate decode: %v", err)
	}
	if est.Confidence != "low" || !est.CostIncomplete {
		t.Fatalf("cold start = %+v, want low confidence with incomplete cost", est)
	}
}

// The repomap route builds the workspace's map on demand (WS3 Phase B).
func TestRepomapRoute(t *testing.T) {
	srv, ctrl := teamServer(t)

	resp, err := http.Get(srv.URL + "/repomap")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("repomap = %d, want 200", resp.StatusCode)
	}
	var m struct {
		Schema  int    `json:"schema"`
		Root    string `json:"root"`
		Modules []struct {
			Path string `json:"path"`
		} `json:"modules"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("repomap decode: %v", err)
	}
	if m.Schema == 0 || m.Root != ctrl.WorkspaceRoot() {
		t.Fatalf("repomap = %+v, want a stamped map of the workspace", m)
	}
}

func putJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPut, url, strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestTeamTemplatesProfilesAndProjectSave(t *testing.T) {
	root := testenv.TempDir(t)
	ctrl := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(ctrl.Close)
	ctrl.SetSessionPath(filepath.Join(testenv.TempDir(t), "s.jsonl"))
	s := New(ctrl, NewBroadcaster(), config.ServeConfig{})
	srv := httptest.NewServer(operatorHandler(s))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/team/templates")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Templates []team.Template      `json:"templates"`
		Profiles  []team.ProfileOption `json:"profiles"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&catalog); err != nil {
		t.Fatalf("catalog decode: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(catalog.Profiles) == 0 {
		t.Fatalf("templates catalog = %+v", catalog)
	}
	var tmpl team.Template
	for _, candidate := range catalog.Templates {
		if candidate.ID == "default" {
			tmpl = candidate
		}
	}
	if len(tmpl.Roles) != 10 {
		t.Fatalf("default template roles = %d, want 10", len(tmpl.Roles))
	}
	tmpl.Roles = append(tmpl.Roles, team.Role{
		ID: "security-auditor", Name: "安全审计", Description: "security checks",
		Profile: "security-review", Grant: team.GrantRead,
	})
	resp = putJSON(t, srv.URL+"/team/templates/default", tmpl)
	var saved team.Template
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		t.Fatalf("saved decode: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(saved.Roles) != 11 {
		t.Fatalf("PUT template = %d %+v", resp.StatusCode, saved)
	}

	// The saved custom role is immediately usable for a run, and only that
	// enabled role becomes a board task.
	resp, err = http.Post(srv.URL+"/team/run", "application/json",
		strings.NewReader(`{"goal":"audit it","templateId":"default","roles":["security-auditor"]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("team/run custom role = %d, want 204", resp.StatusCode)
	}
	board := ctrl.TeamBoard()
	if len(board.Tasks) != 1 || board.Tasks[0].Role != "security-auditor" || board.Tasks[0].Profile != "security-review" {
		t.Fatalf("board after custom role run = %+v", board)
	}

	for _, tc := range []struct {
		body string
		code string
	}{
		{`{"goal":"g","templateId":"default","roles":["cto"]}`, "team.role_unknown"},
		{`{"goal":"g","templateId":"default","roles":[]}`, "team.no_roles"},
	} {
		resp, err = http.Post(srv.URL+"/team/run", "application/json", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || reasonOf(t, raw).Code != tc.code {
			t.Fatalf("team/run %s = %d %s, want 400 %s", tc.body, resp.StatusCode, raw, tc.code)
		}
	}
}

func TestTeamTemplateSaveRequiresWorkspace(t *testing.T) {
	srv, _ := teamServer(t)
	resp := putJSON(t, srv.URL+"/team/templates/default", team.Template{
		ID: "default", Roles: []team.Role{{ID: "explore", Profile: "explore"}},
	})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || reasonOf(t, raw).Code != "team.workspace_missing" {
		t.Fatalf("PUT without workspace = %d %s, want 400 team.workspace_missing", resp.StatusCode, raw)
	}
}

func TestTeamSteerAndStopRoutesRefuseNonRunningTasks(t *testing.T) {
	srv, _ := teamServer(t)

	resp, err := http.Post(srv.URL+"/team/run", "application/json",
		strings.NewReader(`{"goal":"g","templateId":"default","roles":["review"]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("team/run = %d, want 204", resp.StatusCode)
	}

	for _, tc := range []struct {
		path   string
		body   string
		status int
		code   string
	}{
		{"/team/steer", `{"taskId":"task/review","text":"   "}`, http.StatusBadRequest, "team.steer_empty"},
		{"/team/steer", `{"taskId":"task/review","text":"focus"}`, http.StatusConflict, "team.task_not_running"},
		{"/team/steer", `{"taskId":"task/missing","text":"focus"}`, http.StatusBadRequest, "team.task_unknown"},
		{"/team/stop", `{"taskId":"task/review"}`, http.StatusConflict, "team.task_not_running"},
		{"/team/stop", `{"taskId":"task/missing"}`, http.StatusBadRequest, "team.task_unknown"},
	} {
		resp, err := http.Post(srv.URL+tc.path, "application/json", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.status || reasonOf(t, raw).Code != tc.code {
			t.Fatalf("%s %s = %d %s, want %d %s", tc.path, tc.body, resp.StatusCode, raw, tc.status, tc.code)
		}
	}
}
