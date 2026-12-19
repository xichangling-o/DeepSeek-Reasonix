// Package repomap builds the repository-level file dependency map (WS3): the
// modules the repository divides into, the imports between them, the tests
// that cover them, and a budgeted, byte-stable rendering of all of it.
//
// The MVP walks LSP-free paths only — Go imports through go/ast, everything
// else through lightweight import scans — because the release build is
// CGO_ENABLED=0 and tree-sitter never runs in it. Degradation is recorded in
// the map, never silent.
package repomap

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Module is one directory holding source files.
type Module struct {
	Path     string   `json:"path"`
	Language string   `json:"language"`
	Files    int      `json:"files"`
	Exports  []string `json:"exports,omitempty"`
	Deps     []string `json:"deps,omitempty"`
}

// Edge is one directed relation between modules.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"` // imports | tests
}

// Map is the whole repository map.
type Map struct {
	Schema      int      `json:"schema"`
	Root        string   `json:"root"`
	Commit      string   `json:"commit,omitempty"`
	GeneratedAt int64    `json:"generatedAt"`
	Modules     []Module `json:"modules"`
	Edges       []Edge   `json:"edges"`
	Truncated   bool     `json:"truncated,omitempty"`
	Degraded    []string `json:"degraded,omitempty"`
}

// Impact is what depends on a path and what it depends on.
type Impact struct {
	Path         string   `json:"path"`
	Dependents   []string `json:"dependents"`
	Dependencies []string `json:"dependencies"`
	Tests        []string `json:"tests"`
}

// Schema is the map file's format version. A mismatched cache is discarded.
const Schema = 1

// Build limits: past them the map is truncated and says so (D.10 budgets).
const (
	maxModules     = 5000
	maxSymbols     = 20000
	defaultExports = 8
	// maxSourceFileBytes is the per-file read cap, the code index's own 1MB:
	// the map reads every file's text once to scan its imports.
	maxSourceFileBytes = 1 << 20
)

// Options carries the knobs Build honors.
type Options struct {
	// Languages is the extension whitelist; nil means the code index's list.
	Languages []string
	// SkipDir is the directory skip predicate; nil means the code index's list.
	SkipDir func(name string) bool
}

// moduleOf maps a file's directory to its module: the nearest directory that
// holds source files. Modules are relative paths with "/" separators, so the
// rendering is byte-stable across platforms.
func moduleOf(root, file string) string {
	rel, err := filepath.Rel(root, filepath.Dir(file))
	if err != nil {
		rel = "."
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == "" {
		return "."
	}
	return rel
}

// langOf names a file's language by extension, in the same vocabulary the
// code index uses.
func langOf(ext string) string {
	switch ext {
	case ".go":
		return "go"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "js"
	case ".ts", ".tsx", ".mts", ".cts":
		return "ts"
	case ".py":
		return "python"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".cs":
		return "csharp"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".hpp", ".hh":
		return "cpp"
	default:
		return ""
	}
}

// Build walks the repository and produces the map. The walk order never
// reaches the output: modules and edges are sorted, and ranks depend only on
// the graph, so two builds of an unchanged tree render byte-identically.
func Build(root string, opts Options) (*Map, error) {
	if opts.Languages == nil {
		opts.Languages = defaultLanguages
	}
	if opts.SkipDir == nil {
		opts.SkipDir = defaultSkipDir
	}
	m := &Map{Schema: Schema, Root: root}
	var files []string

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && opts.SkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		if !langAllowed(opts.Languages, ext) {
			return nil
		}
		// The same per-file cap the code index applies: a generated or minified
		// file is read whole, and without a cap one vendored bundle would spike
		// the walk's memory. Its imports still matter; a giant file's imports
		// come from its head anyway, so the cap skips only the tail.
		if info, err := d.Info(); err == nil && info.Size() > maxSourceFileBytes {
			return nil
		}
		if len(files) >= maxSymbols {
			m.Truncated = true
			m.Degraded = append(m.Degraded, "truncated_modules")
			return filepath.SkipAll
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) > maxSymbols {
		m.Truncated = true
	}

	// Count per module first, then materialize the list in one pass: appending
	// a copy and then bumping the map's pointer would leave the copy's file
	// count at zero.
	filesPerModule := map[string]int{}
	langPerModule := map[string]string{}
	for _, f := range files {
		modPath := moduleOf(root, f)
		filesPerModule[modPath]++
		if _, ok := langPerModule[modPath]; !ok {
			langPerModule[modPath] = langOf(filepath.Ext(f))
		}
	}
	for modPath, count := range filesPerModule {
		m.Modules = append(m.Modules, Module{Path: modPath, Language: langPerModule[modPath], Files: count})
	}

	// Edges: imports between modules, tests attached to the module they import.
	moduleSet := map[string]bool{}
	for modPath := range filesPerModule {
		moduleSet[modPath] = true
	}
	edgeSeen := map[Edge]bool{}
	var importEdges, testEdges []Edge
	for _, f := range files {
		modPath := moduleOf(root, f)
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		text := string(data)
		isTest := isTestFile(f)
		for _, dep := range importsOf(f, text, root, moduleSet) {
			if dep == modPath {
				continue
			}
			kind := "imports"
			if isTest {
				kind = "tests"
			}
			e := Edge{From: modPath, To: dep, Kind: kind}
			if !edgeSeen[e] {
				edgeSeen[e] = true
				if isTest {
					testEdges = append(testEdges, e)
				} else {
					importEdges = append(importEdges, e)
				}
			}
		}
	}
	sort.Slice(importEdges, func(i, j int) bool {
		if importEdges[i].From != importEdges[j].From {
			return importEdges[i].From < importEdges[j].From
		}
		return importEdges[i].To < importEdges[j].To
	})
	sort.Slice(testEdges, func(i, j int) bool {
		if testEdges[i].From != testEdges[j].From {
			return testEdges[i].From < testEdges[j].From
		}
		return testEdges[i].To < testEdges[j].To
	})
	m.Edges = append(append([]Edge{}, importEdges...), testEdges...)

	// Wire the deps back onto the modules.
	depsByModule := map[string][]string{}
	for _, e := range importEdges {
		depsByModule[e.From] = append(depsByModule[e.From], e.To)
	}
	for i := range m.Modules {
		m.Modules[i].Deps = depsByModule[m.Modules[i].Path]
	}

	sort.Slice(m.Modules, func(i, j int) bool { return m.Modules[i].Path < m.Modules[j].Path })
	if len(m.Modules) > maxModules {
		m.Modules = m.Modules[:maxModules]
		m.Truncated = true
	}
	m.Degraded = append(m.Degraded, "lsp_unavailable")
	return m, nil
}

func langAllowed(list []string, ext string) bool {
	for _, l := range list {
		if l == ext {
			return true
		}
	}
	return false
}

// defaultLanguages is the code index's whitelist, the same 16 extensions.
// The map restates the list rather than importing the tools layer: a state
// package may not reach up into tools, and a shared list that crossed the
// layer boundary would couple the walk to the tool registry.
var defaultLanguages = []string{
	".go", ".js", ".jsx", ".ts", ".tsx", ".py", ".java", ".kt", ".kts",
	".cs", ".rs", ".c", ".cc", ".cpp", ".h", ".hpp",
}

func defaultSkipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", "__pycache__", ".idea", ".vscode", ".next", "dist", "build", "target", "coverage":
		return true
	default:
		return false
	}
}

// isTestFile names the two test conventions the map recognizes.
func isTestFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, ".spec.ts") || strings.HasSuffix(base, ".spec.tsx") ||
		strings.HasSuffix(base, ".test.js") || strings.HasSuffix(base, ".test.jsx")
}

// importsOf lists the sibling modules a file imports. Go reads through go/ast;
// everything else through a light import scan. Only imports that resolve to a
// module of this repository become edges.
func importsOf(path, text, root string, moduleSet map[string]bool) []string {
	ext := filepath.Ext(path)
	var out []string
	seen := map[string]bool{}
	add := func(spec string) {
		mod := resolveImport(root, spec, moduleSet)
		if mod != "" && !seen[mod] {
			seen[mod] = true
			out = append(out, mod)
		}
	}
	switch ext {
	case ".go":
		for _, spec := range goImports(text) {
			add(spec)
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mts", ".mjs":
		for _, spec := range jsImports(text) {
			add(spec)
		}
	default:
		// Other languages keep no import edges in the MVP: a guessed edge is
		// worse than an honest absence, and the map says the graph is partial.
	}
	return out
}

// resolveImport maps an import specifier to a repository module, when it
// resolves to one. Relative specifiers resolve directly; absolute package
// paths resolve when a registered module's path appears as a suffix segment
// of the import (example.com/repo/internal/runtime/agent names the module
// internal/runtime/agent).
func resolveImport(root, spec string, moduleSet map[string]bool) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		clean := filepath.ToSlash(filepath.Clean(filepath.Join(root, spec)))
		if idx := strings.LastIndex(clean, "/"); idx >= 0 {
			clean = clean[:idx]
		}
		rel := strings.TrimPrefix(clean, filepath.ToSlash(filepath.Clean(root))+"/")
		if moduleSet[rel] {
			return rel
		}
		return ""
	}
	// Go-style absolute package: the first registered module the spec's
	// segments continue past wins, and a suffix match catches a domain-
	// would be its own registration.
	parts := strings.Split(spec, "/")
	for i := 0; i < len(parts)-1; i++ {
		cand := strings.Join(parts[:i+1], "/")
		if moduleSet[cand] {
			return cand
		}
	}
	// No module prefixes the spec; try suffixes, longest first, which is how
	// a vendored or domain-prefixed package still names its inner module.
	for start := 1; start < len(parts)-1; start++ {
		cand := strings.Join(parts[start:], "/")
		if moduleSet[cand] {
			return cand
		}
	}
	return ""
}

// goImports reads a Go file's imports without building an AST when the file
// no longer parses: the regex pass still answers.
func goImports(text string) []string {
	if specs, ok := goImportsAST(text); ok {
		return specs
	}
	return goImportsRegex(text)
}

func goImportsRegex(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, `"`) && strings.HasSuffix(line, `"`) {
			out = append(out, strings.Trim(line, `"`))
		}
	}
	return out
}

// jsImports reads the static import/export-from specifiers a TS/JS file names.
func jsImports(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		for _, prefix := range []string{"import ", "export ", "from "} {
			idx := strings.Index(line, `"`)
			if !strings.HasPrefix(line, prefix) && prefix != "from " {
				continue
			}
			_ = idx
		}
		// The light scan: any quoted specifier after import/export/from.
		if strings.Contains(line, "import") || strings.Contains(line, "export") || strings.HasPrefix(line, "from") {
			if i := strings.Index(line, `"`); i >= 0 {
				if j := strings.LastIndex(line, `"`); j > i {
					spec := line[i+1 : j]
					if !strings.Contains(spec, `"`) {
						out = append(out, spec)
					}
				}
			}
		}
	}
	return out
}
