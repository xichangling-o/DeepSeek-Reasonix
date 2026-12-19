package delegation

import (
	"slices"
	"strings"

	"reasonix/internal/ext/skill"
	"reasonix/internal/platform/environment"
	"reasonix/internal/runtime/team"
)

type ProfileDefinition struct {
	Name                   string
	Body                   string
	AllowedTools           []string
	Model                  string
	Effort                 string
	ReadOnly               bool
	Invocation             string
	DisableModelInvocation bool
	NamedBuiltin           bool
}

type ProfileLookup func(name string) (ProfileDefinition, bool)

func ProfileFromSkill(sk skill.Skill) ProfileDefinition {
	return ProfileDefinition{
		Name:                   sk.Name,
		Body:                   sk.Body,
		AllowedTools:           sk.AllowedTools,
		Model:                  sk.Model,
		Effort:                 sk.Effort,
		ReadOnly:               sk.ReadOnly,
		Invocation:             sk.Invocation,
		DisableModelInvocation: sk.DisableModelInvocation,
		NamedBuiltin:           NamedBuiltinProfile(sk.Name),
	}
}

func NamedBuiltinProfile(name string) bool {
	switch strings.TrimSpace(name) {
	case "explore", "locate", "research", "review", "security-review", "security_review":
		return true
	default:
		return false
	}
}

// profileFor resolves the skill behind a kernel-assigned role profile. The
// default worker profile is the pre-skill fallback for an omitted or
// out-of-template role, so it never loads a skill of the same name.
func (r *Runner) profileFor(spec RunSpec) (ProfileDefinition, bool) {
	if r == nil || r.ProfileLookup == nil {
		return ProfileDefinition{}, false
	}
	profile := strings.TrimSpace(spec.Profile)
	if profile == "" || profile == team.DefaultProfile {
		return ProfileDefinition{}, false
	}
	return r.ProfileLookup(profile)
}

// narrowProfileTools scopes a profile-backed worker to its skill's allowed
// tools, narrowed by any tools the task named. An empty result means the task
// asked for a subset outside the skill's scope — not "no restriction".
func narrowProfileTools(allowed, requested []string) []string {
	if len(requested) == 0 {
		return append([]string(nil), allowed...)
	}
	out := make([]string, 0, len(allowed))
	for _, name := range allowed {
		if slices.Contains(requested, name) {
			out = append(out, name)
		}
	}
	return out
}

// profilePrompt is the skill body plus the workspace facts every child needs
// and none should have to spend a round discovering.
func profilePrompt(body, root string) string {
	vcs := environment.WorkspaceVCS(root)
	if vcs == "" {
		vcs = "none (not a repository)"
	}
	return strings.TrimSpace(body) + "\n\n## Workspace\n\n- Version control: " + vcs + "\n"
}
