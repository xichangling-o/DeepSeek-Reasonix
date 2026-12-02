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
	// One slot per listing query, bounded by treeSlotLimit: the beats re-read
	// one constant window, a search word is its own, and the signature —
	// query-independent — answers every slot whose query repeats unchanged.
	slots map[string]*treeListSlot
}

type treeListSlot struct {
	sig  string
	view []treeWorkspace
	at   time.Time // the view's last build or signature revalidation
}

// treeSlotLimit bounds the query keys held. The beats use one or two; a
// reading session paging through folders and words stays well under it, and
// the oldest slot is what a burst evicts.
const treeSlotLimit = 12

// slot returns the cache slot for one listing query, creating and evicting as
// needed. The caller re-checks everything it read after the build, under the
// same lock.
func (c *treeListCache) slot(query string) *treeListSlot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.slots == nil {
		c.slots = map[string]*treeListSlot{}
	}
	if slot, ok := c.slots[query]; ok {
		return slot
	}
	slot := &treeListSlot{}
	if len(c.slots) >= treeSlotLimit {
		oldestKey, oldestAt := "", time.Now()
		for key, s := range c.slots {
			if s.at.Before(oldestAt) {
				oldestKey, oldestAt = key, s.at
			}
		}
		delete(c.slots, oldestKey)
	}
	c.slots[query] = slot
	return slot
}

// keep records a built view under its query, dropping the slot if the listing
// was not storable (a listing still counting its rows would freeze).
func (c *treeListCache) keep(query, sig string, view []treeWorkspace) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slot, ok := c.slots[query]; ok {
		slot.sig, slot.view, slot.at = sig, view, time.Now()
	}
}

// generationSnapshot reads the generation a cache verdict would be keyed by.
func (c *treeListCache) generationSnapshot() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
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
