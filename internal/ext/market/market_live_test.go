package market

// The third-party markets' live probe. Skipped unless REASONIX_MARKET_LIVE is
// set, so no ordinary test run reaches the network; run it by hand to re-check
// the adapters' mapping against each market's current answer shape.

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestZCodeMarketAgainstLiveCDN(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to reach the real market")
	}
	m := NewZCodeMarket(nil)
	page, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatalf("live List: %v", err)
	}
	t.Logf("zcode rows on page one: %d", len(page.Packages))
	if len(page.Packages) == 0 {
		t.Fatal("live list came back empty")
	}
	for i, p := range page.Packages {
		if i >= 5 {
			break
		}
		t.Logf("  %s v%s — %s", p.Slug, p.LatestVersion, p.Summary)
		if p.Pinned != nil && *p.Pinned {
			t.Errorf("%s claims a reviewed pin, which this market never grants", p.Slug)
		}
	}
	d, err := m.Detail(context.Background(), page.Packages[0].Slug)
	if err != nil {
		t.Fatalf("live Detail(%s): %v", page.Packages[0].Slug, err)
	}
	if d.Approved == nil || !remoteZipURL(d.Approved.Source) {
		t.Fatalf("live approved source = %+v; want the marketplace's zip archive", d.Approved)
	}
	t.Logf("  install source: %s", d.Approved.Source)
}

func TestTraeMarketAgainstLiveAPI(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to reach the real market")
	}
	m := NewTraeMarket(nil)
	page, err := m.List(context.Background(), Query{Kind: "skill"})
	if err != nil {
		t.Fatalf("live skill List: %v", err)
	}
	t.Logf("trae skill rows on page one: %d", len(page.Packages))
	if len(page.Packages) == 0 {
		t.Fatal("live skill list came back empty")
	}
	for i, p := range page.Packages {
		if i >= 5 {
			break
		}
		t.Logf("  %s v%s — %s", p.Slug, p.LatestVersion, p.Summary)
	}
	d, err := m.Detail(context.Background(), page.Packages[0].Slug)
	if err != nil {
		t.Fatalf("live skill Detail(%s): %v", page.Packages[0].Slug, err)
	}
	if d.Approved == nil || !strings.HasPrefix(d.Approved.Source, "https://") {
		t.Fatalf("live skill approved source = %+v; want a direct SKILL.md address", d.Approved)
	}

	plugins, err := m.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatalf("live plugin List: %v", err)
	}
	t.Logf("trae plugin rows on page one: %d", len(plugins.Packages))
	if len(plugins.Packages) == 0 {
		t.Fatal("live plugin list came back empty")
	}
	pd, err := m.Detail(context.Background(), plugins.Packages[0].Slug)
	if err != nil {
		t.Fatalf("live plugin Detail(%s): %v", plugins.Packages[0].Slug, err)
	}
	if pd.Approved == nil || !remoteZipURL(pd.Approved.Source) {
		t.Fatalf("live plugin approved source = %+v; want the marketplace's zip archive", pd.Approved)
	}
	t.Logf("  install source: %s", pd.Approved.Source)
}

func TestSkillHubMarketAgainstLiveAPI(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to reach the real market")
	}
	m := NewSkillHubMarket(nil)
	page, err := m.List(context.Background(), Query{Kind: "skill", Q: "excel"})
	if err != nil {
		t.Fatalf("live SkillHub search: %v", err)
	}
	if len(page.Packages) == 0 {
		t.Fatal("live SkillHub search came back empty")
	}
	for i, p := range page.Packages {
		if i >= 3 {
			break
		}
		t.Logf("  %s v%s — %s", p.Slug, p.LatestVersion, p.Summary)
	}
	d, err := m.Detail(context.Background(), page.Packages[0].Slug)
	if err != nil {
		t.Fatalf("live SkillHub Detail(%s): %v", page.Packages[0].Slug, err)
	}
	if d.Approved == nil || !strings.HasPrefix(d.Approved.Source, "https://api.skillhub.cn/api/v1/download?") {
		t.Fatalf("live SkillHub approved source = %+v; want its download endpoint", d.Approved)
	}
	t.Logf("  install source: %s", d.Approved.Source)
}

func TestClawHubMarketAgainstLiveAPI(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to reach the real market")
	}
	m := NewClawHubMarket(nil)
	page, err := m.List(context.Background(), Query{Kind: "skill", Q: "react"})
	if err != nil {
		t.Fatalf("live ClawHub search: %v", err)
	}
	if len(page.Packages) == 0 {
		t.Fatal("live ClawHub search came back empty")
	}
	for i, p := range page.Packages {
		if i >= 3 {
			break
		}
		t.Logf("  %s v%s — %s", p.Slug, p.LatestVersion, p.Summary)
	}
	d, err := m.Detail(context.Background(), page.Packages[0].Slug)
	if err != nil {
		t.Fatalf("live ClawHub Detail(%s): %v", page.Packages[0].Slug, err)
	}
	if d.Approved == nil || !strings.HasPrefix(d.Approved.Source, "https://clawhub.ai/api/v1/download?") {
		t.Fatalf("live ClawHub approved source = %+v; want its download endpoint", d.Approved)
	}
	t.Logf("  install source: %s", d.Approved.Source)
}
