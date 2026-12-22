package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestSendKeyLifecycle(t *testing.T) {
	key, err := NewSendKey()
	if err != nil {
		t.Fatalf("NewSendKey: %v", err)
	}
	if len(key) != SendKeyLength {
		t.Fatalf("len(key) = %d, want %d", len(key), SendKeyLength)
	}

	urlKey := EncodeSendURLKey(key)
	decoded, err := DecodeSendURLKey(urlKey)
	if err != nil {
		t.Fatalf("DecodeSendURLKey: %v", err)
	}
	if !bytes.Equal(decoded, key) {
		t.Fatalf("decoded key mismatch")
	}

	enc, mac, err := StretchSendKey(key)
	if err != nil {
		t.Fatalf("StretchSendKey: %v", err)
	}
	if len(enc) != 32 || len(mac) != 32 {
		t.Fatalf("stretched lens = %d,%d", len(enc), len(mac))
	}
	if bytes.Equal(enc, mac) {
		t.Fatalf("enc and mac keys should differ")
	}

	// Encrypt and decrypt text and file payloads with stretched Send keys.
	ct, err := EncryptString("hello send", enc, mac)
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	plain, err := DecryptString(ct, enc, mac)
	if err != nil || plain != "hello send" {
		t.Fatalf("DecryptString = %q, %v", plain, err)
	}

	fblob, err := EncryptFileBytes([]byte("file payload"), enc, mac)
	if err != nil {
		t.Fatalf("EncryptFileBytes: %v", err)
	}
	fplain, err := DecryptFileBytes(fblob, enc, mac)
	if err != nil || string(fplain) != "file payload" {
		t.Fatalf("DecryptFileBytes = %q, %v", string(fplain), err)
	}

	// Password hash produces 32-byte standard base64 output.
	hash, err := SendPasswordHash("s3cret", key)
	if err != nil {
		t.Fatalf("SendPasswordHash: %v", err)
	}
	rawHash, err := base64.StdEncoding.DecodeString(hash)
	if err != nil || len(rawHash) != 32 {
		t.Fatalf("decoded hash len = %d, err = %v", len(rawHash), err)
	}

	// Reject wrong key lengths.
	if _, _, err := StretchSendKey([]byte("short")); err == nil {
		t.Fatal("expected error for short key in StretchSendKey")
	}
	if _, err := SendPasswordHash("pw", []byte("short")); err == nil {
		t.Fatal("expected error for short key in SendPasswordHash")
	}
}
