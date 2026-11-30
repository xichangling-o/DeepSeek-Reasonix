package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/config"
	"reasonix/internal/session/control"
)

// mcpCacheServer mounts one pane over a user config that names one http server.
func mcpCacheServer(t *testing.T) *httptest.Server {
	t.Helper()
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	writeMcpConfig(t, "[[plugins]]\nname = \"figma\"\ntype = \"http\"\nurl = \"https://mcp.example.test/mcp\"\n")
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "sessions", "me.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Sink: bc, Label: "me", ModelRef: config.UnconfiguredRef, WorkspaceRoot: dir, SessionDir: filepath.Dir(path), SessionPath: path})
	t.Cleanup(ctrl.Close)
	srv := httptest.NewServer(operatorHandler(New(ctrl, bc, config.ServeConfig{})))
	t.Cleanup(srv.Close)
	return srv
}

func writeMcpConfig(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(config.UserConfigPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mcpNames(t *testing.T, url string) map[string]bool {
	t.Helper()
	resp, err := http.Get(url + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /mcp = %d", resp.StatusCode)
	}
	var got struct {
		Servers []mcpEntry `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(got.Servers))
	for _, e := range got.Servers {
		names[e.Name] = true
	}
	return names
}

// The pane re-reads the listing on every surface-ready event and turn boundary;
// the signature gate must answer those repeats from the cache without losing
// any change the inputs actually made.
func TestMcpListingServesRepeatsAndRebuildsOnChange(t *testing.T) {
	srv := mcpCacheServer(t)

	if !mcpNames(t, srv.URL)["figma"] {
		t.Fatal("the configured server is missing from the first read")
	}
	if !mcpNames(t, srv.URL)["figma"] {
		t.Fatal("the repeat read lost the configured server")
	}

	writeMcpConfig(t, "[[plugins]]\nname = \"figma\"\ntype = \"http\"\nurl = \"https://mcp.example.test/mcp\"\n"+
		"[[plugins]]\nname = \"linear\"\ntype = \"http\"\nurl = \"https://linear.example.test/mcp\"\n")

	names := mcpNames(t, srv.URL)
	if !names["figma"] || !names["linear"] {
		t.Fatalf("the rebuilt listing is %+v, want both configured servers", names)
	}
}
