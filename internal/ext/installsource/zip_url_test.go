package installsource

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/ext/pluginpkg"
)

// buildPluginArchive exports a minimal one-skill plugin package as zip bytes.
func buildPluginArchive(t *testing.T, name string) []byte {
	t.Helper()
	src := testenv.TempDir(t)
	writeFile(t, filepath.Join(src, "reasonix-plugin.json"), `{
  "apiVersion": "reasonix.io/plugin/v2",
  "name": "`+name+`",
  "version": "1.0.0",
  "skills": ["skills"]
}`)
	writeFile(t, filepath.Join(src, "skills", "greet", "SKILL.md"),
		"---\nname: greet\ndescription: say hello\n---\nHello")
	archive, _, err := pluginpkg.Export(name, src)
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

// serveZip serves one archive at /pkg.zip over the test TLS endpoint, and lets
// the test swap the bytes it serves between two requests.
func serveZip(t *testing.T, initial []byte) (*httptest.Server, *[]byte) {
	t.Helper()
	served := initial
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ".zip") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(served)
	}))
	t.Cleanup(serve.Close)
	return serve, &served
}

// A marketplace archive arrives as an https URL, and the plan it previews must
// pin the tree it unpacks to: apply downloads the same URL again, and the
// digest check is what tells moved content from the content the person read.
func TestRemoteZipPluginPlanAndApply(t *testing.T) {
	archive := buildPluginArchive(t, "remote")
	serve, _ := serveZip(t, archive)

	home := testenv.TempDir(t)
	tl := NewTool(Options{ProjectRoot: testenv.TempDir(t), HomeDir: home, HTTPClient: serve.Client()})
	source := serve.URL + "/remote.zip"
	plan := execInstall(t, tl, map[string]any{"source": source, "kind": "plugin"})
	if !plan.OK || plan.Status != "planned" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.ContentDigest == "" {
		t.Fatal("a remote archive plan carries no content digest to pin")
	}
	if plan.Kind != "plugin" {
		t.Fatalf("plan kind = %q", plan.Kind)
	}

	apply := execInstall(t, tl, map[string]any{"source": source, "kind": "plugin", "apply": true, "planId": plan.PlanID, "expectDigest": plan.ContentDigest})
	if !apply.OK || apply.Status != "done" {
		t.Fatalf("apply = %+v", apply)
	}
	st, err := pluginpkg.LoadState(filepath.Join(home, ".reasonix"))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Plugins) != 1 || st.Plugins[0].Name != "remote" {
		t.Fatalf("state = %+v", st.Plugins)
	}
	if st.Plugins[0].Source != source {
		t.Fatalf("installed source = %q, want the URL %q", st.Plugins[0].Source, source)
	}
}

// Content that moved between the preview and the apply is refused: the digest
// the preview pinned no longer describes what the URL now serves.
func TestRemoteZipPluginRefusesMovedContent(t *testing.T) {
	archive := buildPluginArchive(t, "moving")
	changed := append([]byte(nil), archive...)
	changed[len(changed)-1] ^= 0xff
	serve, served := serveZip(t, archive)

	home := testenv.TempDir(t)
	tl := NewTool(Options{ProjectRoot: testenv.TempDir(t), HomeDir: home, HTTPClient: serve.Client()})
	source := serve.URL + "/moving.zip"
	plan := execInstall(t, tl, map[string]any{"source": source, "kind": "plugin"})
	if !plan.OK || plan.ContentDigest == "" {
		t.Fatalf("plan = %+v", plan)
	}
	*served = changed
	execInstallRefused(t, tl, map[string]any{"source": source, "kind": "plugin", "apply": true, "planId": plan.PlanID, "expectDigest": plan.ContentDigest})
	if st, err := pluginpkg.LoadState(filepath.Join(home, ".reasonix")); err == nil && len(st.Plugins) != 0 {
		t.Fatalf("moved content landed anyway: %+v", st.Plugins)
	}
}

// A URL that is not an https zip is not a remote archive, whatever it names.
func TestRemoteZipURLShape(t *testing.T) {
	cases := map[string]bool{
		"https://cdn.example.com/pkg.zip":     true,
		"http://cdn.example.com/pkg.zip":      false,
		"https://cdn.example.com/pkg":         false,
		"https://cdn.example.com/pkg.ZIP":     true,
		"file:///etc/pkg.zip":                 false,
		"https://user:pass@example.com/x.zip": false,
	}
	for source, want := range cases {
		if got := remoteZipURL(source); got != want {
			t.Errorf("remoteZipURL(%q) = %v, want %v", source, got, want)
		}
	}
}
