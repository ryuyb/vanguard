package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

const (
	websiteIconMemLimit    = 256
	websiteIconDiskLimit   = 500
	websiteIconDiskBytes   = 32 << 20
	websiteIconDiskTTL     = 30 * 24 * time.Hour
	websiteIconNegTTL      = 15 * time.Minute
	websiteIconMaxWorkers  = 4
	websiteIconMaxQueued   = 512
	websiteIconFlushDelay  = 35 * time.Millisecond
	websiteIconMaxDiskFile = 512 << 10
)

type websiteIconKey struct {
	baseURL string
	host    string
}

type websiteIconEntry struct {
	img      ui.ImageSource
	lastUsed time.Time
	failedAt time.Time
	inFlight bool
}

type websiteIconJob struct {
	key   websiteIconKey
	gen   uint64
	fetch func(ctx context.Context, host string) ([]byte, error)
}

// websiteIconManager caches decoded website logos in memory and persists raw
// icon bytes on disk under hashed filenames (0600) so restarts and offline
// unlocks show logos immediately without exposing domain names in filenames.
type websiteIconManager struct {
	mu      sync.Mutex
	entries map[websiteIconKey]*websiteIconEntry
	queue   []websiteIconJob
	workers int
	gen     uint64
	ctx     context.Context
	cancel  context.CancelFunc

	diskDir    func() string
	now        func() time.Time
	flushDelay time.Duration
	onUpdate   func()

	flushTimer *time.Timer
	diskMu     sync.Mutex
	wg         sync.WaitGroup
}

func newWebsiteIconManager(diskDir func() string, onUpdate func()) *websiteIconManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &websiteIconManager{
		entries:    make(map[websiteIconKey]*websiteIconEntry),
		ctx:        ctx,
		cancel:     cancel,
		diskDir:    diskDir,
		now:        time.Now,
		flushDelay: websiteIconFlushDelay,
		onUpdate:   onUpdate,
	}
}

// lookupOrSchedule returns the cached ImageSource if already decoded in memory.
// Otherwise it enqueues a background disk-check / network fetch (deduplicated
// per key and capped in concurrency) and returns nil so the caller keeps
// showing the monogram fallback until the icon arrives.
func (m *websiteIconManager) lookupOrSchedule(baseURL, host string, fetch func(ctx context.Context, host string) ([]byte, error)) ui.ImageSource {
	if m == nil || baseURL == "" || host == "" {
		return nil
	}
	key := websiteIconKey{baseURL: strings.TrimRight(baseURL, "/"), host: host}
	now := m.now()

	m.mu.Lock()
	defer m.mu.Unlock()

	if e, ok := m.entries[key]; ok {
		e.lastUsed = now
		if e.img != nil {
			return e.img
		}
		if e.inFlight {
			return nil
		}
		if !e.failedAt.IsZero() && now.Sub(e.failedAt) < websiteIconNegTTL {
			return nil
		}
		e.inFlight = true
		e.failedAt = time.Time{}
	} else {
		if fetch == nil && m.currentDiskDir() == "" {
			return nil
		}
		m.entries[key] = &websiteIconEntry{
			lastUsed: now,
			inFlight: true,
		}
	}

	if len(m.queue) >= websiteIconMaxQueued {
		// Drop the oldest queued request rather than growing unboundedly when
		// scrolling quickly through a huge vault.
		dropped := m.queue[0]
		m.queue = m.queue[1:]
		if de, ok := m.entries[dropped.key]; ok {
			de.inFlight = false
		}
	}
	m.queue = append(m.queue, websiteIconJob{
		key:   key,
		gen:   m.gen,
		fetch: fetch,
	})
	m.startWorkersLocked()
	return nil
}

func (m *websiteIconManager) startWorkersLocked() {
	for m.workers < websiteIconMaxWorkers && len(m.queue) > 0 {
		m.workers++
		m.wg.Add(1)
		go m.worker()
	}
}

func (m *websiteIconManager) worker() {
	defer m.wg.Done()
	for {
		m.mu.Lock()
		if len(m.queue) == 0 {
			m.workers--
			m.mu.Unlock()
			return
		}
		job := m.queue[0]
		m.queue = m.queue[1:]
		ctx := m.ctx
		m.mu.Unlock()

		m.runJob(ctx, job)
	}
}

func (m *websiteIconManager) runJob(ctx context.Context, job websiteIconJob) {
	if ctx.Err() != nil {
		return
	}

	diskData, diskFresh := m.readDiskCache(job.key)
	if len(diskData) > 0 && diskFresh {
		if img, err := decodeWebsiteIcon(diskData); err == nil {
			m.finishJob(job, img, true)
			return
		}
		m.removeDiskFile(job.key)
		diskData = nil
	}

	var fetched []byte
	var fetchErr error
	if job.fetch != nil {
		fetched, fetchErr = job.fetch(ctx, job.key.host)
	} else {
		fetchErr = bitwarden.ErrIconNotFound
	}
	if ctx.Err() != nil {
		return
	}

	if fetchErr == nil && len(fetched) > 0 {
		if img, err := decodeWebsiteIcon(fetched); err == nil {
			if m.isCurrentGen(job.gen) {
				m.writeDiskCache(job.key, fetched)
			}
			m.finishJob(job, img, true)
			return
		}
	}

	// If refreshing a stale disk entry failed offline or transiently, keep
	// using the stale cached icon until a future refresh succeeds.
	if len(diskData) > 0 && !errors.Is(fetchErr, bitwarden.ErrIconNotFound) {
		if img, err := decodeWebsiteIcon(diskData); err == nil {
			m.finishJob(job, img, true)
			return
		}
		m.removeDiskFile(job.key)
	}

	m.finishJob(job, nil, false)
}

func (m *websiteIconManager) isCurrentGen(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen == gen
}

func (m *websiteIconManager) finishJob(job websiteIconJob, img ui.ImageSource, ok bool) {
	now := m.now()
	notify := false

	m.mu.Lock()
	if m.gen != job.gen {
		m.mu.Unlock()
		return
	}
	e, exists := m.entries[job.key]
	if !exists {
		e = &websiteIconEntry{}
		m.entries[job.key] = e
	}
	e.inFlight = false
	e.lastUsed = now
	if ok && img != nil {
		e.img = img
		e.failedAt = time.Time{}
		notify = true
	} else {
		e.img = nil
		e.failedAt = now
	}
	m.evictMemoryLocked()
	if notify {
		m.scheduleFlushLocked()
	}
	m.mu.Unlock()
}

func (m *websiteIconManager) evictMemoryLocked() {
	if len(m.entries) <= websiteIconMemLimit {
		return
	}
	type pair struct {
		key      websiteIconKey
		lastUsed time.Time
		inFlight bool
	}
	all := make([]pair, 0, len(m.entries))
	for k, e := range m.entries {
		all = append(all, pair{key: k, lastUsed: e.lastUsed, inFlight: e.inFlight})
	}
	slices.SortFunc(all, func(a, b pair) int {
		if a.inFlight != b.inFlight {
			if !a.inFlight {
				return -1
			}
			return 1
		}
		return a.lastUsed.Compare(b.lastUsed)
	})
	excess := len(m.entries) - websiteIconMemLimit
	for i := range excess {
		if all[i].inFlight {
			break
		}
		delete(m.entries, all[i].key)
	}
}

func (m *websiteIconManager) scheduleFlushLocked() {
	if m.onUpdate == nil {
		return
	}
	if m.flushDelay <= 0 {
		onUpdate := m.onUpdate
		go onUpdate()
		return
	}
	if m.flushTimer != nil {
		return
	}
	onUpdate := m.onUpdate
	m.flushTimer = time.AfterFunc(m.flushDelay, func() {
		m.mu.Lock()
		m.flushTimer = nil
		m.mu.Unlock()
		onUpdate()
	})
}

// resetMemory cancels in-flight downloads and drops all in-memory decoded
// icons while leaving the hashed local disk cache intact (used on lock).
func (m *websiteIconManager) resetMemory() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.gen++
	if m.cancel != nil {
		m.cancel()
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	if m.flushTimer != nil {
		m.flushTimer.Stop()
		m.flushTimer = nil
	}
	m.queue = nil
	m.entries = make(map[websiteIconKey]*websiteIconEntry)
	m.mu.Unlock()
}

// clearAll cancels in-flight downloads and removes both the in-memory cache
// and all cached icon files from disk (used when disabling website icons,
// clearing the offline cache, or signing out all accounts).
func (m *websiteIconManager) clearAll() {
	if m == nil {
		return
	}
	m.resetMemory()
	dir := m.currentDiskDir()
	if dir == "" {
		return
	}
	m.diskMu.Lock()
	defer m.diskMu.Unlock()
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("clearing website icon cache: %v", err)
	}
}

// waitIdle waits for all currently running background icon workers to finish.
func (m *websiteIconManager) waitIdle() {
	if m == nil {
		return
	}
	m.wg.Wait()
}

func (m *websiteIconManager) currentDiskDir() string {
	if m == nil || m.diskDir == nil {
		return ""
	}
	return m.diskDir()
}

func websiteIconDiskName(key websiteIconKey) string {
	sum := sha256.Sum256([]byte(key.baseURL + "\x00" + key.host))
	return hex.EncodeToString(sum[:]) + ".icon"
}

func (m *websiteIconManager) readDiskCache(key websiteIconKey) (data []byte, fresh bool) {
	dir := m.currentDiskDir()
	if dir == "" {
		return nil, false
	}
	path := filepath.Join(dir, websiteIconDiskName(key))
	m.diskMu.Lock()
	defer m.diskMu.Unlock()
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > websiteIconMaxDiskFile {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	return raw, m.now().Sub(info.ModTime()) < websiteIconDiskTTL
}

func (m *websiteIconManager) writeDiskCache(key websiteIconKey, data []byte) {
	dir := m.currentDiskDir()
	if dir == "" || len(data) == 0 || len(data) > websiteIconMaxDiskFile {
		return
	}
	path := filepath.Join(dir, websiteIconDiskName(key))
	m.diskMu.Lock()
	defer m.diskMu.Unlock()
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		log.Printf("writing website icon cache: %v", err)
		return
	}
	m.pruneDiskCacheLocked(dir)
}

func (m *websiteIconManager) removeDiskFile(key websiteIconKey) {
	dir := m.currentDiskDir()
	if dir == "" {
		return
	}
	path := filepath.Join(dir, websiteIconDiskName(key))
	m.diskMu.Lock()
	defer m.diskMu.Unlock()
	_ = os.Remove(path)
}

func (m *websiteIconManager) pruneDiskCacheLocked(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type diskFile struct {
		path    string
		modTime time.Time
		size    int64
	}
	files := make([]diskFile, 0, len(entries))
	var totalBytes int64
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".icon") {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		files = append(files, diskFile{
			path:    filepath.Join(dir, ent.Name()),
			modTime: info.ModTime(),
			size:    info.Size(),
		})
		totalBytes += info.Size()
	}
	if len(files) <= websiteIconDiskLimit && totalBytes <= websiteIconDiskBytes {
		return
	}
	slices.SortFunc(files, func(a, b diskFile) int {
		return a.modTime.Compare(b.modTime)
	})
	remaining := len(files)
	for _, f := range files {
		if remaining <= websiteIconDiskLimit && totalBytes <= websiteIconDiskBytes {
			break
		}
		if err := os.Remove(f.path); err == nil || errors.Is(err, os.ErrNotExist) {
			remaining--
			totalBytes -= f.size
		}
	}
}

// websiteIconSourceFor returns the decoded website icon for c when the user
// enabled Website Icons, or nil to fall back to the monogram tile. It reads
// reactive signals so views refresh automatically when icons arrive or when
// the preference is toggled.
func (a *app) websiteIconSourceFor(c vault.Cipher) ui.ImageSource {
	if c.Type != vault.TypeLogin || a.prefShowWebsiteIcons == nil || !a.prefShowWebsiteIcons.Get() {
		return nil
	}
	if a.websiteIconsRev != nil {
		a.websiteIconsRev.Get()
	}
	return a.lookupWebsiteIcon(c)
}

// lookupWebsiteIcon resolves c's website icon from cache or queues a background
// fetch without reading reactive UI signals.
func (a *app) lookupWebsiteIcon(c vault.Cipher) ui.ImageSource {
	if c.Type != vault.TypeLogin || !a.prefs.ShowWebsiteIcons || a.websiteIcons == nil {
		return nil
	}
	host := websiteIconHost(c)
	if host == "" {
		return nil
	}
	baseURL, fetchFn := a.websiteIconFetcherFor(c.ID)
	if baseURL == "" {
		return nil
	}
	return a.websiteIcons.lookupOrSchedule(baseURL, host, fetchFn)
}

func (a *app) websiteIconFetcherFor(cipherID string) (baseURL string, fetch func(ctx context.Context, host string) ([]byte, error)) {
	if a.iconFetchFn != nil {
		return "mock://icons", a.iconFetchFn
	}
	var sess *bitwarden.Session
	if sl := a.slotForCipher(cipherID); sl != nil && !sl.Locked.Peek() {
		sess = sl.Session
	}
	if sess == nil && a.session != nil && !a.locked.Peek() {
		sess = a.session
	}
	if sess == nil {
		return "", nil
	}
	base := sess.IconsBaseURL()
	if base == "" {
		return "", nil
	}
	return base, sess.FetchIcon
}

func (a *app) bumpWebsiteIconsRev() {
	if a.websiteIconsRev != nil {
		a.websiteIconsRev.Set(a.websiteIconsRev.Peek() + 1)
	}
}

func (a *app) resetWebsiteIconsMemory() {
	if a.websiteIcons != nil {
		a.websiteIcons.resetMemory()
	}
	a.bumpWebsiteIconsRev()
}

func (a *app) clearWebsiteIconsAll() {
	if a.websiteIcons != nil {
		a.websiteIcons.clearAll()
	}
	a.bumpWebsiteIconsRev()
}
