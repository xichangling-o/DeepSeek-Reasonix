package serve

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/config"
	"reasonix/internal/session/control"
)

func externalRefServer(t *testing.T) (srv *httptest.Server, token, externalFile string) {
	t.Helper()
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	work := testenv.TempDir(t)
	outside := testenv.TempDir(t)
	externalFile = filepath.Join(outside, "docs", "plan.md")
	if err := os.MkdirAll(filepath.Dir(externalFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(externalFile, []byte("# Plan\n\nbody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(filepath.Dir(externalFile), "sibling.md")
	if err := os.WriteFile(sibling, []byte("sibling secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Runner: fakeRunner{}, Sink: bc, WorkspaceRoot: work})
	escaped, _, err := ctrl.DroppedRef(externalFile)
	if err != nil {
		t.Fatal(err)
	}
	token = control.UnescapeRefPath(escaped)
	srv = httptest.NewServer(operatorHandler(New(ctrl, bc, config.ServeConfig{})))
	t.Cleanup(srv.Close)
	return srv, token, externalFile
}

func TestWorkspaceFileReadsASessionExternalRefReadOnly(t *testing.T) {
	srv, token, _ := externalRefServer(t)
	resp, err := http.Get(srv.URL + "/workspace/file?" + url.Values{"token": {token}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var file workspaceFile
	if err := json.NewDecoder(resp.Body).Decode(&file); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || file.Content != "# Plan\n\nbody\n" || !file.ReadOnly || file.Path != "plan.md" {
		t.Fatalf("status %d, file %+v", resp.StatusCode, file)
	}
	for _, denied := range []string{strings.TrimSuffix(token, "/plan.md") + "/sibling.md", "unknown/token"} {
		resp, err := http.Get(srv.URL + "/workspace/file?" + url.Values{"token": {denied}}.Encode())
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("token %q: status %d, want 403", denied, resp.StatusCode)
		}
	}
}

func TestWorkspacePreviewReadsASessionExternalRef(t *testing.T) {
	srv, token, _ := externalRefServer(t)
	query := url.Values{"token": {token}}.Encode()
	resp, err := http.Get(srv.URL + "/workspace/preview/info?" + query)
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Kind     string `json:"kind"`
		ReadOnly bool   `json:"readOnly"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || info.Kind != "markdown" || !info.ReadOnly {
		t.Fatalf("info status %d: %+v", resp.StatusCode, info)
	}
	resp, err = http.Get(srv.URL + "/workspace/preview/content?" + query)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(data) != "# Plan\n\nbody\n" {
		t.Fatalf("content status %d: %q", resp.StatusCode, data)
	}
}
