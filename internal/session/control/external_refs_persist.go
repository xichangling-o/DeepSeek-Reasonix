package control

import (
	"html"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"

	"reasonix/internal/contract/provider"
	"reasonix/internal/state/sessionstore"
)

// persistSessionExternalRefs records the external @reference grants this
// conversation holds, so a resumed session still resolves and opens the same
// documents. The sidecar lives with the session and nowhere else.
func (c *Controller) persistSessionExternalRefs() {
	path := c.SessionPath()
	if path == "" {
		return
	}
	if err := sessionstore.SaveSessionExternalRefs(path, c.externalFolders.snapshot()); err != nil {
		slog.Warn("controller: remember external references", "err", err)
	}
}

// restoreSessionExternalRefs replaces the in-memory grants with the ones saved
// for path. An empty or fresh path starts with none.
func (c *Controller) restoreSessionExternalRefs(path string) {
	c.externalFolders.reset()
	for token, root := range sessionstore.LoadSessionExternalRefs(path) {
		c.externalFolders.register(token, root)
	}
}

// fileRefBlockPath matches the display path the kernel wrote beside a resolved
// file reference.
var fileRefBlockPath = regexp.MustCompile(`<file path="([^"]+)"`)

// recoverExternalRefs re-registers the exact-file grants of a conversation
// whose sidecar predates them. Only a token paired with the <file path> block
// it was resolved into is recovered, and only for that one file: a session
// opened before the sidecar existed still resolves and opens what it quoted,
// and nothing it did not.
func (c *Controller) recoverExternalRefs(s *sessionstore.Session) {
	if s == nil {
		return
	}
	added := false
	for _, msg := range s.Snapshot() {
		if msg.Role != provider.RoleUser || msg.RawContent == "" {
			continue
		}
		var tokens []string
		for _, token := range parseRefTokens(msg.RawContent) {
			if !strings.HasPrefix(token, externalFolderRefPrefix+"/") {
				continue
			}
			if _, _, _, ok := c.externalFolderRefTarget(token); !ok {
				tokens = append(tokens, token)
			}
		}
		if len(tokens) == 0 {
			continue
		}
		for _, token := range tokens {
			for _, match := range fileRefBlockPath.FindAllStringSubmatch(msg.Content, -1) {
				abs := filepath.Clean(filepath.FromSlash(html.UnescapeString(match[1])))
				if externalFolderRefToken(filepath.Dir(abs))+"/"+filepath.Base(abs) != token {
					continue
				}
				c.externalFolders.register(token, abs)
				added = true
				break
			}
		}
	}
	if added {
		c.persistSessionExternalRefs()
	}
}
