package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/state/sessionstore"
)

// The wake and glance beats re-read the sidebar every few seconds; the signature
// gate must answer those repeats from the cache while any write to the tree's
// inputs — a transcript append or a kernel-side change with no disk write —
// moves the signature and forces a rebuild.
func TestTreeCacheServesRepeatsAndRebuildsOnWrites(t *testing.T) {
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	root := testenv.TempDir(t)
	path := filepath.Join(SessionDirFor(root), "me.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	saved := sessionstore.NewSession("sys")
	saved.Add(provider.Message{Role: provider.RoleUser, Content: "task"})
	if err := saved.Save(path); err != nil {
		t.Fatal(err)
	}
	h := NewHub(HubOptions{})
	hubRuntime(t, h, root)
	srv := httptest.NewServer(operatorHandler(h))
	t.Cleanup(srv.Close)

	read := func() []treeWorkspace {
		resp, err := http.Get(srv.URL + "/tree")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /tree = %d", resp.StatusCode)
		}
		var out []treeWorkspace
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	first := read()
	if got := read(); len(got) != len(first) {
		t.Fatalf("an unchanged read rebuilt a different tree: %d rows then %d", len(first), len(got))
	}

	saved.Add(provider.Message{Role: provider.RoleAssistant, Content: "reply"})
	if err := saved.Save(path); err != nil {
		t.Fatal(err)
	}
	rebuilt := read()
	if len(rebuilt) == 0 {
		t.Fatal("the rebuilt listing is empty")
	}

	h.treeChanged()
	if got := read(); len(got) != len(rebuilt) {
		t.Fatalf("a kernel-side change rebuilt a different row count: %d then %d", len(rebuilt), len(got))
	}
}

// A read that caches nothing — a search window — must never leave its filtered
// view where a plain beat read will find it, or the sidebar shrinks to the
// search's rows until something writes to disk.
func TestTreeCacheKeepsSearchViewsOutOfThePlainSlot(t *testing.T) {
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	root := testenv.TempDir(t)
	dir := SessionDirFor(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"alpha", "beta"} {
		saved := sessionstore.NewSession("sys")
		saved.Add(provider.Message{Role: provider.RoleUser, Content: word + " task"})
		if err := saved.Save(filepath.Join(dir, word+".jsonl")); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHub(HubOptions{})
	hubRuntime(t, h, root)
	srv := httptest.NewServer(operatorHandler(h))
	t.Cleanup(srv.Close)

	read := func(query string) int {
		resp, err := http.Get(srv.URL + "/tree" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /tree%s = %d", query, resp.StatusCode)
		}
		var out []treeWorkspace
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		rows := 0
		for _, ws := range out {
			rows += len(ws.Sessions)
		}
		return rows
	}

	all := read("")
	filtered := read("?q=alpha")
	if filtered >= all {
		t.Fatalf("the search did not narrow the listing: %d of %d rows", filtered, all)
	}
	if got := read(""); got != all {
		t.Fatalf("the next plain read served the search's view: %d rows, want %d", got, all)
	}
}
