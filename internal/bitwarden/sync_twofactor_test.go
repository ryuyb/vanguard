package bitwarden

import (
	"encoding/json"
	"testing"
	"time"
)

func sameBoolPtr(got, want *bool) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return *got == *want
}

// The sync profile's twoFactorEnabled is a pointer so a missing field stays
// unknown and is never mistaken for false.
func TestDecodeSyncTwoFactorEnabled(t *testing.T) {
	cases := []struct {
		name string
		body string
		want *bool
	}{
		{"enabled", `{"profile":{"id":"u","twoFactorEnabled":true}}`, new(true)},
		{"disabled", `{"profile":{"id":"u","twoFactorEnabled":false}}`, new(false)},
		{"missing", `{"profile":{"id":"u"}}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var resp syncResponse
			if err := json.Unmarshal([]byte(tc.body), &resp); err != nil {
				t.Fatal(err)
			}
			s := encSession(t, "u")
			v, err := decodeSync(&resp, s)
			if err != nil {
				t.Fatalf("decodeSync: %v", err)
			}
			if !sameBoolPtr(v.Security.TwoFactorEnabled, tc.want) {
				t.Fatalf("TwoFactorEnabled = %v, want %v", v.Security.TwoFactorEnabled, tc.want)
			}
			if v.Security.SyncedAt.IsZero() {
				t.Fatal("decodeSync left SyncedAt zero")
			}
		})
	}
}

// The offline snapshot keeps the flag's three states (absent, false, true)
// across JSON encoding and does not share its pointer with callers.
func TestSnapshotTwoFactorRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		in   *bool
	}{
		{"absent", nil},
		{"disabled", new(false)},
		{"enabled", new(true)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := encSession(t, "u")
			s.setSnapshot(VaultSnapshot{
				Version: 2, UserID: "u", SyncedAt: ts,
				TwoFactorEnabled: tc.in,
			})

			snap := s.Snapshot()
			if !sameBoolPtr(snap.TwoFactorEnabled, tc.in) {
				t.Fatalf("snapshot flag = %v, want %v", snap.TwoFactorEnabled, tc.in)
			}
			if snap.TwoFactorEnabled != nil {
				original := *snap.TwoFactorEnabled
				*snap.TwoFactorEnabled = !original
				if again := s.Snapshot(); !sameBoolPtr(again.TwoFactorEnabled, tc.in) {
					t.Fatalf("mutating a snapshot copy changed the stored flag: %v", again.TwoFactorEnabled)
				}
			}

			data, err := json.Marshal(s.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			var back VaultSnapshot
			if err := json.Unmarshal(data, &back); err != nil {
				t.Fatal(err)
			}
			if !sameBoolPtr(back.TwoFactorEnabled, tc.in) {
				t.Fatalf("JSON round trip flag = %v, want %v", back.TwoFactorEnabled, tc.in)
			}
			v, err := s.DecodeSnapshot(back)
			if err != nil {
				t.Fatalf("DecodeSnapshot: %v", err)
			}
			if !sameBoolPtr(v.Security.TwoFactorEnabled, tc.in) {
				t.Fatalf("decoded flag = %v, want %v", v.Security.TwoFactorEnabled, tc.in)
			}
			if !v.Security.SyncedAt.Equal(ts) {
				t.Fatalf("decoded SyncedAt = %v, want %v", v.Security.SyncedAt, ts)
			}
		})
	}
}
