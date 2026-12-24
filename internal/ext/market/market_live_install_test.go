package market

// The live end-to-end probe: browse the real ZCode CDN, plan one plugin, and
// install it into a temporary home through the same plan-then-apply every
// market install takes. Skipped unless REASONIX_MARKET_LIVE is set.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/ext/installsource"
	"reasonix/internal/ext/pluginpkg"
)

func TestZCodeLiveInstallLandsAPlugin(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to install from the real market")
	}
	home := testenv.TempDir(t)
	root := testenv.TempDir(t)
	svc := &Service{
		Registry: NewZCodeMarket(nil),
		Home:     home,
		NewInstaller: func() *installsource.Tool {
			return installsource.NewTool(installsource.Options{
				ProjectRoot:         root,
				HomeDir:             home,
				RequireApprovedPlan: true,
			})
		},
	}
	page, err := svc.Registry.List(context.Background(), Query{Kind: "plugin"})
	if err != nil {
		t.Fatalf("live List: %v", err)
	}
	if len(page.Packages) == 0 {
		t.Fatal("live list came back empty")
	}
	target := page.Packages[0]
	planOut, err := svc.Plan(context.Background(), Request{Slug: target.Slug, Trust: true})
	if err != nil {
		t.Fatalf("Plan(%s): %v", target.Slug, err)
	}
	var planID, digest string
	_ = json.Unmarshal(planOut.Fields["planId"], &planID)
	_ = json.Unmarshal(planOut.Fields["contentDigest"], &digest)
	if planID == "" || digest == "" {
		t.Fatalf("plan fields = %v", planOut.Fields)
	}
	applyOut, err := svc.Install(context.Background(), Request{Slug: target.Slug, Trust: true, PlanID: planID, Digest: digest})
	if err != nil {
		t.Fatalf("Install(%s): %v", target.Slug, err)
	}
	var applied bool
	_ = json.Unmarshal(applyOut.Fields["applied"], &applied)
	if !applied {
		t.Fatalf("apply fields = %v", applyOut.Fields)
	}
	if _, err := pluginpkg.LoadState(filepath.Join(home, ".reasonix")); err != nil {
		t.Fatalf("the install left no plugin state: %v", err)
	}
}

// liveSkillInstall browses one skill market, plans and installs its first
// search hit into a temporary home, and requires a SKILL.md to land.
func liveSkillInstall(t *testing.T, registry Registry, query string) {
	t.Helper()
	home := testenv.TempDir(t)
	root := testenv.TempDir(t)
	svc := &Service{
		Registry: registry,
		Home:     home,
		NewInstaller: func() *installsource.Tool {
			return installsource.NewTool(installsource.Options{
				ProjectRoot: root, HomeDir: home, RequireApprovedPlan: true,
			})
		},
	}
	page, err := registry.List(context.Background(), Query{Kind: "skill", Q: query})
	if err != nil {
		t.Fatalf("live List: %v", err)
	}
	if len(page.Packages) == 0 {
		t.Fatal("live search came back empty")
	}
	target := page.Packages[0]
	planOut, err := svc.Plan(context.Background(), Request{Slug: target.Slug, Trust: true})
	if err != nil {
		t.Fatalf("Plan(%s): %v", target.Slug, err)
	}
	var planID, digest string
	_ = json.Unmarshal(planOut.Fields["planId"], &planID)
	_ = json.Unmarshal(planOut.Fields["contentDigest"], &digest)
	if planID == "" || digest == "" {
		t.Fatalf("plan fields = %v", planOut.Fields)
	}
	applyOut, err := svc.Install(context.Background(), Request{Slug: target.Slug, Trust: true, PlanID: planID, Digest: digest})
	if err != nil {
		t.Fatalf("Install(%s): %v", target.Slug, err)
	}
	var applied bool
	_ = json.Unmarshal(applyOut.Fields["applied"], &applied)
	if !applied {
		t.Fatalf("apply fields = %v", applyOut.Fields)
	}
	found, _ := filepath.Glob(filepath.Join(home, ".reasonix", "skills", "*", "SKILL.md"))
	if len(found) == 0 {
		t.Fatalf("skill install left no SKILL.md under %s", filepath.Join(home, ".reasonix", "skills"))
	}
	t.Logf("installed %s -> %s", target.Slug, found[0])
}

func TestSkillHubLiveInstallLandsASkill(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to install from the real market")
	}
	liveSkillInstall(t, NewSkillHubMarket(nil), "excel")
}

func TestClawHubLiveInstallLandsASkill(t *testing.T) {
	if os.Getenv("REASONIX_MARKET_LIVE") == "" {
		t.Skip("live probe: set REASONIX_MARKET_LIVE=1 to install from the real market")
	}
	liveSkillInstall(t, NewClawHubMarket(nil), "react")
}
