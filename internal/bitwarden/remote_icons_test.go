package bitwarden

import (
	"context"
	"errors"
	"testing"
)

func TestRemoteWebsiteIconsEndpoint(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	sess, _ := e2eAccount(t, server)
	base := sess.IconsBaseURL()
	if base == "" {
		t.Fatal("IconsBaseURL is empty")
	}
	t.Logf("icons base URL: %s", base)

	// A reserved non-existent domain returns Vaultwarden's built-in fallback
	// globe (or 404), which FetchIcon must report as ErrIconNotFound so the
	// client falls back to its monogram tile.
	data, err := sess.FetchIcon(ctx, "nonexistent.invalid")
	if !errors.Is(err, ErrIconNotFound) {
		t.Fatalf("FetchIcon(nonexistent.invalid) = (len=%d, err=%v), want ErrIconNotFound", len(data), err)
	}
	t.Logf("FetchIcon(nonexistent.invalid) correctly recognized fallback/not-found")
}
