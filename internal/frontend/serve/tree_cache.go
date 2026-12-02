package serve

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"reasonix/internal/state/sessionstore"
)

// The sidebar listing's rebuild walks every session directory and reads a
// sidecar per row — work that repeats unchanged when nothing wrote to disk.
// A signature of everything the view derives from gates a cached copy.
type treeListCache struct {
	mu         sync.Mutex
	generation uint64 // bumped by every treeChanged; covers kernel-side memory changes
	// Two views, one per listing shape the beats read — plain and progressive —
	// whose rows carry different fields. Kernel-side changes fold the
	// generation into the signature, so both rebuild on the next read.
	slots [2]treeListSlot
}

type treeListSlot struct {
	sig  string
	view []treeWorkspace
	at   time.Time // the view's last build or signature revalidation
}

// treeSignature folds the tree's inputs into one change signal: every file in
// every session directory (append and sidecar edits move NTFS file times where
// the directory stat does not), the workspace list file, the open panes, and
// the generation of kernel-side tree changes.
func (h *Hub) treeSignature() string {
	h.treeCache.mu.Lock()
	generation := h.treeCache.generation
	h.treeCache.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "g:%d;", generation)
	for _, ref := range h.sessionRoots() {
		dir := SessionDirFor(ref.dir)
		b.WriteString("d:")
		b.WriteString(dir)
		b.WriteString(";")
		entries, err := os.ReadDir(dir)
		if err != nil {
			b.WriteString("missing;")
			continue
		}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				continue
			}
			fmt.Fprintf(&b, "%s:%d:%d;", e.Name(), info.ModTime().UnixNano(), info.Size())
		}
	}
	fmt.Fprintf(&b, "w:%v;", workspacesPath())
	if info, err := os.Stat(workspacesPath()); err == nil {
		fmt.Fprintf(&b, "w:%d:%d;", info.ModTime().UnixNano(), info.Size())
	}
	for _, rt := range h.localRuntimes() {
		fmt.Fprintf(&b, "o:%s;", sessionstore.CanonicalSessionPath(rt.Server.Controller().SessionPath()))
	}
	return b.String()
}
