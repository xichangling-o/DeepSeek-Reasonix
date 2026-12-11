// trae_market.go — Trae's public skill and plugin marketplace as market rows.
// The listing endpoints answer without an account; every row carries the
// publisher's own Chinese and English descriptions, and the install source is
// either a direct SKILL.md (a skill) or the marketplace's package archive (a
// plugin, whose detail endpoint names it with a checksum). Nothing on this
// market was reviewed, so every install takes the trust path a preview pins.
package market

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	traeAPIHost = "api.trae.com.cn"
	// Deep offsets are walked token page by token page; twenty pages bound how
	// far a listing can walk before it honestly returns nothing.
	traeMaxWalkPages = 20
	traePageSize     = defaultPageSize
)

// TraeMarket serves one fixed host's skill and plugin listings.
type TraeMarket struct {
	http  *http.Client
	base  url.URL
	cache *diskCache
}

// WithCache returns a market that keeps its listings' last good pages under
// root and serves them, marked, when the API cannot answer. Empty root leaves
// caching off.
func (m *TraeMarket) WithCache(root string) *TraeMarket {
	out := *m
	out.cache = thirdPartyCache(root)
	return &out
}

// NewTraeMarket wraps hc (the caller's proxy-aware client) for Trae's market.
func NewTraeMarket(hc *http.Client) *TraeMarket {
	return newTraeMarket(url.URL{Scheme: "https", Host: traeAPIHost}, hc)
}

func newTraeMarket(base url.URL, hc *http.Client) *TraeMarket {
	if hc == nil {
		hc = &http.Client{}
	}
	c := *hc
	c.Timeout = requestTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &TraeMarket{http: &c, base: base}
}

// traeI18n is the description translations one row carries, keyed by language.
type traeI18n struct {
	Description map[string]string `json:"description"`
}

func (t traeI18n) zh() string {
	for _, k := range []string{"zh-cn", "zh-CN", "zh"} {
		if s := strings.TrimSpace(t.Description[k]); s != "" {
			return s
		}
	}
	return ""
}

type traeSkill struct {
	SkillID     string       `json:"skill_id"`
	Name        string       `json:"name"`
	DisplayName string       `json:"display_name"`
	Description string       `json:"description"`
	I18n        traeI18n     `json:"i18n"`
	Version     string       `json:"version"`
	Categories  []string     `json:"categories"`
	SkillMDURL  string       `json:"skill_md_url"`
	IconURL     string       `json:"icon_url"`
	UpdatedAt   flexibleText `json:"updated_at"`
}

type traePlugin struct {
	PluginID        string   `json:"plugin_id"`
	OriginName      string   `json:"origin_plugin_name"`
	Description     string   `json:"description"`
	I18n            traeI18n `json:"i18n"`
	IconURL         string   `json:"icon_url"`
	Registry        string   `json:"registry"`
	Version         string   `json:"version"`
	Categories      []string `json:"categories"`
	DownloadsCount  int      `json:"downloads_count"`
	UpdatedAtMillis int64    `json:"updated_at"`
	Status          string   `json:"status"`
	Visibility      string   `json:"visibility"`
	IsDeleted       bool     `json:"is_deleted"`
}

type traeListEnvelope struct {
	Success string `json:"success"`
	Data    struct {
		Skills        []traeSkill  `json:"skills"`
		Plugins       []traePlugin `json:"plugins"`
		NextPageToken string       `json:"next_page_token"`
	} `json:"data"`
}

type traeDetailEnvelope struct {
	Data struct {
		DownloadURL string `json:"download_url"`
	} `json:"data"`
}

// List answers one kind's listing page. The API pages by an opaque token, so a
// deep offset walks forward from the start, bounded; past the bound it
// honestly returns nothing rather than guessing.
func (m *TraeMarket) List(ctx context.Context, q Query) (Page, error) {
	switch q.Kind {
	case "skill":
		raw, note, err := m.walkSkills(ctx, q.Q, max(0, min(q.Offset, 10000))+defaultPageSize)
		if err != nil {
			return Page{}, err
		}
		page, err := slicePage(skillPackages(raw), q.Offset)
		if err != nil {
			return Page{}, err
		}
		page.Cache = note
		return page, nil
	case "plugin":
		raw, note, err := m.walkPlugins(ctx, q.Q, max(0, min(q.Offset, 10000))+defaultPageSize)
		if err != nil {
			return Page{}, err
		}
		page, err := slicePage(pluginPackages(raw), q.Offset)
		if err != nil {
			return Page{}, err
		}
		page.Cache = note
		return page, nil
	}
	return Page{Limit: defaultPageSize}, nil
}

// walkSkills collects raw skill rows until at least want are held, following
// the API's opaque page token. It stops early when the listing runs out. The
// note is set when any page the walk read was the API's last good copy.
func (m *TraeMarket) walkSkills(ctx context.Context, query string, want int) ([]traeSkill, *CacheNote, error) {
	var out []traeSkill
	var note *CacheNote
	token := ""
	for page := 0; page < traeMaxWalkPages && len(out) < want; page++ {
		v := url.Values{}
		v.Set("page_size", strconv.Itoa(traePageSize))
		if s := strings.TrimSpace(query); s != "" {
			v.Set("query", s)
		}
		if token != "" {
			v.Set("next_page_token", token)
		}
		var env traeListEnvelope
		paged, err := m.fetch(ctx, "/extensions/api/-/skill/list-v3", v, &env)
		if err != nil {
			return nil, nil, err
		}
		note = firstNote(note, paged)
		out = append(out, env.Data.Skills...)
		if env.Data.NextPageToken == "" || env.Data.NextPageToken == token {
			break
		}
		token = env.Data.NextPageToken
	}
	return out, note, nil
}

// walkPlugins is walkSkills over the plugin listing.
func (m *TraeMarket) walkPlugins(ctx context.Context, query string, want int) ([]traePlugin, *CacheNote, error) {
	var out []traePlugin
	var note *CacheNote
	token := ""
	for page := 0; page < traeMaxWalkPages && len(out) < want; page++ {
		v := url.Values{}
		v.Set("page_size", strconv.Itoa(traePageSize))
		if s := strings.TrimSpace(query); s != "" {
			v.Set("query", s)
		}
		if token != "" {
			v.Set("next_page_token", token)
		}
		var env traeListEnvelope
		paged, err := m.fetch(ctx, "/extensions/api/-/plugin/list", v, &env)
		if err != nil {
			return nil, nil, err
		}
		note = firstNote(note, paged)
		out = append(out, env.Data.Plugins...)
		if env.Data.NextPageToken == "" || env.Data.NextPageToken == token {
			break
		}
		token = env.Data.NextPageToken
	}
	return out, note, nil
}

// skillPackages maps the raw rows. A row's slug takes its public name, which
// this market keeps unique; the id's owner/path spelling carries slashes a
// slug cannot, so it is only the fallback when a name is missing. Rows whose
// every identity fails the slug rules drop out — a handful of this market's
// rows name themselves outside that alphabet.
func skillPackages(rows []traeSkill) []Package {
	out := make([]Package, 0, len(rows))
	seen := map[string]bool{}
	for _, s := range rows {
		id := strings.TrimSpace(s.Name)
		if id == "" {
			id = strings.TrimSpace(s.SkillID)
		}
		if id == "" || seen[id] || !slugPart(id) {
			continue
		}
		seen[id] = true
		summary := strings.TrimSpace(s.I18n.zh())
		if summary == "" {
			summary = strings.TrimSpace(s.Description)
		}
		out = append(out, Package{
			Kind:          "skill",
			Handle:        TraeSource,
			Name:          id,
			Slug:          TraeSource + "/" + id,
			Summary:       summary,
			Description:   strings.TrimSpace(s.Description),
			IconUrl:       strings.TrimSpace(s.IconURL),
			Tags:          append([]string(nil), s.Categories...),
			LatestVersion: s.Version,
			Status:        "active",
			UpdatedAt:     traeStamp(s.UpdatedAt),
			// Pinned stays nil: no reviewer has bound a digest to anything here.
		})
	}
	return out
}

// pluginPackages maps the raw rows, keeping published public entries and
// collapsing re-listings of one plugin to its first row.
func pluginPackages(rows []traePlugin) []Package {
	out := make([]Package, 0, len(rows))
	seen := map[string]bool{}
	for _, p := range rows {
		if p.Status != "PUBLISHED" || p.Visibility != "PUBLIC" || p.IsDeleted {
			continue
		}
		name := strings.TrimSpace(p.OriginName)
		if name == "" || seen[name] || !slugPart(name) {
			continue
		}
		seen[name] = true
		summary := strings.TrimSpace(p.I18n.zh())
		if summary == "" {
			summary = strings.TrimSpace(p.Description)
		}
		out = append(out, Package{
			Kind:          "plugin",
			Handle:        TraeSource,
			Name:          name,
			Slug:          TraeSource + "/" + name,
			Summary:       summary,
			Description:   strings.TrimSpace(p.Description),
			IconUrl:       strings.TrimSpace(p.IconURL),
			Tags:          append([]string(nil), p.Categories...),
			LatestVersion: p.Version,
			InstallCount:  p.DownloadsCount,
			Status:        "active",
			UpdatedAt:     traeMillis(p.UpdatedAtMillis),
		})
	}
	return out
}

// Detail answers one row with its install source: a skill's direct SKILL.md,
// or a plugin's package archive as the detail endpoint names it.
func (m *TraeMarket) Detail(ctx context.Context, slug string) (Detail, error) {
	handle, name, err := SplitSlug(slug)
	if err != nil {
		return Detail{}, err
	}
	if handle != TraeSource {
		return Detail{}, ErrNotFound
	}
	// The listing is the only index this market offers, so the detail walks it
	// with the name as the query and reads the exact match's own fields.
	rows, note, _ := m.walkSkills(ctx, name, 100)
	for _, s := range rows {
		if strings.TrimSpace(s.Name) != name && strings.TrimSpace(s.SkillID) != name {
			continue
		}
		pkgs := skillPackages([]traeSkill{s})
		if len(pkgs) == 0 || strings.TrimSpace(s.SkillMDURL) == "" {
			break
		}
		return Detail{Package: pkgs[0], Cache: note, Approved: &Version{Version: firstNonEmpty(s.Version, "1"), Source: s.SkillMDURL}}, nil
	}
	return m.pluginDetail(ctx, name)
}

// pluginDetail finds one plugin in the listing, then reads its detail endpoint
// for the package archive an install would fetch.
func (m *TraeMarket) pluginDetail(ctx context.Context, name string) (Detail, error) {
	var raw *traePlugin
	rows, note, _ := m.walkPlugins(ctx, name, 100)
	for i := range rows {
		if strings.TrimSpace(rows[i].OriginName) == name {
			raw = &rows[i]
			break
		}
	}
	if raw == nil {
		return Detail{}, ErrNotFound
	}
	pkgs := pluginPackages([]traePlugin{*raw})
	if len(pkgs) == 0 {
		return Detail{}, ErrNotFound
	}
	v := url.Values{}
	v.Set("plugin_id", raw.PluginID)
	v.Set("registry", raw.Registry)
	var detail traeDetailEnvelope
	paged, err := m.fetch(ctx, "/extensions/api/-/plugin/detail", v, &detail)
	if err != nil {
		return Detail{}, err
	}
	note = firstNote(note, paged)
	source := strings.TrimSpace(detail.Data.DownloadURL)
	if source == "" || !remoteZipURL(source) {
		return Detail{Package: pkgs[0], Cache: note}, nil
	}
	return Detail{Package: pkgs[0], Cache: note, Approved: &Version{Version: firstNonEmpty(pkgs[0].LatestVersion, "1"), Source: source}}, nil
}

// flexibleText reads one JSON field that some rows spell as a string and
// others as a number, keeping the literal either way.
type flexibleText string

func (t *flexibleText) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*t = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = flexibleText(s)
		return nil
	}
	*t = flexibleText(b)
	return nil
}

// traeStamp normalizes one row's timestamp: an epoch renders as RFC3339 in
// UTC, a date the publisher already wrote stays as it came.
func traeStamp(raw flexibleText) string {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return ""
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
		return traeMillis(ms)
	}
	return s
}

func traeMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func (m *TraeMarket) fetch(ctx context.Context, path string, query url.Values, into any) (*CacheNote, error) {
	u := m.base
	u.Path = path
	return cachedDoc(ctx, m.http, m.cache, u, query, maxListBody, into)
}

// firstNote is the earlier of two cache notes, so a page that answered from
// its last good copy is reported however many pages followed it.
func firstNote(a, b *CacheNote) *CacheNote {
	if a != nil {
		return a
	}
	return b
}

var _ Registry = (*TraeMarket)(nil)
