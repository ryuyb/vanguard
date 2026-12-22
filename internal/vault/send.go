package vault

import (
	"slices"
	"strings"
	"time"
)

// SendType is the kind of payload a Bitwarden Send shares.
//
// See https://github.com/bitwarden/server/blob/main/src/Core/Tools/Enums/SendType.cs
type SendType int

const (
	SendTypeText SendType = 0
	SendTypeFile SendType = 1
)

// SendTypeFilter narrows Sends by type in the list toolbar.
type SendTypeFilter int

const (
	SendFilterAll  SendTypeFilter = -1
	SendFilterText SendTypeFilter = SendTypeFilter(SendTypeText)
	SendFilterFile SendTypeFilter = SendTypeFilter(SendTypeFile)
)

// SendStatus narrows Sends by availability in the list filter strip.
type SendStatus string

const (
	SendStatusAll      SendStatus = "all"
	SendStatusActive   SendStatus = "active"
	SendStatusInactive SendStatus = "inactive"
)

// SendSortBy controls how Vault.MatchingSends orders Sends.
type SendSortBy string

const (
	SendSortDefault     SendSortBy = "default" // active first, then soonest deletion / name
	SendSortNameAsc     SendSortBy = "name_asc"
	SendSortNameDesc    SendSortBy = "name_desc"
	SendSortExpiresAsc  SendSortBy = "expires_asc"
	SendSortUpdatedDesc SendSortBy = "updated_desc"
)

// SendText is the payload of a text Send.
type SendText struct {
	Text   string
	Hidden bool
}

// SendFile is the metadata of a file Send. The encrypted file bytes are stored
// separately on the server and downloaded on demand.
type SendFile struct {
	ID       string
	FileName string
	Size     int64
	SizeName string
}

// Send is one Bitwarden Send: an end-to-end encrypted, expiring share link for
// text or a single file.
type Send struct {
	ID       string
	AccessID string
	Type     SendType
	Name     string
	Notes    string

	// Key is the decrypted 16-byte raw secret key for this Send, and URLKey is
	// its unpadded URL-safe base64 representation used in the share link.
	Key    []byte
	URLKey string

	MaxAccessCount *int
	AccessCount    int

	RevisionDate   time.Time
	ExpirationDate *time.Time
	DeletionDate   time.Time

	HasPassword bool
	Disabled    bool
	HideEmail   bool

	Text *SendText
	File *SendFile
}

// IsExpiredAt reports whether s can no longer be accessed at now because it
// passed its expiration/deletion date or reached its maximum access count.
func (s Send) IsExpiredAt(now time.Time) bool {
	if s.ExpirationDate != nil && !s.ExpirationDate.IsZero() && !now.Before(*s.ExpirationDate) {
		return true
	}
	if !s.DeletionDate.IsZero() && !now.Before(s.DeletionDate) {
		return true
	}
	if s.MaxAccessCount != nil && *s.MaxAccessCount > 0 && s.AccessCount >= *s.MaxAccessCount {
		return true
	}
	return false
}

// IsExpired reports whether s is expired right now.
func (s Send) IsExpired() bool { return s.IsExpiredAt(time.Now()) }

// IsActiveAt reports whether s is live and accessible at now.
func (s Send) IsActiveAt(now time.Time) bool {
	return !s.Disabled && !s.IsExpiredAt(now)
}

// IsActive reports whether s is live and accessible right now.
func (s Send) IsActive() bool { return s.IsActiveAt(time.Now()) }

// EffectiveExpiry returns the earlier of ExpirationDate and DeletionDate.
func (s Send) EffectiveExpiry() time.Time {
	if s.ExpirationDate != nil && !s.ExpirationDate.IsZero() {
		if s.DeletionDate.IsZero() || s.ExpirationDate.Before(s.DeletionDate) {
			return *s.ExpirationDate
		}
	}
	return s.DeletionDate
}

// ShareURL returns the shareable Bitwarden web vault link for s, or empty if
// either the base URL, AccessID, or URLKey is missing.
func (s Send) ShareURL(webVaultBase string) string {
	base := strings.TrimRight(strings.TrimSpace(webVaultBase), "/")
	if base == "" || s.AccessID == "" || s.URLKey == "" {
		return ""
	}
	return base + "/#/send/" + s.AccessID + "/" + s.URLKey
}

// Holds reports whether the lowercased query appears in s's non-secret metadata
// (name, private notes, filename, or access ID).
func (s Send) Holds(q string) bool {
	if strings.Contains(strings.ToLower(s.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(s.Notes), q) {
		return true
	}
	if s.File != nil && strings.Contains(strings.ToLower(s.File.FileName), q) {
		return true
	}
	if strings.Contains(strings.ToLower(s.AccessID), q) {
		return true
	}
	return false
}

// SendFilter narrows and orders Sends shown in the list pane.
type SendFilter struct {
	Type   SendTypeFilter // SendFilterAll, SendFilterText, or SendFilterFile
	Status SendStatus     // SendStatusAll, SendStatusActive, or SendStatusInactive
	Query  string
	Sort   SendSortBy
	Now    time.Time // zero defaults to time.Now()
}

func (f SendFilter) keeps(s Send, now time.Time, q string) bool {
	if f.Type >= 0 && SendType(f.Type) != s.Type {
		return false
	}
	switch f.Status {
	case SendStatusActive:
		if !s.IsActiveAt(now) {
			return false
		}
	case SendStatusInactive:
		if s.IsActiveAt(now) {
			return false
		}
	}
	if q != "" && !s.Holds(q) {
		return false
	}
	return true
}

// MatchingSends returns the Sends matching f, ordered per f.Sort.
func (v Vault) MatchingSends(f SendFilter) []Send {
	now := f.Now
	if now.IsZero() {
		now = time.Now()
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	type match struct {
		s      Send
		name   string
		active bool
	}
	var out []match
	for _, s := range v.Sends {
		if !f.keeps(s, now, q) {
			continue
		}
		out = append(out, match{s: s, name: strings.ToLower(s.Name), active: s.IsActiveAt(now)})
	}
	slices.SortStableFunc(out, func(a, b match) int {
		switch f.Sort {
		case SendSortNameAsc:
			return strings.Compare(a.name, b.name)
		case SendSortNameDesc:
			return strings.Compare(b.name, a.name)
		case SendSortExpiresAsc:
			ea, eb := a.s.EffectiveExpiry(), b.s.EffectiveExpiry()
			if !ea.Equal(eb) {
				if ea.IsZero() {
					return 1
				}
				if eb.IsZero() {
					return -1
				}
				if ea.Before(eb) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		case SendSortUpdatedDesc:
			if !a.s.RevisionDate.Equal(b.s.RevisionDate) {
				if a.s.RevisionDate.After(b.s.RevisionDate) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		default:
			if a.active != b.active {
				if a.active {
					return -1
				}
				return 1
			}
			if !a.s.RevisionDate.Equal(b.s.RevisionDate) {
				if a.s.RevisionDate.After(b.s.RevisionDate) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		}
	})
	res := make([]Send, len(out))
	for i, m := range out {
		res[i] = m.s
	}
	return res
}

// CountSends returns how many Sends match f (ignoring f.Query).
func (v Vault) CountSends(f SendFilter) int {
	now := f.Now
	if now.IsZero() {
		now = time.Now()
	}
	n := 0
	for _, s := range v.Sends {
		if f.keeps(s, now, "") {
			n++
		}
	}
	return n
}

// SendByID returns the Send with the given ID, or the zero Send.
func (v Vault) SendByID(id string) Send {
	for _, s := range v.Sends {
		if s.ID == id {
			return s
		}
	}
	return Send{}
}

// SearchSends returns all Sends whose metadata matches query, sorted by name.
func (v Vault) SearchSends(query string) []Send {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []Send
	for _, s := range v.Sends {
		if s.Holds(q) {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b Send) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func (v Vault) withSends(sends []Send) Vault {
	v.Sends = sends
	return v
}

// UpsertSend stores a Send returned by the server, replacing any existing entry
// with the same ID or appending it.
func (v Vault) UpsertSend(s Send) Vault {
	sends := append([]Send(nil), v.Sends...)
	for i := range sends {
		if sends[i].ID == s.ID {
			sends[i] = s
			return v.withSends(sends)
		}
	}
	sends = append(sends, s)
	return v.withSends(sends)
}

// RemoveSend removes the Send with id from v.
func (v Vault) RemoveSend(id string) Vault {
	sends := slices.DeleteFunc(slices.Clone(v.Sends), func(s Send) bool { return s.ID == id })
	return v.withSends(sends)
}

// AddSend adds a new Send locally (offline/seeded mode), populating RevisionDate.
func (v Vault) AddSend(s Send) (Vault, Send) {
	if s.RevisionDate.IsZero() {
		s.RevisionDate = time.Now().UTC()
	}
	return v.withSends(append(slices.Clone(v.Sends), s)), s
}

// PutSend replaces an existing Send locally (offline/seeded mode).
func (v Vault) PutSend(s Send) Vault {
	sends := slices.Clone(v.Sends)
	for i := range sends {
		if sends[i].ID == s.ID {
			s.RevisionDate = time.Now().UTC()
			sends[i] = s
			return v.withSends(sends)
		}
	}
	return v
}
