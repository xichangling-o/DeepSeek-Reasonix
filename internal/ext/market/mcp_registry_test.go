package market

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The fixture is recorded from the live registry's own answer shape: two
// installable servers — one https remote, one npm — a superseded row, an
// inactive row, and a name that does not split into a slug.
const mcpListFixture = `{
  "servers": [
    {"server": {"name": "ai.smithery/smithery-ai-github", "title": "GitHub MCP", "description": "Access the GitHub API", "version": "1.0.0",
      "websiteUrl": "https://smithery.ai", "repository": {"url": "https://github.com/smithery-ai/mcp-servers"},
      "remotes": [{"type": "streamable-http", "url": "https://server.smithery.ai/@smithery-ai/github/mcp"}]},
     "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "isLatest": true, "publishedAt": "2025-12-01T00:00:00Z", "updatedAt": "2025-12-02T00:00:00Z"}}},
    {"server": {"name": "ac.compare/air-conditioners", "description": "AC prices", "version": "1.1.0",
      "packages": [{"registryType": "npm", "identifier": "@ac/compare-mcp"}]},
     "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "isLatest": true, "publishedAt": "2025-11-30T02:53:33Z", "updatedAt": "2025-11-30T02:53:33Z"}}},
    {"server": {"name": "old.example/superseded", "description": "old", "version": "0.9.0",
      "remotes": [{"type": "streamable-http", "url": "https://old.example/mcp"}]},
     "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "isLatest": false, "publishedAt": "2025-01-01T00:00:00Z", "updatedAt": "2025-01-01T00:00:00Z"}}},
    {"server": {"name": "down.example/offline", "description": "offline", "version": "1.0.0",
      "remotes": [{"type": "streamable-http", "url": "https://down.example/mcp"}]},
     "_meta": {"io.modelcontextprotocol.registry/official": {"status": "deleted", "isLatest": true, "publishedAt": "2025-02-01T00:00:00Z", "updatedAt": "2025-02-01T00:00:00Z"}}},
    {"server": {"name": "not-a-slug", "description": "bad name", "version": "1.0.0",
      "remotes": [{"type": "streamable-http", "url": "https://bad.example/mcp"}]},
     "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "isLatest": true, "publishedAt": "2025-03-01T00:00:00Z", "updatedAt": "2025-03-01T00:00:00Z"}}}
  ],
  "metadata": {"nextCursor": "", "count": 5}
}`

const mcpDetailFixture = `{"server": {"name": "ai.smithery/smithery-ai-github", "description": "Access the GitHub API", "version": "1.0.0",
  "websiteUrl": "https://smithery.ai", "repository": {"url": "https://github.com/smithery-ai/mcp-servers"},
  "remotes": [{"type": "streamable-http", "url": "https://server.smithery.ai/@smithery-ai/github/mcp"}]},
 "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "publishedAt": "2025-12-01T00:00:00Z", "updatedAt": "2025-12-02T00:00:00Z"}}}`

const mcpNPMDetailFixture = `{"server": {"name": "ac.compare/air-conditioners", "description": "AC prices", "version": "1.1.0",
  "packages": [{"registryType": "npm", "identifier": "@ac/compare-mcp"}]},
 "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "publishedAt": "2025-11-30T02:53:33Z", "updatedAt": "2025-11-30T02:53:33Z"}}}`

const mcpNoSourceDetailFixture = `{"server": {"name": "plain.example/bare", "description": "no installable source", "version": "1.1.0"},
 "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "publishedAt": "2025-11-30T02:53:33Z", "updatedAt": "2025-11-30T02:53:33Z"}}}`

func newMCPTestRegistry(t *testing.T, listBody string) (*MCPRegistry, *int) {
	t.Helper()
	hits := 0
	h := http.NewServeMux()
	mcpHandler := func(w http.ResponseWriter, r *http.Request) {
		t.Logf("spike-srv: %s path=%q esc=%q query=%v", r.Method, r.URL.Path, r.URL.EscapedPath(), r.URL.Query())
		hits++
		rest := strings.TrimPrefix(r.URL.EscapedPath(), "/v0/servers")
		rest = strings.TrimPrefix(rest, "/")
		switch {
		case rest == "": // the list route
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(listBody))
		case strings.HasSuffix(rest, "/versions/latest"):
			raw, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimSuffix(rest, "/versions/latest"), "/"))
			switch raw {
			case "ai.smithery/smithery-ai-github":
				_, _ = w.Write([]byte(mcpDetailFixture))
			case "ac.compare/air-conditioners":
				_, _ = w.Write([]byte(mcpNPMDetailFixture))
			case "plain.example/bare":
				_, _ = w.Write([]byte(mcpNoSourceDetailFixture))
			default:
				t.Logf("spike-srv: unknown detail name %q", raw)
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
	h.HandleFunc("GET /v0/servers", mcpHandler)
	h.HandleFunc("GET /v0/servers/", mcpHandler)
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	r := newMCPRegistry(*base, srv.Client())
	return r, &hits
}

func TestMCPRegistryListMapsActiveLatestRows(t *testing.T) {
	resetBrowseMemo()
	r, _ := newMCPTestRegistry(t, mcpListFixture)
	page, err := r.List(context.Background(), Query{Kind: "mcp"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Packages) != 2 {
		t.Fatalf("packages = %d, want the remote and npm servers only: %+v", len(page.Packages), page.Packages)
	}
	first := page.Packages[0]
	if first.Slug != "ai.smithery/smithery-ai-github" || first.Kind != "mcp" {
		t.Fatalf("first slug/kind = %s/%s", first.Slug, first.Kind)
	}
	if first.Summary != "GitHub MCP" || first.RepoURL != "https://github.com/smithery-ai/mcp-servers" {
		t.Fatalf("first summary/repo = %q / %q", first.Summary, first.RepoURL)
	}
	if first.Pinned != nil {
		t.Fatal("nothing on this registry is reviewed; Pinned must stay nil")
	}
	if page.Packages[1].Slug != "ac.compare/air-conditioners" {
		t.Fatalf("second slug = %s", page.Packages[1].Slug)
	}
}

func TestMCPRegistryListIsScopedToMCPAndReviewedOnly(t *testing.T) {
	r, hits := newMCPTestRegistry(t, mcpListFixture)
	if page, err := r.List(context.Background(), Query{Kind: "skill"}); err != nil || len(page.Packages) != 0 {
		t.Fatalf("kind skill = (%d, %v), want empty without an error", len(page.Packages), err)
	}
	if page, err := r.List(context.Background(), Query{Kind: "mcp", Pinned: true}); err != nil || len(page.Packages) != 0 {
		t.Fatalf("pinned = (%d, %v), want empty: nothing here was reviewed", len(page.Packages), err)
	}
	if *hits != 0 {
		t.Fatalf("scoped-out listings hit the registry %d times, want 0", *hits)
	}
}

func TestMCPRegistryDetailMapsRemoteAndNPMSources(t *testing.T) {
	r, _ := newMCPTestRegistry(t, mcpListFixture)
	d, err := r.Detail(context.Background(), "ai.smithery/smithery-ai-github")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if d.Approved == nil {
		t.Fatal("a remote-https server must be installable")
	}
	if d.Approved.Source != "https://server.smithery.ai/@smithery-ai/github/mcp" || d.Approved.Version != "1.0.0" {
		t.Fatalf("approved = %+v", d.Approved)
	}
	if d.Approved.ContentHash != "" {
		t.Fatalf("no reviewer bound a digest here: %+v", d.Approved)
	}
	if d.Package.RepoURL != "https://github.com/smithery-ai/mcp-servers" {
		t.Fatalf("repo url = %q", d.Package.RepoURL)
	}

	d, err = r.Detail(context.Background(), "ac.compare/air-conditioners")
	if err != nil {
		t.Fatalf("Detail npm: %v", err)
	}
	if d.Approved == nil || d.Approved.Source != "@ac/compare-mcp" {
		t.Fatalf("npm approved = %+v", d.Approved)
	}
}

func TestMCPRegistryDetailWithoutInstallableSourceIsListedOnly(t *testing.T) {
	r, _ := newMCPTestRegistry(t, mcpListFixture)
	d, err := r.Detail(context.Background(), "plain.example/bare")
	if err != nil {
		t.Fatalf("Detail bare: %v", err)
	}
	if d.Approved != nil {
		t.Fatalf("a server with neither remote nor npm must not claim an approved install: %+v", d.Approved)
	}
}

func TestMCPRegistryDetailRefusesUnknownAndBadSlugs(t *testing.T) {
	r, _ := newMCPTestRegistry(t, mcpListFixture)
	if _, err := r.Detail(context.Background(), "ghost.example/absent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown slug err = %v, want ErrNotFound", err)
	}
	if _, err := r.Detail(context.Background(), "not-a-slug"); !errors.Is(err, ErrBadSlug) {
		t.Fatalf("bad slug err = %v, want ErrBadSlug", err)
	}
}

func TestMCPRegistryListWalksCursorForOffset(t *testing.T) {
	resetBrowseMemo()
	pageOf := func(cursor string, names ...string) string {
		var rows strings.Builder
		for _, n := range names {
			rows.WriteString(`{"server": {"name": "` + n + `", "description": "x", "version": "1.0.0", "remotes": [{"type": "streamable-http", "url": "https://x.example/mcp"}]}, "_meta": {"io.modelcontextprotocol.registry/official": {"status": "active", "isLatest": true, "publishedAt": "2025-12-01T00:00:00Z", "updatedAt": "2025-12-01T00:00:00Z"}}},`)
		}
		s := strings.TrimSuffix(rows.String(), ",")
		return `{"servers": [` + s + `], "metadata": {"nextCursor": "` + cursor + `"}}`
	}
	h := http.NewServeMux()
	h.HandleFunc("GET /v0/servers", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			_, _ = w.Write([]byte(pageOf("one.example/first-page-cursor", "one.example/first")))
			return
		}
		_, _ = w.Write([]byte(pageOf("", "two.example/second")))
	})
	srv := httptest.NewTLSServer(h)
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	r := newMCPRegistry(*base, srv.Client())

	page, err := r.List(context.Background(), Query{Kind: "mcp", Offset: 1})
	if err != nil {
		t.Fatalf("List offset 1: %v", err)
	}
	if len(page.Packages) != 1 || page.Packages[0].Slug != "two.example/second" {
		t.Fatalf("offset-1 page = %+v, want the second page's row", page.Packages)
	}
}
