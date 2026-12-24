// Package workflow is the model-authored dynamic workflow runtime: an ordered
// list of stages, each fanning out to isolated sub-agent tasks, with typed JSON
// results, one aggregated report and bounded retry / failure recovery.
//
// Execution goes through the shared delegation.Runner, so concurrency, write
// leases, permissions and child transcripts stay one implementation. A workflow
// is static data: stages run in order, tasks inside a stage concurrently, and
// later tasks interpolate earlier results with {{task_id}} or {{task_id.field}}.
package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"reasonix/internal/runtime/delegation"
)

// Limits keep one workflow call bounded: enough for a real
// survey → plan → review shape without letting one call fan out unboundedly.
const (
	MaxStages     = 12
	MaxStageTasks = 8
	MaxTotalTasks = 48
	MaxRetries    = 3
	MaxTitleRunes = 80
	HeadRunes     = 1200
)

// TaskRunner is the delegation surface a workflow drives. *delegation.Runner
// implements it; tests substitute a fake.
type TaskRunner interface {
	Run(ctx context.Context, spec delegation.RunSpec) (delegation.RunOutput, error)
}

// RoleMapper resolves a team role id to its kernel-assigned profile and
// reports whether the role belongs to the session's bound template.
// *delegation.Runner implements it.
type RoleMapper interface {
	MapRole(ctx context.Context, role string) (profile string, roleInvalid bool)
}

// Definition is one workflow: ordered stages of parallel tasks.
type Definition struct {
	Name   string  `json:"name,omitempty"`
	Stages []Stage `json:"stages"`
}

// Stage is one sequential step; its tasks run concurrently.
type Stage struct {
	ID        string `json:"id"`
	OnFailure string `json:"on_failure,omitempty"` // fail (default) | continue
	Tasks     []Task `json:"tasks"`
}

// OnFailure values.
const (
	OnFailureFail     = "fail"
	OnFailureContinue = "continue"
)

// Task is one isolated sub-agent call inside a stage.
type Task struct {
	ID             string      `json:"id,omitempty"`
	Title          string      `json:"title,omitempty"`
	Task           string      `json:"task"`
	Role           string      `json:"role,omitempty"`
	Tools          []string    `json:"tools,omitempty"`
	Model          string      `json:"model,omitempty"`
	Effort         string      `json:"effort,omitempty"`
	Retries        int         `json:"retries,omitempty"`
	Result         *ResultSpec `json:"result,omitempty"`
	ContinueFrom   string      `json:"continue_from,omitempty"`
	TimeoutSeconds int         `json:"timeout_seconds,omitempty"`
}

// ResultSpec is the JSON-Schema subset a typed task must return. Supported
// types: object, array, string, number, integer, boolean.
type ResultSpec struct {
	Type       string                `json:"type,omitempty"`
	Required   []string              `json:"required,omitempty"`
	Properties map[string]ResultSpec `json:"properties,omitempty"`
	Items      *ResultSpec           `json:"items,omitempty"`
	Enum       []string              `json:"enum,omitempty"`
}

// Report is what workflow_run returns and what the engine aggregates: every
// task's status, typed result, answer preview, error and measured cost.
type Report struct {
	Name     string                       `json:"name,omitempty"`
	Status   string                       `json:"status"` // completed | failed | partial
	Error    string                       `json:"error,omitempty"`
	Stages   []StageReport                `json:"stages"`
	Messages []delegation.SubagentMessage `json:"messages,omitempty"`
	Usage    *delegation.EnvelopeUsage    `json:"usage,omitempty"`
}

// StageReport is the settled state of one stage.
type StageReport struct {
	ID     string       `json:"id"`
	Status string       `json:"status"` // completed | failed | skipped
	Tasks  []TaskReport `json:"tasks"`
}

// TaskReport is the settled state of one task.
type TaskReport struct {
	ID       string                    `json:"id"`
	Title    string                    `json:"title,omitempty"`
	Status   string                    `json:"status"` // completed | failed | skipped
	Failure  string                    `json:"failure,omitempty"`
	Ref      string                    `json:"ref,omitempty"`
	Head     string                    `json:"head,omitempty"`
	Chars    int                       `json:"chars,omitempty"`
	More     bool                      `json:"more,omitempty"`
	Result   any                       `json:"result,omitempty"`
	Attempts int                       `json:"attempts,omitempty"`
	Read     []string                  `json:"read,omitempty"`
	Wrote    []string                  `json:"wrote,omitempty"`
	Error    string                    `json:"error,omitempty"`
	Usage    *delegation.EnvelopeUsage `json:"usage,omitempty"`
}

type taskOutcome struct {
	report TaskReport
	answer string
	value  any
	ok     bool
}

// Validate rejects a definition the engine cannot execute, naming the first
// problem found.
func Validate(def Definition) error {
	if len(def.Stages) == 0 {
		return fmt.Errorf("workflow needs at least one stage")
	}
	if len(def.Stages) > MaxStages {
		return fmt.Errorf("workflow has %d stages; at most %d", len(def.Stages), MaxStages)
	}
	stageIDs := map[string]bool{}
	taskIDs := map[string]bool{}
	total := 0
	for si := range def.Stages {
		st := &def.Stages[si]
		st.ID = strings.TrimSpace(st.ID)
		if st.ID == "" {
			return fmt.Errorf("stage %d has no id", si+1)
		}
		if !validID(st.ID) {
			return fmt.Errorf("stage id %q must be letters, digits, '_', '-' or '.'", st.ID)
		}
		if stageIDs[st.ID] {
			return fmt.Errorf("stage id %q repeats", st.ID)
		}
		stageIDs[st.ID] = true
		switch strings.TrimSpace(st.OnFailure) {
		case "", OnFailureFail, OnFailureContinue:
		default:
			return fmt.Errorf("stage %q on_failure %q must be %q or %q", st.ID, st.OnFailure, OnFailureFail, OnFailureContinue)
		}
		if len(st.Tasks) == 0 {
			return fmt.Errorf("stage %q has no tasks", st.ID)
		}
		if len(st.Tasks) > MaxStageTasks {
			return fmt.Errorf("stage %q has %d tasks; at most %d", st.ID, len(st.Tasks), MaxStageTasks)
		}
		for ti := range st.Tasks {
			t := &st.Tasks[ti]
			t.ID = strings.TrimSpace(t.ID)
			if t.ID == "" {
				t.ID = fmt.Sprintf("%s_%d", st.ID, ti+1)
			}
			if !validID(t.ID) {
				return fmt.Errorf("task id %q must be letters, digits, '_', '-' or '.'", t.ID)
			}
			if taskIDs[t.ID] {
				return fmt.Errorf("task id %q repeats across the workflow", t.ID)
			}
			taskIDs[t.ID] = true
			total++
			if strings.TrimSpace(t.Task) == "" {
				return fmt.Errorf("task %q has no task text", t.ID)
			}
			if t.Retries < 0 || t.Retries > MaxRetries {
				return fmt.Errorf("task %q retries %d must be 0..%d", t.ID, t.Retries, MaxRetries)
			}
			if t.TimeoutSeconds < 0 || t.TimeoutSeconds > 7200 {
				return fmt.Errorf("task %q timeout_seconds must be 1..7200 (0 uses the session default)", t.ID)
			}
			if t.Result != nil {
				if err := validateResultSpec(*t.Result, "result"); err != nil {
					return fmt.Errorf("task %q: %w", t.ID, err)
				}
			}
		}
	}
	if total > MaxTotalTasks {
		return fmt.Errorf("workflow has %d tasks; at most %d", total, MaxTotalTasks)
	}
	return nil
}

func validateResultSpec(spec ResultSpec, path string) error {
	switch spec.Type {
	case "", "object", "array", "string", "number", "integer", "boolean":
	default:
		return fmt.Errorf("%s.type %q is not one of object, array, string, number, integer, boolean", path, spec.Type)
	}
	if spec.Type == "array" && spec.Items != nil {
		if err := validateResultSpec(*spec.Items, path+".items"); err != nil {
			return err
		}
	}
	for key, prop := range spec.Properties {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("%s has an empty property name", path)
		}
		if err := validateResultSpec(prop, path+"."+key); err != nil {
			return err
		}
	}
	return nil
}

func validID(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
		default:
			return false
		}
	}
	return true
}

// Run executes def through runner, returning the aggregated report. A cancelled
// context stops between tasks and surfaces the context error as the report's
// error; the returned error is reserved for invalid definitions.
func Run(ctx context.Context, runner TaskRunner, def Definition) (Report, error) {
	if runner == nil {
		return Report{}, fmt.Errorf("workflow runtime is not available in this session")
	}
	if err := Validate(def); err != nil {
		return Report{}, err
	}
	report := Report{Name: def.Name, Status: "completed", Stages: make([]StageReport, 0, len(def.Stages))}
	outcomes := map[string]*taskOutcome{}
	roleMapper, _ := runner.(RoleMapper)
	var mailbox *delegation.Mailbox
	if countTasks(def) > 1 {
		mailbox = delegation.NewMailbox()
		for _, st := range def.Stages {
			for _, t := range st.Tasks {
				mailbox.Register(t.ID)
			}
		}
	}
	failed := false
	stopped := false
	for si := range def.Stages {
		st := def.Stages[si]
		sr := StageReport{ID: st.ID, Status: "completed", Tasks: make([]TaskReport, len(st.Tasks))}
		if stopped {
			sr.Status = "skipped"
			for ti := range st.Tasks {
				sr.Tasks[ti] = TaskReport{ID: st.Tasks[ti].ID, Title: taskTitle(st.Tasks[ti]), Status: "skipped"}
			}
			report.Stages = append(report.Stages, sr)
			continue
		}
		rendered := make([]string, len(st.Tasks))
		renderErrs := make([]error, len(st.Tasks))
		for ti := range st.Tasks {
			rendered[ti], renderErrs[ti] = renderTaskText(st.Tasks[ti].Task, outcomes)
		}
		out := make([]*taskOutcome, len(st.Tasks))
		var wg sync.WaitGroup
		for ti := range st.Tasks {
			ti := ti
			if renderErrs[ti] != nil {
				out[ti] = &taskOutcome{report: TaskReport{ID: st.Tasks[ti].ID, Title: taskTitle(st.Tasks[ti]), Status: "failed", Error: renderErrs[ti].Error()}}
				continue
			}
			wg.Add(1)
			taskCtx := ctx
			if mailbox != nil {
				taskCtx = delegation.WithMailbox(ctx, mailbox, st.Tasks[ti].ID)
			}
			go func() {
				defer wg.Done()
				out[ti] = runTask(taskCtx, runner, roleMapper, st.Tasks[ti], rendered[ti])
			}()
		}
		wg.Wait()
		stageFailed := false
		for ti := range st.Tasks {
			res := out[ti]
			outcomes[st.Tasks[ti].ID] = res
			sr.Tasks[ti] = res.report
			if !res.ok {
				stageFailed = true
			}
		}
		if stageFailed {
			sr.Status = "failed"
			failed = true
			if strings.TrimSpace(st.OnFailure) != OnFailureContinue {
				stopped = true
			}
		}
		report.Stages = append(report.Stages, sr)
	}
	if mailbox != nil {
		if msgs := mailbox.Drain("parent"); len(msgs) > 0 {
			report.Messages = msgs
		}
	}
	switch {
	case stopped:
		report.Status = "failed"
		report.Error = "a stage failed and its on_failure policy stopped the workflow"
	case failed:
		report.Status = "partial"
	default:
		report.Status = "completed"
	}
	var total delegation.EnvelopeUsage
	for _, st := range report.Stages {
		for _, task := range st.Tasks {
			if task.Usage != nil {
				total = total.Add(*task.Usage)
			}
		}
	}
	if !total.IsZero() {
		report.Usage = &total
	}
	return report, nil
}

func taskTitle(t Task) string {
	title := strings.TrimSpace(t.Title)
	if title == "" {
		title = strings.TrimSpace(t.ID)
	}
	return truncateRunes(title, MaxTitleRunes)
}

func runTask(ctx context.Context, runner TaskRunner, roleMapper RoleMapper, task Task, text string) *taskOutcome {
	title := taskTitle(task)
	out := &taskOutcome{}
	profile := ""
	if role := strings.TrimSpace(task.Role); role != "" && roleMapper != nil {
		// An out-of-template role falls back to the worker profile; the runner
		// treats that the same way spawn_agents does.
		profile, _ = roleMapper.MapRole(ctx, role)
	}
	attempts := 1 + task.Retries
	var lastErr string
	var usage delegation.EnvelopeUsage
	usagePtr := func() *delegation.EnvelopeUsage {
		if usage.IsZero() {
			return nil
		}
		u := usage
		return &u
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			out.report = TaskReport{ID: task.ID, Title: title, Status: "failed", Failure: string(delegation.FailureOf(err)), Attempts: attempt - 1, Error: "cancelled: " + err.Error(), Usage: usagePtr()}
			return out
		}
		callText := text
		if attempt > 1 && lastErr != "" {
			callText = text + "\n\n[workflow retry " + fmt.Sprint(attempt-1) + ": previous attempt failed: " + lastErr + "]"
		}
		res, err := runner.Run(ctx, delegation.RunSpec{
			Title: title, Task: callText, Kind: "workflow", Name: task.ID,
			Tools: task.Tools, Model: strings.TrimSpace(task.Model), Effort: strings.TrimSpace(task.Effort),
			Role: strings.TrimSpace(task.Role), Profile: profile,
			ContinueFrom: strings.TrimSpace(task.ContinueFrom),
			Timeout:      time.Duration(task.TimeoutSeconds) * time.Second,
		})
		usage = usage.Add(res.Usage)
		if err != nil {
			lastErr = err.Error()
			if attempt == attempts {
				out.report = TaskReport{ID: task.ID, Title: title, Status: "failed", Failure: string(delegation.FailureOf(err)), Ref: res.Ref, Attempts: attempt, Error: err.Error(), Usage: usagePtr()}
				return out
			}
			continue
		}
		answer := strings.TrimSpace(res.Answer)
		value := any(answer)
		if task.Result != nil {
			parsed, parseErr := parseTypedResult(answer, *task.Result)
			if parseErr != nil {
				lastErr = parseErr.Error()
				if attempt == attempts {
					out.report = TaskReport{ID: task.ID, Title: title, Status: "failed", Ref: res.Ref, Attempts: attempt,
						Head: truncateRunes(answer, HeadRunes), Chars: utf8.RuneCountInString(answer), More: utf8.RuneCountInString(answer) > HeadRunes,
						Error: "result schema mismatch: " + parseErr.Error(), Usage: usagePtr()}
					return out
				}
				continue
			}
			value = parsed
		}
		chars := utf8.RuneCountInString(answer)
		out.report = TaskReport{
			ID: task.ID, Title: title, Status: "completed", Ref: res.Ref, Head: truncateRunes(answer, HeadRunes),
			Chars: chars, More: chars > HeadRunes, Result: value, Attempts: attempt, Read: res.Read, Wrote: res.Wrote, Usage: usagePtr(),
		}
		out.answer, out.value, out.ok = answer, value, true
		return out
	}
	out.report = TaskReport{ID: task.ID, Title: title, Status: "failed", Error: lastErr, Usage: usagePtr()}
	return out
}

// parseTypedResult extracts the JSON document from a child's answer and
// validates it against spec. A fenced or prose-wrapped answer is accepted: the
// first complete JSON object or array is tried, after the whole answer.
func parseTypedResult(answer string, spec ResultSpec) (any, error) {
	candidates := []string{strings.TrimSpace(answer)}
	if unfenced := unfence(answer); unfenced != strings.TrimSpace(answer) {
		candidates = append([]string{unfenced}, candidates...)
	}
	if extracted, ok := extractJSONValue(answer); ok {
		candidates = append(candidates, extracted)
	}
	var lastErr error
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		var value any
		if err := json.Unmarshal([]byte(candidate), &value); err != nil {
			lastErr = err
			continue
		}
		if err := validateValue(value, spec, "result"); err != nil {
			lastErr = err
			continue
		}
		return value, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no JSON value found in the answer")
	}
	return nil, lastErr
}

func unfence(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	rest := strings.TrimPrefix(trimmed, "```")
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:]
	}
	if end := strings.LastIndex(rest, "```"); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest)
}

// extractJSONValue finds the first balanced JSON object or array in s,
// respecting string escaping so a brace inside a string does not end it.
func extractJSONValue(s string) (string, bool) {
	start := -1
	var open, close byte
	for i := 0; i < len(s); i++ {
		if s[i] == '{' || s[i] == '[' {
			start = i
			open = s[i]
			if open == '{' {
				close = '}'
			} else {
				close = ']'
			}
			break
		}
	}
	if start < 0 {
		return "", false
	}
	depth := 0
	inString, escaped := false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				// The matching close must be the same bracket the value opened
				// with; an array closed by '}' is not the value we started.
				if c == close {
					return s[start : i+1], true
				}
				return "", false
			}
		}
	}
	return "", false
}

func validateValue(value any, spec ResultSpec, path string) error {
	switch spec.Type {
	case "", "any":
		return nil
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be an object", path)
		}
		for _, key := range spec.Required {
			if _, present := obj[key]; !present {
				return fmt.Errorf("%s is missing required field %q", path, key)
			}
		}
		for key, prop := range spec.Properties {
			if v, present := obj[key]; present {
				if err := validateValue(v, prop, path+"."+key); err != nil {
					return err
				}
			}
		}
		return nil
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s must be an array", path)
		}
		if spec.Items != nil {
			for i, item := range arr {
				if err := validateValue(item, *spec.Items, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
		return nil
	case "string":
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a string", path)
		}
		if len(spec.Enum) > 0 {
			found := false
			for _, allowed := range spec.Enum {
				if s == allowed {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%s must be one of %v", path, spec.Enum)
			}
		}
		return nil
	case "number":
		if _, ok := value.(float64); !ok {
			return fmt.Errorf("%s must be a number", path)
		}
		return nil
	case "integer":
		n, ok := value.(float64)
		if !ok || n != float64(int64(n)) {
			return fmt.Errorf("%s must be an integer", path)
		}
		return nil
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean", path)
		}
		return nil
	default:
		return fmt.Errorf("%s uses unsupported type %q", path, spec.Type)
	}
}

var templateRef = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// renderTaskText substitutes {{task_id}} (the child's answer) and
// {{task_id.field}} (a field of its typed JSON result). An unknown task or
// field renders as an empty string so one missing optional field does not
// break the whole stage.
func renderTaskText(text string, outcomes map[string]*taskOutcome) (string, error) {
	var firstErr error
	out := templateRef.ReplaceAllStringFunc(text, func(match string) string {
		ref := strings.TrimSpace(templateRef.FindStringSubmatch(match)[1])
		parts := strings.SplitN(ref, ".", 2)
		outcome, ok := outcomes[parts[0]]
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("workflow references unknown task %q", parts[0])
			}
			return ""
		}
		if !outcome.ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("workflow references failed task %q", parts[0])
			}
			return ""
		}
		if len(parts) == 1 {
			return outcome.answer
		}
		return fieldString(outcome.value, strings.Split(parts[1], "."))
	})
	return out, firstErr
}

func fieldString(value any, path []string) string {
	cur := value
	for _, key := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur, ok = obj[key]
		if !ok {
			return ""
		}
	}
	switch v := cur.(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func truncateRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}
