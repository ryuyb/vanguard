package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const (
	xaesKeySize   = 32
	xaesNonceSize = 24

	aesCBCHMACAEADKeySize   = 64
	aesCBCHMACAEADNonceSize = 16
	aesCBCHMACAEADMACSize   = 32
	aesCBCHMACAEADDomain    = "bitwarden.aes256-cbc-hmac-sha256-aead.v1"
)

// dblBlock performs GF(2^128) doubling on a 16-byte AES block for AES-CMAC
// subkey derivation (RFC 4493 / C2SP XAES-256-GCM).
func dblBlock(b [16]byte) [16]byte {
	var out [16]byte
	var carry byte
	for i := 15; i >= 0; i-- {
		out[i] = (b[i] << 1) | carry
		carry = b[i] >> 7
	}
	if carry != 0 {
		out[15] ^= 0x87
	}
	return out
}

// xaesDeriveSubkey derives the 256-bit AES-GCM subkey from key and the first
// 12 bytes of the 24-byte nonce per https://c2sp.org/XAES-256-GCM.
func xaesDeriveSubkey(block cipher.Block, noncePrefix []byte) [32]byte {
	var zero, l [16]byte
	block.Encrypt(l[:], zero[:])
	k1 := dblBlock(l)

	var m1, m2 [16]byte
	m1[0], m1[1], m1[2], m1[3] = 0x00, 0x01, 'X', 0x00
	m2[0], m2[1], m2[2], m2[3] = 0x00, 0x02, 'X', 0x00
	copy(m1[4:], noncePrefix)
	copy(m2[4:], noncePrefix)
	for i := range 16 {
		m1[i] ^= k1[i]
		m2[i] ^= k1[i]
	}

	var subkey [32]byte
	block.Encrypt(subkey[0:16], m1[:])
	block.Encrypt(subkey[16:32], m2[:])
	clear(l[:])
	clear(k1[:])
	clear(m1[:])
	clear(m2[:])
	return subkey
}

func xaes256GCMEncrypt(key, nonce, plaintext, aad []byte) ([]byte, error) {
	if len(key) != xaesKeySize {
		return nil, errors.New("xaes-256-gcm key must be 32 bytes")
	}
	if len(nonce) != xaesNonceSize {
		return nil, errors.New("xaes-256-gcm nonce must be 24 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	subkey := xaesDeriveSubkey(block, nonce[:12])
	defer clear(subkey[:])
	subBlock, err := aes.NewCipher(subkey[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(subBlock)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nil, nonce[12:24], plaintext, aad), nil
}

func xaes256GCMDecrypt(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	if len(key) != xaesKeySize {
		return nil, errors.New("xaes-256-gcm key must be 32 bytes")
	}
	if len(nonce) != xaesNonceSize {
		return nil, errors.New("xaes-256-gcm nonce must be 24 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	subkey := xaesDeriveSubkey(block, nonce[:12])
	defer clear(subkey[:])
	subBlock, err := aes.NewCipher(subkey[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(subBlock)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nonce[12:24], ciphertext, aad)
}

func aesCBCHMACAEADMAC(iv, ct, aad, macKey []byte) []byte {
	h := hmac.New(sha256.New, macKey)
	h.Write([]byte(aesCBCHMACAEADDomain))
	h.Write(iv)
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(ct)))
	h.Write(lenBuf[:])
	h.Write(ct)
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(aad)))
	h.Write(lenBuf[:])
	h.Write(aad)
	return h.Sum(nil)
}

func aes256CBCHMACAEADEncrypt(key, iv, plaintext, aad []byte) ([]byte, error) {
	if len(key) != aesCBCHMACAEADKeySize {
		return nil, errors.New("aes-256-cbc-hmac-aead key must be 64 bytes")
	}
	if len(iv) != aesCBCHMACAEADNonceSize {
		return nil, errors.New("aes-256-cbc-hmac-aead iv must be 16 bytes")
	}
	block, err := aes.NewCipher(key[:32])
	if err != nil {
		return nil, err
	}
	pad := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := make([]byte, len(plaintext)+pad)
	copy(padded, plaintext)
	for i := len(plaintext); i < len(padded); i++ {
		padded[i] = byte(pad)
	}
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	clear(padded)

	mac := aesCBCHMACAEADMAC(iv, ct, aad, key[32:])
	out := make([]byte, 0, len(ct)+len(mac))
	out = append(out, ct...)
	out = append(out, mac...)
	return out, nil
}

func aes256CBCHMACAEADDecrypt(key, iv, ciphertext, aad []byte) ([]byte, error) {
	if len(key) != aesCBCHMACAEADKeySize {
		return nil, errors.New("aes-256-cbc-hmac-aead key must be 64 bytes")
	}
	if len(iv) != aesCBCHMACAEADNonceSize {
		return nil, errors.New("aes-256-cbc-hmac-aead iv must be 16 bytes")
	}
	if len(ciphertext) < aesCBCHMACAEADMACSize {
		return nil, errors.New("ciphertext too short")
	}
	ct := ciphertext[:len(ciphertext)-aesCBCHMACAEADMACSize]
	gotMAC := ciphertext[len(ciphertext)-aesCBCHMACAEADMACSize:]
	wantMAC := aesCBCHMACAEADMAC(iv, ct, aad, key[32:])
	if !hmac.Equal(gotMAC, wantMAC) {
		return nil, errors.New("mac mismatch")
	}
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext length")
	}
	block, err := aes.NewCipher(key[:32])
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ct)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(out) {
		clear(out)
		return nil, errors.New("invalid padding")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			clear(out)
			return nil, errors.New("invalid padding")
		}
	}
	return out[:len(out)-pad], nil
}

// padBytes applies Bitwarden's PKCS#7-like padding to reach at least minLen
// bytes with at least 1 and at most 255 padding bytes.
func padBytes(data []byte, minLen int) ([]byte, error) {
	padLen := max(minLen-len(data), 1)
	if padLen > 255 {
		return nil, errors.New("invalid padding length")
	}
	out := make([]byte, len(data)+padLen)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(padLen)
	}
	return out, nil
}

// unpadBytes removes Bitwarden's PKCS#7-like padding written by padBytes.
func unpadBytes(padded []byte) ([]byte, error) {
	if len(padded) == 0 {
		return nil, errors.New("invalid padding")
	}
	padLen := int(padded[len(padded)-1])
	if padLen == 0 || padLen > len(padded) {
		return nil, errors.New("invalid padding")
	}
	for _, b := range padded[len(padded)-padLen:] {
		if int(b) != padLen {
			return nil, errors.New("invalid padding")
		}
	}
	return padded[:len(padded)-padLen], nil
}
