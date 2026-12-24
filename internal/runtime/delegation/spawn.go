package delegation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"reasonix/internal/contract/event"
	"reasonix/internal/runtime/team"
	"reasonix/internal/state/checkpoint"
)

const (
	SpawnToolName    = "spawn_agents"
	maxSpawnTasks    = 8
	spawnHeadBudget  = 8000
	spawnHeadMin     = 600
	spawnHeadMax     = 2000
	spawnTitleRunes  = 80
	spawnReadToolRef = "read_subagent_result"
	// maxSpawnTimeoutSeconds bounds one task's wall-clock limit (two hours).
	maxSpawnTimeoutSeconds = 7200
)

type Spawner struct{ runner *Runner }

func NewSpawner(runner *Runner) *Spawner { return &Spawner{runner: runner} }

// SetMutationObserver forwards the parent's checkpoint observer to the shared
// runner, so writes children make enter the parent's rewind history.
func (s *Spawner) SetMutationObserver(obs *checkpoint.MutationObserver) {
	if s != nil && s.runner != nil {
		s.runner.SetMutationObserver(obs)
	}
}

func (*Spawner) Name() string { return SpawnToolName }

func (*Spawner) Description() string {
	return "Run independent tasks in parallel, each in its own fresh session that does not see this conversation. A plain sub-agent has three tools: read_file, write_file and bash; a task given a role adopts that role's skill prompt and allowed tools. In plan mode it can only read. Give each task a short title and a self-contained task. A task may set `model` and `effort` explicitly (see list_models), may set `continue_from` to a prior sa_... reference to continue that sub-agent's conversation, and may set `timeout_seconds` to bound its wall-clock time. Siblings in one call can message each other with send_subagent_message (address a sibling by its title) and read_subagent_messages; messages addressed to \"parent\" come back in this result's `messages`. Every sub-agent's full answer is archived; you get back its title, a reference, and the opening of its answer. When an answer is cut off, read the rest with " + spawnReadToolRef + " using the reference. Each result also carries a host-observed `status`, and when it produced no answer a `failure` class (no_task, depth_exceeded, no_tools, model_unresolved, timeout, cancelled, continuation_invalid, store, internal) so you can retry, switch role or escalate instead of guessing from the error text. Each result also reports the host-measured `usage` (tokens, requests, toolCalls, wallMs) and lists the files the sub-agent read and wrote, so you can open the exact ones yourself. Do not delegate reading a file you are about to edit: read it yourself. Use sub-agents for broad searches, for questions that need only a conclusion, and for independent work that can run in parallel. Sub-agents cannot start sub-agents."
}

func (s *Spawner) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "tasks":{
    "type":"array",
    "minItems":1,
    "maxItems":8,
    "description":"Independent tasks to run at the same time. At most 8 per call; beyond the session concurrency limit the extras wait in the slot queue rather than failing.",
    "items":{
      "type":"object",
      "properties":{
        "title":{"type":"string","description":"Short label for the task, shown to the user."},
        "task":{"type":"string","description":"What to find out. Be specific about the evidence or summary to return."},
        "tools":{"type":"array","items":{"type":"string"},"description":"Optional narrowing of the sub-agent tools (read_file, write_file, bash unless the role skill allows more)."},
        "role":{"type":"string","enum":` + roleEnumJSON(s.templates().RoleIDs()) + `,"description":"Role id from the bound team template; the worker loads that role's skill prompt and tool scope. Omit for the plain worker profile."},
        "model":{"type":"string","description":"Optional provider/model reference for this task, as returned by list_models (e.g. \"deepseek/deepseek-chat\"). Omit to inherit the sub-agent default."},
        "effort":{"type":"string","description":"Optional reasoning effort for the chosen model (e.g. low, medium, high, max). Omit for the model default."},
        "continue_from":{"type":"string","description":"Optional sa_... reference from a previous spawn_agents result: continue that sub-agent's conversation with this task instead of starting fresh."},
        "timeout_seconds":{"type":"integer","minimum":1,"maximum":7200,"description":"Optional wall-clock limit for this task in seconds; when it expires the task stops with failure class timeout. Omit for the session default."}
      },
      "required":["title","task"],
      "additionalProperties":false
    }
  }
},
"required":["tasks"],
"additionalProperties":false
}`)
}

// templates is the registry this spawner advertises in its role enum.
func (s *Spawner) templates() *team.Registry {
	if s != nil && s.runner != nil && s.runner.Templates != nil {
		return s.runner.Templates
	}
	return team.DefaultRegistry()
}

// roleEnumJSON is the role enum injected into the schema at construction time.
// The team registry is the kernel's single source of truth for role ids, so
// the enum is built from it rather than duplicated in the schema text.
func roleEnumJSON(ids []string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = `"` + id + `"`
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (*Spawner) ReadOnly() bool { return false }

func (*Spawner) PlanModeSafe() bool { return true }

func (*Spawner) CapabilityAliases() []string { return []string{"task:subagent"} }

func (*Spawner) ResolveProfile(args json.RawMessage) *event.Profile {
	var p struct {
		Tasks []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(args, &p); err != nil || len(p.Tasks) == 0 {
		return &event.Profile{Name: SpawnToolName}
	}
	return &event.Profile{Name: SpawnToolName, Count: len(p.Tasks)}
}

type spawnTask struct {
	Title          string   `json:"title"`
	Task           string   `json:"task"`
	Tools          []string `json:"tools"`
	Role           string   `json:"role"`
	Model          string   `json:"model"`
	Effort         string   `json:"effort"`
	ContinueFrom   string   `json:"continue_from"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

// Results reuse ResultEnvelope: the parent needs the run's status and failure
// class to choose a next step, not just the opening of an answer.

func (s *Spawner) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	if s == nil || s.runner == nil {
		return "", fmt.Errorf("sub-agents are not available in this session")
	}
	var p struct {
		Tasks []spawnTask `json:"tasks"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("arguments must be {tasks: [{title, task}]}: %w", err)
	}
	if len(p.Tasks) == 0 {
		return "", fmt.Errorf("tasks must not be empty")
	}
	if len(p.Tasks) > maxSpawnTasks {
		return "", fmt.Errorf("at most %d tasks per call", maxSpawnTasks)
	}
	for i, t := range p.Tasks {
		if strings.TrimSpace(t.Task) == "" {
			return "", fmt.Errorf("task %d has no task text", i+1)
		}
		if t.TimeoutSeconds < 0 || t.TimeoutSeconds > maxSpawnTimeoutSeconds {
			return "", fmt.Errorf("task %d timeout_seconds must be 1..%d (0 uses the session default)", i+1, maxSpawnTimeoutSeconds)
		}
	}
	head := min(max(spawnHeadBudget/len(p.Tasks), spawnHeadMin), spawnHeadMax)
	// Sibling messaging only exists for a real group: a single task keeps the
	// plain child tool set (and its own answer already reports to the parent).
	var mailbox *Mailbox
	addresses := make([]string, len(p.Tasks))
	if len(p.Tasks) > 1 {
		mailbox = NewMailbox()
		for i, t := range p.Tasks {
			addresses[i] = spawnAddress(t, i)
			mailbox.Register(addresses[i])
		}
	}
	results := make([]ResultEnvelope, len(p.Tasks))
	var wg sync.WaitGroup
	for i, t := range p.Tasks {
		taskCtx := ctx
		if mailbox != nil {
			taskCtx = WithMailbox(ctx, mailbox, addresses[i])
		}
		wg.Go(func() { results[i] = s.one(taskCtx, i, t, head) })
	}
	wg.Wait()
	payload := map[string]any{"agents": results}
	if mailbox != nil {
		if msgs := mailbox.Drain("parent"); len(msgs) > 0 {
			payload["messages"] = msgs
		}
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// spawnAddress is the name siblings and the parent use to address one task:
// its title, or task-<n> when the title is empty.
func spawnAddress(t spawnTask, index int) string {
	if title := strings.TrimSpace(t.Title); title != "" {
		return title
	}
	return fmt.Sprintf("task-%d", index+1)
}

func (s *Spawner) one(ctx context.Context, index int, t spawnTask, head int) ResultEnvelope {
	title := truncateRunes(strings.TrimSpace(t.Title), spawnTitleRunes)
	// The kernel assigns the profile: the model names a role from the bound
	// template, and the registry maps it. A role outside the template does not
	// break the turn — it falls back to the default profile and is flagged.
	role := strings.TrimSpace(t.Role)
	profile, roleInvalid := mapProfile(ctx, s.runner, role)
	out, err := s.runner.Run(ctx, RunSpec{Title: title, Task: t.Task, Kind: "task", Name: title, Tools: t.Tools, Model: strings.TrimSpace(t.Model), Effort: strings.TrimSpace(t.Effort), Index: index, Role: role, Profile: profile, ContinueFrom: strings.TrimSpace(t.ContinueFrom), Timeout: time.Duration(t.TimeoutSeconds) * time.Second})
	env := Envelope(title, out, err, head)
	env.Role, env.Profile, env.RoleInvalid = role, profile, roleInvalid
	return env
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}

// mapProfile is the kernel's role→profile assignment for one spawned task:
// the template the session's board is bound to (the registry's default when
// there is no board), the model-named role, and whether the role belongs to
// that template. An out-of-template role resolves to the default profile and
// is flagged, without breaking the turn; a nil runner resolves the same way.
func mapProfile(ctx context.Context, r *Runner, role string) (profile string, roleInvalid bool) {
	registry := team.DefaultRegistry()
	if r != nil && r.Templates != nil {
		registry = r.Templates
	}
	templateID := firstNonEmpty(TeamTemplateID(ctx, r), team.DefaultTemplateID)
	profile = registry.ProfileFor(templateID, role)
	_, roleOK := registry.Resolve(templateID, role)
	return profile, role != "" && !roleOK
}
