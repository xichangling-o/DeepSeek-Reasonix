// Package verify derives the project's verification checklist from its
// structure (WS2). It is the layer the prompt used to carry: which commands
// prove the work, derived in code, from the files at the project root.
//
// The output reuses instruction.VerifyCheck — the type the declarative
// "Reasonix host checks" section already feeds the host — so declared and
// derived checks flow down one channel and no second check type appears.
package verify

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"reasonix/internal/state/instruction"
)

// Kind classifies a check by what it proves. The order here is the output
// order Detect uses: typecheck, lint, test, build.
type Kind string

const (
	KindTest      Kind = "test"
	KindTypecheck Kind = "typecheck"
	KindLint      Kind = "lint"
	KindBuild     Kind = "build"
)

// Check is one derived check on the plan.
type Check struct {
	ID       string `json:"id"`
	Kind     Kind   `json:"kind"`
	Command  string `json:"command"`
	Source   string `json:"source"`
	Required bool   `json:"required"`
}

// Plan is what the host will run to verify work in a project root.
type Plan struct {
	Root     string                    `json:"root"`
	Checks   []Check                   `json:"checks"`
	Declared []instruction.VerifyCheck `json:"declared,omitempty"`
}

// Detect walks the project root's manifest files and derives the checks the
// structure implies. Only explicit scripts count: a package.json without a
// test script does not get a guessed command because jest happened to be in
// its dependencies (AGENT_EVOLUTION_V2 D.4 rule 4).
func Detect(ctx context.Context, root string) (Plan, error) {
	plan := Plan{Root: root}
	// From the root down at most two levels (D.4 rule 1). A go.work splits the
	// tree into per-module plans, each derived separately; the root no longer
	// merges a command across modules.
	dirs := rootAndTwoLevels(root)
	for _, dir := range dirs {
		plan.Checks = append(plan.Checks, detectDir(dir)...)
	}
	plan.Checks = dedupe(plan.Checks)
	return plan, nil
}

// Merge folds declared checks (from the "Reasonix host checks" section) over
// the derived plan: a declaration of the same kind wins, and it replaces the
// derived entry rather than sitting beside it (D.4 rule 5). Same-command
// duplicates are dropped.
func Merge(plan Plan, declared []instruction.VerifyCheck) Plan {
	plan.Declared = append([]instruction.VerifyCheck(nil), declared...)
	if len(declared) == 0 {
		return plan
	}
	out := make([]Check, 0, len(plan.Checks))
	for _, check := range plan.Checks {
		replaced := false
		for _, dec := range declared {
			if kindOfDeclaration(dec, check) {
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, check)
		}
	}
	for _, dec := range declared {
		out = append(out, Check{
			ID:       checkID(string(kindOf(dec)), dec.Command),
			Kind:     kindOf(dec),
			Command:  dec.Command,
			Source:   dec.SourcePath,
			Required: true,
		})
	}
	out = dedupeCommand(out)
	sortChecks(out)
	return Plan{Root: plan.Root, Checks: out, Declared: plan.Declared}
}

// kindOf classifies a declared check by reading its command: the same
// vocabulary Detect uses, so declared and derived checks share one set of
// kinds.
func kindOf(dec instruction.VerifyCheck) Kind {
	cmd := strings.TrimSpace(dec.Command)
	switch {
	case strings.Contains(cmd, "test"):
		return KindTest
	case strings.Contains(cmd, "tsc") || strings.Contains(cmd, "typecheck"):
		return KindTypecheck
	case strings.Contains(cmd, "lint"):
		return KindLint
	case strings.Contains(cmd, "build"):
		return KindBuild
	default:
		// A declared command the classifier cannot name is still a check: it
		// keeps the test kind, the kind the host gate consumes.
		return KindTest
	}
}

// kindOfDeclaration reports whether a declared check replaces a derived one:
// same kind means the declaration wins.
func kindOfDeclaration(dec instruction.VerifyCheck, derived Check) bool {
	return kindOf(dec) == derived.Kind
}

// rootAndTwoLevels lists the root and the directories at most two levels
// below it that could carry a manifest (D.4 rule 1). Manifests deeper than
// two levels are not derived checks.
func rootAndTwoLevels(root string) []string {
	dirs := []string{root}
	entries, err := os.ReadDir(root)
	if err != nil {
		return dirs
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sub := filepath.Join(root, e.Name())
		dirs = append(dirs, sub)
		subs, err := os.ReadDir(sub)
		if err != nil {
			continue
		}
		for _, s := range subs {
			if s.IsDir() && !strings.HasPrefix(s.Name(), ".") {
				dirs = append(dirs, filepath.Join(sub, s.Name()))
			}
		}
	}
	return dirs
}

// detectDir derives the checks one directory's manifests imply.
func detectDir(dir string) []Check {
	var checks []Check
	// go.mod -> go test ./...
	if fileExists(dir, "go.mod") {
		checks = append(checks, Check{
			ID: checkID(string(KindTest), "go test ./..."), Kind: KindTest,
			Command: "go test ./...", Source: filepath.Join(dir, "go.mod"), Required: true,
		})
	}
	// package.json -> its declared scripts, and only declared ones.
	if cmd, ok := packageJSONScript(dir, "test"); ok {
		checks = append(checks, Check{ID: checkID(string(KindTest), cmd), Kind: KindTest, Command: cmd, Source: filepath.Join(dir, "package.json"), Required: true})
	}
	if cmd, ok := packageJSONScript(dir, "typecheck"); ok {
		checks = append(checks, Check{ID: checkID(string(KindTypecheck), cmd), Kind: KindTypecheck, Command: cmd, Source: filepath.Join(dir, "package.json"), Required: true})
	}
	if cmd, ok := packageJSONScript(dir, "lint"); ok {
		checks = append(checks, Check{ID: checkID(string(KindLint), cmd), Kind: KindLint, Command: cmd, Source: filepath.Join(dir, "package.json"), Required: true})
	}
	if cmd, ok := packageJSONScript(dir, "build"); ok {
		checks = append(checks, Check{ID: checkID(string(KindBuild), cmd), Kind: KindBuild, Command: cmd, Source: filepath.Join(dir, "package.json"), Required: true})
	}
	// A tsconfig without a typecheck script still means tsc --noEmit.
	if fileExists(dir, "tsconfig.json") {
		if _, hasScript := packageJSONScript(dir, "typecheck"); !hasScript {
			checks = append(checks, Check{ID: checkID(string(KindTypecheck), "tsc --noEmit"), Kind: KindTypecheck, Command: "tsc --noEmit", Source: filepath.Join(dir, "tsconfig.json"), Required: true})
		}
	}
	// pyproject.toml or pytest.ini -> pytest.
	if fileExists(dir, "pyproject.toml") || fileExists(dir, "pytest.ini") {
		checks = append(checks, Check{ID: checkID(string(KindTest), "pytest"), Kind: KindTest, Command: "pytest", Source: filepath.Join(dir, "pyproject.toml"), Required: true})
	}
	// Cargo.toml -> cargo test.
	if fileExists(dir, "Cargo.toml") {
		checks = append(checks, Check{ID: checkID(string(KindTest), "cargo test"), Kind: KindTest, Command: "cargo test", Source: filepath.Join(dir, "Cargo.toml"), Required: true})
	}
	return checks
}

// packageJSONScript reads one script from a package.json. A missing script is
// an absence, not an error: no script means no derived check from that slot.
func packageJSONScript(dir, script string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", false
	}
	cmd := strings.TrimSpace(pkg.Scripts[script])
	return cmd, cmd != ""
}

// dedupe drops same-kind same-command checks, keeping the shallowest source
// (D.4 rule 3): the root's check wins over a subdirectory's.
func dedupe(checks []Check) []Check {
	best := map[string]Check{}
	var order []string
	for _, c := range checks {
		key := string(c.Kind) + "\x00" + c.Command
		if prev, ok := best[key]; ok {
			if depthOf(c.Source) < depthOf(prev.Source) {
				best[key] = c
			}
		} else {
			best[key] = c
			order = append(order, key)
		}
	}
	out := make([]Check, 0, len(order))
	for _, key := range order {
		out = append(out, best[key])
	}
	return out
}

// dedupeCommand is dedupe without the kind split, used after Merge folds
// declared checks in.
func dedupeCommand(checks []Check) []Check {
	seen := map[string]bool{}
	out := make([]Check, 0, len(checks))
	for _, c := range checks {
		if seen[c.Command] {
			continue
		}
		seen[c.Command] = true
		out = append(out, c)
	}
	return out
}

func depthOf(path string) int {
	if path == "" {
		return 0
	}
	return strings.Count(filepath.ToSlash(path), "/")
}

func fileExists(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !info.IsDir()
}

func checkID(kind, command string) string {
	return kind + ":" + command
}

// sortChecks is the stable output order: kind in typecheck, lint, test, build
// order; within a kind, by source path (D.4 rule 6).
func sortChecks(checks []Check) {
	rank := map[Kind]int{KindTypecheck: 0, KindLint: 1, KindTest: 2, KindBuild: 3}
	sort.SliceStable(checks, func(i, j int) bool {
		if rank[checks[i].Kind] != rank[checks[j].Kind] {
			return rank[checks[i].Kind] < rank[checks[j].Kind]
		}
		return checks[i].Source < checks[j].Source
	})
}
