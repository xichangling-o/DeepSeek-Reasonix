package sessionstore

import (
	"maps"
	"path/filepath"
	"slices"
)

// MaxSessionExternalRefs bounds the external @reference grants a sidecar can
// hand back.
const MaxSessionExternalRefs = 128

// LoadSessionExternalRefs returns the external @reference grants remembered
// for the conversation at path: token -> absolute local path. A missing or
// unreadable sidecar remembers nothing.
func LoadSessionExternalRefs(path string) map[string]string {
	if path == "" {
		return nil
	}
	m, ok, err := LoadBranchMeta(path)
	if err != nil || !ok || len(m.ExternalRefs) == 0 {
		return nil
	}
	out := make(map[string]string, len(m.ExternalRefs))
	for _, token := range slices.Sorted(maps.Keys(m.ExternalRefs)) {
		if len(out) >= MaxSessionExternalRefs {
			break
		}
		root := m.ExternalRefs[token]
		if token == "" || len(token) > 512 || root == "" || len(root) > 4096 || !filepath.IsAbs(root) {
			continue
		}
		out[token] = filepath.Clean(root)
	}
	return out
}

// SaveSessionExternalRefs records the conversation's external @reference
// grants in its sidecar, without touching its activity time. The sidecar is
// written even before the first turn creates the transcript, so a drop that
// preceded the first message survives a restart.
func SaveSessionExternalRefs(path string, refs map[string]string) error {
	if path == "" {
		return nil
	}
	clean := make(map[string]string, len(refs))
	for _, token := range slices.Sorted(maps.Keys(refs)) {
		if len(clean) >= MaxSessionExternalRefs {
			break
		}
		root := refs[token]
		if token == "" || len(token) > 512 || root == "" || len(root) > 4096 || !filepath.IsAbs(root) {
			continue
		}
		clean[token] = filepath.Clean(root)
	}
	if len(clean) == 0 {
		clean = nil
	}
	if maps.Equal(LoadSessionExternalRefs(path), clean) {
		return nil
	}
	return UpdateBranchMeta(path, false, func(m *BranchMeta) error {
		m.ExternalRefs = clean
		return nil
	})
}
