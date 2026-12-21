package control

import (
	"os"
	"path/filepath"
)

// ExternalFolderRefLocalPath resolves a registered external-folder token path to
// the local filesystem path authorized for this controller session.
func (c *Controller) ExternalFolderRefLocalPath(tokenPath string) (path, displayPath string, ok bool) {
	root, rel, displayPath, ok := c.ExternalFolderRefLocation(tokenPath)
	if !ok {
		return "", "", false
	}
	if rel == "." {
		return root, displayPath, true
	}
	return filepath.Join(root, filepath.FromSlash(rel)), displayPath, true
}

// ExternalFolderRefLocation resolves a registered external-folder token to the
// directory that bounds it, the path inside that directory, and the readable
// display path. A single dropped file is bounded to its own folder and name,
// so its token can never read a sibling.
func (c *Controller) ExternalFolderRefLocation(tokenPath string) (root, rel, displayPath string, ok bool) {
	_, sub, abs, ok := c.externalFolderRefTarget(tokenPath)
	if !ok {
		return "", "", "", false
	}
	if sub == "." {
		info, err := os.Stat(abs)
		if err != nil {
			return "", "", "", false
		}
		if !info.IsDir() {
			return filepath.Dir(abs), filepath.Base(abs), filepath.ToSlash(abs), true
		}
		return abs, ".", filepath.ToSlash(abs), true
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", "", "", false
	}
	return abs, sub, externalFolderDisplayPath(abs, sub), true
}
