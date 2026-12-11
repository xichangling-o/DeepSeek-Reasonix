// mcp_registry.go — the official MCP registry (registry.modelcontextprotocol.io)
// as a second market source, mapped onto the mcp kind. Spike: browse and the
// install-source mapping only. Nothing on that registry carries a reviewer's
// digest, so every row is unpinned and every install takes the unreviewed trust
// path; publish, votes, and the browse cache deliberately have no part here.
package market

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	mcpRegistryHost = "registry.modelcontextprotocol.io"
	// Deep offsets are walked cursor page by cursor page; twenty pages bound
	// how far a listing can walk before it honestly returns nothing.
	mcpMaxWalkPages = 20
)

// MCPRegistry serves the official MCP registry as market rows. Every field it
// lists is a publisher's claim; none of it decides what gets installed.
type MCPRegistry struct {
	http *http.Client
	base url.URL
}

// NewMCPRegistry wraps hc (the caller's proxy-aware client) for the registry.
func NewMCPRegistry(hc *http.Client) *MCPRegistry {
	return newMCPRegistry(url.URL{Scheme: "https", Host: mcpRegistryHost}, hc)
}

func newMCPRegistry(base url.URL, hc *http.Client) *MCPRegistry {
	if hc == nil {
		hc = &http.Client{}
	}
	c := *hc
	c.Timeout = requestTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &MCPRegistry{http: &c, base: base}
}

// The wire shape of the registry's server record. Only the fields this side
// maps are named; the rest is untrusted data this side ignores.
type mcpServerRecord struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Version     string `json:"version"`
	WebsiteUrl  string `json:"websiteUrl"`
	Repository  *struct {
		URL string `json:"url"`
	} `json:"repository,omitempty"`
	Remotes []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"remotes,omitempty"`
	Packages []struct {
		RegistryType string `json:"registryType"`
		Identifier   string `json:"identifier"`
	} `json:"packages,omitempty"`
}

type mcpServerRow struct {
	Server mcpServerRecord `json:"server"`
	Meta   struct {
		Official struct {
			Status    string `json:"status"`
			IsLatest  bool   `json:"isLatest"`
			UpdatedAt string `json:"updatedAt"`
		} `json:"io.modelcontextprotocol.registry/official"`
	} `json:"_meta"`
}

type mcpServerList struct {
	Servers  []mcpServerRow `json:"servers"`
	Metadata struct {
		NextCursor string `json:"nextCursor"`
	} `json:"metadata"`
}

type mcpServerEnvelope struct {
	Server mcpServerRecord `json:"server"`
	Meta   struct {
		Official struct {
			Status      string `json:"status"`
			PublishedAt string `json:"publishedAt"`
			UpdatedAt   string `json:"updatedAt"`
		} `json:"io.modelcontextprotocol.registry/official"`
	} `json:"_meta"`
}

// installSource picks the source an install would fetch: an https remote URL
// first, then an npm package — the two shapes sourceInstallable admits for the
// mcp kind. Empty means the row is listed but nothing here could install it.
func (s mcpServerRecord) installSource() string {
	for _, rem := range s.Remotes {
		if rest, ok := strings.CutPrefix(rem.URL, "git:github.com/"); ok {
			return "https://github.com/" + rest
		}
		if u, err := url.Parse(rem.URL); err == nil && u.Scheme == "https" && u.Host != "" {
			return rem.URL
		}
	}
	for _, p := range s.Packages {
		if p.RegistryType == "npm" && npmPackage(p.Identifier) {
			return p.Identifier
		}
	}
	return ""
}

// package maps one registry row onto a listed package. ok is false when the
// server's name does not split into a slug this side can serve. The summary
// leads with this side's built-in Chinese digest when the server has one —
// the field a reader of this market actually acts on — and falls back to the
// publisher's own title.
func (s mcpServerRecord) toPackage(updatedAt string) (Package, bool) {
	handle, name, ok := strings.Cut(strings.TrimSpace(s.Name), "/")
	if !ok || !slugPart(handle) || !slugPart(name) {
		return Package{}, false
	}
	var repo string
	if s.Repository != nil {
		repo = s.Repository.URL
	}
	summary := s.Title
	if zh := mcpDigest(s.Name); zh != "" {
		summary = zh
	}
	return Package{
		Kind:          "mcp",
		Handle:        handle,
		Name:          name,
		Slug:          handle + "/" + name,
		Summary:       summary,
		Description:   s.Description,
		Homepage:      s.WebsiteUrl,
		RepoURL:       repo,
		LatestVersion: s.Version,
		UpdatedAt:     updatedAt,
		// Pinned stays nil: no reviewer has bound a digest to anything here.
	}, true
}

// List answers the registry's latest server rows as mcp packages. The registry
// pages by cursor, so a deep offset walks forward from the start, bounded; past
// the bound it honestly returns nothing rather than guessing.
func (r *MCPRegistry) List(ctx context.Context, q Query) (Page, error) {
	// The registry carries only MCP services, and nothing on it was reviewed:
	// a reviewed-only listing has no rows here at all.
	if (q.Kind != "" && q.Kind != "mcp") || q.Pinned {
		return Page{Limit: defaultPageSize}, nil
	}
	if strings.TrimSpace(q.Q) != "" {
		return r.search(ctx, q)
	}
	// Browse: the merged first page (featured servers first) answers on its
	// own while the offset is inside it; past that the alphabetical tail
	// continues from the memo's cursor in the registry's own order.
	page, cursor, err := r.browse(ctx)
	if err != nil {
		return Page{}, err
	}
	want := max(0, min(q.Offset, mcpMaxWalkPages*defaultPageSize))
	if want >= len(page) {
		tail, err := r.walkFrom(ctx, cursor, want-len(page)+defaultPageSize)
		if err != nil {
			return Page{}, err
		}
		page = append(append([]Package{}, page...), tail...)
	}
	end := min(want+defaultPageSize, len(page))
	if want >= len(page) {
		return Page{Packages: nil, Limit: defaultPageSize, Offset: q.Offset}, nil
	}
	return Page{Packages: page[want:end], Limit: defaultPageSize, Offset: q.Offset}, nil
}

// search walks the registry's own relevance-ordered answer for the query.
func (r *MCPRegistry) search(ctx context.Context, q Query) (Page, error) {
	want := max(0, min(q.Offset, mcpMaxWalkPages*defaultPageSize))
	var pkgs []Package
	cursor := ""
	for page := 0; page < mcpMaxWalkPages && len(pkgs) < want+defaultPageSize; page++ {
		var raw mcpServerList
		v := url.Values{}
		v.Set("limit", strconv.Itoa(defaultPageSize))
		v.Set("version", "latest")
		if s := strings.TrimSpace(q.Q); s != "" {
			v.Set("search", s)
		}
		if cursor != "" {
			v.Set("cursor", cursor)
		}
		if err := r.fetch(ctx, r.listURL(), v, maxListBody, &raw); err != nil {
			return Page{}, err
		}
		// A registry that repeats a cursor would answer the same rows forever;
		// skip the page instead of walking it a second time.
		if raw.Metadata.NextCursor != "" && raw.Metadata.NextCursor == cursor {
			break
		}
		for _, row := range raw.Servers {
			// version=latest should already keep one row per server; the filter
			// stays as a defense against a registry that ignores the parameter.
			if row.Meta.Official.Status != "active" || !row.Meta.Official.IsLatest {
				continue
			}
			if pkg, ok := row.Server.toPackage(row.Meta.Official.UpdatedAt); ok {
				pkgs = append(pkgs, pkg)
			}
		}
		if raw.Metadata.NextCursor == "" {
			break
		}
		cursor = raw.Metadata.NextCursor
	}
	end := min(want+defaultPageSize, len(pkgs))
	if want >= len(pkgs) {
		return Page{Packages: nil, Limit: defaultPageSize, Offset: q.Offset}, nil
	}
	return Page{Packages: pkgs[want:end], Limit: defaultPageSize, Offset: q.Offset}, nil
}

// walkFrom continues the alphabetical listing from a page's cursor until need
// rows are held, bounded by the walk-page ceiling.
func (r *MCPRegistry) walkFrom(ctx context.Context, cursor string, need int) ([]Package, error) {
	var pkgs []Package
	for page := 0; page < mcpMaxWalkPages && cursor != "" && len(pkgs) < need; page++ {
		var raw mcpServerList
		v := url.Values{}
		v.Set("limit", "100")
		v.Set("version", "latest")
		v.Set("cursor", cursor)
		if err := r.fetch(ctx, r.listURL(), v, manifestBodyLimit, &raw); err != nil {
			return pkgs, err
		}
		if raw.Metadata.NextCursor != "" && raw.Metadata.NextCursor == cursor {
			break
		}
		for _, row := range raw.Servers {
			if row.Meta.Official.Status != "active" || !row.Meta.Official.IsLatest {
				continue
			}
			if pkg, ok := row.Server.toPackage(row.Meta.Official.UpdatedAt); ok {
				pkgs = append(pkgs, pkg)
			}
		}
		cursor = raw.Metadata.NextCursor
	}
	return pkgs, nil
}

// Detail answers the latest record of one server. Its approved version carries
// no content digest — nothing on this registry was reviewed — so installing it
// takes the person's explicit trust pinned to the preview they confirmed.
func (r *MCPRegistry) Detail(ctx context.Context, slug string) (Detail, error) {
	handle, name, err := SplitSlug(slug)
	if err != nil {
		return Detail{}, err
	}
	var raw mcpServerEnvelope
	server := handle + "/" + name
	// The name's slash must survive as one path segment: Path holds the decoded
	// form and RawPath its escaped spelling, or url.URL.String escapes twice.
	u := r.base
	u.Path = "/v0/servers/" + server + "/versions/latest"
	u.RawPath = "/v0/servers/" + url.PathEscape(server) + "/versions/latest"
	if err := r.fetch(ctx, u, nil, maxDetailBody, &raw); err != nil {
		return Detail{}, err
	}
	if raw.Meta.Official.Status != "active" {
		return Detail{}, ErrNotFound
	}
	pkg, ok := raw.Server.toPackage(raw.Meta.Official.UpdatedAt)
	if !ok {
		return Detail{}, ErrNotFound
	}
	out := Detail{Package: pkg}
	if src := raw.Server.installSource(); src != "" {
		out.Approved = &Version{Version: raw.Server.Version, Source: src, CreatedAt: raw.Meta.Official.PublishedAt}
	}
	return out, nil
}

// listURL is the servers listing endpoint of the fixed registry host.
func (r *MCPRegistry) listURL() url.URL {
	u := r.base
	u.Path = "/v0/servers"
	return u
}

// fetch makes one GET to the fixed registry host and decodes a 2xx answer into
// into, reading at most limit bytes of it.
func (r *MCPRegistry) fetch(ctx context.Context, u url.URL, query url.Values, limit int64, into any) error {
	u.RawQuery = query.Encode()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	resp, err := r.http.Do(req)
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

// compile-time proof the adapter satisfies the same interface the first-party
// client serves, so the serve layer can swap one for the other.
var _ Registry = (*MCPRegistry)(nil)
