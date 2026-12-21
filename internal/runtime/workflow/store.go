package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Scope names where a saved workflow lives.
const (
	ScopeProject = "project"
	ScopeGlobal  = "global"
)

// SavedWorkflow is one stored workflow file.
type SavedWorkflow struct {
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	Path   string `json:"path"`
	Stages int    `json:"stages"`
	Tasks  int    `json:"tasks"`
}

// projectDir is <workspace>/.reasonix/workflows; globalDir is <home>/workflows.
func projectDir(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	return filepath.Join(root, ".reasonix", "workflows")
}

func globalDir(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "workflows")
}

func validWorkflowName(name string) bool {
	return validID(strings.TrimSpace(name)) && !strings.Contains(name, "..")
}

// Save writes def under name in scope. An existing file is replaced only when
// replace is true.
func Save(root, home, name, scope string, def Definition, replace bool) (SavedWorkflow, error) {
	name = strings.TrimSpace(name)
	if !validWorkflowName(name) {
		return SavedWorkflow{}, fmt.Errorf("workflow name %q must be letters, digits, '_', '-' or '.'", name)
	}
	v := strings.ToLower(strings.TrimSpace(scope))
	if v == "" {
		v = ScopeProject
	}
	var dir string
	switch v {
	case ScopeProject:
		dir = projectDir(root)
		if dir == "" {
			return SavedWorkflow{}, fmt.Errorf("project scope needs a workspace folder")
		}
	case ScopeGlobal:
		dir = globalDir(home)
		if dir == "" {
			return SavedWorkflow{}, fmt.Errorf("global scope needs a Reasonix home directory")
		}
	default:
		return SavedWorkflow{}, fmt.Errorf("scope must be %q or %q", ScopeProject, ScopeGlobal)
	}
	def.Name = name
	if err := Validate(def); err != nil {
		return SavedWorkflow{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return SavedWorkflow{}, fmt.Errorf("workflow store: %w", err)
	}
	path := filepath.Join(dir, name+".json")
	if _, err := os.Stat(path); err == nil && !replace {
		return SavedWorkflow{}, fmt.Errorf("workflow %q already exists at %s; pass replace=true to overwrite it", name, path)
	}
	data, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		return SavedWorkflow{}, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return SavedWorkflow{}, fmt.Errorf("workflow store: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return SavedWorkflow{}, fmt.Errorf("workflow store: %w", err)
	}
	return SavedWorkflow{Name: name, Scope: v, Path: path, Stages: len(def.Stages), Tasks: countTasks(def)}, nil
}

// Load resolves name from the project scope first, then the global scope.
func Load(root, home, name string) (Definition, string, error) {
	name = strings.TrimSpace(name)
	if !validWorkflowName(name) {
		return Definition{}, "", fmt.Errorf("workflow name %q must be letters, digits, '_', '-' or '.'", name)
	}
	for _, dir := range []string{projectDir(root), globalDir(home)} {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, name+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var def Definition
		if err := json.Unmarshal(data, &def); err != nil {
			return Definition{}, "", fmt.Errorf("workflow %q at %s: %w", name, path, err)
		}
		if def.Name == "" {
			def.Name = name
		}
		if err := Validate(def); err != nil {
			return Definition{}, "", fmt.Errorf("workflow %q at %s: %w", name, path, err)
		}
		return def, path, nil
	}
	return Definition{}, "", fmt.Errorf("workflow %q was not found in project or global scope", name)
}

// List returns every saved workflow, project scope shadowing a global file with
// the same name, sorted by name.
func List(root, home string) []SavedWorkflow {
	byName := map[string]SavedWorkflow{}
	for _, pair := range []struct {
		dir   string
		scope string
	}{
		{globalDir(home), ScopeGlobal},
		{projectDir(root), ScopeProject},
	} {
		if pair.dir == "" {
			continue
		}
		entries, err := os.ReadDir(pair.dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
				continue
			}
			path := filepath.Join(pair.dir, entry.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var def Definition
			if err := json.Unmarshal(data, &def); err != nil || Validate(def) != nil {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			byName[name] = SavedWorkflow{Name: name, Scope: pair.scope, Path: path, Stages: len(def.Stages), Tasks: countTasks(def)}
		}
	}
	out := make([]SavedWorkflow, 0, len(byName))
	for _, wf := range byName {
		out = append(out, wf)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func countTasks(def Definition) int {
	total := 0
	for _, st := range def.Stages {
		total += len(st.Tasks)
	}
	return total
}
