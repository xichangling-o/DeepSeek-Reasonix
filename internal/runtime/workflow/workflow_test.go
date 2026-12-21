package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/runtime/delegation"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls []delegation.RunSpec
	run   func(spec delegation.RunSpec, n int) (delegation.RunOutput, error)
	n     atomic.Int64
}

func (f *fakeRunner) Run(_ context.Context, spec delegation.RunSpec) (delegation.RunOutput, error) {
	f.mu.Lock()
	f.calls = append(f.calls, spec)
	f.mu.Unlock()
	n := int(f.n.Add(1))
	if f.run != nil {
		return f.run(spec, n)
	}
	return delegation.RunOutput{Ref: "sa_" + spec.Name, Answer: "answer for " + spec.Name}, nil
}

func (f *fakeRunner) MapRole(_ context.Context, role string) (string, bool) {
	switch role {
	case "review", "explore", "coder":
		return role, false
	case "":
		return "", false
	default:
		return "worker", true
	}
}

func (f *fakeRunner) specs() []delegation.RunSpec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]delegation.RunSpec(nil), f.calls...)
}

func TestStagesFanOutAndInterpolateTypedResult(t *testing.T) {
	runner := &fakeRunner{run: func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		switch spec.Name {
		case "s1":
			return delegation.RunOutput{Ref: "sa_s1", Answer: "```json\n{\"summary\":\"auth is fine\",\"files\":[\"a.go\",\"b.go\"]}\n```", Read: []string{"a.go"}}, nil
		case "s2":
			return delegation.RunOutput{Ref: "sa_s2", Answer: "plain answer"}, nil
		case "s3":
			return delegation.RunOutput{Ref: "sa_s3", Answer: "review done"}, nil
		default:
			return delegation.RunOutput{}, nil
		}
	}}
	def := Definition{Name: "audit", Stages: []Stage{
		{ID: "survey", Tasks: []Task{
			{ID: "s1", Title: "Survey", Task: "survey the auth code", Role: "explore",
				Result: &ResultSpec{Type: "object", Required: []string{"summary", "files"}, Properties: map[string]ResultSpec{
					"summary": {Type: "string"},
					"files":   {Type: "array", Items: &ResultSpec{Type: "string"}},
				}}},
			{ID: "s2", Title: "Notes", Task: "take notes"},
		}},
		{ID: "plan", Tasks: []Task{
			{ID: "s3", Title: "Review", Task: "Review summary: {{s1.summary}}; files: {{s1.files}}; notes: {{s2}}", Role: "review"},
		}},
	}}
	report, err := Run(context.Background(), runner, def)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Status != "completed" {
		t.Fatalf("status = %q, error = %q", report.Status, report.Error)
	}
	specs := runner.specs()
	if len(specs) != 3 {
		t.Fatalf("ran %d tasks, want 3", len(specs))
	}
	var review delegation.RunSpec
	for _, s := range specs {
		if s.Name == "s3" {
			review = s
		}
	}
	if review.Profile != "review" || review.Role != "review" {
		t.Fatalf("role mapping = role %q profile %q, want review/review", review.Role, review.Profile)
	}
	want := `Review summary: auth is fine; files: ["a.go","b.go"]; notes: plain answer`
	if review.Task != want {
		t.Fatalf("interpolated task = %q, want %q", review.Task, want)
	}
	if len(report.Stages) != 2 || report.Stages[0].Status != "completed" || report.Stages[1].Status != "completed" {
		t.Fatalf("stages = %+v", report.Stages)
	}
	s1 := report.Stages[0].Tasks[0]
	if s1.Status != "completed" || s1.Result == nil || s1.More {
		t.Fatalf("typed task report = %+v", s1)
	}
	if got := s1.Result.(map[string]any)["summary"]; got != "auth is fine" {
		t.Fatalf("result summary = %v", got)
	}
	if len(s1.Read) != 1 || s1.Read[0] != "a.go" {
		t.Fatalf("read paths = %v", s1.Read)
	}
}

func TestTypedResultMismatchRetriesThenSucceeds(t *testing.T) {
	var attempts atomic.Int64
	runner := &fakeRunner{run: func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		n := attempts.Add(1)
		if n == 1 {
			return delegation.RunOutput{Ref: "sa_r", Answer: `{"summary": 42}`}, nil
		}
		if !strings.Contains(spec.Task, "workflow retry 1") {
			t.Errorf("retry task did not carry the failure feedback: %q", spec.Task)
		}
		return delegation.RunOutput{Ref: "sa_r", Answer: `{"summary":"ok"}`}, nil
	}}
	def := Definition{Stages: []Stage{{ID: "st", Tasks: []Task{
		{ID: "r", Task: "do it", Retries: 1, Result: &ResultSpec{Type: "object", Required: []string{"summary"}, Properties: map[string]ResultSpec{"summary": {Type: "string"}}}},
	}}}}
	report, err := Run(context.Background(), runner, def)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "completed" {
		t.Fatalf("status = %q error = %q", report.Status, report.Error)
	}
	task := report.Stages[0].Tasks[0]
	if task.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", task.Attempts)
	}
	if task.Result.(map[string]any)["summary"] != "ok" {
		t.Fatalf("result = %v", task.Result)
	}
}

func TestTypedResultMismatchFailsAfterRetries(t *testing.T) {
	runner := &fakeRunner{run: func(delegation.RunSpec, int) (delegation.RunOutput, error) {
		return delegation.RunOutput{Ref: "sa_r", Answer: `not json at all`}, nil
	}}
	def := Definition{Stages: []Stage{{ID: "st", Tasks: []Task{
		{ID: "r", Task: "do it", Retries: 0, Result: &ResultSpec{Type: "object"}},
	}}}}
	report, _ := Run(context.Background(), runner, def)
	task := report.Stages[0].Tasks[0]
	if task.Status != "failed" || !strings.Contains(task.Error, "result schema mismatch") {
		t.Fatalf("task = %+v", task)
	}
	if report.Status != "failed" {
		t.Fatalf("status = %q, want failed", report.Status)
	}
}

func TestOnFailureStopsOrContinues(t *testing.T) {
	runner := &fakeRunner{run: func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		if spec.Name == "bad" {
			return delegation.RunOutput{}, errors.New("boom")
		}
		return delegation.RunOutput{Answer: "ok"}, nil
	}}
	base := func(policy string) Definition {
		return Definition{Stages: []Stage{
			{ID: "one", OnFailure: policy, Tasks: []Task{{ID: "bad", Task: "fail"}}},
			{ID: "two", Tasks: []Task{{ID: "good", Task: "run"}}},
		}}
	}
	report, _ := Run(context.Background(), runner, base(OnFailureFail))
	if report.Status != "failed" || report.Stages[1].Status != "skipped" {
		t.Fatalf("fail policy report = %+v", report)
	}
	if report.Stages[1].Tasks[0].Status != "skipped" {
		t.Fatalf("skipped task = %+v", report.Stages[1].Tasks[0])
	}
	runner2 := &fakeRunner{run: func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		if spec.Name == "bad" {
			return delegation.RunOutput{}, errors.New("boom")
		}
		return delegation.RunOutput{Answer: "ok"}, nil
	}}
	report, _ = Run(context.Background(), runner2, base(OnFailureContinue))
	if report.Status != "partial" || report.Stages[1].Status != "completed" {
		t.Fatalf("continue policy report = %+v", report)
	}
}

func TestValidationRefusesBadDefinitions(t *testing.T) {
	cases := map[string]Definition{
		"no stages":      {},
		"no tasks":       {Stages: []Stage{{ID: "a"}}},
		"empty task":     {Stages: []Stage{{ID: "a", Tasks: []Task{{ID: "t"}}}}},
		"duplicate task": {Stages: []Stage{{ID: "a", Tasks: []Task{{ID: "t", Task: "x"}, {ID: "t", Task: "y"}}}}},
		"bad policy":     {Stages: []Stage{{ID: "a", OnFailure: "maybe", Tasks: []Task{{ID: "t", Task: "x"}}}}},
		"bad retries":    {Stages: []Stage{{ID: "a", Tasks: []Task{{ID: "t", Task: "x", Retries: 9}}}}},
		"bad type":       {Stages: []Stage{{ID: "a", Tasks: []Task{{ID: "t", Task: "x", Result: &ResultSpec{Type: "date"}}}}}},
	}
	for name, def := range cases {
		if err := Validate(def); err == nil {
			t.Errorf("%s: Validate accepted an invalid definition", name)
		}
	}
}

func TestSaveListLoadAndScopeShadowing(t *testing.T) {
	root, home := testenv.TempDir(t), testenv.TempDir(t)
	def := Definition{Stages: []Stage{{ID: "a", Tasks: []Task{{ID: "t", Task: "x"}}}}}
	global, err := Save(root, home, "audit", ScopeGlobal, def, false)
	if err != nil {
		t.Fatal(err)
	}
	if global.Scope != ScopeGlobal || global.Tasks != 1 {
		t.Fatalf("global saved = %+v", global)
	}
	if _, err := Save(root, home, "audit", ScopeProject, def, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(root, home, "audit", ScopeProject, def, false); err == nil {
		t.Fatal("save without replace overwrote an existing workflow")
	}
	if _, err := Save(root, home, "audit", ScopeProject, def, true); err != nil {
		t.Fatalf("replace save: %v", err)
	}
	list := List(root, home)
	if len(list) != 1 || list[0].Scope != ScopeProject || list[0].Name != "audit" {
		t.Fatalf("list = %+v, want one project workflow", list)
	}
	loaded, path, err := Load(root, home, "audit")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(path, "workflows") || loaded.Name != "audit" || len(loaded.Stages) != 1 {
		t.Fatalf("loaded = %+v from %s", loaded, path)
	}
	if _, _, err := Load(root, home, "missing"); err == nil {
		t.Fatal("Load accepted a missing workflow")
	}
}

func TestToolsRunSaveList(t *testing.T) {
	root, home := testenv.TempDir(t), testenv.TempDir(t)
	runner := &fakeRunner{}
	runTool := NewRunTool(runner, root, home)
	args := json.RawMessage(`{"stages":[{"id":"s","tasks":[{"id":"t","task":"hello","result":{"type":"object","required":["ok"],"properties":{"ok":{"type":"boolean"}}}}]}]}`)
	// Fake runner answers prose; give it a typed answer for this call.
	runner.run = func(spec delegation.RunSpec, _ int) (delegation.RunOutput, error) {
		return delegation.RunOutput{Ref: "sa_t", Answer: `{"ok":true}`}, nil
	}
	out, err := runTool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("workflow_run: %v", err)
	}
	var report Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("report json: %v\n%s", err, out)
	}
	if report.Status != "completed" || report.Stages[0].Tasks[0].Status != "completed" {
		t.Fatalf("report = %+v", report)
	}

	saveTool := NewSaveTool(root, home)
	saved, err := saveTool.Execute(context.Background(), json.RawMessage(`{"name":"demo","stages":[{"id":"s","tasks":[{"task":"hello"}]}]}`))
	if err != nil {
		t.Fatalf("workflow_save: %v", err)
	}
	if !strings.Contains(saved, `"name":"demo"`) {
		t.Fatalf("save result = %s", saved)
	}
	listed, err := NewListTool(root, home).Execute(context.Background(), json.RawMessage(`{}`))
	if err != nil || !strings.Contains(listed, `"demo"`) {
		t.Fatalf("workflow_list = %s, err = %v", listed, err)
	}
	// Run by saved name.
	if _, err := runTool.Execute(context.Background(), json.RawMessage(`{"name":"demo"}`)); err != nil {
		t.Fatalf("run saved: %v", err)
	}
	if _, err := runTool.Execute(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("workflow_run accepted empty arguments")
	}
}
