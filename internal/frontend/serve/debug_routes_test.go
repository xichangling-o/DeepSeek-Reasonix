package serve

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/config"
	"reasonix/internal/session/control"
)

func debugServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctrl := control.New(control.Options{})
	t.Cleanup(ctrl.Close)
	ctrl.SetSessionPath(filepath.Join(testenv.TempDir(t), "s.jsonl"))
	s := New(ctrl, NewBroadcaster(), config.ServeConfig{})
	return httptest.NewServer(operatorHandler(s))
}

func TestDebugRoutesServePprofWhenEnabled(t *testing.T) {
	t.Setenv("REASONIX_DEBUG_PPROF", "1")
	srv := debugServer(t)
	resp, err := http.Get(srv.URL + "/debug/pprof/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pprof cmdline = %d, want 200", resp.StatusCode)
	}
}

func TestDebugRoutesAreAbsentByDefault(t *testing.T) {
	// A host that carries the switch set (this machine's user env does) must
	// not read as the default; the test declares the default itself.
	t.Setenv("REASONIX_DEBUG_PPROF", "")
	srv := debugServer(t)
	resp, err := http.Get(srv.URL + "/debug/pprof/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("pprof answered without REASONIX_DEBUG_PPROF=1")
	}
}
