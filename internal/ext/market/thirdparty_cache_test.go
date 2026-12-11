package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
)

// resetManifestMemo drops the process memo so a read reaches the disk cache
// the way the next launch would.
func resetManifestMemo() {
	manifestMemo.mu.Lock()
	defer manifestMemo.mu.Unlock()
	manifestMemo.at = time.Time{}
}

// zcodeStub serves the manifest until its state says otherwise: 0 answers the
// fixture, 1 a 502, 2 a 429. The counter is how the fresh window proves no
// request happened.
func zcodeStub(t *testing.T, state *atomic.Int32) (*PluginMarketplace, *int32, *httptest.Server) {
	t.Helper()
	hits := new(int32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		switch s := state.Load(); s {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(zcodeFixture))
		}
	}))
	t.Cleanup(srv.Close)
	m := newPluginMarketplace(ZCodeSource, mustURL(srv.URL+"/manifest.json"), srv.Client()).WithCache(testenv.TempDir(t))
	return m, hits, srv
}

func TestZCodeManifestFallsBackToTheLastGoodCopyAndSaysSo(t *testing.T) {
	now := freezeClock(t)
	state := new(atomic.Int32)
	m, _, srv := zcodeStub(t, state)
	first, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil || first.Cache != nil {
		t.Fatalf("first = %+v err = %v", first, err)
	}
	*now = now.Add(thirdPartyFreshFor + time.Minute)
	resetManifestMemo()
	srv.Close()
	page, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Cache == nil || page.Cache.Cause != CacheCauseUnreachable || len(page.Packages) != 2 {
		t.Fatalf("page = %+v err = %v", page, err)
	}
}

func TestZCodeManifestServerErrorsFallBackMarkedBadResponse(t *testing.T) {
	now := freezeClock(t)
	state := new(atomic.Int32)
	m, _, _ := zcodeStub(t, state)
	if _, err := m.List(context.Background(), Query{Kind: "plugin"}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(thirdPartyFreshFor + time.Minute)
	resetManifestMemo()
	state.Store(1)
	page, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Cache == nil || page.Cache.Cause != CacheCauseBadResponse || len(page.Packages) != 2 {
		t.Fatalf("page = %+v err = %v", page, err)
	}
}

func TestZCodeManifestClientErrorsAreNotMasked(t *testing.T) {
	now := freezeClock(t)
	state := new(atomic.Int32)
	m, _, _ := zcodeStub(t, state)
	if _, err := m.List(context.Background(), Query{Kind: "plugin"}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(thirdPartyFreshFor + time.Minute)
	resetManifestMemo()
	state.Store(2)
	if _, err := m.List(context.Background(), Query{Kind: "plugin"}); err == nil {
		t.Fatal("a 429 answered from the cache")
	}
}

func TestThirdPartyFreshWindowAnswersWithoutRequests(t *testing.T) {
	now := freezeClock(t)
	state := new(atomic.Int32)
	m, hits, _ := zcodeStub(t, state)
	if _, err := m.List(context.Background(), Query{Kind: "plugin"}); err != nil {
		t.Fatal(err)
	}
	if *hits != 1 {
		t.Fatalf("hits = %d", *hits)
	}
	*now = now.Add(thirdPartyFreshFor / 2)
	resetManifestMemo()
	if _, err := m.List(context.Background(), Query{Kind: "plugin"}); err != nil {
		t.Fatal(err)
	}
	if *hits != 1 {
		t.Fatalf("a fresh copy re-fetched: hits = %d", *hits)
	}
}

func TestTraeListFallsBackToTheLastGoodCopy(t *testing.T) {
	now := freezeClock(t)
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client()).WithCache(testenv.TempDir(t))
	if _, err := m.List(context.Background(), Query{Kind: "skill"}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(thirdPartyFreshFor + time.Minute)
	serve.Close()
	page, err := m.List(context.Background(), Query{Kind: "skill"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Cache == nil || page.Cache.Cause != CacheCauseUnreachable || len(page.Packages) != 2 {
		t.Fatalf("page = %+v err = %v", page, err)
	}
}

// mcpStub serves the registry fixture with a hit counter and a breakable
// state, so the fresh window and the fallback are both provable on one host.
func mcpStub(t *testing.T, state *atomic.Int32) (*MCPRegistry, *int32, *httptest.Server) {
	t.Helper()
	hits := new(int32)
	h := http.NewServeMux()
	h.HandleFunc("GET /v0/servers", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if state != nil && state.Load() == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(mcpListFixture))
	})
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	r := newMCPRegistry(*base, srv.Client()).WithCache(testenv.TempDir(t))
	return r, hits, srv
}

func TestMCPBrowseFallsBackToTheLastGoodCopy(t *testing.T) {
	now := freezeClock(t)
	resetBrowseMemo()
	r, hits, srv := mcpStub(t, nil)
	if _, err := r.List(context.Background(), Query{Kind: "mcp"}); err != nil {
		t.Fatal(err)
	}
	if *hits == 0 {
		t.Fatal("the first browse must read the registry")
	}
	resetBrowseMemo()
	*now = now.Add(thirdPartyFreshFor + time.Minute)
	srv.Close()
	page, err := r.List(context.Background(), Query{Kind: "mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Cache == nil || page.Cache.Cause != CacheCauseUnreachable || len(page.Packages) != 2 {
		t.Fatalf("page = %+v err = %v", page, err)
	}
}

func TestMCPBrowseFreshWindowAnswersWithoutRequests(t *testing.T) {
	now := freezeClock(t)
	resetBrowseMemo()
	r, hits, _ := mcpStub(t, nil)
	if _, err := r.List(context.Background(), Query{Kind: "mcp"}); err != nil {
		t.Fatal(err)
	}
	first := *hits
	if first == 0 {
		t.Fatal("the first browse must read the registry")
	}
	resetBrowseMemo()
	*now = now.Add(thirdPartyFreshFor / 2)
	if _, err := r.List(context.Background(), Query{Kind: "mcp"}); err != nil {
		t.Fatal(err)
	}
	if *hits != first {
		t.Fatalf("a fresh copy re-fetched: hits = %d, want %d", *hits, first)
	}
}
