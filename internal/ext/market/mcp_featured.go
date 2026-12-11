// mcp_featured.go — the browse page's reading order. The registry lists
// thousands of long-tail servers alphabetically, so a plain browse opens on
// names nobody recognizes. This side therefore asks the registry's own search
// for a fixed list of well-known server names, keeps only the rows this side
// can introduce in Chinese, and puts them ahead of the alphabetical page it
// also fetches. The merged page is held in a process-wide memo for half an
// hour, so reopening the tab costs nothing and deep paging continues from the
// memo's cursor.
package market

import (
	"context"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// mcpFeaturedQueries are the well-known server names the browse page asks the
// registry's search for. Each maps to at least one built-in Chinese digest;
// a search that only surfaces rows the digest table does not know contributes
// nothing.
var mcpFeaturedQueries = []string{
	"playwright", "github", "filesystem", "fetch", "sequential-thinking", "context7",
	"firecrawl", "brave-search", "exa", "tavily", "notion", "linear", "postgres",
	"postgresql", "sqlite", "mysql", "redis", "supabase", "duckdb", "docker",
	"kubernetes", "sentry", "slack", "gitlab", "git", "stripe", "google-drive",
	"desktop-commander", "obsidian", "feishu",
}

// mcpBrowseTTL is how long one merged browse page is held. Past it the next
// browse re-asks the registry; nothing refreshes behind the user's back.
const mcpBrowseTTL = 30 * time.Minute

// mcpBrowseConcurrency bounds how many featured searches run at once.
const mcpBrowseConcurrency = 6

type mcpBrowseMemo struct {
	mu     sync.Mutex
	at     time.Time
	page   []Package
	cursor string
}

var mcpBrowse = mcpBrowseMemo{}

// featuredRows asks the registry's search for one featured name and answers
// the rows this side can actually introduce — everything else is a long-tail
// squatter on a familiar word, and stays out of the featured page.
func (r *MCPRegistry) featuredRows(ctx context.Context, term string) []Package {
	v := url.Values{}
	v.Set("limit", strconv.Itoa(5))
	v.Set("version", "latest")
	v.Set("search", term)
	var raw mcpServerList
	if err := r.fetch(ctx, r.listURL(), v, maxListBody, &raw); err != nil {
		return nil // one dead search must not sink the whole browse
	}
	var out []Package
	for _, row := range raw.Servers {
		if row.Meta.Official.Status != "active" || !row.Meta.Official.IsLatest {
			continue
		}
		pkg, ok := row.Server.toPackage(row.Meta.Official.UpdatedAt)
		if !ok || mcpDigest(pkg.Handle+"/"+pkg.Name) == "" {
			continue
		}
		out = append(out, pkg)
	}
	return out
}

// browsePage fetches the merged first page: the featured servers first, then
// the registry's own alphabetical page, deduplicated by slug.
func (r *MCPRegistry) browsePage(ctx context.Context) ([]Package, string, error) {
	v := url.Values{}
	v.Set("limit", "100")
	v.Set("version", "latest")
	var raw mcpServerList
	if err := r.fetch(ctx, r.listURL(), v, manifestBodyLimit, &raw); err != nil {
		return nil, "", err
	}
	var alpha []Package
	for _, row := range raw.Servers {
		if row.Meta.Official.Status != "active" || !row.Meta.Official.IsLatest {
			continue
		}
		if pkg, ok := row.Server.toPackage(row.Meta.Official.UpdatedAt); ok {
			alpha = append(alpha, pkg)
		}
	}

	seen := map[string]bool{}
	feat := make([]Package, 0, len(mcpFeaturedQueries))
	var mu sync.Mutex
	sem := make(chan struct{}, mcpBrowseConcurrency)
	var wg sync.WaitGroup
	for _, term := range mcpFeaturedQueries {
		wg.Add(1)
		sem <- struct{}{}
		go func(term string) {
			defer wg.Done()
			defer func() { <-sem }()
			for _, pkg := range r.featuredRows(ctx, term) {
				mu.Lock()
				if !seen[pkg.Slug] {
					seen[pkg.Slug] = true
					feat = append(feat, pkg)
				}
				mu.Unlock()
			}
		}(term)
	}
	wg.Wait()

	for _, pkg := range alpha {
		if !seen[pkg.Slug] {
			seen[pkg.Slug] = true
			feat = append(feat, pkg)
		}
	}
	return feat, raw.Metadata.NextCursor, nil
}

// resetBrowseMemo drops the memo. Tests call it so one fixture's cached page
// cannot answer another's.
func resetBrowseMemo() {
	mcpBrowse.mu.Lock()
	defer mcpBrowse.mu.Unlock()
	mcpBrowse.at = time.Time{}
	mcpBrowse.page = nil
	mcpBrowse.cursor = ""
}

// browse answers the merged first page from the memo when it is fresh, and
// otherwise fetches it once and holds it.
func (r *MCPRegistry) browse(ctx context.Context) ([]Package, string, error) {
	mcpBrowse.mu.Lock()
	defer mcpBrowse.mu.Unlock()
	if time.Since(mcpBrowse.at) < mcpBrowseTTL {
		return mcpBrowse.page, mcpBrowse.cursor, nil
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	page, cursor, err := r.browsePage(ctx)
	if err != nil {
		return nil, "", err
	}
	mcpBrowse.at = time.Now()
	mcpBrowse.page, mcpBrowse.cursor = page, cursor
	return page, cursor, nil
}
