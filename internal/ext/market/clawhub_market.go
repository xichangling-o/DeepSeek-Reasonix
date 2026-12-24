// clawhub_market.go — ClawHub's public skill registry as market rows. Search,
// listings and detail answer without an account; a skill's archive download is
// named by its install endpoint, and every row is unreviewed publisher content.
package market

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	clawHubAPIHost  = "clawhub.ai"
	clawHubWalkMax  = 8
	clawHubPageSize = 24
)

// ClawHubMarket serves one fixed host's skill listings.
type ClawHubMarket struct {
	http  *http.Client
	base  url.URL
	cache *diskCache
}

// WithCache keeps the last good anonymous pages under root and serves them,
// marked, when ClawHub cannot answer. Empty root leaves caching off.
func (m *ClawHubMarket) WithCache(root string) *ClawHubMarket {
	out := *m
	out.cache = thirdPartyCache(root)
	return &out
}

// NewClawHubMarket wraps hc (the caller's proxy-aware client) for ClawHub.
func NewClawHubMarket(hc *http.Client) *ClawHubMarket {
	return newClawHubMarket(url.URL{Scheme: "https", Host: clawHubAPIHost}, hc)
}

func newClawHubMarket(base url.URL, hc *http.Client) *ClawHubMarket {
	if hc == nil {
		hc = &http.Client{}
	}
	c := *hc
	c.Timeout = requestTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &ClawHubMarket{http: &c, base: base}
}

type clawhubRow struct {
	Slug        string       `json:"slug"`
	DisplayName string       `json:"displayName"`
	Summary     string       `json:"summary"`
	Description string       `json:"description"`
	OwnerHandle string       `json:"ownerHandle"`
	Categories  []string     `json:"categories"`
	Topics      []string     `json:"topics"`
	Icon        *string      `json:"icon"`
	Downloads   int          `json:"downloads"`
	Version     string       `json:"version"`
	UpdatedAt   flexibleText `json:"updatedAt"`
	Stats       *struct {
		Downloads int `json:"downloads"`
		Installs  int `json:"installs"`
		Stars     int `json:"stars"`
	} `json:"stats"`
	LatestVersion *struct {
		Version string `json:"version"`
	} `json:"latestVersion"`
	Metrics *struct {
		LifetimeInstalls     int          `json:"lifetimeInstalls"`
		Trending24hDownloads int          `json:"trending24hDownloads"`
		UpdatedAt            flexibleText `json:"updatedAt"`
	} `json:"metrics"`
	Install *struct {
		Kind      string  `json:"kind"`
		Reference string  `json:"reference"`
		SourceURL *string `json:"sourceUrl"`
	} `json:"install"`
}

type clawhubResults struct {
	Results []clawhubRow `json:"results"`
}

type clawhubItems struct {
	Items      []clawhubRow `json:"items"`
	NextCursor string       `json:"nextCursor"`
}

type clawhubDetailEnvelope struct {
	Skill struct {
		Slug        string            `json:"slug"`
		DisplayName string            `json:"displayName"`
		Summary     string            `json:"summary"`
		Description string            `json:"description"`
		Icon        *string           `json:"icon"`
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

type clawhubInstallEnvelope struct {
	OK      bool   `json:"ok"`
	Slug    string `json:"slug"`
	Archive *struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
	} `json:"archive"`
}

// List answers one skill listing page. Search pages by limit; the listing and
// trending endpoints page by cursor, walked until the requested offset is met.
func (m *ClawHubMarket) List(ctx context.Context, q Query) (Page, error) {
	if q.Kind != "" && q.Kind != "skill" {
		return Page{Limit: defaultPageSize}, nil
	}
	offset := max(0, min(q.Offset, 10000))
	query := strings.TrimSpace(q.Q)
	var rows []clawhubRow
	var note *CacheNote
	var err error
	if query != "" {
		v := url.Values{}
		v.Set("q", query)
		v.Set("limit", strconv.Itoa(min(offset+clawHubPageSize, 100)))
		var env clawhubResults
		note, err = m.fetch(ctx, "/api/v1/search", v, &env)
		rows = env.Results
	} else {
		path := "/api/v1/skills"
		if strings.TrimSpace(q.Sort) == "trending" {
			path = "/api/v1/trending"
		}
		rows, note, err = m.walk(ctx, path, offset+clawHubPageSize)
	}
	if err != nil {
		return Page{}, err
	}
	packages := clawhubPackages(rows)
	start := min(offset, len(packages))
	end := min(start+defaultPageSize, len(packages))
	return Page{Packages: packages[start:end], Limit: defaultPageSize, Offset: offset, Cache: note}, nil
}

// walk follows the listings' opaque cursors until want rows are held, bounded.
func (m *ClawHubMarket) walk(ctx context.Context, path string, want int) ([]clawhubRow, *CacheNote, error) {
	var out []clawhubRow
	var note *CacheNote
	cursor := ""
	for page := 0; page < clawHubWalkMax && len(out) < want; page++ {
		v := url.Values{}
		v.Set("limit", strconv.Itoa(clawHubPageSize))
		if cursor != "" {
			v.Set("cursor", cursor)
		}
		var env clawhubItems
		pageNote, err := m.fetch(ctx, path, v, &env)
		if err != nil {
			if page == 0 {
				return nil, nil, err
			}
			note = firstNote(note, pageNote)
			break
		}
		note = firstNote(note, pageNote)
		out = append(out, env.Items...)
		if env.NextCursor == "" || env.NextCursor == cursor {
			break
		}
		cursor = env.NextCursor
	}
	return out, note, nil
}

// Detail answers one skill and its archive download URL. Skills without an
// archive install answer without an approved version, which no install can use.
func (m *ClawHubMarket) Detail(ctx context.Context, slug string) (Detail, error) {
	handle, name, err := SplitSlug(slug)
	if err != nil {
		return Detail{}, err
	}
	if handle != ClawHubSource || !slugPart(name) {
		return Detail{}, ErrNotFound
	}
	var raw clawhubDetailEnvelope
	note, err := m.fetch(ctx, "/api/v1/skills/"+url.PathEscape(name), nil, &raw)
	if err != nil {
		return Detail{}, err
	}
	summary := strings.TrimSpace(raw.Skill.Summary)
	if summary == "" {
		summary = strings.TrimSpace(raw.Skill.Description)
	}
	tags := make([]string, 0, len(raw.Skill.Tags))
	for tag := range raw.Skill.Tags {
		tags = append(tags, tag)
	}
	version := firstNonEmpty(strings.TrimSpace(raw.LatestVersion.Version), "1")
	pkg := Package{
		Kind:          "skill",
		Handle:        ClawHubSource,
		Name:          name,
		Slug:          ClawHubSource + "/" + name,
		Summary:       summary,
		Description:   strings.TrimSpace(raw.Skill.Description),
		IconUrl:       derefString(raw.Skill.Icon),
		Tags:          tags,
		LatestVersion: version,
		InstallCount:  raw.Skill.Stats.Downloads,
		StarCount:     raw.Skill.Stats.Stars,
		Status:        "active",
		UpdatedAt:     traeStamp(raw.Skill.UpdatedAt),
	}
	var install clawhubInstallEnvelope
	if installNote, ierr := m.fetch(ctx, "/api/v1/skills/"+url.PathEscape(name)+"/install", nil, &install); ierr == nil {
		note = firstNote(note, installNote)
	}
	var approved *Version
	if install.OK && install.Archive != nil && strings.HasPrefix(strings.TrimSpace(install.Archive.DownloadURL), "https://") {
		approved = &Version{
			Version: firstNonEmpty(strings.TrimSpace(install.Archive.Version), version),
			Source:  strings.TrimSpace(install.Archive.DownloadURL),
		}
	}
	return Detail{Package: pkg, Approved: approved, Cache: note}, nil
}

func clawhubPackages(rows []clawhubRow) []Package {
	out := make([]Package, 0, len(rows))
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Slug)
		if name == "" || seen[name] || !slugPart(name) {
			continue
		}
		seen[name] = true
		summary := firstNonEmpty(strings.TrimSpace(r.Summary), strings.TrimSpace(r.Description))
		version := firstNonEmpty(strings.TrimSpace(r.Version), versionOf(r))
		downloads := r.Downloads
		if downloads == 0 && r.Stats != nil {
			downloads = max(r.Stats.Downloads, r.Stats.Installs)
		}
		if downloads == 0 && r.Metrics != nil {
			downloads = max(r.Metrics.LifetimeInstalls, r.Metrics.Trending24hDownloads)
		}
		updated := r.UpdatedAt
		if strings.TrimSpace(string(updated)) == "" && r.Metrics != nil {
			updated = r.Metrics.UpdatedAt
		}
		tags := append(append([]string(nil), r.Categories...), r.Topics...)
		out = append(out, Package{
			Kind:          "skill",
			Handle:        ClawHubSource,
			Name:          name,
			Slug:          ClawHubSource + "/" + name,
			Summary:       summary,
			Description:   strings.TrimSpace(r.Description),
			IconUrl:       derefString(r.Icon),
			Tags:          tags,
			LatestVersion: firstNonEmpty(version, "1"),
			InstallCount:  downloads,
			Status:        "active",
			UpdatedAt:     traeStamp(updated),
		})
	}
	return out
}

func versionOf(r clawhubRow) string {
	if r.LatestVersion != nil {
		return r.LatestVersion.Version
	}
	return ""
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func (m *ClawHubMarket) fetch(ctx context.Context, path string, query url.Values, into any) (*CacheNote, error) {
	u := m.base
	u.Path = path
	return cachedDoc(ctx, m.http, m.cache, u, query, maxListBody, into)
}

var _ Registry = (*ClawHubMarket)(nil)
