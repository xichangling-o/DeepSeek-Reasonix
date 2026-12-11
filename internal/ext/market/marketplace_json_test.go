package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// zcodeFixture is the CDN manifest shape: zip sources with digests and a
// publisher-supplied Chinese description.
const zcodeFixture = `{
  "name": "zcode-plugins-official",
  "plugins": [
    {
      "name": "cloudbase-skills",
      "source": {"source": "url", "type": "zip", "url": "https://cdn-zcode.z.ai/zcode/official-plugin/plugins/cloudbase-skills/0.1.0/plugin.zip", "sha256": "abc"},
      "description": "CloudBase development skills and MCP integration.",
      "description_i18n": {"en": "CloudBase development skills and MCP integration.", "zh-CN": "腾讯云 CloudBase 开发技能与 MCP 集成。"},
      "version": "0.1.0",
      "author": {"name": "TencentCloudBase"},
      "category": "developer-tools",
      "keywords": ["cloudbase", "mcp"],
      "publisherType": "official",
      "componentTypes": ["skill", "mcp"]
    },
    {
      "name": "video-agent-kit",
      "source": {"source": "url", "type": "zip", "url": "https://cdn-zcode.z.ai/zcode/official-plugin/plugins/video-agent-kit/1.0.0/plugin.zip"},
      "description": "一体化视频插件。",
      "version": "1.0.0",
      "category": "productivity",
      "publisherType": "community"
    }
  ]
}`

func serveManifest(t *testing.T, body string) *httptest.Server {
	t.Helper()
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(serve.Close)
	return serve
}

func TestPluginMarketplaceListMapsRows(t *testing.T) {
	serve := serveManifest(t, zcodeFixture)
	m := newPluginMarketplace(ZCodeSource, mustURL(serve.URL+"/manifest.json"), serve.Client())
	page, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 2 {
		t.Fatalf("packages = %d", len(page.Packages))
	}
	first := page.Packages[0]
	if first.Slug != "zcode/cloudbase-skills" || first.Kind != "plugin" || first.LatestVersion != "0.1.0" {
		t.Fatalf("first = %+v", first)
	}
	// The Chinese description leads when the publisher supplies one; that is
	// the field this market's readers act on.
	if first.Summary != "腾讯云 CloudBase 开发技能与 MCP 集成。" {
		t.Fatalf("summary = %q", first.Summary)
	}
	if !hasTag(first.Tags, "c:skill") || !hasTag(first.Tags, "c:mcp") || !hasTag(first.Tags, "developer-tools") {
		t.Fatalf("tags = %v", first.Tags)
	}
	if first.Pinned != nil {
		t.Fatal("no reviewer has pinned anything on this market")
	}
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func TestPluginMarketplaceListFilters(t *testing.T) {
	serve := serveManifest(t, zcodeFixture)
	m := newPluginMarketplace(ZCodeSource, mustURL(serve.URL+"/manifest.json"), serve.Client())
	if page, err := m.List(context.Background(), Query{Kind: "skill"}); err != nil || len(page.Packages) != 0 {
		t.Fatalf("non-plugin kind = %v, %d packages", err, len(page.Packages))
	}
	page, err := m.List(context.Background(), Query{Kind: "plugin", Q: "cloudbase"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 || page.Packages[0].Name != "cloudbase-skills" {
		t.Fatalf("queried = %+v", page.Packages)
	}
	// Deep offsets slice the same in-memory listing.
	page, err = m.List(context.Background(), Query{Kind: "plugin", Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Packages) != 1 || page.Packages[0].Name != "video-agent-kit" {
		t.Fatalf("offset page = %+v", page.Packages)
	}
}

func TestPluginMarketplaceDetailZipSource(t *testing.T) {
	serve := serveManifest(t, zcodeFixture)
	m := newPluginMarketplace(ZCodeSource, mustURL(serve.URL+"/manifest.json"), serve.Client())
	d, err := m.Detail(context.Background(), "zcode/cloudbase-skills")
	if err != nil {
		t.Fatal(err)
	}
	if d.Approved == nil || d.Approved.Source != "https://cdn-zcode.z.ai/zcode/official-plugin/plugins/cloudbase-skills/0.1.0/plugin.zip" {
		t.Fatalf("approved = %+v", d.Approved)
	}
	if d.Approved.ContentHash != "" {
		t.Fatal("the publisher's digest is not a reviewer's pin")
	}
}

func TestPluginMarketplaceUnknownSlug(t *testing.T) {
	serve := serveManifest(t, zcodeFixture)
	m := newPluginMarketplace(ZCodeSource, mustURL(serve.URL+"/manifest.json"), serve.Client())
	if _, err := m.Detail(context.Background(), "zcode/nope"); err == nil {
		t.Fatal("an unknown slug answered")
	}
	if _, err := m.Detail(context.Background(), "other/nope"); err == nil {
		t.Fatal("a foreign handle answered")
	}
}
