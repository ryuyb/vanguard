package security

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func hibpFixture(parts ...string) string {
	return strings.Join(parts, "")
}

func TestHIBPRangeLookupAndPadding(t *testing.T) {
	pw := hibpFixture("k7", "m2", "p9", "v4", "x6")
	prefix, suffix := HIBPParts(pw)
	if len(prefix) != 5 || len(suffix) != 35 {
		t.Fatalf("parts = %q/%q, want 5/35 chars", prefix, suffix)
	}
	paddingSuffix := strings.Repeat("0", 35)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/range/"+prefix {
			t.Errorf("path = %q, want /range/%s", r.URL.Path, prefix)
		}
		if r.URL.RawQuery != "" || strings.Contains(r.URL.String(), pw) {
			t.Errorf("request URL leaked more than the prefix: %q", r.URL.String())
		}
		if got := r.Header.Get("Add-Padding"); got != "true" {
			t.Errorf("Add-Padding = %q, want true", got)
		}
		if got := r.Header.Get("User-Agent"); got != "vanguard/test" {
			t.Errorf("User-Agent = %q, want vanguard/test", got)
		}
		fmt.Fprintf(w, "%s:77\r\n%s:0\r\nmalformed\r\n", suffix, paddingSuffix)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	if lk := c.Lookup(pw); !lk.Missing {
		t.Fatalf("initial lookup = %+v, want missing", lk)
	}
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, false); err != nil {
		t.Fatalf("RefreshPrefixes: %v", err)
	}
	lk := c.Lookup(pw)
	if lk.Count != 77 || !lk.HasResult || !lk.Ready() || lk.Missing || lk.Failed {
		t.Fatalf("lookup after fetch = %+v", lk)
	}

	before := requests.Load()
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, false); err != nil {
		t.Fatalf("cached RefreshPrefixes: %v", err)
	}
	if requests.Load() != before {
		t.Fatalf("fresh prefix was requested again: %d -> %d", before, requests.Load())
	}
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, true); err != nil {
		t.Fatalf("forced RefreshPrefixes: %v", err)
	}
	if requests.Load() != before+1 {
		t.Fatalf("forced refresh requests = %d, want %d", requests.Load(), before+1)
	}
}

func TestHIBPRefreshFailureKeepsPriorResult(t *testing.T) {
	pw := hibpFixture("r9", "t4", "y8", "u3", "i6")
	prefix, suffix := HIBPParts(pw)
	var fail atomic.Bool
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if fail.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, "%s:42\r\n", suffix)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, false); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	fail.Store(true)
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, true); err == nil {
		t.Fatal("failed refresh returned nil error")
	}
	lk := c.Lookup(pw)
	if lk.Count != 42 || !lk.HasResult || !lk.Failed || lk.Ready() {
		t.Fatalf("lookup after failed refresh = %+v, want prior count with Failed", lk)
	}
	before := requests.Load()
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, false); err != nil {
		t.Fatalf("automatic refresh after failure: %v", err)
	}
	if requests.Load() != before {
		t.Fatalf("automatic scan retried a failed prefix: %d -> %d", before, requests.Load())
	}
	fail.Store(false)
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, true); err != nil {
		t.Fatalf("manual retry: %v", err)
	}
	if lk := c.Lookup(pw); lk.Count != 42 || !lk.Ready() || lk.Failed {
		t.Fatalf("lookup after retry = %+v", lk)
	}
}

func TestHIBPDefaultClientRejectsRedirect(t *testing.T) {
	pw := hibpFixture("d2", "r4", "e6", "i8", "t0")
	prefix, _ := HIBPParts(pw)
	var redirected atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/redirected") {
			redirected.Add(1)
			fmt.Fprintf(w, "%s:99\r\n", strings.Repeat("A", 35))
			return
		}
		http.Redirect(w, r, "/redirected/"+prefix, http.StatusFound)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:   srv.URL,
		UserAgent: "vanguard/test",
	})
	err := c.RefreshPrefixes(context.Background(), []string{prefix}, false)
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect error = %v, want status 302", err)
	}
	if got := redirected.Load(); got != 0 {
		t.Fatalf("default client followed redirect %d times", got)
	}
	lk := c.Lookup(pw)
	if lk.Ready() || lk.HasResult || lk.Count != 0 || !lk.Failed || !lk.Missing {
		t.Fatalf("lookup after redirect = %+v, want failed without a result", lk)
	}
	if c.NeedsRefresh(prefix) {
		t.Fatal("failed prefix is still scheduled for automatic refresh")
	}
}

type zeroTestReader struct{}

func (zeroTestReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestHIBPResponseSizeLimit(t *testing.T) {
	pw := hibpFixture("b3", "g5", "k7", "m9", "q2")
	prefix, _ := HIBPParts(pw)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Length", fmt.Sprint(hibpMaxBodyBytes+1))
		_, _ = io.CopyN(w, zeroTestReader{}, hibpMaxBodyBytes+1)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:   srv.URL,
		UserAgent: "vanguard/test",
	})
	err := c.RefreshPrefixes(context.Background(), []string{prefix}, false)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized response error = %v, want too large", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("oversized response requests = %d, want 1", got)
	}
	lk := c.Lookup(pw)
	if lk.Ready() || lk.HasResult || lk.Count != 0 || !lk.Failed || !lk.Missing {
		t.Fatalf("lookup after oversized response = %+v, want failed without a result", lk)
	}
	if c.NeedsRefresh(prefix) {
		t.Fatal("oversized failed prefix is still scheduled for automatic refresh")
	}
}

func TestHIBPCacheLRUAndTTL(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		CacheSize:  2,
		CacheTTL:   time.Hour,
		Now:        func() time.Time { return now },
	})
	p1 := hibpFixture("a1", "b2", "c3", "d4")
	p2 := hibpFixture("e5", "f6", "g7", "h8")
	p3 := hibpFixture("i9", "j0", "k1", "l2")
	pre1, _ := HIBPParts(p1)
	pre2, _ := HIBPParts(p2)
	pre3, _ := HIBPParts(p3)
	if pre1 == pre2 || pre2 == pre3 || pre1 == pre3 {
		t.Fatal("test fixtures share a SHA-1 prefix")
	}
	if err := c.RefreshPrefixes(context.Background(), []string{pre1, pre2}, false); err != nil {
		t.Fatal(err)
	}
	_ = c.Lookup(p1)
	if err := c.RefreshPrefixes(context.Background(), []string{pre3}, false); err != nil {
		t.Fatal(err)
	}
	if c.CacheLen() != 2 {
		t.Fatalf("cache len = %d, want 2", c.CacheLen())
	}
	if lk := c.Lookup(p1); !lk.HasResult {
		t.Fatalf("recently used prefix was evicted: %+v", lk)
	}
	if lk := c.Lookup(p2); !lk.Missing {
		t.Fatalf("least recently used prefix stayed in cache: %+v", lk)
	}

	before := requests.Load()
	now = now.Add(2 * time.Hour)
	lk := c.Lookup(p1)
	if !lk.Stale || lk.Fresh || lk.Ready() || !lk.HasResult {
		t.Fatalf("expired lookup = %+v, want stale with prior result", lk)
	}
	if err := c.RefreshPrefixes(context.Background(), []string{pre1}, false); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != before+1 {
		t.Fatalf("stale prefix requests = %d, want %d", requests.Load(), before+1)
	}
	if lk := c.Lookup(p1); !lk.Ready() {
		t.Fatalf("refreshed lookup = %+v, want ready", lk)
	}
}

func TestHIBPConcurrencyLimit(t *testing.T) {
	var active, maxActive atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		active.Add(-1)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	prefixes := make([]string, 0, 6)
	for i := range 6 {
		prefix, _ := HIBPParts(hibpFixture("conc", fmt.Sprint(i)))
		prefixes = append(prefixes, prefix)
	}
	if err := c.RefreshPrefixes(context.Background(), prefixes, true); err != nil {
		t.Fatalf("RefreshPrefixes: %v", err)
	}
	if got := maxActive.Load(); got > hibpMaxConcurrent {
		t.Fatalf("max concurrent requests = %d, want at most %d", got, hibpMaxConcurrent)
	}
	if got := active.Load(); got != 0 {
		t.Fatalf("active requests after return = %d, want 0", got)
	}
}

func TestHIBPClearDiscardsInFlightResponse(t *testing.T) {
	pw := hibpFixture("c1", "l2", "e3", "a4", "r5")
	prefix, suffix := HIBPParts(pw)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		fmt.Fprintf(w, "%s:99\r\n", suffix)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	done := make(chan error, 1)
	go func() {
		done <- c.RefreshPrefixes(context.Background(), []string{prefix}, true)
	}()
	<-started
	c.Clear()
	close(release)
	<-done
	if got := c.CacheLen(); got != 0 {
		t.Fatalf("cache len after Clear = %d, want 0", got)
	}
	if lk := c.Lookup(pw); !lk.Missing || lk.HasResult {
		t.Fatalf("lookup after Clear = %+v, want missing", lk)
	}
}

func TestHIBPCancelDoesNotPoisonCache(t *testing.T) {
	pw := hibpFixture("n1", "t2", "e3", "r4", "m5")
	prefix, suffix := HIBPParts(pw)
	started := make(chan struct{}, 1)
	var first atomic.Bool
	first.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first.CompareAndSwap(true, false) {
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		fmt.Fprintf(w, "%s:7\r\n", suffix)
	}))
	defer srv.Close()

	c := NewHIBPClient(HIBPOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		UserAgent:  "vanguard/test",
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- c.RefreshPrefixes(ctx, []string{prefix}, false)
	}()
	<-started
	cancel()
	<-done

	lk := c.Lookup(pw)
	if !lk.Missing || lk.HasResult || lk.Failed {
		t.Fatalf("lookup after cancel = %+v, want missing without a failure marker", lk)
	}
	if !c.NeedsRefresh(prefix) {
		t.Fatal("cancelled prefix is not scheduled for a retry")
	}
	if err := c.RefreshPrefixes(context.Background(), []string{prefix}, false); err != nil {
		t.Fatalf("retry after cancel: %v", err)
	}
	if lk := c.Lookup(pw); !lk.Ready() || lk.Count != 7 {
		t.Fatalf("lookup after retry = %+v, want count 7", lk)
	}
}
