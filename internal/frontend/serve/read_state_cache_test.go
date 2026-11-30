package serve

import (
	"testing"

	"reasonix/internal/base/testenv"
)

// The theme listing is served from a signature-gated cache; a pack installed
// after the first read must reach the next response, not sit behind the cache.
func TestThemeListPicksUpAPackInstalledAfterItWasRead(t *testing.T) {
	t.Setenv("REASONIX_HOME", testenv.TempDir(t))
	installPack(t, "dusk", "Dusk")
	srv := themeServer(t)

	find(t, listThemes(t, srv.URL), "dusk")
	installPack(t, "aurora", "Aurora")

	find(t, listThemes(t, srv.URL), "aurora")
}

// The appearance view is cached against the config file's stat; a save through
// the handler rewrites that file, so the next read must serve the saved value.
func TestAppearanceReadServesTheSavedValueAfterACachedRead(t *testing.T) {
	zoomHome(t, "1.25")

	if got := zoomRead(t).Zoom; got != 1.25 {
		t.Fatalf("stored zoom read as %v, want 1.25", got)
	}
	zoomSave(t, map[string]any{"zoom": 1.1})

	if got := zoomRead(t).Zoom; got != 1.1 {
		t.Fatalf("read after save serves %v, want the saved 1.1", got)
	}
}
