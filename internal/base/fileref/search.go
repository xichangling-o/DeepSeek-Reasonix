package fileref

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var skipEntryNames = map[string]bool{
	".codex":       true,
	".DS_Store":    true,
	".git":         true,
	".npm":         true,
	".pnpm-store":  true,
	"node_modules": true,
	"Thumbs.db":    true,
}

// skipDirNames are build outputs across ecosystems: their contents are
// generated, so an "@" hit inside one points at a file nobody edits (#3900).
var skipDirNames = map[string]bool{
	"build":         true,
	"dist":          true,
	"target":        true,
	"__pycache__":   true,
	"venv":          true,
	".venv":         true,
	".gradle":       true,
	".next":         true,
	".nuxt":         true,
	".svelte-kit":   true,
	".pytest_cache": true,
	".mypy_cache":   true,
	".tox":          true,
	".terraform":    true,
	".dart_tool":    true,
}

// SkipEntry reports whether a workspace entry is hidden from file pickers. rel
// is the entry's slash-separated path from the workspace root.
func SkipEntry(rel, name string, isDir bool) bool {
	if skipEntryNames[name] {
		return true
	}
	return isDir && (skipDirNames[name] || skipDirPaths[rel])
}

var skipDirPaths = map[string]bool{
	"bin":         true,
	"npm/.stage":  true,
	"site/.astro": true,
	"stage":       true,
	"tmp":         true,
}

const (
	minQueryLen    = 2
	maxWalkEntries = 50000
)

// Completion asks on every keystroke, so the walk is cached per root and the
// match runs in memory. A cached walk that answers nothing rebuilds once, so a
// file created moments ago is found rather than waiting out the TTL — but a
// miss right after a walk waits, so garbage keystrokes cannot turn into one
// walk each.
const (
	searchCacheTTL = 30 * time.Second
	missRebuildTTL = 2 * time.Second
	maxCachedRoots = 8
)

// idxEntry is one walked entry, kept in the case-folding and visibility the
// matcher needs so a query costs string compares and nothing else.
type idxEntry struct {
	rel       string // slash-separated path from the root
	nameLower string
	isDir     bool
	hidden    bool // some segment of rel starts with a dot
}

type rootIndex struct {
	entries []idxEntry
	at      time.Time
}

var searchCache = struct {
	sync.Mutex
	roots map[string]rootIndex
}{roots: make(map[string]rootIndex)}

// SearchResult is a single entry returned by Search. It carries the relative
// path (slash-normalized) and whether the entry is a directory, so callers
// can present the correct icon and append "/" vs " " on selection.
type SearchResult struct {
	Path  string
	IsDir bool
}

// Search finds entries under root whose path matches query: the query is a
// substring of a directory name, the basename, or a path segment, or — ranked
// last — its letters appear in order in a name ("proinf" → ProjectInfo.tsx).
// It is bounded by limit and skips generated/vendor directories so interactive
// completion stays responsive on large workspaces.
func Search(root, query string, limit int) []SearchResult {
	query = strings.ToLower(strings.TrimSpace(query))
	if len(query) < minQueryLen || strings.ContainsAny(query, `/\`) || limit <= 0 {
		return nil
	}

	showHidden := strings.HasPrefix(query, ".")
	entries, at, cached := searchEntries(root)
	out := matchIndex(entries, query, limit, showHidden)
	if len(out) == 0 && cached && time.Since(at) > missRebuildTTL {
		out = matchIndex(storeIndex(root), query, limit, showHidden)
	}
	return out
}

// searchEntries returns the root's walked index and when it was taken,
// rebuilding it when the cache holds none fresh enough. The bool reports a
// cache hit.
func searchEntries(root string) ([]idxEntry, time.Time, bool) {
	searchCache.Lock()
	idx, ok := searchCache.roots[root]
	searchCache.Unlock()
	if ok && time.Since(idx.at) < searchCacheTTL {
		return idx.entries, idx.at, true
	}
	return storeIndex(root), time.Time{}, false
}

func storeIndex(root string) []idxEntry {
	entries := buildIndex(root)
	searchCache.Lock()
	if len(searchCache.roots) >= maxCachedRoots {
		oldest, at := "", time.Time{}
		for r, idx := range searchCache.roots {
			if oldest == "" || idx.at.Before(at) {
				oldest, at = r, idx.at
			}
		}
		delete(searchCache.roots, oldest)
	}
	searchCache.roots[root] = rootIndex{entries: entries, at: time.Now()}
	searchCache.Unlock()
	return entries
}

// buildIndex walks root once, collecting every entry a picker may offer.
// Generated and vendor directories are skipped; hidden entries stay in the
// index, because which queries may see them is a match-time decision.
func buildIndex(root string) []idxEntry {
	var entries []idxEntry
	visited := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		visited++
		if visited > maxWalkEntries {
			return filepath.SkipAll
		}
		name := d.Name()
		if d.IsDir() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return filepath.SkipDir
			}
			if SkipEntry(rel, name, true) {
				return filepath.SkipDir
			}
			rel = filepath.ToSlash(rel)
			entries = append(entries, idxEntry{rel: rel, nameLower: strings.ToLower(name), isDir: true, hidden: hiddenPath(rel)})
			return nil
		}
		if skipEntryNames[name] {
			return nil
		}
		if info, err := d.Info(); err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		entries = append(entries, idxEntry{rel: rel, nameLower: strings.ToLower(name), hidden: hiddenPath(rel)})
		return nil
	})
	return entries
}

// matchIndex ranks entries against the query: directories whose name matches
// first (quota'd so they are never crowded out), then basename hits, path-
// segment hits, and in-order letter hits, each tier path-sorted.
func matchIndex(entries []idxEntry, query string, limit int, showHidden bool) []SearchResult {
	var basenameHits, segmentHits, subsequenceHits []SearchResult
	var dirHits []SearchResult
	for _, e := range entries {
		if !showHidden && e.hidden {
			continue
		}
		if e.isDir {
			switch {
			case strings.Contains(e.nameLower, query):
				dirHits = append(dirHits, SearchResult{Path: e.rel, IsDir: true})
			case subsequence(e.nameLower, query):
				subsequenceHits = append(subsequenceHits, SearchResult{Path: e.rel, IsDir: true})
			}
			continue
		}
		switch {
		case strings.Contains(e.nameLower, query):
			basenameHits = append(basenameHits, SearchResult{Path: e.rel})
		case pathSegmentContains(e.rel, query):
			segmentHits = append(segmentHits, SearchResult{Path: e.rel})
		case subsequence(e.nameLower, query):
			subsequenceHits = append(subsequenceHits, SearchResult{Path: e.rel})
		}
	}
	const dirQuota = 5
	byPath(dirHits)
	out := make([]SearchResult, 0, limit)
	out = append(out, dirHits[:min(len(dirHits), dirQuota)]...)
	for _, tier := range [][]SearchResult{basenameHits, segmentHits, subsequenceHits} {
		byPath(tier)
		out = append(out, tier[:max(0, min(len(tier), limit-len(out)))]...)
	}
	return out
}

func byPath(hits []SearchResult) {
	sort.Slice(hits, func(i, j int) bool { return hits[i].Path < hits[j].Path })
}

// subsequence reports whether query's runes appear in target in order, not
// necessarily adjacent. Both are already lower-cased.
func subsequence(target, query string) bool {
	q := []rune(query)
	i := 0
	for _, r := range target {
		if r == q[i] {
			i++
			if i == len(q) {
				return true
			}
		}
	}
	return false
}

// pathSegmentContains reports whether query appears in any slash-separated
// segment of the slash-normalized relative path. The basename is matched
// independently by the caller, so this helper is meaningful only for
// directories above the file (e.g. "src/planind/index.tsx" with query
// "planind" matches the "planind" segment).
func pathSegmentContains(relSlash, queryLower string) bool {
	for seg := range strings.SplitSeq(relSlash, "/") {
		if strings.Contains(strings.ToLower(seg), queryLower) {
			return true
		}
	}
	return false
}

// hiddenPath reports whether any segment of the slash-normalized path starts
// with a dot, which a plain query must not reach.
func hiddenPath(rel string) bool {
	for seg := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}
