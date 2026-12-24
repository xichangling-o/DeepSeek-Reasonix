package installsource

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/ext/skilllock"
)

func skillArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serveSkillArchive(t *testing.T, initial []byte) (*httptest.Server, *[]byte) {
	t.Helper()
	served := initial
	serve := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(served)
	}))
	t.Cleanup(serve.Close)
	return serve, &served
}

func TestRemoteZipSkillPlanAndApply(t *testing.T) {
	archive := skillArchive(t, map[string]string{
		"SKILL.md":  "---\nname: zip-skill\ndescription: from archive\n---\nUse the archive.",
		"notes.txt": "extra file",
	})
	serve, _ := serveSkillArchive(t, archive)
	home := testenv.TempDir(t)
	tl := NewTool(Options{ProjectRoot: testenv.TempDir(t), HomeDir: home, HTTPClient: serve.Client()})
	source := serve.URL + "/api/v1/download?slug=zip-skill&namespace=acme"

	plan := execInstall(t, tl, map[string]any{"source": source, "kind": "skill", "mode": "copy", "scope": "global"})
	if !plan.OK || plan.Status != "planned" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Kind != "skill" || plan.ContentDigest == "" {
		t.Fatalf("plan kind=%q digest=%q, want a pinnable skill plan", plan.Kind, plan.ContentDigest)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Source != source {
		t.Fatalf("plan actions = %+v, want the archive URL as source", plan.Actions)
	}
	again := execInstall(t, tl, map[string]any{"source": source, "kind": "skill", "mode": "copy", "scope": "global"})
	if again.PlanID != plan.PlanID || again.ContentDigest != plan.ContentDigest {
		t.Fatalf("re-plan changed: planId %q -> %q, digest %q -> %q; action %+v", plan.PlanID, again.PlanID, plan.ContentDigest, again.ContentDigest, again.Actions)
	}

	apply := execInstall(t, tl, map[string]any{"source": source, "kind": "skill", "mode": "copy", "scope": "global", "apply": true, "planId": plan.PlanID, "expectDigest": plan.ContentDigest})
	if !apply.OK || apply.Status != "done" {
		t.Fatalf("apply = %+v", apply)
	}
	installed := filepath.Join(home, ".reasonix", "skills", "zip-skill")
	for name, want := range map[string]string{"SKILL.md": "Use the archive.", "notes.txt": "extra file"} {
		got, err := os.ReadFile(filepath.Join(installed, name))
		if err != nil || !strings.Contains(string(got), want) {
			t.Fatalf("%s = %q err=%v, want %q", name, got, err, want)
		}
	}
	rec, ok, err := skilllock.Find(filepath.Join(home, ".reasonix"), "zip-skill", "global")
	if err != nil || !ok || rec.Source != source {
		t.Fatalf("skill lock = %+v ok=%v err=%v, want source %q", rec, ok, err, source)
	}
}

func TestRemoteZipSkillRefusesMovedContent(t *testing.T) {
	archive := skillArchive(t, map[string]string{
		"SKILL.md": "---\nname: moving-skill\ndescription: from archive\n---\nv1",
	})
	serve, served := serveSkillArchive(t, archive)
	home := testenv.TempDir(t)
	tl := NewTool(Options{ProjectRoot: testenv.TempDir(t), HomeDir: home, HTTPClient: serve.Client()})
	source := serve.URL + "/skill.zip"
	plan := execInstall(t, tl, map[string]any{"source": source, "kind": "skill", "mode": "copy", "scope": "global"})
	if !plan.OK || plan.ContentDigest == "" {
		t.Fatalf("plan = %+v", plan)
	}
	*served = skillArchive(t, map[string]string{
		"SKILL.md": "---\nname: moving-skill\ndescription: from archive\n---\nv2",
	})
	execInstallRefused(t, tl, map[string]any{"source": source, "kind": "skill", "mode": "copy", "scope": "global", "apply": true, "planId": plan.PlanID, "expectDigest": plan.ContentDigest})
	if _, err := os.Stat(filepath.Join(home, ".reasonix", "skills", "moving-skill")); !os.IsNotExist(err) {
		t.Fatalf("moved content landed anyway: %v", err)
	}
}

func TestRemoteZipSkillRefusesMultipleOrMissingSkills(t *testing.T) {
	archive := skillArchive(t, map[string]string{
		"one/SKILL.md": "---\nname: one\ndescription: first\n---\n1",
		"two/SKILL.md": "---\nname: two\ndescription: second\n---\n2",
	})
	serve, _ := serveSkillArchive(t, archive)
	tl := NewTool(Options{ProjectRoot: testenv.TempDir(t), HomeDir: testenv.TempDir(t), HTTPClient: serve.Client()})
	execInstallRefused(t, tl, map[string]any{"source": serve.URL + "/multi.zip", "kind": "skill", "mode": "copy", "scope": "global"})
}
