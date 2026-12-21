// Package modelinfo provides the read-only list_models tool: the model-facing
// view of the session's configured models and the effort levels each accepts.
// It lets the model choose a model or effort for a delegated task without
// guessing provider/model spellings.
package modelinfo

import (
	"context"
	"encoding/json"
	"sort"

	"reasonix/internal/contract/provider"
)

// Entry is one model the session can run.
type Entry struct {
	Ref           string   `json:"ref"`
	Model         string   `json:"model,omitempty"`
	DisplayName   string   `json:"display_name,omitempty"`
	Default       bool     `json:"default,omitempty"`
	Current       bool     `json:"current,omitempty"`
	Vision        bool     `json:"vision,omitempty"`
	Reasoning     bool     `json:"reasoning,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"default_effort,omitempty"`
	ContextWindow int      `json:"context_window,omitempty"`
}

// EntriesFromCatalog maps a provider catalog to list_models entries, marking
// the model the current session runs on.
func EntriesFromCatalog(catalog []provider.Descriptor, current string) []Entry {
	out := make([]Entry, 0, len(catalog))
	for _, d := range catalog {
		ref := d.Ref
		if ref == "" {
			continue
		}
		out = append(out, Entry{
			Ref:           ref,
			Model:         d.Model,
			DisplayName:   d.DisplayName,
			Default:       d.Default,
			Current:       ref == current,
			Vision:        d.Vision,
			Reasoning:     d.Reasoning,
			Efforts:       append([]string(nil), d.Efforts...),
			DefaultEffort: d.DefaultEffort,
			ContextWindow: d.ContextWindow,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

// ListModelsTool reads the session's model catalog.
type ListModelsTool struct {
	catalog func() []Entry
}

// NewListModelsTool builds the tool over a live catalog function.
func NewListModelsTool(catalog func() []Entry) *ListModelsTool {
	return &ListModelsTool{catalog: catalog}
}

func (*ListModelsTool) Name() string { return "list_models" }

func (*ListModelsTool) Description() string {
	return "List the models this session can run, with the effort levels each supports. Each `ref` is what spawn_agents' `model` field accepts (provider/model); append a supported effort level in `effort`. Read-only: it does not switch the current session's model. Use it before choosing a non-default model or effort for a delegated task."
}

func (*ListModelsTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (*ListModelsTool) ReadOnly() bool { return true }

func (*ListModelsTool) PlanModeSafe() bool { return true }

func (t *ListModelsTool) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	entries := []Entry{}
	if t != nil && t.catalog != nil {
		if got := t.catalog(); got != nil {
			entries = got
		}
	}
	current := ""
	for _, e := range entries {
		if e.Current {
			current = e.Ref
			break
		}
	}
	out, err := json.Marshal(map[string]any{"current": current, "models": entries})
	if err != nil {
		return "", err
	}
	return string(out), nil
}
