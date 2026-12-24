package market

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func skillHubFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"results":[{"slug":"excel","name":"excel","displayName":"Excel","description_zh":"Excel 表格工具","description":"Excel tools","version":"2.2.6","icon_url":"https://cdn.test/excel.png","downloads":119982,"stars":14,"tags":["excel"],"updated_at":1798103724387,"namespace":{"handle":"zcwl","displayName":"zcwl","publicSlug":"excel"}}]}`))
		case r.URL.Path == "/api/v1/showcase/recommended":
			_, _ = w.Write([]byte(`{"skills":[{"slug":"parenting-expert","name":"parenting-expert","displayName":"育儿专家","description_zh":"育儿专家。","version":"1.0.0","iconUrl":"https://cdn.test/parenting.png","downloads":1187765,"stars":2,"tags":["育儿"],"updated_at":1798103724387,"namespace":{"handle":"user_f1","displayName":"user_f1","publicSlug":"parenting-expert"}}]}`))
		case r.URL.Path == "/api/v1/skills/excel":
			if r.URL.Query().Get("namespace") != "zcwl" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"slug":"excel","namespace":{"handle":"zcwl","displayName":"zcwl","publicSlug":"excel","canonicalName":"@zcwl/excel"},"skill":{"slug":"excel","displayName":"Excel","summary":"Excel 表格工具","summary_zh":"表格工具选择","iconUrl":"https://cdn.test/excel.png","tags":{"excel":"1.0.0","办公":"1.0.0"},"stats":{"downloads":210867,"stars":14}},"latestVersion":{"version":"2.2.6"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(serve.Close)
	return serve
}

func TestSkillHubListSearchUsesNamespaceSlug(t *testing.T) {
	serve := skillHubFixtureServer(t)
	m := newSkillHubMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "skill", Q: "excel"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 {
		t.Fatalf("packages = %+v", page.Packages)
	}
	p := page.Packages[0]
	if p.Slug != "zcwl/excel" || p.Handle != "zcwl" || p.Name != "excel" || p.Kind != "skill" {
		t.Fatalf("package = %+v", p)
	}
	if p.Summary != "Excel 表格工具" || p.LatestVersion != "2.2.6" || p.InstallCount != 119982 {
		t.Fatalf("fields = %+v", p)
	}
	if p.Pinned != nil {
		t.Fatal("skillhub rows never carry a reviewer pin")
	}
}

func TestSkillHubListShowcaseMapsCamelIcon(t *testing.T) {
	serve := skillHubFixtureServer(t)
	m := newSkillHubMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "skill", Sort: "recommended"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 || page.Packages[0].Slug != "user_f1/parenting-expert" {
		t.Fatalf("packages = %+v", page.Packages)
	}
	if page.Packages[0].IconUrl != "https://cdn.test/parenting.png" {
		t.Fatalf("icon = %q", page.Packages[0].IconUrl)
	}
}

func TestSkillHubDetailNamesTheArchiveDownload(t *testing.T) {
	serve := skillHubFixtureServer(t)
	m := newSkillHubMarket(mustURL(serve.URL), serve.Client())
	d, err := m.Detail(context.Background(), "zcwl/excel")
	if err != nil {
		t.Fatal(err)
	}
	if d.Approved == nil || d.Approved.Version != "2.2.6" {
		t.Fatalf("approved = %+v", d.Approved)
	}
	if !strings.HasPrefix(d.Approved.Source, serve.URL+"/api/v1/download?") || !strings.Contains(d.Approved.Source, "slug=excel") || !strings.Contains(d.Approved.Source, "namespace=zcwl") {
		t.Fatalf("source = %q", d.Approved.Source)
	}
	if d.Package.Summary != "表格工具选择" || len(d.Package.Tags) != 2 {
		t.Fatalf("package = %+v", d.Package)
	}
	if _, err := m.Detail(context.Background(), "other/excel"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatched namespace err = %v, want ErrNotFound", err)
	}
}

func clawHubFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"results":[{"slug":"react","displayName":"React","summary":"Build React apps","description":"React skill","ownerHandle":"ivangdavila","categories":["operations"],"downloads":10327,"version":"1.0.7","updatedAt":1785070153224}]}`))
		case r.URL.Path == "/api/v1/skills":
			if r.URL.Query().Get("cursor") == "c2" {
				_, _ = w.Write([]byte(`{"items":[{"slug":"second","displayName":"Second","summary":"Second skill","stats":{"downloads":90,"installs":3,"stars":1},"latestVersion":{"version":"2.0.0"},"updatedAt":1798103724387}],"nextCursor":""}`))
				return
			}
			_, _ = w.Write([]byte(`{"items":[{"slug":"network-ai","displayName":"Network-AI","summary":"Local Python orchestration","categories":["other"],"stats":{"downloads":8604,"installs":165,"stars":6},"latestVersion":{"version":"8.2.0"},"updatedAt":1798103699518}],"nextCursor":"c2"}`))
		case r.URL.Path == "/api/v1/trending":
			_, _ = w.Write([]byte(`{"items":[{"slug":"lusor","displayName":"Lusor","summary":"Automation","categories":["integrations"],"metrics":{"lifetimeInstalls":1,"trending24hDownloads":2728,"updatedAt":1798099258791}}]}`))
		case r.URL.Path == "/api/v1/skills/react":
			_, _ = w.Write([]byte(`{"skill":{"slug":"react","displayName":"React","summary":"Build React apps","description":"Detailed React skill","icon":"https://cdn.test/react.png","tags":{"react":"1.0.7","hooks":"1.0.7"},"stats":{"downloads":10327,"installs":200,"stars":12},"updatedAt":1785070153224},"latestVersion":{"version":"1.0.7"}}`))
		case r.URL.Path == "/api/v1/skills/react/install":
			_, _ = w.Write([]byte(`{"ok":true,"slug":"react","installKind":"archive","archive":{"version":"1.0.7","downloadUrl":"https://clawhub.ai/api/v1/download?slug=react&version=1.0.7"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(serve.Close)
	return serve
}

func TestClawHubListWalksCursorPages(t *testing.T) {
	serve := clawHubFixtureServer(t)
	m := newClawHubMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "skill"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 2 || page.Packages[0].Slug != "clawhub/network-ai" || page.Packages[1].Slug != "clawhub/second" {
		t.Fatalf("packages = %+v", page.Packages)
	}
	next, err := m.List(context.Background(), Query{Kind: "skill", Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Packages) != 1 || next.Packages[0].Slug != "clawhub/second" {
		t.Fatalf("offset page = %+v", next.Packages)
	}
	trending, err := m.List(context.Background(), Query{Kind: "skill", Sort: "trending"})
	if err != nil {
		t.Fatal(err)
	}
	if len(trending.Packages) != 1 || trending.Packages[0].InstallCount != 2728 {
		t.Fatalf("trending = %+v", trending.Packages)
	}
}

func TestClawHubSearchAndDetailArchive(t *testing.T) {
	serve := clawHubFixtureServer(t)
	m := newClawHubMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "skill", Q: "react"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 || page.Packages[0].InstallCount != 10327 || page.Packages[0].LatestVersion != "1.0.7" {
		t.Fatalf("search = %+v", page.Packages)
	}
	d, err := m.Detail(context.Background(), "clawhub/react")
	if err != nil {
		t.Fatal(err)
	}
	if d.Approved == nil || d.Approved.Version != "1.0.7" || d.Approved.Source != "https://clawhub.ai/api/v1/download?slug=react&version=1.0.7" {
		t.Fatalf("approved = %+v", d.Approved)
	}
	if d.Package.Summary != "Build React apps" || len(d.Package.Tags) != 2 {
		t.Fatalf("package = %+v", d.Package)
	}
	if _, err := m.Detail(context.Background(), "other/react"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign handle err = %v, want ErrNotFound", err)
	}
}
