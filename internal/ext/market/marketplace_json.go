// marketplace_json.go — the Claude Code plugin marketplace manifest shape as
// market rows, which ZCode's official CDN serves: a plugin may carry skills,
// commands, agents or MCP servers, and every row is a publisher's claim no
// reviewer has pinned. Entries install from their marketplace's own package
// archive.
package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// zcodeMarketURL is ZCode's official plugin marketplace document.
	zcodeMarketURL = "https://cdn-zcode.z.ai/zcode/official-plugin/marketplace.json"
	// manifestBodyLimit bounds one marketplace document; four megabytes allows
	// a market that grew past what one page of browsing can honestly serve.
	manifestBodyLimit = 4 << 20
)

// The manifest is one document per market and both browse and detail read it,
// so it is held in a process-wide memo for a few minutes: opening an entry's
// detail after a browse costs no second fetch, and a refresh=1 read still
// bypasses it.
const manifestTTL = 5 * time.Minute

var manifestMemo = struct {
	mu       sync.Mutex
	at       time.Time
	base     string
	manifest marketplaceManifest
	note     *CacheNote
}{}

// NewZCodeMarket serves ZCode's official marketplace from its fixed CDN host.
func NewZCodeMarket(hc *http.Client) *PluginMarketplace {
	return newPluginMarketplace(ZCodeSource, mustURL(zcodeMarketURL), hc)
}

func mustURL(raw string) url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return *u
}

// PluginMarketplace serves one marketplace.json document.
type PluginMarketplace struct {
	http   *http.Client
	base   url.URL
	handle string
	cache  *diskCache
}

// WithCache returns a marketplace that keeps its manifest's last good copy
// under root and serves it, marked, when the CDN cannot answer. Empty root
// leaves caching off.
func (m *PluginMarketplace) WithCache(root string) *PluginMarketplace {
	out := *m
	out.cache = thirdPartyCache(root)
	return &out
}

func newPluginMarketplace(handle string, base url.URL, hc *http.Client) *PluginMarketplace {
	if hc == nil {
		hc = &http.Client{}
	}
	c := *hc
	c.Timeout = requestTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &PluginMarketplace{http: &c, base: base, handle: handle}
}

// marketplaceEntry is one plugin row as the manifest describes it. Only the
// fields this side maps are named; the rest is untrusted data it ignores.
type marketplaceEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Homepage    string   `json:"homepage"`
	Icon        string   `json:"icon"`
	Category    string   `json:"category"`
	Keywords    []string `json:"keywords"`
	Author      *struct {
		Name string `json:"name"`
	} `json:"author"`
	DescriptionI18n map[string]string `json:"description_i18n"`
	ComponentTypes  []string          `json:"componentTypes"`
	PublisherType   string            `json:"publisherType"`
	// Source stays raw here and is interpreted only where the manifest's own
	// source kind names a shape this side knows.
	Source json.RawMessage `json:"source"`
}

type marketplaceManifest struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Plugins     []marketplaceEntry `json:"plugins"`
}

// zipSource is the object source shape: the marketplace's own package archive.
type zipSource struct {
	Source string `json:"source"`
	Type   string `json:"type"`
	URL    string `json:"url"`
}

func (m *PluginMarketplace) fetchManifest(ctx context.Context) (marketplaceManifest, *CacheNote, error) {
	key := m.base.String()
	manifestMemo.mu.Lock()
	if !refreshAsked(ctx) && manifestMemo.base == key && time.Since(manifestMemo.at) < manifestTTL {
		manifest, note := manifestMemo.manifest, manifestMemo.note
		manifestMemo.mu.Unlock()
		return manifest, note, nil
	}
	manifestMemo.mu.Unlock()
	var manifest marketplaceManifest
	note, err := cachedDoc(ctx, m.http, m.cache, m.base, nil, manifestBodyLimit, &manifest)
	if err != nil {
		return marketplaceManifest{}, nil, err
	}
	manifestMemo.mu.Lock()
	manifestMemo.at, manifestMemo.base, manifestMemo.manifest, manifestMemo.note = time.Now(), key, manifest, note
	manifestMemo.mu.Unlock()
	return manifest, note, nil
}

// List answers the manifest's rows as one in-memory listing: the document is
// the whole market, so paging slices it and search narrows it here.
func (m *PluginMarketplace) List(ctx context.Context, q Query) (Page, error) {
	if q.Kind != "" && q.Kind != "plugin" {
		return Page{Limit: defaultPageSize}, nil
	}
	manifest, note, err := m.fetchManifest(ctx)
	if err != nil {
		return Page{}, err
	}
	pkgs := make([]Package, 0, len(manifest.Plugins))
	for _, e := range manifest.Plugins {
		pkg, ok := m.toPackage(e)
		if !ok {
			continue
		}
		if q.Q != "" && !matchesQuery(pkg, q.Q) {
			continue
		}
		pkgs = append(pkgs, pkg)
	}
	page, err := slicePage(pkgs, q.Offset)
	if err != nil {
		return Page{}, err
	}
	page.Cache = note
	return page, nil
}

// Detail answers one row with the package archive an install would fetch.
func (m *PluginMarketplace) Detail(ctx context.Context, slug string) (Detail, error) {
	handle, name, err := SplitSlug(slug)
	if err != nil {
		return Detail{}, err
	}
	if handle != m.handle {
		return Detail{}, ErrNotFound
	}
	manifest, note, err := m.fetchManifest(ctx)
	if err != nil {
		return Detail{}, err
	}
	for _, e := range manifest.Plugins {
		if e.Name != name {
			continue
		}
		pkg, ok := m.toPackage(e)
		if !ok {
			return Detail{}, ErrNotFound
		}
		out := Detail{Package: pkg, Cache: note}
		if source := m.installSource(e); source != "" {
			out.Approved = &Version{Version: firstNonEmpty(e.Version, "1"), Source: source}
		}
		return out, nil
	}
	return Detail{}, ErrNotFound
}

// installSource picks what an install would fetch: the row's own zip archive
// when the manifest names one. Empty means the row is listed but nothing here
// could install it.
func (m *PluginMarketplace) installSource(e marketplaceEntry) string {
	var zs zipSource
	if json.Unmarshal(e.Source, &zs) == nil && zs.Source == "url" && remoteZipURL(zs.URL) {
		return zs.URL
	}
	return ""
}

// toPackage maps one manifest entry onto a listed package. The Chinese
// description leads when the publisher supplies one, since that is the field
// this market's readers actually act on.
func (m *PluginMarketplace) toPackage(e marketplaceEntry) (Package, bool) {
	name := strings.TrimSpace(e.Name)
	if !slugPart(name) {
		return Package{}, false
	}
	summary := strings.TrimSpace(e.Description)
	if zh := strings.TrimSpace(e.DescriptionI18n["zh-CN"]); zh != "" {
		summary = zh
	}
	tags := append([]string(nil), e.Keywords...)
	if e.Category != "" {
		tags = append([]string{e.Category}, tags...)
	}
	for _, c := range e.ComponentTypes {
		tags = append(tags, "c:"+c)
	}
	return Package{
		Kind:          "plugin",
		Handle:        m.handle,
		Name:          name,
		Slug:          m.handle + "/" + name,
		Summary:       summary,
		Description:   strings.TrimSpace(e.Description),
		Homepage:      e.Homepage,
		IconUrl:       strings.TrimSpace(e.Icon),
		Tags:          tags,
		LatestVersion: e.Version,
		Verified:      e.PublisherType == "official",
		Status:        "active",
		// Pinned stays nil: no reviewer has bound a digest to anything here.
	}, true
}

func matchesQuery(p Package, q string) bool {
	hay := strings.ToLower(p.Name + " " + p.Summary + " " + p.Description + " " + strings.Join(p.Tags, " "))
	for _, part := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, part) {
			return false
		}
	}
	return true
}

func slicePage(pkgs []Package, offset int) (Page, error) {
	want := max(0, min(offset, 10000))
	if want >= len(pkgs) {
		return Page{Packages: nil, Limit: defaultPageSize, Offset: offset}, nil
	}
	end := min(want+defaultPageSize, len(pkgs))
	return Page{Packages: pkgs[want:end], Limit: defaultPageSize, Offset: offset}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// fetchJSON makes one GET and decodes a 2xx answer into into, reading at most
// limit bytes of it.
func fetchJSON(ctx context.Context, hc *http.Client, u url.URL, query url.Values, limit int64, into any) error {
	u.RawQuery = query.Encode()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "reasonix-market/1.0")
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: HTTP %d", ErrBadResponse, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if int64(len(body)) > limit {
		return fmt.Errorf("%w: body over %d bytes", ErrBadResponse, limit)
	}
	if err := decode(body, into); err != nil {
		return err
	}
	return nil
}

// compile-time proof the adapters serve the same registry surface the
// first-party client does, so the serve layer can swap one for another.
var _ Registry = (*PluginMarketplace)(nil)
