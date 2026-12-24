package webauthn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
)

// This file is a small, strict CBOR codec covering what WebAuthn needs:
// attestation objects and COSE keys (RFC 8949). It intentionally rejects
// floats, tags, indefinite lengths, and simple values other than the
// booleans and null, so malformed authenticator data never decodes into
// something surprising.

var errCBORTruncated = errors.New("webauthn: truncated CBOR data")

const maxCBORDepth = 32

func cborKeyEqual(a, b any) bool {
	switch ka := a.(type) {
	case int64:
		kb, ok := b.(int64)
		return ok && ka == kb
	case string:
		kb, ok := b.(string)
		return ok && ka == kb
	case bool:
		kb, ok := b.(bool)
		return ok && ka == kb
	case nil:
		return b == nil
	case []byte:
		kb, ok := b.([]byte)
		return ok && bytes.Equal(ka, kb)
	}
	return false
}

// cborMap keeps map entries in encoded order (or insertion order), which
// lets COSE keys be written in CTAP2 canonical order.
type cborMap struct {
	entries []cborEntry
}

type cborEntry struct {
	key, value any
}

func (m cborMap) getString(key string) (any, bool) {
	for _, e := range m.entries {
		if s, ok := e.key.(string); ok && s == key {
			return e.value, true
		}
	}
	return nil, false
}

func (m cborMap) getInt(key int64) (any, bool) {
	for _, e := range m.entries {
		if k, ok := e.key.(int64); ok && k == key {
			return e.value, true
		}
	}
	return nil, false
}

// decodeCBOR decodes the first CBOR item in data and returns it with the
// number of bytes it took.
func decodeCBOR(data []byte) (any, int, error) {
	r := cborReader{data: data}
	v, err := r.value()
	if err != nil {
		return nil, 0, err
	}
	return v, r.pos, nil
}

// decodeCBORAll decodes one item and rejects trailing bytes.
func decodeCBORAll(data []byte) (any, error) {
	v, n, err := decodeCBOR(data)
	if err != nil {
		return nil, err
	}
	if n != len(data) {
		return nil, fmt.Errorf("webauthn: trailing bytes after CBOR item (%d of %d)", n, len(data))
	}
	return v, nil
}

type cborReader struct {
	data []byte
	pos  int
}

func (r *cborReader) value() (any, error) {
	return r.valueDepth(0)
}

func (r *cborReader) valueDepth(depth int) (any, error) {
	if depth > maxCBORDepth {
		return nil, errors.New("webauthn: CBOR nesting is too deep")
	}
	if r.pos >= len(r.data) {
		return nil, errCBORTruncated
	}
	head := r.data[r.pos]
	r.pos++
	major := head >> 5
	additional := head & 0x1f
	n, err := r.argument(additional)
	if err != nil {
		return nil, err
	}
	switch major {
	case 0: // unsigned integer
		if n > math.MaxInt64 {
			return nil, errors.New("webauthn: CBOR integer out of range")
		}
		return int64(n), nil
	case 1: // negative integer
		if n > math.MaxInt64 {
			return nil, errors.New("webauthn: CBOR negative integer out of range")
		}
		return -1 - int64(n), nil
	case 2: // byte string
		length, err := r.count(n)
		if err != nil {
			return nil, err
		}
		b := append([]byte(nil), r.data[r.pos:r.pos+length]...)
		r.pos += length
		return b, nil
	case 3: // text string
		length, err := r.count(n)
		if err != nil {
			return nil, err
		}
		s := string(r.data[r.pos : r.pos+length])
		r.pos += length
		return s, nil
	case 4: // array
		length, err := r.count(n)
		if err != nil {
			return nil, err
		}
		arr := make([]any, 0, length)
		for range length {
			v, err := r.valueDepth(depth + 1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	case 5: // map
		length, err := r.count(n)
		if err != nil {
			return nil, err
		}
		m := cborMap{entries: make([]cborEntry, 0, length)}
		for range length {
			k, err := r.valueDepth(depth + 1)
			if err != nil {
				return nil, err
			}
			for _, e := range m.entries {
				if cborKeyEqual(e.key, k) {
					return nil, errors.New("webauthn: duplicate CBOR map key")
				}
			}
			v, err := r.valueDepth(depth + 1)
			if err != nil {
				return nil, err
			}
			m.entries = append(m.entries, cborEntry{key: k, value: v})
		}
		return m, nil
	case 6: // tags are not used by the WebAuthn data we parse
		return nil, errors.New("webauthn: CBOR tags are not supported")
	case 7: // simple values / floats
		switch additional {
		case 20:
			return false, nil
		case 21:
			return true, nil
		case 22, 23:
			return nil, nil
		case 24:
			return nil, errors.New("webauthn: unsupported CBOR simple value")
		case 25, 26, 27:
			// Floats are not used by WebAuthn data we parse. The argument
			// was already consumed above only for 24; handle the raw floats
			// explicitly instead of treating them as lengths.
			return nil, errors.New("webauthn: unsupported CBOR float")
		}
		return nil, errors.New("webauthn: unsupported CBOR simple value")
	}
	return nil, errors.New("webauthn: unsupported CBOR major type")
}

// count converts a CBOR length after proving it fits in the remaining bytes
// and in an int.
func (r *cborReader) count(n uint64) (int, error) {
	remaining := len(r.data) - r.pos
	//nolint:gosec // n is checked against the remaining bytes before conversion
	if n > uint64(remaining) {
		return 0, errCBORTruncated
	}
	//nolint:gosec // n is at most remaining, which fits in int
	return int(n), nil
}

// argument reads a CBOR additional-information argument. For major type 7
// (simple values) the caller handles floats itself, so the length semantics
// below only consume bytes for 24..27; for floats, this consumes the bytes
// and yields 0 so value() can report unsupported.
func (r *cborReader) argument(additional byte) (uint64, error) {
	switch {
	case additional < 24:
		return uint64(additional), nil
	case additional == 24:
		if r.pos >= len(r.data) {
			return 0, errCBORTruncated
		}
		n := uint64(r.data[r.pos])
		r.pos++
		return n, nil
	case additional == 25:
		if len(r.data)-r.pos < 2 {
			return 0, errCBORTruncated
		}
		n := uint64(binary.BigEndian.Uint16(r.data[r.pos:]))
		r.pos += 2
		return n, nil
	case additional == 26:
		if len(r.data)-r.pos < 4 {
			return 0, errCBORTruncated
		}
		n := uint64(binary.BigEndian.Uint32(r.data[r.pos:]))
		r.pos += 4
		return n, nil
	case additional == 27:
		if len(r.data)-r.pos < 8 {
			return 0, errCBORTruncated
		}
		n := binary.BigEndian.Uint64(r.data[r.pos:])
		r.pos += 8
		return n, nil
	default:
		return 0, errors.New("webauthn: indefinite-length CBOR is not supported")
	}
}

func appendCBORHead(out []byte, major byte, n uint64) []byte {
	m := major << 5
	switch {
	case n < 24:
		return append(out, m|byte(n))
	case n <= 0xff:
		return append(out, m|24, byte(n))
	case n <= 0xffff:
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(n))
		return append(out, m|25, b[0], b[1])
	case n <= 0xffffffff:
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(n))
		return append(out, m|26, b[0], b[1], b[2], b[3])
	default:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], n)
		return append(out, m|27, b[0], b[1], b[2], b[3], b[4], b[5], b[6], b[7])
	}
}

// encodeCBOR writes v in definite-length CBOR. Maps encode in insertion
// order; callers that need canonical ordering build a cborMap ordered by
// key. map[string]any is sorted by encoded key bytes.
func encodeCBOR(v any) ([]byte, error) {
	var out []byte
	var err error
	out, err = appendCBOR(out, v)
	return out, err
}

func appendCBOR(out []byte, v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return append(out, 0xf6), nil
	case bool:
		if x {
			return append(out, 0xf5), nil
		}
		return append(out, 0xf4), nil
	case int:
		return appendCBORInt(out, int64(x))
	case int64:
		return appendCBORInt(out, x)
	case uint64:
		return appendCBORHead(out, 0, x), nil
	case []byte:
		out = appendCBORHead(out, 2, uint64(len(x)))
		return append(out, x...), nil
	case string:
		out = appendCBORHead(out, 3, uint64(len(x)))
		return append(out, x...), nil
	case []any:
		out = appendCBORHead(out, 4, uint64(len(x)))
		for _, item := range x {
			var err error
			out, err = appendCBOR(out, item)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	case cborMap:
		out = appendCBORHead(out, 5, uint64(len(x.entries)))
		for _, e := range x.entries {
			var err error
			out, err = appendCBOR(out, e.key)
			if err != nil {
				return nil, err
			}
			out, err = appendCBOR(out, e.value)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	case map[string]any:
		type pair struct {
			key []byte
			val any
		}
		pairs := make([]pair, 0, len(x))
		for k, val := range x {
			key, err := encodeCBOR(k)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair{key: key, val: val})
		}
		sort.Slice(pairs, func(i, j int) bool { return string(pairs[i].key) < string(pairs[j].key) })
		out = appendCBORHead(out, 5, uint64(len(pairs)))
		for _, p := range pairs {
			out = append(out, p.key...)
			var err error
			out, err = appendCBOR(out, p.val)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("webauthn: cannot encode %T as CBOR", v)
	}
}

func appendCBORInt(out []byte, n int64) ([]byte, error) {
	if n >= 0 {
		return appendCBORHead(out, 0, uint64(n)), nil
	}
	return appendCBORHead(out, 1, uint64(-1-n)), nil
}
