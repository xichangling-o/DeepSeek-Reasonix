// skillhub_market.go — SkillHub's public skill store as market rows. The
// search, showcase and detail endpoints answer without an account; every row
// is a publisher's claim and installs from its downloadable skill archive.
package market

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	skillHubAPIHost = "api.skillhub.cn"
	skillHubPageCap = 100
)

// SkillHubMarket serves one fixed host's skill listings.
type SkillHubMarket struct {
	http  *http.Client
	base  url.URL
	cache *diskCache
}

// WithCache keeps the last good anonymous pages under root and serves them,
// marked, when SkillHub cannot answer. Empty root leaves caching off.
func (m *SkillHubMarket) WithCache(root string) *SkillHubMarket {
	out := *m
	out.cache = thirdPartyCache(root)
	return &out
}

// NewSkillHubMarket wraps hc (the caller's proxy-aware client) for SkillHub.
func NewSkillHubMarket(hc *http.Client) *SkillHubMarket {
	return newSkillHubMarket(url.URL{Scheme: "https", Host: skillHubAPIHost}, hc)
}

func newSkillHubMarket(base url.URL, hc *http.Client) *SkillHubMarket {
	if hc == nil {
		hc = &http.Client{}
	}
	c := *hc
	c.Timeout = requestTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &SkillHubMarket{http: &c, base: base}
}

type skillhubNamespace struct {
	Handle        string `json:"handle"`
	DisplayName   string `json:"displayName"`
	PublicSlug    string `json:"publicSlug"`
	CanonicalName string `json:"canonicalName"`
}

type skillhubRow struct {
	Slug          string             `json:"slug"`
	Name          string             `json:"name"`
	DisplayName   string             `json:"displayName"`
	Description   string             `json:"description"`
	DescriptionZh string             `json:"description_zh"`
	Summary       string             `json:"summary"`
	Version       string             `json:"version"`
	IconURL       string             `json:"icon_url"`
	IconURLCamel  string             `json:"iconUrl"`
	Downloads     int                `json:"downloads"`
	Stars         int                `json:"stars"`
	Tags          []string           `json:"tags"`
	UpdatedAt     flexibleText       `json:"updated_at"`
	Namespace     *skillhubNamespace `json:"namespace"`
	Homepage      string             `json:"homepage"`
}

type skillhubSearchEnvelope struct {
	Results []skillhubRow `json:"results"`
}

type skillhubShowcaseEnvelope struct {
	Skills []skillhubRow `json:"skills"`
}

type skillhubDetailEnvelope struct {
	Slug      string            `json:"slug"`
	Namespace skillhubNamespace `json:"namespace"`
	Skill     struct {
		Slug        string            `json:"slug"`
		DisplayName string            `json:"displayName"`
		Summary     string            `json:"summary"`
		SummaryZh   string            `json:"summary_zh"`
		IconURL     string            `json:"iconUrl"`
		Category    string            `json:"category"`
		Tags        map[string]string `json:"tags"`
		Stats       struct {
			Downloads int `json:"downloads"`
			Installs  int `json:"installs"`
			Stars     int `json:"stars"`
		} `json:"stats"`
		UpdatedAt flexibleText `json:"updatedAt"`
	} `json:"skill"`
	LatestVersion struct {
		Version string `json:"version"`
	} `json:"latestVersion"`
}

// List answers one skill listing page. Search pages by limit; the showcase
// endpoints return a bounded top list that is sliced locally.
func (m *SkillHubMarket) List(ctx context.Context, q Query) (Page, error) {
	if q.Kind != "" && q.Kind != "skill" {
		return Page{Limit: defaultPageSize}, nil
	}
	offset := max(0, min(q.Offset, 10000))
	want := min(offset+defaultPageSize, skillHubPageCap)
	query := strings.TrimSpace(q.Q)
	var rows []skillhubRow
	var note *CacheNote
	var err error
	if query != "" {
		v := url.Values{}
		v.Set("q", query)
		v.Set("limit", strconv.Itoa(want))
		var env skillhubSearchEnvelope
		note, err = m.fetch(ctx, "/api/v1/search", v, &env)
		rows = env.Results
	} else {
		section := "recommended"
		switch strings.TrimSpace(q.Sort) {
		case "trending":
			section = "trending"
		case "new":
			section = "newest"
		case "installs":
			section = "hot"
		}
		var env skillhubShowcaseEnvelope
		note, err = m.fetch(ctx, "/api/v1/showcase/"+section, nil, &env)
		rows = env.Skills
	}
	if err != nil {
		return Page{}, err
	}
	packages := skillhubPackages(rows)
	start := min(offset, len(packages))
	end := min(start+defaultPageSize, len(packages))
	return Page{Packages: packages[start:end], Limit: defaultPageSize, Offset: offset, Cache: note}, nil
}

// Detail answers one skill by its requested namespace/slug and names the zip
// download endpoint as the install source; no reviewer pinned anything here.
func (m *SkillHubMarket) Detail(ctx context.Context, slug string) (Detail, error) {
	handle, name, err := SplitSlug(slug)
	if err != nil {
		return Detail{}, err
	}
	if !slugPart(handle) || !slugPart(name) {
		return Detail{}, ErrNotFound
	}
	v := url.Values{}
	if handle != SkillHubSource {
		v.Set("namespace", handle)
	}
	var raw skillhubDetailEnvelope
	note, err := m.fetch(ctx, "/api/v1/skills/"+url.PathEscape(name), v, &raw)
	if err != nil {
		return Detail{}, err
	}
	if strings.TrimSpace(raw.Namespace.Handle) != "" && raw.Namespace.Handle != handle {
		return Detail{}, ErrNotFound
	}
	summary := firstNonEmpty(strings.TrimSpace(raw.Skill.SummaryZh), strings.TrimSpace(raw.Skill.Summary))
	tags := make([]string, 0, len(raw.Skill.Tags))
	for tag := range raw.Skill.Tags {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	pkg := Package{
		Kind:          "skill",
		Handle:        handle,
		Name:          name,
		Slug:          handle + "/" + name,
		Summary:       summary,
		Description:   strings.TrimSpace(raw.Skill.Summary),
		IconUrl:       strings.TrimSpace(raw.Skill.IconURL),
		Tags:          tags,
		LatestVersion: firstNonEmpty(strings.TrimSpace(raw.LatestVersion.Version), "1"),
		InstallCount:  raw.Skill.Stats.Downloads,
		StarCount:     raw.Skill.Stats.Stars,
		Status:        "active",
		UpdatedAt:     traeStamp(raw.Skill.UpdatedAt),
	}
	download := m.base
	download.Path = "/api/v1/download"
	download.RawQuery = url.Values{"slug": {name}, "namespace": {handle}}.Encode()
	return Detail{
		Package:  pkg,
		Approved: &Version{Version: pkg.LatestVersion, Source: download.String()},
		Cache:    note,
	}, nil
}

func skillhubPackages(rows []skillhubRow) []Package {
	out := make([]Package, 0, len(rows))
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Slug)
		if name == "" {
			name = strings.TrimSpace(r.Name)
		}
		handle := SkillHubSource
		if r.Namespace != nil && slugPart(strings.TrimSpace(r.Namespace.Handle)) {
			handle = strings.TrimSpace(r.Namespace.Handle)
		}
		if !slugPart(name) {
			continue
		}
		slug := handle + "/" + name
		if seen[slug] {
			continue
		}
		seen[slug] = true
		summary := firstNonEmpty(strings.TrimSpace(r.DescriptionZh), strings.TrimSpace(r.Summary), strings.TrimSpace(r.Description))
		if summary == "" {
			summary = strings.TrimSpace(r.DisplayName)
		}
		out = append(out, Package{
			Kind:          "skill",
			Handle:        handle,
			Name:          name,
			Slug:          slug,
			Summary:       summary,
			Description:   strings.TrimSpace(r.Description),
			IconUrl:       firstNonEmpty(strings.TrimSpace(r.IconURL), strings.TrimSpace(r.IconURLCamel)),
			Tags:          append([]string(nil), r.Tags...),
			LatestVersion: firstNonEmpty(strings.TrimSpace(r.Version), "1"),
			InstallCount:  r.Downloads,
			StarCount:     r.Stars,
			Status:        "active",
			UpdatedAt:     traeStamp(r.UpdatedAt),
		})
	}
	return out
}

func (m *SkillHubMarket) fetch(ctx context.Context, path string, query url.Values, into any) (*CacheNote, error) {
	u := m.base
	u.Path = path
	return cachedDoc(ctx, m.http, m.cache, u, query, maxListBody, into)
}

var _ Registry = (*SkillHubMarket)(nil)
