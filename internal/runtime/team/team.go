// Package team holds the team template registry: the mapping from a template's
// role ids to worker profiles, grants and write scopes. It is the kernel-side
// counterpart of the Team workbench (WS1): the model picks a role, the kernel
// maps it to a profile, and only the kernel assigns it — spawn_agents carries
// a role id, never a profile.
package team

import "sort"

// Role is one assignable position inside a template.
type Role struct {
	ID      string `json:"id"`
	Profile string `json:"profile"`
	Grant   string `json:"grant"`
	Writes  string `json:"writes,omitempty"`
}

// Template is one named team layout.
type Template struct {
	ID    string `json:"id"`
	Roles []Role `json:"roles"`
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

// defaultTemplate is the shipped template. Role IDs are the names the model
// passes to spawn_agents; Profile is the builtin skill each role aligns to, so
// every profile resolves to a real skill (tester→test, map→locate,
// analyze→research). One template keeps the schema's role enum and the
// frontend's role list on a single source of truth.
var defaultTemplate = Template{
	ID: "default",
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

// Template returns the template with the given id.
func LookupTemplate(id string) (Template, bool) {
	for _, t := range defaultTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// RoleIDs returns every role id the registry knows, sorted, for the
// spawn_agents schema's role enum.
func RoleIDs() []string {
	seen := map[string]bool{}
	var ids []string
	for _, t := range defaultTemplates {
		for _, r := range t.Roles {
			if !seen[r.ID] {
				seen[r.ID] = true
				ids = append(ids, r.ID)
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
func Resolve(templateID, roleID string) (profile string, ok bool) {
	t, found := LookupTemplate(templateID)
	if !found {
		return "", false
	}
	for _, r := range t.Roles {
		if r.ID == roleID {
			return r.Profile, true
		}
	}
	return "", false
}

// ProfileFor is Resolve with the DefaultProfile fallback: a missing template,
// an empty role id, or a role outside the template all resolve to the default
// profile, mirroring the pre-WS1 behavior of every worker becoming one
// member:worker.
func ProfileFor(templateID, roleID string) string {
	profile, ok := Resolve(templateID, roleID)
	if !ok || profile == "" {
		return DefaultProfile
	}
	return profile
}

// GrantFor is the authority envelope a role's tasks run under, as the
// registry spells it. An unknown role keeps the read grant: an unregistered
// role is not evidence that the work may write.
func GrantFor(templateID, roleID string) string {
	t, found := LookupTemplate(templateID)
	if !found {
		return GrantRead
	}
	for _, r := range t.Roles {
		if r.ID == roleID && r.Grant != "" {
			return r.Grant
		}
	}
	return GrantRead
}
