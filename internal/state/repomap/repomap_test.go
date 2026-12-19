package repomap

import (
	"reasonix/internal/base/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRepo lays down a Go repository fixture: each key is a slash-relative
// path with its content.
func writeRepo(t *testing.T, files map[string]string) string {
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

func TestBuildGoImportGraph(t *testing.T) {
	root := writeRepo(t, map[string]string{
		"go.mod":                        "module example.com/repo\n",
		"internal/session/control/a.go": "package control\n\nimport \"example.com/repo/internal/runtime/agent\"\n",
		"internal/runtime/agent/b.go":   "package agent\n",
		// A test module that imports another module is the edge kind "tests".
		// A test inside its own module names no module but its own, so it
		// carries no edge: its coverage is the module it already belongs to.
		"internal/integration/suite_test.go": "package integration\n\nimport \"example.com/repo/internal/runtime/agent\"\n",
	})
	m, err := Build(root, Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(m.Modules) != 3 {
		t.Fatalf("modules = %+v, want three", m.Modules)
	}
	var importCount, testCount int
	for _, e := range m.Edges {
		switch e.Kind {
		case "imports":
			importCount++
			if e.From != "internal/session/control" || e.To != "internal/runtime/agent" {
				t.Fatalf("import edge = %+v", e)
			}
		case "tests":
			testCount++
		}
	}
	if importCount != 1 || testCount != 1 {
		t.Fatalf("edges = %+v, want one of each kind", m.Edges)
	}
	// Degradation is explicit, not silent: the MVP runs without LSP.
	if len(m.Degraded) == 0 {
		t.Fatal("build did not record its degradation")
	}
}

func TestRenderStable(t *testing.T) {
	m := &Map{
		Schema: Schema, Root: "/repo",
		Modules: []Module{
			{Path: "internal/runtime/agent", Language: "go", Files: 3},
			{Path: "internal/session/control", Language: "go", Files: 31, Deps: []string{"internal/runtime/agent"}},
			{Path: "cmd/reasonix", Language: "go", Files: 2},
		},
		Edges: []Edge{
			{From: "internal/session/control", To: "internal/runtime/agent", Kind: "imports"},
		},
	}
	first := Render(m, 512)
	second := Render(m, 512)
	if first != second {
		t.Fatal("two renders of the same map differ: the render must be byte-stable")
	}
	if !strings.Contains(first, "## Repository map") {
		t.Fatalf("render = %q, missing the header", first)
	}
	if !strings.Contains(first, "truncated: false") {
		t.Fatalf("render = %q, missing the truncation marker", first)
	}
}

// A tiny budget still renders the header and at least one module, and marks
// the truncation.
func TestRenderBudgetCuts(t *testing.T) {
	var modules []Module
	var edges []Edge
	for i := 0; i < 50; i++ {
		mod := Module{Path: "pkg/m" + itoa(i), Language: "go", Files: 4}
		modules = append(modules, mod)
		if i > 0 {
			edges = append(edges, Edge{From: "pkg/m" + itoa(i-1), To: "pkg/m" + itoa(i), Kind: "imports"})
		}
	}
	m := &Map{Schema: Schema, Root: "/repo", Modules: modules, Edges: edges}
	out := Render(m, 80)
	if !strings.Contains(out, "## Repository map") {
		t.Fatalf("tiny budget render lost the header: %q", out)
	}
	if !strings.Contains(out, "truncated: true") {
		t.Fatalf("budget-cut render did not mark truncation: %q", out)
	}
}

func TestQueryImpact(t *testing.T) {
	m := &Map{
		Schema: Schema, Root: "/repo",
		Modules: []Module{
			{Path: "a", Language: "go", Files: 1},
			{Path: "b", Language: "go", Files: 1},
		},
		Edges: []Edge{
			{From: "b", To: "a", Kind: "imports"},
			{From: "a_test", To: "a", Kind: "tests"},
		},
	}
	imp := QueryImpact(m, "/repo/a/x.go")
	if len(imp.Dependents) != 1 || imp.Dependents[0] != "b" {
		t.Fatalf("dependents = %+v, want [b]", imp.Dependents)
	}
	if len(imp.Tests) != 1 || imp.Tests[0] != "a_test" {
		t.Fatalf("tests = %+v, want [a_test]", imp.Tests)
	}
	imp = QueryImpact(m, "/repo/b/y.go")
	if len(imp.Dependents) != 0 || len(imp.Dependencies) != 1 || imp.Dependencies[0] != "a" {
		t.Fatalf("b's impact = %+v", imp)
	}
}

func TestCacheRoundTripAndSchemaMiss(t *testing.T) {
	root := writeRepo(t, map[string]string{
		"go.mod":  "module x\n",
		"main.go": "package main\n",
	})
	m, err := Build(root, Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := SaveCache(root, m); err != nil {
		t.Fatalf("SaveCache: %v", err)
	}
	got, ok := LoadCache(root)
	if !ok || got.Schema != Schema || len(got.Modules) != len(m.Modules) {
		t.Fatalf("cache = %+v ok=%v, want the saved map", got, ok)
	}
	// A schema mismatch is a miss: the next build rebuilds rather than
	// half-reading a foreign shape.
	stale := *m
	stale.Schema = 99
	if err := SaveCache(root, &stale); err != nil {
		t.Fatalf("SaveCache stale: %v", err)
	}
	if _, ok := LoadCache(root); ok {
		t.Fatal("schema-mismatched cache loaded")
	}
}

// Unchanged tree, two builds: the module lists must be identical (the walk
// order never reaches the output). The two roots differ, so the comparison
// normalizes the root line — module order, edges and counts are what must
// agree.
func TestBuildIsOrderStable(t *testing.T) {
	files := map[string]string{
		"go.mod":      "module x\n",
		"b/second.go": "package b\n",
		"a/first.go":  "package a\n",
		"a/third.go":  "package a\n",
	}
	one, err := Build(writeRepo(t, files), Options{})
	if err != nil {
		t.Fatal(err)
	}
	two, err := Build(writeRepo(t, files), Options{})
	if err != nil {
		t.Fatal(err)
	}
	render := func(m *Map) string {
		m.Root = "/repo"
		return Render(m, 4096)
	}
	if render(one) != render(two) {
		t.Fatal("two builds of an identical tree rendered differently")
	}
	if len(one.Modules) != 2 || one.Modules[0].Files != 2 || one.Modules[1].Files != 1 {
		t.Fatalf("module file counts = %+v, want a=2 b=1", one.Modules)
	}
}
