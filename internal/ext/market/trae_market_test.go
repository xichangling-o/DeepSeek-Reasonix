package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// traeFixtureServer serves the skill listing, the plugin listing, and one
// plugin detail, walking two pages before the token runs out.
func traeFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/skill/list-v3"):
			if r.URL.Query().Get("next_page_token") == "next" {
				_, _ = w.Write([]byte(`{"success":"true","data":{"skills":[{"skill_id":"second","name":"second","display_name":"Second","description":"another skill","version":"2.0.0","categories":["dev"],"skill_md_url":"https://market.byteimg.test/skills/second/SKILL.md"}],"next_page_token":""}}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":"true","data":{"skills":[{"skill_id":"archify","name":"archify","display_name":"Archify","description":"Create validated diagrams.","i18n":{"description":{"en":"English text","zh-cn":"中文描述"}},"version":"3.2.0","author":"涂少坤","categories":["development_tools"],"skill_md_url":"https://market.byteimg.test/skills/1001/archify/3.2.0/SKILL.md","zip_url":"https://market.byteimg.test/skills/1001/archify/3.2.0/package.zip"}],"next_page_token":"next"}}`))
		case strings.HasSuffix(r.URL.Path, "/plugin/list"):
			_, _ = w.Write([]byte(`{"success":"true","data":{"plugins":[{"plugin_id":"fee89aac","name":"trae-remote-official:tashan-research-skills","origin_plugin_name":"tashan-research-skills","display_name":"他山科研","description":"18 项高频科研 Skills。","i18n":{"description":{"en":"18 research skills.","ja":"研究スキル"}},"registry":"trae-remote-official","version":"1.0.0","categories":["student_special"],"downloads_count":6195,"updated_at":1795080096000,"status":"PUBLISHED","visibility":"PUBLIC"}],"total":1}}`))
		case strings.HasSuffix(r.URL.Path, "/plugin/detail"):
			if r.URL.Query().Get("plugin_id") == "" {
				_, _ = w.Write([]byte(`{"error":"plugin not found","code":40401}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"plugin":{},"download_url":"https://p11-market.byteimg.test/package.zip","checksum":"c6f44104","file_size":1963885}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(serve.Close)
	return serve
}

func TestTraeListSkills(t *testing.T) {
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "skill"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 2 {
		t.Fatalf("packages = %d: %+v", len(page.Packages), page.Packages)
	}
	first := page.Packages[0]
	if first.Slug != "trae/archify" || first.Kind != "skill" || first.LatestVersion != "3.2.0" {
		t.Fatalf("first = %+v", first)
	}
	// The Chinese description leads when the publisher supplies one.
	if first.Summary != "中文描述" {
		t.Fatalf("summary = %q", first.Summary)
	}
	if first.Pinned != nil {
		t.Fatal("no reviewer has pinned anything on this market")
	}
}

func TestTraeListPlugins(t *testing.T) {
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 {
		t.Fatalf("packages = %d", len(page.Packages))
	}
	p := page.Packages[0]
	if p.Slug != "trae/tashan-research-skills" || p.InstallCount != 6195 {
		t.Fatalf("plugin = %+v", p)
	}
	if p.UpdatedAt != "2026-11-19T09:21:36Z" {
		t.Fatalf("updated = %q", p.UpdatedAt)
	}
}

func TestTraeDetailSkillUsesSkillMD(t *testing.T) {
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client())
	d, err := m.Detail(context.Background(), "trae/archify")
	if err != nil {
		t.Fatal(err)
	}
	if d.Approved == nil || d.Approved.Source != "https://market.byteimg.test/skills/1001/archify/3.2.0/SKILL.md" {
		t.Fatalf("approved = %+v", d.Approved)
	}
}

func TestTraeDetailPluginUsesDetailEndpoint(t *testing.T) {
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client())
	d, err := m.Detail(context.Background(), "trae/tashan-research-skills")
	if err != nil {
		t.Fatal(err)
	}
	if d.Approved == nil || d.Approved.Source != "https://p11-market.byteimg.test/package.zip" {
		t.Fatalf("approved = %+v", d.Approved)
	}
}

func TestTraeDetailUnknown(t *testing.T) {
	serve := traeFixtureServer(t)
	m := newTraeMarket(mustURL(serve.URL), serve.Client())
	if _, err := m.Detail(context.Background(), "trae/nope"); err == nil {
		t.Fatal("an unknown slug answered")
	}
	if _, err := m.Detail(context.Background(), "other/nope"); err == nil {
		t.Fatal("a foreign handle answered")
	}
}
