package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const stagesSchema = `{
  "type":"array",
  "minItems":1,
  "maxItems":12,
  "description":"Ordered stages. Stages run one after another; tasks inside a stage run in parallel.",
  "items":{
    "type":"object",
    "properties":{
      "id":{"type":"string","description":"Stage id (letters, digits, '_', '-', '.'), unique in the workflow."},
      "on_failure":{"type":"string","enum":["fail","continue"],"description":"fail (default) stops the workflow when any task fails; continue runs later stages anyway."},
      "tasks":{
        "type":"array",
        "minItems":1,
        "maxItems":8,
        "items":{
          "type":"object",
          "properties":{
            "id":{"type":"string","description":"Task id used by later {{task_id}} / {{task_id.field}} references. Defaults to <stage>_<n>."},
            "title":{"type":"string","description":"Short label shown to the user."},
            "task":{"type":"string","description":"Self-contained instruction for the isolated sub-agent. May interpolate earlier results with {{task_id}} (full answer) or {{task_id.field}} (typed JSON field)."},
            "role":{"type":"string","description":"Optional team role id (same ids as spawn_agents)."},
            "tools":{"type":"array","items":{"type":"string"},"description":"Optional narrowing of the sub-agent tools."},
            "model":{"type":"string","description":"Optional provider/model ref from list_models."},
            "effort":{"type":"string","description":"Optional reasoning effort for model."},
            "continue_from":{"type":"string","description":"Optional sa_... reference from a previous sub-agent result: continue that conversation instead of starting fresh."},
            "timeout_seconds":{"type":"integer","minimum":1,"maximum":7200,"description":"Optional wall-clock limit for this task in seconds; when it expires the task stops with failure class timeout."},
            "retries":{"type":"integer","minimum":0,"maximum":3,"description":"Extra attempts after a failure or result-schema mismatch (default 0)."},
            "result":{
              "type":"object",
              "description":"Optional JSON-Schema subset the child's final answer must contain as JSON: {type: object|array|string|number|integer|boolean, required:[...], properties:{key:{type:..., items:...}}, items:{...}, enum:[...]}. When set, the answer is parsed, validated, and later tasks can reference its fields.",
              "properties":{
                "type":{"type":"string","enum":["object","array","string","number","integer","boolean"]},
                "required":{"type":"array","items":{"type":"string"}},
                "properties":{"type":"object"},
                "items":{"type":"object"},
                "enum":{"type":"array","items":{"type":"string"}}
              }
            }
          },
          "required":["task"],
          "additionalProperties":false
        }
      }
    },
    "required":["id","tasks"],
    "additionalProperties":false
  }
}`

// RunTool executes a workflow inline or from the saved workflow store.
type RunTool struct {
	runner TaskRunner
	root   string
	home   string
}

// NewRunTool builds workflow_run over the shared delegation runner.
func NewRunTool(runner TaskRunner, root, home string) *RunTool {
	return &RunTool{runner: runner, root: root, home: home}
}

func (*RunTool) Name() string { return "workflow_run" }

func (*RunTool) Description() string {
	return "Run a multi-stage sub-agent workflow and return one aggregated report. Stages run in order; tasks inside a stage run concurrently, each in an isolated sub-agent with a self-contained task. Later tasks can interpolate earlier answers with {{task_id}} or typed fields with {{task_id.field}}. Give a task a `result` JSON schema to require its final answer to be a JSON value: the runtime parses and validates it, retries up to `retries` times on a mismatch, and exposes its fields to later stages. `retries` also recovers a failed sub-agent call; `on_failure` decides whether a failed stage stops the workflow or lets later stages run; `timeout_seconds` bounds one task's wall-clock time. A failed task reports its `failure` class (no_task, depth_exceeded, no_tools, model_unresolved, timeout, cancelled, continuation_invalid, store, internal) and every task reports host-measured `usage` (tokens, requests, toolCalls, wallMs), with the report carrying the aggregate. Every task's full answer is archived: the report carries its head and a `ref` for read_subagent_result. Use for an explicit workflow request or a genuinely staged multi-agent job; a single delegation or a few independent lookups belong to spawn_agents."
}

func (*RunTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "name":{"type":"string","description":"Saved workflow name to run (workflow_save). Omit when providing stages inline."},
  "stages":` + stagesSchema + `
},
"additionalProperties":false
}`)
}

func (*RunTool) ReadOnly() bool { return false }

func (*RunTool) PlanModeSafe() bool { return true }

func (t *RunTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Name   string  `json:"name"`
		Stages []Stage `json:"stages"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("workflow_run arguments must be {name} or {stages}: %w", err)
	}
	var def Definition
	switch {
	case len(p.Stages) > 0:
		def = Definition{Name: strings.TrimSpace(p.Name), Stages: p.Stages}
	case strings.TrimSpace(p.Name) != "":
		loaded, _, err := Load(t.root, t.home, p.Name)
		if err != nil {
			return "", err
		}
		def = loaded
	default:
		return "", fmt.Errorf("workflow_run needs either `stages` or a saved `name`")
	}
	report, err := Run(ctx, t.runner, def)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// SaveTool saves a workflow definition for later runs.
type SaveTool struct {
	root string
	home string
}

// NewSaveTool builds workflow_save over the project/global workflow folders.
func NewSaveTool(root, home string) *SaveTool { return &SaveTool{root: root, home: home} }

func (*SaveTool) Name() string { return "workflow_save" }

func (*SaveTool) Description() string {
	return "Save a reusable workflow definition under a name so workflow_run can run it by name later. Project scope writes <workspace>/.reasonix/workflows/<name>.json; global scope writes <Reasonix home>/workflows/<name>.json. Refuses to overwrite an existing workflow unless replace=true."
}

func (*SaveTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "name":{"type":"string","description":"Workflow name (letters, digits, '_', '-', '.')."},
  "scope":{"type":"string","enum":["project","global"],"description":"project (default) or global."},
  "replace":{"type":"boolean","description":"Overwrite an existing workflow of the same name."},
  "stages":` + stagesSchema + `
},
"required":["name","stages"],
"additionalProperties":false
}`)
}

func (*SaveTool) ReadOnly() bool { return false }

func (*SaveTool) PlanModeSafe() bool { return true }

func (t *SaveTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Name    string  `json:"name"`
		Scope   string  `json:"scope"`
		Replace bool    `json:"replace"`
		Stages  []Stage `json:"stages"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("workflow_save arguments must be {name, stages, scope?, replace?}: %w", err)
	}
	saved, err := Save(t.root, t.home, p.Name, p.Scope, Definition{Stages: p.Stages}, p.Replace)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(saved)
	return string(out), nil
}

// ListTool lists saved workflows.
type ListTool struct {
	root string
	home string
}

// NewListTool builds workflow_list.
func NewListTool(root, home string) *ListTool { return &ListTool{root: root, home: home} }

func (*ListTool) Name() string { return "workflow_list" }

func (*ListTool) Description() string {
	return "List saved workflows the session can run by name, with their scope, stage count and task count. Project workflows shadow a global workflow of the same name."
}

func (*ListTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (*ListTool) ReadOnly() bool { return true }

func (*ListTool) PlanModeSafe() bool { return true }

func (t *ListTool) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	out, err := json.Marshal(map[string]any{"workflows": List(t.root, t.home)})
	if err != nil {
		return "", err
	}
	return string(out), nil
}
