package skill

import (
	"slices"
	"sync"
	"time"
)

const scanTTL = 2 * time.Second

type scanKey struct {
	dir   string
	scope Scope
	flat  bool
	agent bool
}

type scanEntry struct {
	at     time.Time
	skills []Skill
}

// scanCache keeps one discovery pass per root for scanTTL, so a burst of slash
// completions reads each skill file once. The store's own writers drop it;
// edits made outside the process show up when the window closes.
type scanCache struct {
	mu       sync.Mutex
	now      func() time.Time
	entries  map[scanKey]scanEntry
	inflight map[scanKey]*scanFlight
	gen      uint64
}

type scanFlight struct {
	done   chan struct{}
	skills []Skill
}

func (c *scanCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// load returns the cached scan or shares one pass across concurrent callers.
func (c *scanCache) load(k scanKey, scan func() []Skill) []Skill {
	c.mu.Lock()
	if e, ok := c.entries[k]; ok && c.clock().Sub(e.at) < scanTTL {
		out := slices.Clone(e.skills)
		c.mu.Unlock()
		return out
	}
	if f := c.inflight[k]; f != nil {
		c.mu.Unlock()
		<-f.done
		return slices.Clone(f.skills)
	}
	f := &scanFlight{done: make(chan struct{})}
	if c.inflight == nil {
		c.inflight = map[scanKey]*scanFlight{}
	}
	c.inflight[k] = f
	gen := c.gen
	c.mu.Unlock()

	out := scan()
	f.skills = slices.Clone(out)

	c.mu.Lock()
	if gen == c.gen {
		if c.entries == nil {
			c.entries = map[scanKey]scanEntry{}
		}
		c.entries[k] = scanEntry{at: c.clock(), skills: slices.Clone(out)}
	}
	if c.inflight[k] == f {
		delete(c.inflight, k)
	}
	close(f.done)
	c.mu.Unlock()
	return out
}

func (c *scanCache) drop() {
	c.mu.Lock()
	c.entries = nil
	c.inflight = nil
	c.gen++
	c.mu.Unlock()
}

func (s *Store) discoverRootCached(r discoveryRoot) []Skill {
	k := scanKey{dir: r.Dir, scope: r.Scope, flat: r.requireFlatMarker, agent: r.forceSubagent}
	return s.scans.load(k, func() []Skill { return s.discoverRoot(r) })
}
