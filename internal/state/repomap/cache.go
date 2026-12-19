package repomap

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// goImportsAST reads a Go file's import paths through go/ast. A file that no
// longer parses answers through the regex fallback instead.
func goImportsAST(text string) ([]string, bool) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "in.go", text, parser.ImportsOnly)
	if err != nil {
		return nil, false
	}
	var out []string
	for _, imp := range f.Imports {
		spec := strings.Trim(imp.Path.Value, `"`)
		if spec != "" {
			out = append(out, spec)
		}
	}
	return out, true
}

// CachePath is where a workspace's map cache lives; a read-only workspace
// writes beside the data directory instead.
func CachePath(root string) string {
	return filepath.Join(root, ".reasonix", "repomap.json")
}

// SaveCache writes the map under the workspace's .reasonix directory, with
// the schema stamp a later read checks.
func SaveCache(root string, m *Map) error {
	dir := filepath.Join(root, ".reasonix")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(CachePath(root), data, 0o600)
}

// LoadCache reads the cached map. A missing, unreadable or schema-mismatched
// cache is a miss, not an error: the caller rebuilds.
func LoadCache(root string) (*Map, bool) {
	data, err := os.ReadFile(CachePath(root))
	if err != nil {
		return nil, false
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false
	}
	if m.Schema != Schema {
		return nil, false
	}
	return &m, true
}
