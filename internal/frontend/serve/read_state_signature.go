package serve

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// pathsSignature folds the stat of each path into one change signal for the
// read-mostly settings surfaces. A file contributes its modtime and size; a
// directory contributes its own stat plus the names of its first-level
// entries. Editing a file in place changes its modtime; adding or removing a
// pack changes the directory stat — every mutation the lists can see.
func pathsSignature(paths ...string) string {
	var b strings.Builder
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			b.WriteString(p + ":missing;")
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", p, info.ModTime().UnixNano(), info.Size())
		if !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		b.WriteString(strings.Join(names, ",") + ";")
	}
	return b.String()
}
