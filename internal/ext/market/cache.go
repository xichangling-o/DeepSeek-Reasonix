package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"reasonix/internal/base/fileutil"
)

// Why a listing came from disk instead of the registry.
const (
	CacheCauseUnreachable = "unreachable"
	CacheCauseBadResponse = "bad_response"
)

// thirdPartyFreshFor is how long a stored third-party document answers before
// the network is asked again: these marketplaces change rarely and none of
// their hosts revalidate, so the stored copy is what makes a reopen instant.
// refresh=1 skips the window.
const thirdPartyFreshFor = 30 * time.Minute

// thirdPartyCache builds the browse cache the third-party adapters share with
// the first-party client's directory; entries are keyed per host, so one
// directory holds every market's copies under one pruning budget.
func thirdPartyCache(root string) *diskCache {
	if root == "" {
		return nil
	}
	d := newDiskCache(filepath.Join(root, "market"))
	d.freshFor = thirdPartyFreshFor
	return d
}

const (
	cacheEntryVersion = 1
	cacheMaxEntries   = 200
	cacheMaxBytes     = 8 << 20
	cacheMaxAge       = 7 * 24 * time.Hour
	cacheFreshFor     = time.Minute
)

// CacheNote marks an answer that is the last good copy of what the registry
// said, not what it says now.
type CacheNote struct {
	CachedAt string `json:"cachedAt"`
	Cause    string `json:"cause"`
}

// cacheNow is the clock the cache reads, replaced by tests.
var cacheNow = time.Now

var cacheFile = regexp.MustCompile(`^[0-9a-f]{64}\.json$`)

// pruneMu serialises trimming across every cache in the process; readers and
// writers need no lock because each file is replaced atomically.
var pruneMu sync.Mutex

type cacheEntry struct {
	Version      int             `json:"v"`
	Key          string          `json:"key"`
	ETag         string          `json:"etag,omitempty"`
	LastModified string          `json:"lastModified,omitempty"`
	FetchedAt    time.Time       `json:"fetchedAt"`
	Body         json.RawMessage `json:"body"`
}

// diskCache keeps the last good answer per anonymous browse request. Only
// requests that carry no credential reach it, so nothing here is per-account.
type diskCache struct {
	dir        string
	maxEntries int
	maxBytes   int64
	maxAge     time.Duration
	freshFor   time.Duration
}

func newDiskCache(dir string) *diskCache {
	return &diskCache{dir: dir, maxEntries: cacheMaxEntries, maxBytes: cacheMaxBytes, maxAge: cacheMaxAge, freshFor: cacheFreshFor}
}

func (d *diskCache) fresh(e cacheEntry) bool {
	age := cacheNow().Sub(e.FetchedAt)
	return age >= 0 && age < d.freshFor
}

type refreshKey struct{}

// WithRefresh marks a read the person asked to repeat: it skips the fresh
// window of a stored copy and goes to the registry.
func WithRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, refreshKey{}, true)
}

func refreshAsked(ctx context.Context) bool { return ctx.Value(refreshKey{}) == true }

// noStore reports an answer the registry marked private or not to be kept,
// which is how it labels anything tied to an identity or not a plain success.
func noStore(h http.Header) bool {
	for _, line := range h.Values("Cache-Control") {
		for part := range strings.SplitSeq(line, ",") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if n := strings.ToLower(name); n == "no-store" || n == "private" {
				return true
			}
		}
	}
	return false
}

func (d *diskCache) key(host, path string, query url.Values) string {
	sum := sha256.Sum256([]byte("market-cache/v1\n" + host + "\n" + path + "\n" + query.Encode()))
	return hex.EncodeToString(sum[:])
}

func (d *diskCache) path(key string) string { return filepath.Join(d.dir, key+".json") }

func (d *diskCache) load(key string) (cacheEntry, bool) {
	f, err := os.Open(d.path(key))
	if err != nil {
		return cacheEntry{}, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, d.maxBytes+1))
	if err != nil || int64(len(raw)) > d.maxBytes {
		return cacheEntry{}, false
	}
	var e cacheEntry
	if json.Unmarshal(raw, &e) != nil || e.Version != cacheEntryVersion || e.Key != key || !json.Valid(e.Body) {
		return cacheEntry{}, false
	}
	if age := cacheNow().Sub(e.FetchedAt); age > d.maxAge || age < -time.Hour {
		return cacheEntry{}, false
	}
	return e, true
}

func (d *diskCache) store(key string, h http.Header, body []byte) {
	e := cacheEntry{Version: cacheEntryVersion, Key: key, ETag: h.Get("ETag"), LastModified: h.Get("Last-Modified"), FetchedAt: cacheNow().UTC(), Body: body}
	d.write(e)
}

func (d *diskCache) write(e cacheEntry) {
	raw, err := json.Marshal(e)
	if err != nil || int64(len(raw)) > d.maxBytes {
		return
	}
	if os.MkdirAll(d.dir, 0o700) != nil {
		return
	}
	if fileutil.AtomicWriteFile(d.path(e.Key), raw, 0o600) != nil {
		return
	}
	d.prune()
}

func (d *diskCache) remove(key string) { _ = os.Remove(d.path(key)) }

func (d *diskCache) prune() {
	pruneMu.Lock()
	defer pruneMu.Unlock()
	items, err := os.ReadDir(d.dir)
	if err != nil {
		return
	}
	type held struct {
		name string
		at   time.Time
		size int64
	}
	var kept []held
	var total int64
	for _, it := range items {
		if it.IsDir() || !cacheFile.MatchString(it.Name()) {
			continue
		}
		info, err := it.Info()
		if err != nil {
			continue
		}
		if cacheNow().Sub(info.ModTime()) > d.maxAge {
			_ = os.Remove(filepath.Join(d.dir, it.Name()))
			continue
		}
		kept = append(kept, held{it.Name(), info.ModTime(), info.Size()})
		total += info.Size()
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].at.Before(kept[j].at) })
	for len(kept) > 0 && (len(kept) > d.maxEntries || total > d.maxBytes) {
		_ = os.Remove(filepath.Join(d.dir, kept[0].name))
		total -= kept[0].size
		kept = kept[1:]
	}
}

type docAnswer struct {
	status  int
	header  http.Header
	body    []byte
	garbled bool
}

// docFetch makes one GET through hc and reads at most limit bytes of the
// answer, returning it with the status and headers the cache judges.
func docFetch(ctx context.Context, hc *http.Client, u url.URL, query url.Values, limit int64) (docAnswer, error) {
	u.RawQuery = query.Encode()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return docAnswer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "reasonix-market/1.0")
	resp, err := hc.Do(req)
	if err != nil {
		return docAnswer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return docAnswer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if int64(len(body)) > limit {
		return docAnswer{}, fmt.Errorf("%w: body over %d bytes", ErrBadResponse, limit)
	}
	return docAnswer{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

// cachedDoc fetches one JSON document through the disk cache: a stored copy
// inside its fresh window answers with no request at all, refresh=1 skips that
// window, and a fetch that fails answers the last good copy marked with a
// CacheNote — the same policy Client.get holds, minus the revalidation these
// hosts do not answer. A nil cache fetches directly.
func cachedDoc(ctx context.Context, hc *http.Client, d *diskCache, u url.URL, query url.Values, limit int64, into any) (*CacheNote, error) {
	var key string
	if d != nil {
		key = d.key(u.Host, u.Path, query)
		if held, ok := d.load(key); ok && !refreshAsked(ctx) && d.fresh(held) && decode(held.Body, into) == nil {
			return nil, nil
		}
	}
	doc, err := docFetch(ctx, hc, u, query, limit)
	if err == nil {
		switch {
		case doc.status == http.StatusNotFound:
			if d != nil {
				d.remove(key)
			}
			return nil, ErrNotFound
		case doc.status >= 200 && doc.status < 300:
			if derr := decode(doc.body, into); derr != nil {
				doc.garbled, err = true, derr
			} else {
				if d != nil && !noStore(doc.header) {
					d.store(key, doc.header, doc.body)
				}
				return nil, nil
			}
		default:
			err = fmt.Errorf("%w: HTTP %d", ErrBadResponse, doc.status)
		}
	}
	if d == nil || ctx.Err() != nil {
		return nil, err
	}
	var cause string
	switch {
	case errors.Is(err, ErrUnreachable):
		cause = CacheCauseUnreachable
	case doc.garbled || (doc.status >= 500):
		cause = CacheCauseBadResponse
	default:
		return nil, err
	}
	held, ok := d.load(key)
	if !ok || decode(held.Body, into) != nil {
		return nil, err
	}
	return &CacheNote{CachedAt: held.FetchedAt.UTC().Format(time.RFC3339), Cause: cause}, nil
}
