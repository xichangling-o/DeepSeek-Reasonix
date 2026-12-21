// Package team holds the team template registry: the mapping from a template's
// role ids to worker profiles, grants and write scopes. The model picks a role,
// the kernel maps it to a profile, and only the kernel assigns it — spawn_agents
// carries a role id, never a profile.
//
// The built-in "default" template ships with Reasonix. Users and projects add
// templates as JSON under <home>/teams/*.json and <workspace>/.reasonix/teams/*.json.
package team

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Role is one assignable position inside a template.
type Role struct {
	ID      string `json:"id"`
	Profile string `json:"profile"`
	Grant   string `json:"grant"`
	Writes  string `json:"writes,omitempty"`
}

// Template is one named team layout.
type Template struct {
	ID          string `json:"id"`
	Description string `json:"description,omitempty"`
	Roles       []Role `json:"roles"`
}

// Grants follow the execution-graph vocabulary (agentgraph.Grant): "read" or
// "write". Only the two roles the design document names as writing carry
// write; every other role keeps the read grant.
const (
	GrantRead  = "read"
	GrantWrite = "write"
)

// DefaultProfile is the profile every role outside the registry falls back to.
// It is the same name the pre-WS1 view used for every worker, so an
// unbound or out-of-template role changes nothing about what the UI shows.
const DefaultProfile = "worker"

// DefaultTemplateID is the built-in template's id and the template a session
// uses when its board never chose one.
const DefaultTemplateID = "default"

// defaultTemplate is the shipped template. Role IDs are the names the model
// passes to spawn_agents; Profile is the builtin skill each role aligns to, so
// every profile resolves to a real skill (tester→test, map→locate,
// analyze→research). One template keeps the schema's role enum and the
// frontend's role list on a single source of truth.
var defaultTemplate = Template{
	ID: DefaultTemplateID,
	Roles: []Role{
		{ID: "explore", Profile: "explore", Grant: GrantRead},
		{ID: "review", Profile: "review", Grant: GrantRead},
		{ID: "tester", Profile: "test", Grant: GrantRead},
		{ID: "map", Profile: "locate", Grant: GrantRead},
		{ID: "analyze", Profile: "research", Grant: GrantRead},
		{ID: "plan", Profile: "plan", Grant: GrantRead},
		{ID: "write-up", Profile: "write-up", Grant: GrantRead},
		{ID: "verify", Profile: "verify", Grant: GrantRead},
		{ID: "coder", Profile: "coder", Grant: GrantWrite},
		{ID: "refactor", Profile: "refactor", Grant: GrantWrite, Writes: "write paths leased by the session"},
	},
}

// defaultTemplates is the registry's template list. A fresh slice each call so
// callers cannot mutate the shared set.
var defaultTemplates = []Template{defaultTemplate}

// Registry is a resolved set of templates. A nil *Registry and an empty one
// answer from the built-in default template, so callers never need a special
// case for an unconfigured session.
type Registry struct {
	templates []Template
}

// NewRegistry builds a registry from templates. The built-in default template
// is always kept when the input does not supply one, so role resolution stays
// total and a custom registry can never remove the default roles.
func NewRegistry(templates ...Template) *Registry {
	out := make([]Template, 0, len(templates)+1)
	hasDefault := false
	for _, t := range templates {
		if strings.TrimSpace(t.ID) == "" {
			continue
		}
		if t.ID == DefaultTemplateID {
			hasDefault = true
		}
		out = append(out, cloneTemplate(t))
	}
	if !hasDefault {
		out = append(out, cloneTemplate(defaultTemplate))
	}
	return &Registry{templates: out}
}

// DefaultRegistry returns the built-in registry.
func DefaultRegistry() *Registry {
	return &Registry{templates: defaultTemplates}
}

func cloneTemplate(t Template) Template {
	t.Roles = append([]Role(nil), t.Roles...)
	return t
}

// Templates returns a copy of every template in the registry, sorted by id.
func (r *Registry) Templates() []Template {
	src := r.list()
	out := make([]Template, 0, len(src))
	for _, t := range src {
		out = append(out, cloneTemplate(t))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) list() []Template {
	if r == nil || len(r.templates) == 0 {
		return defaultTemplates
	}
	return r.templates
}

// LookupTemplate returns the template with the given id.
func (r *Registry) LookupTemplate(id string) (Template, bool) {
	for _, t := range r.list() {
		if t.ID == id {
			return cloneTemplate(t), true
		}
	}
	return Template{}, false
}

// RoleIDs returns every role id the registry knows across all templates,
// sorted, for the spawn_agents schema's role enum.
func (r *Registry) RoleIDs() []string {
	seen := map[string]bool{}
	var ids []string
	for _, t := range r.list() {
		for _, role := range t.Roles {
			if !seen[role.ID] {
				seen[role.ID] = true
				ids = append(ids, role.ID)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// Resolve maps a role id to its profile within a template. The second return
// value reports whether the role belongs to the template; a role the model
// named that the template does not carry resolves to false and the caller
// falls back to DefaultProfile rather than erroring the turn.
func (r *Registry) Resolve(templateID, roleID string) (string, bool) {
	t, found := r.LookupTemplate(templateID)
	if !found {
		return "", false
	}
	for _, role := range t.Roles {
		if role.ID == roleID {
			return role.Profile, true
		}
	}
	return "", false
}

// ProfileFor is Resolve with the DefaultProfile fallback: a missing template,
// an empty role id, or a role outside the template all resolve to the default
// profile, mirroring the pre-WS1 behavior of every worker becoming one
// member:worker.
func (r *Registry) ProfileFor(templateID, roleID string) string {
	profile, ok := r.Resolve(templateID, roleID)
	if !ok || profile == "" {
		return DefaultProfile
	}
	return profile
}

// GrantFor is the authority envelope a role's tasks run under, as the
// registry spells it. An unknown role keeps the read grant: an unregistered
// role is not evidence that the work may write.
func (r *Registry) GrantFor(templateID, roleID string) string {
	t, found := r.LookupTemplate(templateID)
	if !found {
		return GrantRead
	}
	for _, role := range t.Roles {
		if role.ID == roleID && role.Grant != "" {
			return role.Grant
		}
	}
	return GrantRead
}

// LookupTemplate returns the built-in registry's template with the given id.
func LookupTemplate(id string) (Template, bool) { return DefaultRegistry().LookupTemplate(id) }

// RoleIDs returns every role id the built-in registry knows.
func RoleIDs() []string { return DefaultRegistry().RoleIDs() }

// Resolve maps a role id to its profile within a template.
func Resolve(templateID, roleID string) (string, bool) {
	return DefaultRegistry().Resolve(templateID, roleID)
}

// ProfileFor is Resolve with the DefaultProfile fallback.
func ProfileFor(templateID, roleID string) string {
	return DefaultRegistry().ProfileFor(templateID, roleID)
}

// GrantFor is the authority envelope a role's tasks run under.
func GrantFor(templateID, roleID string) string {
	return DefaultRegistry().GrantFor(templateID, roleID)
}

// Options locates the template files a session loads.
type Options struct {
	WorkspaceRoot string
	HomeDir       string
}

// Load builds a session registry from the built-in templates plus the user's
// global templates (<home>/teams/*.json) and project templates
// (<workspace>/.reasonix/teams/*.json); later scopes override earlier ids.
// Invalid files are skipped and reported as warnings.
func Load(opts Options) (*Registry, []string) {
	templates := map[string]Template{}
	var order []string
	add := func(t Template) {
		if _, exists := templates[t.ID]; !exists {
			order = append(order, t.ID)
		}
		templates[t.ID] = cloneTemplate(t)
	}
	add(defaultTemplate)
	var warnings []string
	loadDir := func(dir, label string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				warnings = append(warnings, fmt.Sprintf("%s team templates: %v", label, err))
			}
			return
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			loaded, err := loadFile(path)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %v", path, err))
				continue
			}
			for _, t := range loaded {
				add(t)
			}
		}
	}
	loadDir(filepath.Join(opts.HomeDir, "teams"), "global")
	loadDir(filepath.Join(opts.WorkspaceRoot, ".reasonix", "teams"), "project")
	out := make([]Template, 0, len(order))
	for _, id := range order {
		out = append(out, templates[id])
	}
	return NewRegistry(out...), warnings
}

func loadFile(path string) ([]Template, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	var templates []Template
	switch {
	case strings.HasPrefix(trimmed, "["):
		if err := json.Unmarshal(data, &templates); err != nil {
			return nil, fmt.Errorf("decode team templates: %w", err)
		}
	default:
		var one Template
		if err := json.Unmarshal(data, &one); err != nil {
			return nil, fmt.Errorf("decode team template: %w", err)
		}
		templates = []Template{one}
	}
	if len(templates) == 0 {
		return nil, fmt.Errorf("no team template in file")
	}
	for i := range templates {
		if err := Validate(templates[i]); err != nil {
			return nil, err
		}
		templates[i] = normalizeTemplate(templates[i])
	}
	return templates, nil
}

// Validate reports why a template is not usable, or nil when it is.
func Validate(t Template) error {
	if !validID(t.ID) {
		return fmt.Errorf("team template id %q must be letters, digits, '_', '-' or '.'", t.ID)
	}
	if len(t.Roles) == 0 {
		return fmt.Errorf("team template %q has no roles", t.ID)
	}
	seen := map[string]bool{}
	for i, role := range t.Roles {
		if !validID(role.ID) {
			return fmt.Errorf("team template %q role %d id %q must be letters, digits, '_', '-' or '.'", t.ID, i+1, role.ID)
		}
		if seen[role.ID] {
			return fmt.Errorf("team template %q repeats role %q", t.ID, role.ID)
		}
		seen[role.ID] = true
		if strings.TrimSpace(role.Profile) == "" {
			return fmt.Errorf("team template %q role %q has no profile", t.ID, role.ID)
		}
		switch strings.TrimSpace(role.Grant) {
		case "", GrantRead, GrantWrite:
		default:
			return fmt.Errorf("team template %q role %q grant %q must be %q or %q", t.ID, role.ID, role.Grant, GrantRead, GrantWrite)
		}
	}
	return nil
}

func normalizeTemplate(t Template) Template {
	t.ID = strings.TrimSpace(t.ID)
	t.Description = strings.TrimSpace(t.Description)
	roles := make([]Role, 0, len(t.Roles))
	for _, role := range t.Roles {
		role.ID = strings.TrimSpace(role.ID)
		role.Profile = strings.TrimSpace(role.Profile)
		role.Grant = strings.TrimSpace(role.Grant)
		if role.Grant == "" {
			role.Grant = GrantRead
		}
		if role.Grant != GrantWrite {
			role.Writes = ""
		}
		roles = append(roles, role)
	}
	t.Roles = roles
	return t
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
