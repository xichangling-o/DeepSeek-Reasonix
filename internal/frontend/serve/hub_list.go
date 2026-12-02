package serve

// List returns the open runtimes in the order they were opened. The beats
// re-read it every couple of seconds; a read whose generation is unchanged is
// answered from the view the last change built, so a quiet pane costs the
// request line and not the lease, composition and path work under it.
func (h *Hub) List() []RuntimeView {
	gen := h.treeCache.generationSnapshot()
	h.listMu.Lock()
	if h.listView != nil && h.listGen == gen {
		out := h.listView
		h.listMu.Unlock()
		return out
	}
	h.listMu.Unlock()
	out := h.list()
	h.listMu.Lock()
	h.listGen, h.listView = gen, out
	h.listMu.Unlock()
	return out
}

func (h *Hub) list() []RuntimeView {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]RuntimeView, 0, len(h.order))
	for _, id := range h.order {
		if rt := h.runtimes[id]; rt != nil {
			out = append(out, rt.view())
		}
	}
	return out
}
