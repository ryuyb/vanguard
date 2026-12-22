package vault

import (
	"testing"
	"time"
)

func TestSendLifecycleAndFilters(t *testing.T) {
	now := time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC)
	max5 := 5
	max3 := 3
	expPast := now.Add(-1 * time.Hour)
	expFuture := now.Add(18 * time.Hour)

	v := Vault{
		Sends: []Send{
			{
				ID: "s1", AccessID: "acc1", URLKey: "urlkey1", Type: SendTypeText,
				Name: "Staging DB", AccessCount: 2, MaxAccessCount: &max5,
				ExpirationDate: &expFuture, DeletionDate: now.Add(7 * 24 * time.Hour),
				RevisionDate: now.Add(-10 * time.Minute),
				Text:         &SendText{Text: "secret", Hidden: true},
			},
			{
				ID: "s2", AccessID: "acc2", URLKey: "urlkey2", Type: SendTypeFile,
				Name: "Audit.pdf", AccessCount: 1,
				DeletionDate: now.Add(6 * 24 * time.Hour),
				RevisionDate: now.Add(-2 * time.Hour),
				File:         &SendFile{ID: "f1", FileName: "Audit.pdf", Size: 1024, SizeName: "1 KB"},
			},
			{
				ID: "s3", AccessID: "acc3", URLKey: "urlkey3", Type: SendTypeText,
				Name: "Guest WiFi", Disabled: true,
				DeletionDate: now.Add(10 * 24 * time.Hour),
				RevisionDate: now.Add(-3 * time.Hour),
			},
			{
				ID: "s4", AccessID: "acc4", URLKey: "urlkey4", Type: SendTypeText,
				Name: "Token", AccessCount: 3, MaxAccessCount: &max3,
				DeletionDate: now.Add(2 * 24 * time.Hour),
				RevisionDate: now.Add(-4 * time.Hour),
			},
			{
				ID: "s5", AccessID: "acc5", URLKey: "urlkey5", Type: SendTypeText,
				Name: "Old Link", ExpirationDate: &expPast,
				DeletionDate: now.Add(2 * 24 * time.Hour),
				RevisionDate: now.Add(-5 * time.Hour),
			},
		},
	}

	if got := v.SendByID("s1").ShareURL("https://vault.example.com/"); got != "https://vault.example.com/#/send/acc1/urlkey1" {
		t.Fatalf("ShareURL = %q", got)
	}
	if !v.SendByID("s1").IsActiveAt(now) {
		t.Fatal("s1 should be active")
	}
	if v.SendByID("s3").IsActiveAt(now) {
		t.Fatal("s3 is disabled, should not be active")
	}
	if !v.SendByID("s4").IsExpiredAt(now) {
		t.Fatal("s4 reached max access count, should be expired")
	}
	if !v.SendByID("s5").IsExpiredAt(now) {
		t.Fatal("s5 passed expiration date, should be expired")
	}

	if got := v.CountSends(SendFilter{Type: SendFilterAll, Status: SendStatusActive, Now: now}); got != 2 {
		t.Fatalf("active count = %d, want 2", got)
	}
	if got := v.CountSends(SendFilter{Type: SendFilterAll, Status: SendStatusInactive, Now: now}); got != 3 {
		t.Fatalf("inactive count = %d, want 3", got)
	}
	if got := v.CountSends(SendFilter{Type: SendFilterFile, Status: SendStatusAll, Now: now}); got != 1 {
		t.Fatalf("file count = %d, want 1", got)
	}

	// Default sort places active sends before inactive sends.
	all := v.MatchingSends(SendFilter{Type: SendFilterAll, Status: SendStatusAll, Now: now})
	if len(all) != 5 || all[0].ID != "s1" || all[1].ID != "s2" {
		t.Fatalf("unexpected default order: %v", []string{all[0].ID, all[1].ID})
	}

	// Search never matches hidden text body ("secret"), only metadata.
	if res := v.SearchSends("secret"); len(res) != 0 {
		t.Fatalf("SearchSends matched secret body: %+v", res)
	}
	if res := v.SearchSends("audit"); len(res) != 1 || res[0].ID != "s2" {
		t.Fatalf("SearchSends(audit) = %+v", res)
	}
}
