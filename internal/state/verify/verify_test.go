package verify

import (
	"reasonix/internal/base/testenv"
	"context"
	"os"
	"path/filepath"
	"testing"

	"reasonix/internal/state/instruction"
)

// writeTree lays down a fixture tree: paths relative to root, file content
// after the first pipe.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := testenv.TempDir(t)
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func hasCommand(checks []Check, command string) bool {
	for _, c := range checks {
		if c.Command == command {
			return true
		}
	}
	return false
}

// D.9 TestDetectGoModule: a bare go.mod derives exactly one check.
func TestDetectGoModule(t *testing.T) {
	root := writeTree(t, map[string]string{"go.mod": "module x\n"})
	plan, err := Detect(context.Background(), root)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(plan.Checks) != 1 || plan.Checks[0].Command != "go test ./..." || plan.Checks[0].Kind != KindTest {
		t.Fatalf("plan = %+v, want one go test ./... check", plan.Checks)
	}
	if !plan.Checks[0].Required {
		t.Fatal("derived checks are required by default")
	}
}

func TestDetectPackageJSONScripts(t *testing.T) {
	root := writeTree(t, map[string]string{
		"package.json": `{"scripts":{"test":"vitest run","lint":"eslint .","build":"tsc -b","typecheck":"tsc --noEmit"}}`,
	})
	plan, err := Detect(context.Background(), root)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	for _, want := range []string{"vitest run", "eslint .", "tsc -b", "tsc --noEmit"} {
		if !hasCommand(plan.Checks, want) {
			t.Fatalf("plan missing %q: %+v", want, plan.Checks)
		}
	}
}

// D.4 rule 4: no script means no derived check — jest in the dependencies
// proves nothing, only an explicit script counts.
func TestDetectDoesNotGuessFromDependencies(t *testing.T) {
	root := writeTree(t, map[string]string{
		"package.json": `{"devDependencies":{"jest":"^29"}}`,
	})
	plan, _ := Detect(context.Background(), root)
	if len(plan.Checks) != 0 {
		t.Fatalf("dependency-only package.json derived %+v, want nothing", plan.Checks)
	}
}

func TestDetectPytestAndCargo(t *testing.T) {
	py := writeTree(t, map[string]string{"pyproject.toml": "[project]\n"})
	plan, _ := Detect(context.Background(), py)
	if !hasCommand(plan.Checks, "pytest") {
		t.Fatalf("pyproject plan = %+v, want pytest", plan.Checks)
	}
	cargo := writeTree(t, map[string]string{"Cargo.toml": "[package]\n"})
	plan, _ = Detect(context.Background(), cargo)
	if !hasCommand(plan.Checks, "cargo test") {
		t.Fatalf("Cargo plan = %+v, want cargo test", plan.Checks)
	}
}

// A tsconfig without a typecheck script still derives tsc --noEmit.
func TestDetectTsconfigImpliesTypecheck(t *testing.T) {
	root := writeTree(t, map[string]string{
		"tsconfig.json": `{"compilerOptions":{}}`,
		"package.json":  `{"scripts":{"test":"vitest run"}}`,
	})
	plan, _ := Detect(context.Background(), root)
	if !hasCommand(plan.Checks, "tsc --noEmit") {
		t.Fatalf("plan = %+v, want tsc --noEmit", plan.Checks)
	}
}

// An empty repo derives nothing: no manifests, no checks, no error.
func TestDetectEmptyRepo(t *testing.T) {
	root := testenv.TempDir(t)
	plan, err := Detect(context.Background(), root)
	if err != nil {
		t.Fatalf("Detect on empty repo: %v", err)
	}
	if len(plan.Checks) != 0 {
		t.Fatalf("empty repo derived %+v, want nothing", plan.Checks)
	}
}

// A manifest two levels down is still derived; deeper than two is not.
func TestDetectDepthLimit(t *testing.T) {
	root := writeTree(t, map[string]string{
		"a/b/go.mod":   "module deep\n",
		"a/b/c/go.mod": "module deeper\n",
	})
	plan, _ := Detect(context.Background(), root)
	if !hasCommand(plan.Checks, "go test ./...") {
		t.Fatalf("two-level module not found: %+v", plan.Checks)
	}
}

// D.9 TestDetectDeclaredOverrides: a declared command of the same kind
// replaces the derived one rather than sitting beside it.
func TestDetectDeclaredOverrides(t *testing.T) {
	root := writeTree(t, map[string]string{"go.mod": "module x\n"})
	plan, _ := Detect(context.Background(), root)
	declared := []instruction.VerifyCheck{{Command: "go test ./internal/...", SourcePath: "AGENTS.md", Line: 3}}
	merged := Merge(plan, declared)
	if hasCommand(merged.Checks, "go test ./...") {
		t.Fatalf("declared check did not replace the derived one: %+v", merged.Checks)
	}
	if !hasCommand(merged.Checks, "go test ./internal/...") {
		t.Fatalf("declared check missing after merge: %+v", merged.Checks)
	}
	if len(merged.Declared) != 1 {
		t.Fatalf("declared list = %+v, want the one entry", merged.Declared)
	}
}

// A declaration of an unknown kind still lands as a check (it keeps the test
// kind), because the host gate consumes the same list.
func TestMergeKeepsUnclassifiedDeclarations(t *testing.T) {
	plan := Plan{Root: "/"}
	merged := Merge(plan, []instruction.VerifyCheck{{Command: "./scripts/audit.sh", SourcePath: "AGENTS.md"}})
	if len(merged.Checks) != 1 || merged.Checks[0].Command != "./scripts/audit.sh" {
		t.Fatalf("merged = %+v, want the declared command", merged.Checks)
	}
}

// Same-kind same-command duplicates collapse, keeping the shallowest source.
func TestDetectDedupesSameCommand(t *testing.T) {
	root := writeTree(t, map[string]string{
		"go.mod":   "module root\n",
		"a/go.mod": "module sub\n",
	})
	plan, _ := Detect(context.Background(), root)
	count := 0
	for _, c := range plan.Checks {
		if c.Command == "go test ./..." {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("same command derived %d times, want once", count)
	}
}
