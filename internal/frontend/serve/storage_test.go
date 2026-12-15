package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/config"
)

func readStorage(t *testing.T, base string) map[string]any {
	t.Helper()
	resp, err := http.Get(base + "/storage")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /storage = %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func resetSurveyCache(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		surveyCache.mu.Lock()
		surveyCache.byDir = map[string]*surveyEntry{}
		surveyCache.mu.Unlock()
	})
}

// A lived-in install stats tens of thousands of files per survey, so the
// second read inside the TTL must answer from the cache rather than walk again.
func TestStorageSurveyServesTheCachedWalkWhileItIsFresh(t *testing.T) {
	resetSurveyCache(t)
	s := newProviderEditServer(t)
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	home := config.RootDir(config.RootHome)
	readStorage(t, srv.URL)
	surveyCache.mu.Lock()
	first := surveyCache.byDir[home]
	surveyCache.mu.Unlock()
	if first == nil || first.at.IsZero() {
		t.Fatal("no survey cached after the first read")
	}
	readStorage(t, srv.URL)
	surveyCache.mu.Lock()
	second := surveyCache.byDir[home]
	surveyCache.mu.Unlock()
	if !second.at.Equal(first.at) {
		t.Fatal("a fresh cache answered only after re-walking the roots")
	}
}

// A stale cache answers with the previous numbers immediately and reruns the
// walk behind the answer - during a turn the walk fights the transcript
// writes, and the panel must never wait on that fight.
func TestStorageSurveyServesThePreviousNumbersWhileRevalidating(t *testing.T) {
	resetSurveyCache(t)
	s := newProviderEditServer(t)
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	home := config.RootDir(config.RootHome)
	readStorage(t, srv.URL)
	surveyCache.mu.Lock()
	entry := surveyCache.byDir[home]
	entry.at = entry.at.Add(-surveyTTL - time.Minute)
	surveyCache.mu.Unlock()

	start := time.Now()
	readStorage(t, srv.URL)
	if time.Since(start) > 2*time.Second {
		t.Fatal("a stale cache answered only after re-walking the roots")
	}
	deadline := time.Now().Add(90 * time.Second)
	entryWall := entry.at.Round(0)
	for {
		surveyCache.mu.Lock()
		at, walk, n := surveyCache.byDir[home].at, surveyCache.byDir[home].walk, len(surveyCache.byDir[home].roots)
		surveyCache.mu.Unlock()
		if !walk && n > 0 && at.Round(0).After(entryWall) {
			break
		}
		if time.Now().After(deadline) {
			surveyCache.mu.Lock()
			entryPtr := fmt.Sprintf("%p", surveyCache.byDir[home])
			surveyCache.mu.Unlock()
			t.Fatalf("background revalidation never finished: walk=%v roots=%d at=%v entry=%s entryWall=%v", walk, n, at, entryPtr, entryWall)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func storageRootsOf(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	rows, ok := body["roots"].([]any)
	if !ok {
		t.Fatalf("no roots in %v", body)
	}
	out := map[string]map[string]any{}
	for _, row := range rows {
		entry, ok := row.(map[string]any)
		if !ok {
			t.Fatalf("root row = %T", row)
		}
		out[entry["id"].(string)] = entry
	}
	return out
}

// The panel enumerates whatever the kernel declares, so every root has to
// arrive — including the ones it may only show and never offer to move.
func TestStorageListsEveryRootWithItsRelocationFacts(t *testing.T) {
	s := newProviderEditServer(t)
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	roots := storageRootsOf(t, readStorage(t, srv.URL))
	for _, id := range config.RootIDs() {
		row, ok := roots[string(id)]
		if !ok {
			t.Fatalf("root %q missing from /storage", id)
		}
		if row["relocatable"] != config.RootRelocatable(id) {
			t.Fatalf("root %q reported relocatable=%v", id, row["relocatable"])
		}
	}
	if roots["locks"]["relocatable"] != false {
		t.Fatal("the locks root was offered as movable over the wire")
	}
}

// A plan is the answer to "what would this cost", and it must be reachable
// without doing anything: the panel shows the cost before a person commits.
func TestStoragePlanReportsCostAndRefusalsWithoutMoving(t *testing.T) {
	s := newProviderEditServer(t)
	s.AllowProviderEdit()
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	before := config.RootDir(config.RootState)
	resp := postProvider(t, srv.URL, "/storage/plan", `{"root":"state","dir":""}`)
	defer resp.Body.Close()
	var plan map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&plan); err != nil {
		t.Fatal(err)
	}
	if plan["ok"] != false {
		t.Fatalf("an empty target planned as ok: %v", plan)
	}
	refusals, _ := plan["refusals"].([]any)
	if len(refusals) == 0 {
		t.Fatal("a refused plan carried no reason")
	}
	first := refusals[0].(map[string]any)
	if first["code"] == "" || first["detail"] == "" {
		t.Fatalf("refusal missing a code or a sentence: %v", first)
	}
	if got := config.RootDir(config.RootState); got != before {
		t.Fatalf("planning moved the root to %q", got)
	}
}

// Relocation writes the configuration of the machine running the kernel, which
// is the one thing a server reachable over a network must not let a client do.
func TestStorageMoveIsRefusedUntilTheHostGrantsIt(t *testing.T) {
	s := newProviderEditServer(t)
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	resp := postProvider(t, srv.URL, "/storage/move", `{"root":"state","dir":"`+storagePathLiteral(testenv.TempDir(t))+`"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /storage/move without the grant = %d, want 403", resp.StatusCode)
	}
}

// The move runs past the request that started it and reports through the same
// listing the panel already reads.
func TestStorageMoveRunsAndReportsThroughTheListing(t *testing.T) {
	s := newProviderEditServer(t)
	s.AllowProviderEdit()
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	home := config.RootDir(config.RootState)
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "a.jsonl"), make([]byte, 512), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(testenv.TempDir(t), "moved")
	t.Cleanup(config.InvalidateStorageDirs)

	resp := postProvider(t, srv.URL, "/storage/move", `{"root":"state","dir":"`+storagePathLiteral(target)+`"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := readAllString(resp)
		t.Fatalf("POST /storage/move = %d: %s", resp.StatusCode, body)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		move, _ := readStorage(t, srv.URL)["move"].(map[string]any)
		if move != nil && move["done"] == true {
			if errText, _ := move["err"].(string); errText != "" {
				t.Fatalf("move failed: %s", errText)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("move never finished: %v", move)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(target, "sessions", "a.jsonl")); err != nil {
		t.Fatalf("the transcript did not arrive: %v", err)
	}
}

// storagePathLiteral escapes a Windows path for embedding in a JSON string.
func storagePathLiteral(p string) string {
	b, err := json.Marshal(p)
	if err != nil {
		return p
	}
	return string(b[1 : len(b)-1])
}

func getStorage(t *testing.T, url string) map[string]map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return storageRootsOf(t, body)
}

// A panel that cannot measure one root still has to draw the others: the
// layout answers without reading disk, and a root is measured on its own.
func TestStorageAnswersLayoutFirstThenOneRootAtATime(t *testing.T) {
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	s := newProviderEditServer(t)
	srv := httptest.NewServer(operatorHandler(s))
	defer srv.Close()

	layout := getStorage(t, srv.URL+"/storage?layout=1")
	if len(layout) != len(config.RootIDs()) {
		t.Fatalf("layout has %d roots, want %d", len(layout), len(config.RootIDs()))
	}
	for id, row := range layout {
		if row["dir"] != "" && row["pending"] != true {
			t.Fatalf("layout root %s is not marked pending: %v", id, row)
		}
	}
	one := getStorage(t, srv.URL+"/storage?root=state")
	if len(one) != 1 || one["state"]["pending"] == true {
		t.Fatalf("?root=state = %v", one)
	}
	for url, code := range map[string]int{
		"/storage?root=nope":           http.StatusBadRequest,
		"/storage?layout=1&root=state": http.StatusBadRequest,
		"/storage?layout=0":            http.StatusOK,
	} {
		resp, err := http.Get(srv.URL + url)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode != code {
			t.Fatalf("%s = %d, want %d", url, resp.StatusCode, code)
		}
		if code == http.StatusBadRequest && body["code"] != "request.bad_value" {
			t.Fatalf("%s refused with %v", url, body["code"])
		}
		if url == "/storage?layout=0" {
			for _, row := range storageRootsOf(t, body) {
				if row["pending"] == true {
					t.Fatalf("layout=0 took the layout branch: %v", row)
				}
			}
		}
	}
}
