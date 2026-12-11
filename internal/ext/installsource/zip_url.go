// zip_url.go — a plugin package handed over as an https .zip URL. The bytes
// are fetched once into a temporary archive, and everything after that is the
// local .zip path: unpack, parse, and one install action whose tree digest
// pins what was previewed, so a plan and its apply describe the same content
// or the apply refuses.
package installsource

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A remote archive gets the tarball's budget, not the local file's: it is the
// answer to a URL someone else controls, so the same bounds against a mirror
// that streams forever apply here.
const remoteZipFetchLimit = tarballFetchLimit

// remoteZipURL reports whether source is an https URL naming a zip archive.
// A local path would resolve on this machine, which no plan has previewed.
func remoteZipURL(source string) bool {
	u, err := url.Parse(source)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil &&
		strings.EqualFold(filepath.Ext(u.Path), ".zip")
}

// fetchZipArchive downloads source into a temporary file, bounded, and returns
// its path with the cleanup that removes it.
func (t *Tool) fetchZipArchive(ctx context.Context, source string) (string, func(), error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, tarballFetchTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return "", func() {}, newErr(ErrSourceUnreadable, "%s: %v", source, err)
	}
	req.Header.Set("User-Agent", "reasonix-install/1.0")
	resp, err := t.httpClient.Do(req)
	if err != nil {
		return "", func() {}, newErr(ErrSourceUnreadable, "%s: %v", source, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", func() {}, &sourceHTTPError{sentinel: ErrAuthRequired, status: resp.StatusCode}
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return "", func() {}, &sourceHTTPError{sentinel: ErrSourceUnreadable, status: resp.StatusCode}
	}
	tmp, err := os.CreateTemp("", "reasonix-plugin-zip-*.zip")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.Remove(tmp.Name()) }
	written, err := io.Copy(tmp, io.LimitReader(resp.Body, remoteZipFetchLimit+1))
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return "", func() {}, newErr(ErrSourceUnreadable, "%s: %v", source, err)
	}
	if written > remoteZipFetchLimit {
		cleanup()
		return "", func() {}, &sourceBoundaryError{code: sourceTotalSize, limit: remoteZipFetchLimit}
	}
	return tmp.Name(), cleanup, nil
}

// planRemoteZipPlugin plans a plugin package from an https .zip URL through the
// local-archive path, keeping the URL — not the temporary file — as the action's
// source so the plan describes what the person asked for.
func (t *Tool) planRemoteZipPlugin(ctx context.Context, req request) ([]action, []string, error) {
	archive, cleanup, err := t.fetchZipArchive(ctx, req.Source)
	if err != nil {
		return nil, nil, err
	}
	actions, warnings, planErr := t.planZipPlugin(req, archive)
	if planErr != nil || len(actions) == 0 {
		cleanup()
		return actions, warnings, planErr
	}
	// The temporary archive outlives planZipPlugin's own unpack only for the
	// response's lifetime; apply re-resolves the URL through pluginSource.
	previous := actions[0].cleanup
	actions[0].cleanup = func() {
		if previous != nil {
			previous()
		}
		cleanup()
	}
	actions[0].Source = req.Source
	return actions, warnings, nil
}

// prepareRemoteZipPlugin is the apply half: fetch the archive again, unpack it
// where an install copies from, and hand back the tree with one cleanup for
// both the unpack and the download.
func (t *Tool) prepareRemoteZipPlugin(ctx context.Context, source, mode string) (string, string, func(), error) {
	archive, cleanup, err := t.fetchZipArchive(ctx, source)
	if err != nil {
		return "", "", func() {}, err
	}
	root, commit, unpackCleanup, err := t.preparePluginZip(archive, mode)
	if err != nil {
		cleanup()
		return "", "", func() {}, err
	}
	return root, commit, func() { unpackCleanup(); cleanup() }, nil
}
