package security

import (
	"container/list"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultHIBPBaseURL is Have I Been Pwned's k-anonymity range endpoint.
	DefaultHIBPBaseURL = "https://api.pwnedpasswords.com"
	// DefaultHIBPCacheSize is the number of prefix responses kept in memory.
	DefaultHIBPCacheSize = 256
	// DefaultHIBPCacheTTL is how long a successful prefix response is fresh.
	DefaultHIBPCacheTTL = 24 * time.Hour
	// DefaultHIBPTimeout bounds one range request.
	DefaultHIBPTimeout = 5 * time.Second

	hibpMaxConcurrent = 2
	hibpMaxBodyBytes  = 16 << 20
)

// HIBPOptions configures a HIBPClient. Tests inject BaseURL and HTTPClient;
// production uses the defaults.
type HIBPOptions struct {
	BaseURL    string
	HTTPClient *http.Client
	UserAgent  string
	CacheSize  int
	CacheTTL   time.Duration
	Timeout    time.Duration
	Now        func() time.Time
}

// HIBPLookup is the cached breach result for one password. HasResult stays
// true when a previous successful response is retained after a failed refresh.
type HIBPLookup struct {
	Count     int
	HasResult bool
	FetchedAt time.Time
	Fresh     bool
	Stale     bool
	Failed    bool
	Missing   bool
}

// Ready reports whether the response was fetched successfully and is still
// fresh, so a zero count can be shown as passed.
func (l HIBPLookup) Ready() bool {
	return l.HasResult && l.Fresh && !l.Failed
}

type hibpEntry struct {
	prefix    string
	counts    map[string]int
	fetchedAt time.Time
	failedAt  time.Time
}

func hibpEntryAt(el *list.Element) (*hibpEntry, bool) {
	if el == nil {
		return nil, false
	}
	e, ok := el.Value.(*hibpEntry)
	return e, ok
}

// HIBPClient is a k-anonymity client for Have I Been Pwned's range API. It
// sends only a five-character SHA-1 prefix, keeps responses in an in-memory
// LRU cache, never logs, and never writes results to disk.
type HIBPClient struct {
	baseURL   string
	http      *http.Client
	userAgent string
	cacheSize int
	cacheTTL  time.Duration
	timeout   time.Duration
	now       func() time.Time

	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List
	sem     chan struct{}
	gen     uint64
}

// NewHIBPClient builds a client with the supplied options and safe defaults.
func NewHIBPClient(opts HIBPOptions) *HIBPClient {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultHIBPBaseURL
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = "vanguard"
	}
	cacheSize := opts.CacheSize
	if cacheSize <= 0 {
		cacheSize = DefaultHIBPCacheSize
	}
	cacheTTL := opts.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = DefaultHIBPCacheTTL
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultHIBPTimeout
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &HIBPClient{
		baseURL:   baseURL,
		http:      client,
		userAgent: userAgent,
		cacheSize: cacheSize,
		cacheTTL:  cacheTTL,
		timeout:   timeout,
		now:       now,
		entries:   make(map[string]*list.Element),
		order:     list.New(),
		sem:       make(chan struct{}, hibpMaxConcurrent),
	}
}

// HIBPParts returns the uppercase SHA-1 prefix and suffix of password. The
// prefix is the only part that may leave the device.
func HIBPParts(password string) (prefix, suffix string) {
	if password == "" {
		return "", ""
	}
	//nolint:gosec // G401: the HIBP range protocol is defined over SHA-1 prefixes.
	sum := sha1.Sum([]byte(password))
	encoded := hex.EncodeToString(sum[:])
	clear(sum[:])
	upper := strings.ToUpper(encoded)
	return upper[:5], upper[5:]
}

// Lookup returns the cached breach count for password without making a
// request. A missing entry has Missing set; a failed refresh keeps any prior
// successful result and marks Failed.
func (c *HIBPClient) Lookup(password string) HIBPLookup {
	prefix, suffix := HIBPParts(password)
	if prefix == "" {
		return HIBPLookup{Missing: true}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[prefix]
	if !ok {
		return HIBPLookup{Missing: true}
	}
	e, ok := hibpEntryAt(el)
	if !ok {
		return HIBPLookup{Missing: true}
	}
	c.order.MoveToFront(el)
	now := c.now()
	has := !e.fetchedAt.IsZero()
	stale := has && now.Sub(e.fetchedAt) >= c.cacheTTL
	failed := !e.failedAt.IsZero() && (!has || e.failedAt.After(e.fetchedAt))
	out := HIBPLookup{
		HasResult: has,
		FetchedAt: e.fetchedAt,
		Stale:     stale,
		Failed:    failed,
		Missing:   !has,
		Fresh:     has && !stale,
	}
	if has {
		out.Count = e.counts[suffix]
	}
	return out
}

// RefreshPrefixes fetches the given five-character prefixes, at most two
// requests at a time. Automatic scans skip fresh entries and prefixes whose
// last attempt failed, so they do not retry in a storm. force bypasses both
// skips for a manual rescan.
func (c *HIBPClient) RefreshPrefixes(ctx context.Context, prefixes []string, force bool) error {
	toFetch := make([]string, 0, len(prefixes))
	seen := make(map[string]bool, len(prefixes))
	for _, raw := range prefixes {
		prefix := strings.ToUpper(strings.TrimSpace(raw))
		if len(prefix) != 5 || !isHex(prefix) || seen[prefix] {
			continue
		}
		seen[prefix] = true
		if !force && !c.needsAutoRefresh(prefix) {
			continue
		}
		toFetch = append(toFetch, prefix)
	}
	if len(toFetch) == 0 {
		return nil
	}

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	for _, prefix := range toFetch {
		wg.Add(1)
		go func(prefix string) {
			defer wg.Done()
			if err := c.fetchPrefix(ctx, prefix); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(prefix)
	}
	wg.Wait()
	return firstErr
}

func (c *HIBPClient) needsAutoRefresh(prefix string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[prefix]
	if !ok {
		return true
	}
	e, ok := hibpEntryAt(el)
	if !ok {
		return true
	}
	now := c.now()
	if !e.fetchedAt.IsZero() && now.Sub(e.fetchedAt) < c.cacheTTL {
		return false
	}
	if !e.failedAt.IsZero() && (e.fetchedAt.IsZero() || e.failedAt.After(e.fetchedAt)) {
		return false
	}
	return true
}

// NeedsRefresh reports whether prefix needs an automatic request: it is
// missing or stale and its last attempt did not fail. A failed prefix is left
// for a manual force refresh so automatic scans do not retry in a storm.
func (c *HIBPClient) NeedsRefresh(prefix string) bool {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if len(prefix) != 5 || !isHex(prefix) {
		return false
	}
	return c.needsAutoRefresh(prefix)
}

func (c *HIBPClient) fetchPrefix(ctx context.Context, prefix string) error {
	gen := c.currentGen()
	fail := func(err error) error {
		if ctx.Err() != nil {
			// A cancelled scan (lock/sign-out) must not leave a failure
			// marker in a cache that is being cleared.
			return ctx.Err()
		}
		c.recordFailure(prefix, gen)
		return err
	}
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	url := c.baseURL + "/range/" + prefix
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Add-Padding", "true")
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fail(fmt.Errorf("hibp: status %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, hibpMaxBodyBytes+1))
	if err != nil {
		return fail(err)
	}
	if len(body) > hibpMaxBodyBytes {
		return fail(fmt.Errorf("hibp: response too large"))
	}
	c.recordSuccess(prefix, parseHIBPRange(body), gen)
	return nil
}

func (c *HIBPClient) currentGen() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func parseHIBPRange(body []byte) map[string]int {
	counts := make(map[string]int)
	for line := range strings.Lines(string(body)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		suffix, rawCount, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		suffix = strings.ToUpper(strings.TrimSpace(suffix))
		if len(suffix) != 35 || !isHex(suffix) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(rawCount))
		if err != nil || n <= 0 {
			// Add-Padding responses contain zero-count padding rows.
			continue
		}
		counts[suffix] = n
	}
	return counts
}

func (c *HIBPClient) recordSuccess(prefix string, counts map[string]int, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		clear(counts)
		return
	}
	now := c.now()
	if el, ok := c.entries[prefix]; ok {
		if e, ok := hibpEntryAt(el); ok {
			e.counts = counts
			e.fetchedAt = now
			e.failedAt = time.Time{}
			c.order.MoveToFront(el)
			return
		}
	}
	el := c.order.PushFront(&hibpEntry{prefix: prefix, counts: counts, fetchedAt: now})
	c.entries[prefix] = el
	for c.order.Len() > c.cacheSize {
		back := c.order.Back()
		if e, ok := hibpEntryAt(back); ok {
			delete(c.entries, e.prefix)
			clear(e.counts)
		}
		c.order.Remove(back)
	}
}

func (c *HIBPClient) recordFailure(prefix string, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	now := c.now()
	if el, ok := c.entries[prefix]; ok {
		if e, ok := hibpEntryAt(el); ok {
			e.failedAt = now
			c.order.MoveToFront(el)
			return
		}
	}
	el := c.order.PushFront(&hibpEntry{prefix: prefix, failedAt: now})
	c.entries[prefix] = el
	for c.order.Len() > c.cacheSize {
		back := c.order.Back()
		if e, ok := hibpEntryAt(back); ok {
			delete(c.entries, e.prefix)
			clear(e.counts)
		}
		c.order.Remove(back)
	}
}

// Clear empties the in-memory prefix cache.
func (c *HIBPClient) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	for _, el := range c.entries {
		if e, ok := hibpEntryAt(el); ok {
			clear(e.counts)
		}
	}
	c.entries = make(map[string]*list.Element)
	c.order.Init()
}

// CacheLen reports how many prefix entries are currently cached.
func (c *HIBPClient) CacheLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
