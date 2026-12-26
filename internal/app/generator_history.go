package app

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/locales"
)

// generatorHistoryModalRequest asks the secondary history dialog to fill a
// password field through Use and close.
type generatorHistoryModalRequest struct {
	Use func(entry generatorHistoryEntry)
}

// generatorHistoryEntry is one recent generation kept in the encrypted
// per-account history. Value is only ever stored inside the sealed payload.
type generatorHistoryEntry struct {
	ID        string                 `json:"id"`
	Value     string                 `json:"value"`
	Algorithm string                 `json:"algorithm"`
	Bits      float64                `json:"bits"`
	Config    crypto.GeneratorConfig `json:"config"`
	CreatedAt time.Time              `json:"createdAt"`
}

type generatorHistoryPayload struct {
	Entries []generatorHistoryEntry `json:"entries"`
}

// generatorHistoryIdentity binds a history file to the active account's
// filesystem location and encryption AAD.
type generatorHistoryIdentity struct {
	accountID  string
	legacyRoot bool
	userID     string
	server     string
	sl         *accountSlot
}

func (a *app) generatorHistoryIdentity() (generatorHistoryIdentity, bool) {
	if sl := a.activeSlot(); sl != nil {
		server := sl.Account.Server
		userID := ""
		if sl.Session != nil {
			server = sl.Session.Server()
			userID = sl.Session.UserID
		}
		if server == "" {
			server = a.server
		}
		return generatorHistoryIdentity{
			accountID:  sl.ID,
			legacyRoot: sl.LegacyRoot,
			userID:     userID,
			server:     server,
			sl:         sl,
		}, true
	}
	if a.session != nil {
		s := a.session
		return generatorHistoryIdentity{
			accountID:  makeAccountID(s.Server(), s.UserID, s.Email),
			legacyRoot: true,
			userID:     s.UserID,
			server:     s.Server(),
		}, true
	}
	if a.account.Email != "" || a.account.Server != "" {
		server := a.account.Server
		if server == "" {
			server = a.server
		}
		return generatorHistoryIdentity{
			accountID:  makeAccountID(server, "", a.account.Email),
			legacyRoot: true,
			server:     server,
		}, true
	}
	return generatorHistoryIdentity{}, false
}

// generatorHistoryUserKey returns a copy of the unlocked account's 64-byte
// user key, or false when the account is locked or has no real session key
// (the local seeded test vault). The caller clears the slice.
func (a *app) generatorHistoryUserKey(id generatorHistoryIdentity) ([]byte, bool) {
	var sess = a.session
	if id.sl != nil {
		sess = id.sl.Session
	}
	if sess == nil {
		return nil, false
	}
	key, err := sess.ExportUserKey()
	if err != nil {
		clear(key)
		return nil, false
	}
	if parsed, perr := crypto.ValidateEncodedUserKey(key); perr != nil {
		clear(key)
		return nil, false
	} else {
		parsed.Clear()
	}
	return key, true
}

func (a *app) bumpGeneratorHistoryRev() {
	if a.generatorHistoryRev != nil {
		a.generatorHistoryRev.Set(a.generatorHistoryRev.Peek() + 1)
	}
}

// generatorHistorySnapshot returns a copy of the recent entries, tracking
// the revision signal so views redraw when history changes.
func (a *app) generatorHistorySnapshot() []generatorHistoryEntry {
	if a.generatorHistoryRev != nil {
		a.generatorHistoryRev.Get()
	}
	out := make([]generatorHistoryEntry, len(a.generatorHistory))
	copy(out, a.generatorHistory)
	return out
}

func (a *app) generatorHistoryCount() int {
	if a.generatorHistoryRev != nil {
		a.generatorHistoryRev.Get()
	}
	return len(a.generatorHistory)
}

// reloadGeneratorHistory clears the in-memory history and loads and decrypts
// the active account's file (if the account is unlocked and has a key).
func (a *app) reloadGeneratorHistory() {
	a.clearGeneratorHistoryEntries()
	a.loadGeneratorHistory()
}

func (a *app) clearGeneratorHistoryEntries() {
	a.generatorHistory = nil
	a.generatorHistoryReadOnly = false
	a.generatorRevealed.Clear()
	a.bumpGeneratorHistoryRev()
}

// clearGeneratorHistoryOnLock clears plaintext history and closes open
// generator UI while preserving the encrypted file.
func (a *app) clearGeneratorHistoryOnLock() {
	a.clearGeneratorHistoryEntries()
	if a.generatorHistoryOpen != nil {
		a.generatorHistoryOpen.Set(false)
	}
	if a.generatorHistoryModal != nil {
		a.generatorHistoryModal.Set(nil)
	}
	if a.generatorOpen != nil {
		a.generatorOpen.Set(false)
	}
	if a.generatorMain != nil {
		a.generatorMain.clearCurrent()
	}
}

func (a *app) loadGeneratorHistory() {
	id, ok := a.generatorHistoryIdentity()
	if !ok || a.store == nil {
		return
	}
	key, ok := a.generatorHistoryUserKey(id)
	if !ok {
		return
	}
	defer clear(key)
	raw, err := a.store.readGeneratorHistoryFor(id.accountID, id.legacyRoot)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("generator history unavailable for %s", id.accountID)
		}
		return
	}
	var env crypto.GeneratorHistoryEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		clear(raw)
		return
	}
	clear(raw)
	if env.Version > crypto.GeneratorHistoryVersion {
		// Written by a newer version: show no history and do not overwrite.
		a.generatorHistoryReadOnly = true
		a.bumpGeneratorHistoryRev()
		return
	}
	plain, err := crypto.OpenGeneratorHistory(key, env, id.accountID, id.userID, id.server)
	if err != nil {
		return
	}
	defer clear(plain)
	var payload generatorHistoryPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return
	}
	entries := sanitizeGeneratorHistory(payload.Entries)
	a.generatorHistory = entries
	a.bumpGeneratorHistoryRev()
}

func sanitizeGeneratorHistory(entries []generatorHistoryEntry) []generatorHistoryEntry {
	out := make([]generatorHistoryEntry, 0, min(len(entries), crypto.GeneratorHistoryMaxEntries))
	for _, e := range entries {
		if len(out) >= crypto.GeneratorHistoryMaxEntries {
			break
		}
		if e.ID == "" || e.Value == "" || len(e.Value) > 256 {
			continue
		}
		if e.Algorithm != crypto.GeneratorAlgorithmRandom && e.Algorithm != crypto.GeneratorAlgorithmPassphrase {
			continue
		}
		out = append(out, e)
	}
	return out
}

// persistGeneratorHistory writes the full current history as one sealed
// snapshot. An empty history removes the file. Failures never downgrade to a
// plaintext write; the in-memory history stays usable.
func (a *app) persistGeneratorHistory() {
	id, ok := a.generatorHistoryIdentity()
	if !ok || a.store == nil || a.generatorHistoryReadOnly {
		return
	}
	if len(a.generatorHistory) == 0 {
		if err := a.store.removeGeneratorHistoryFor(id.accountID, id.legacyRoot); err != nil {
			log.Printf("removing generator history failed")
		}
		return
	}
	key, ok := a.generatorHistoryUserKey(id)
	if !ok {
		return
	}
	defer clear(key)
	payload := generatorHistoryPayload{Entries: a.generatorHistory}
	plain, err := json.Marshal(payload)
	if err != nil {
		log.Printf("encoding generator history failed")
		return
	}
	defer clear(plain)
	env, err := crypto.SealGeneratorHistory(key, id.accountID, id.userID, id.server, plain, time.Now().UTC())
	if err != nil {
		log.Printf("sealing generator history failed")
		a.toast(locales.GeneratorHistorySaveFailedTitle(), locales.GeneratorHistorySaveFailedBody(), "error")
		return
	}
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		log.Printf("encoding generator history envelope failed")
		return
	}
	if err := a.store.writeGeneratorHistoryFor(id.accountID, id.legacyRoot, data); err != nil {
		log.Printf("writing generator history failed")
		a.toast(locales.GeneratorHistorySaveFailedTitle(), locales.GeneratorHistorySaveFailedBody(), "error")
		return
	}
}

// generatorHistoryInsert records a generation and returns its entry ID. When
// replaceID names an existing entry (a draft replaced by adjusting options),
// that entry is updated in place and moved to the front; otherwise a new
// entry is added at the front and the list is capped at 20 (FIFO).
func (a *app) generatorHistoryInsert(res crypto.GeneratedPassword, replaceID string) string {
	entry := generatorHistoryEntry{
		ID:        crypto.RandomID(),
		Value:     res.Value,
		Algorithm: res.Algorithm,
		Bits:      res.Bits,
		Config:    res.Config,
		CreatedAt: time.Now().UTC(),
	}
	if replaceID != "" {
		for i := range a.generatorHistory {
			if a.generatorHistory[i].ID == replaceID {
				entry.ID = replaceID
				rest := make([]generatorHistoryEntry, 0, len(a.generatorHistory))
				rest = append(rest, entry)
				rest = append(rest, a.generatorHistory[:i]...)
				rest = append(rest, a.generatorHistory[i+1:]...)
				if len(rest) > crypto.GeneratorHistoryMaxEntries {
					clear(rest[crypto.GeneratorHistoryMaxEntries:])
					rest = rest[:crypto.GeneratorHistoryMaxEntries]
				}
				a.generatorHistory = rest
				a.bumpGeneratorHistoryRev()
				a.persistGeneratorHistory()
				return entry.ID
			}
		}
	}
	next := make([]generatorHistoryEntry, 0, len(a.generatorHistory)+1)
	next = append(next, entry)
	next = append(next, a.generatorHistory...)
	if len(next) > crypto.GeneratorHistoryMaxEntries {
		clear(next[crypto.GeneratorHistoryMaxEntries:])
		next = next[:crypto.GeneratorHistoryMaxEntries]
	}
	a.generatorHistory = next
	a.bumpGeneratorHistoryRev()
	a.persistGeneratorHistory()
	return entry.ID
}

// generatorHistoryDelete removes one entry and rewrites the encrypted file.
func (a *app) generatorHistoryDelete(id string) {
	if id == "" {
		return
	}
	idx := -1
	for i := range a.generatorHistory {
		if a.generatorHistory[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	a.generatorRevealed.Delete(id)
	next := make([]generatorHistoryEntry, 0, len(a.generatorHistory)-1)
	next = append(next, a.generatorHistory[:idx]...)
	next = append(next, a.generatorHistory[idx+1:]...)
	a.generatorHistory = next
	a.bumpGeneratorHistoryRev()
	a.persistGeneratorHistory()
}

// generatorHistoryClear clears memory and deletes the encrypted file.
func (a *app) generatorHistoryClear() {
	a.generatorHistory = nil
	a.generatorHistoryReadOnly = false
	a.generatorRevealed.Clear()
	a.bumpGeneratorHistoryRev()
	id, ok := a.generatorHistoryIdentity()
	if ok && a.store != nil {
		if err := a.store.removeGeneratorHistoryFor(id.accountID, id.legacyRoot); err != nil {
			log.Printf("removing generator history failed")
		}
	}
}

// toggleGeneratorEntryReveal flips whether one history row shows its secret.
func (a *app) toggleGeneratorEntryReveal(id string) {
	if a.generatorRevealed.Has(id) {
		a.generatorRevealed.Delete(id)
	} else {
		a.generatorRevealed.Add(id)
	}
}

func (a *app) openGeneratorHistoryModal(use func(entry generatorHistoryEntry)) {
	a.generatorRevealed.Clear()
	a.generatorHistoryModal.Set(&generatorHistoryModalRequest{Use: use})
}

func (a *app) closeGeneratorHistoryModal() {
	a.generatorRevealed.Clear()
	a.generatorHistoryModal.Set(nil)
}

// generatorSummary describes an entry using the same wording as the
// generator options.
func generatorSummary(res crypto.GeneratedPassword) string {
	cfg := res.Config
	if res.Algorithm == crypto.GeneratorAlgorithmPassphrase {
		return locales.GeneratorSummaryPassphrase(cfg.Words)
	}
	classes := 0
	for _, on := range []bool{cfg.Lower, cfg.Upper, cfg.Digits, cfg.Symbols} {
		if on {
			classes++
		}
	}
	return locales.GeneratorSummaryRandom(cfg.Length, classes)
}

func generatorEntrySummary(e generatorHistoryEntry) string {
	cfg := e.Config
	if e.Algorithm == crypto.GeneratorAlgorithmPassphrase {
		return locales.GeneratorSummaryPassphrase(cfg.Words)
	}
	classes := 0
	for _, on := range []bool{cfg.Lower, cfg.Upper, cfg.Digits, cfg.Symbols} {
		if on {
			classes++
		}
	}
	return locales.GeneratorSummaryRandom(cfg.Length, classes)
}

// generatorStrengthLabel is the word beside a generator strength meter.
func generatorStrengthLabel(bits float64) string {
	return passwordScoreLabel(crypto.GeneratorStrengthScore(bits))
}

// generatorEntryTime is a short human-readable timestamp for history rows.
func generatorEntryTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return strings.TrimSpace(stamp(t) + " " + clock(t))
}
