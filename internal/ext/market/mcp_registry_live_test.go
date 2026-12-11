package market

// The spike's live probe. Skipped unless REASONIX_MARKET_SPIKE_LIVE is set, so
// no ordinary test run reaches the network; run it by hand to re-check the
// adapter's mapping against the registry's current answer shape.

import (
	"context"
	"os"
	"testing"
)

func TestMCPSpikeAgainstLiveRegistry(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_SPIKE_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_SPIKE_LIVE=1 to reach the real registry")
	}
	r := NewMCPRegistry(nil)
	page, err := r.List(context.Background(), Query{Kind: "mcp"})
	if err != nil {
		t.Fatalf("live List: %v", err)
	}
	t.Logf("live rows on page one: %d", len(page.Packages))
	if len(page.Packages) == 0 {
		t.Fatal("live list came back empty")
	}
	for i, p := range page.Packages {
		if i >= 5 {
			break
		}
		t.Logf("  %s v%s — %s", p.Slug, p.LatestVersion, p.Summary)
		if p.Pinned != nil && *p.Pinned {
			t.Errorf("%s claims a reviewed pin, which this registry never grants", p.Slug)
		}
	}
	slug := page.Packages[0].Slug
	d, err := r.Detail(context.Background(), slug)
	if err != nil {
		t.Fatalf("live Detail(%s): %v", slug, err)
	}
	if d.Approved == nil {
		t.Logf("live Detail(%s): listed but carries no installable source", slug)
		return
	}
	t.Logf("live Detail(%s): approved %s, source %s", slug, d.Approved.Version, d.Approved.Source)
	if d.Approved.ContentHash != "" {
		t.Errorf("live Detail(%s) unexpectedly pinned to %q", slug, d.Approved.ContentHash)
	}
}
