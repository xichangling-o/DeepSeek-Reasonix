package control

import (
	"sync"
	"time"

	"reasonix/internal/contract/config"
	"reasonix/internal/ext/command"
)

const liveCommandCacheTTL = 2 * time.Second

type liveCommandSnapshot struct {
	key  string
	at   time.Time
	cmds []command.Command
}

type liveCommandFlight struct {
	key  string
	done chan struct{}
	cmds []command.Command
}

type liveCommandCache struct {
	mu      sync.Mutex
	now     func() time.Time
	cur     liveCommandSnapshot
	pending *liveCommandFlight
}

func (c *liveCommandCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// liveCommands reloads a live composition's command roots at most once per
// window and shares one walk among concurrent completion requests.
func (c *Controller) liveCommands() []command.Command {
	b := c.CompositionBinding()
	if b == nil {
		return nil
	}
	home := c.PresetStore().Home
	key := b.Digest + "\x00" + b.Version.Revision + "\x00" + c.workspaceRoot + "\x00" + home

	c.liveCmds.mu.Lock()
	if cur := c.liveCmds.cur; cur.key == key && c.liveCmds.clock().Sub(cur.at) < liveCommandCacheTTL {
		cmds := cur.cmds
		c.liveCmds.mu.Unlock()
		return cmds
	}
	if f := c.liveCmds.pending; f != nil && f.key == key {
		c.liveCmds.mu.Unlock()
		<-f.done
		return f.cmds
	}
	f := &liveCommandFlight{key: key, done: make(chan struct{})}
	c.liveCmds.pending = f
	c.liveCmds.mu.Unlock()

	cmds, _ := command.LoadRoots(config.RootsForHome(home).CommandRootsForRoot(c.workspaceRoot)...)
	out := compositionCommands(cmds, b.Resolved)

	c.liveCmds.mu.Lock()
	c.liveCmds.cur = liveCommandSnapshot{key: key, at: c.liveCmds.clock(), cmds: out}
	if c.liveCmds.pending == f {
		c.liveCmds.pending = nil
	}
	f.cmds = out
	close(f.done)
	c.liveCmds.mu.Unlock()
	return out
}
