package control

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/state/sessionstore"
	"reasonix/internal/tools/builtin"
)

// A document dropped outside the workspace stays readable after the session is
// reopened: the grant lives in the conversation's sidecar.
func TestExternalFolderRefSurvivesSessionResume(t *testing.T) {
	workspace := testenv.TempDir(t)
	sessionDir := testenv.TempDir(t)
	sessionPath := filepath.Join(sessionDir, "s.jsonl")
	if err := os.WriteFile(sessionPath, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(testenv.TempDir(t), "docs", "plan.md")
	if err := os.MkdirAll(filepath.Dir(external), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(external, []byte("external plan body"), 0o600); err != nil {
		t.Fatal(err)
	}

	paths := builtin.NewPathResolver()
	first := New(Options{WorkspaceRoot: workspace, SessionDir: sessionDir, SessionPath: sessionPath, ExternalFolderToolRefs: paths})
	escaped, _, err := first.DroppedRef(external)
	if err != nil {
		t.Fatalf("DroppedRef: %v", err)
	}
	token := UnescapeRefPath(escaped)
	first.Close()

	resumedPaths := builtin.NewPathResolver()
	resumed := New(Options{WorkspaceRoot: workspace, SessionDir: sessionDir, SessionPath: sessionPath, ExternalFolderToolRefs: resumedPaths})
	defer resumed.Close()
	block, errs := resumed.ResolveScopedRefs(context.Background(), "read @"+EscapeRefPath(token))
	if len(errs) != 0 || !strings.Contains(block, "external plan body") {
		t.Fatalf("resumed refs: block=%q errs=%v", block, errs)
	}
	root, rel, display, ok := resumed.ExternalFolderRefLocation(token)
	if !ok || rel != "plan.md" || !strings.HasSuffix(filepath.ToSlash(display), "docs/plan.md") || !filepath.IsAbs(root) {
		t.Fatalf("location = %q %q %q %v", root, rel, display, ok)
	}
	if resolved, ok := resumedPaths.Resolve(token); !ok || !resolved.External {
		t.Fatalf("resumed tool resolver did not register the token: %+v", resolved)
	}
}

// A session saved before the sidecar recorded grants still resolves and opens
// the exact files its messages quoted.
func TestResumeRecoversExternalRefsFromQuotedFiles(t *testing.T) {
	workspace := testenv.TempDir(t)
	sessionDir := testenv.TempDir(t)
	sessionPath := filepath.Join(sessionDir, "old.jsonl")
	external := filepath.Join(testenv.TempDir(t), "docs", "plan.md")
	if err := os.MkdirAll(filepath.Dir(external), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(external, []byte("old plan body"), 0o600); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(filepath.Dir(external), "sibling.md")
	if err := os.WriteFile(sibling, []byte("sibling body"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := &Controller{}
	escaped, display, err := probe.DroppedRef(external)
	if err != nil {
		t.Fatal(err)
	}
	token := UnescapeRefPath(escaped)
	content := "Referenced context:\n\n<file path=\"" + display + "\">\nold plan body\n</file>\n\nread it"
	sess := sessionstore.NewSession("")
	sess.Add(provider.Message{Role: provider.RoleUser, RawContent: "@" + escaped + " read it", Content: content})

	c := New(Options{WorkspaceRoot: workspace, SessionDir: sessionDir})
	defer c.Close()
	if err := c.Resume(sess, sessionPath); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	block, errs := c.ResolveScopedRefs(context.Background(), "read @"+escaped)
	if len(errs) != 0 || !strings.Contains(block, "old plan body") {
		t.Fatalf("recovered refs: block=%q errs=%v", block, errs)
	}
	if saved := sessionstore.LoadSessionExternalRefs(sessionPath); saved[token] == "" {
		t.Fatalf("recovered grant was not persisted: %+v", saved)
	}
	// The recovery is bounded to the exact file quoted, never its sibling.
	denied := strings.TrimSuffix(token, "/plan.md") + "/sibling.md"
	if block, _ := c.ResolveScopedRefs(context.Background(), "read @"+EscapeRefPath(denied)); strings.Contains(block, "sibling body") {
		t.Fatalf("recovery widened the grant to a sibling: %q", block)
	}
}

// A fresh conversation does not inherit the previous one's external grants.
func TestFreshSessionStartsWithNoExternalRefs(t *testing.T) {
	workspace := testenv.TempDir(t)
	sessionDir := testenv.TempDir(t)
	sessionPath := filepath.Join(sessionDir, "s.jsonl")
	if err := os.WriteFile(sessionPath, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(testenv.TempDir(t), "note.md")
	if err := os.WriteFile(external, []byte("note body"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(Options{WorkspaceRoot: workspace, SessionDir: sessionDir, SessionPath: sessionPath})
	defer c.Close()
	escaped, _, err := c.DroppedRef(external)
	if err != nil {
		t.Fatal(err)
	}
	token := UnescapeRefPath(escaped)
	if _, _, _, ok := c.ExternalFolderRefLocation(token); !ok {
		t.Fatal("drop was not registered")
	}
	c.SetFreshSessionPath(filepath.Join(sessionDir, "fresh.jsonl"))
	if _, _, _, ok := c.ExternalFolderRefLocation(token); ok {
		t.Fatal("a fresh session kept the previous conversation's external grant")
	}
	block, _ := c.ResolveScopedRefs(context.Background(), "read @"+EscapeRefPath(token))
	if strings.Contains(block, "note body") {
		t.Fatalf("fresh session resolved an old external grant: %q", block)
	}
}
