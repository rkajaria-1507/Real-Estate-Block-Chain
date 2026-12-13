// Package jcs implements the JSON Canonicalization Scheme (RFC 8785) for the
// values the ledger hashes: objects, arrays, strings, booleans, null and
// integers. Checkpoint bodies and ledger payloads are hashed over these
// bytes, and an outside verifier recomputes them with any RFC 8785 library,
// so this must match the RFC byte for byte.
//
// Non-integer numbers are rejected rather than formatted: their RFC 8785
// form follows ECMAScript's shortest round-trip rules, which no value we
// hash needs, and a near miss there would silently break verification.
package jcs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// maxSafeInteger is 2^53-1: beyond it an IEEE double (and so every
// ECMAScript-based verifier) cannot represent every integer.
const maxSafeInteger = 1<<53 - 1

// Marshal returns the canonical form of v. v may hold map[string]any,
// []any, string, bool, nil, Go integer types and json.Number.
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := encode(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Canonicalize parses JSON text and returns its canonical form. Duplicate
// object keys are rejected (RFC 8785 s3.1 requires I-JSON input).
func Canonicalize(raw []byte) ([]byte, error) {
	v, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return Marshal(v)
}

// Parse decodes JSON text into the generic form Marshal accepts, keeping
// numbers exact (json.Number) and rejecting duplicate keys and trailing data.
func Parse(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("jcs: input is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimLeft(raw[dec.InputOffset():], " \t\r\n")) != 0 {
		return nil, errors.New("jcs: trailing data after JSON value")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("jcs: %w", err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			m := map[string]any{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, fmt.Errorf("jcs: %w", err)
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("jcs: object key is not a string")
				}
				if _, dup := m[k]; dup {
					return nil, fmt.Errorf("jcs: duplicate object key %q", k)
				}
				if m[k], err = parseValue(dec); err != nil {
					return nil, err
				}
			}
			if _, err := dec.Token(); err != nil {
				return nil, fmt.Errorf("jcs: %w", err)
			}
			return m, nil
		case '[':
			a := []any{}
			for dec.More() {
				x, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				a = append(a, x)
			}
			if _, err := dec.Token(); err != nil {
				return nil, fmt.Errorf("jcs: %w", err)
			}
			return a, nil
		}
		return nil, fmt.Errorf("jcs: unexpected %v", t)
	default:
		return t, nil // string, bool, nil, json.Number
	}
}

func encode(b *bytes.Buffer, v any) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		return encodeString(b, t)
	case int:
		return encodeInt(b, int64(t))
	case int32:
		return encodeInt(b, int64(t))
	case int64:
		return encodeInt(b, t)
	case uint32:
		return encodeInt(b, int64(t))
	case uint64:
		if t > maxSafeInteger {
			return fmt.Errorf("jcs: integer %d is outside the IEEE double safe range", t)
		}
		return encodeInt(b, int64(t))
	case json.Number:
		return encodeNumber(b, t)
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, compareUTF16)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := encodeString(b, k); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := encode(b, t[k]); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, x := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := encode(b, x); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case float32, float64:
		return errors.New("jcs: floating-point values are not supported; use integers or strings")
	default:
		return fmt.Errorf("jcs: unsupported type %T", v)
	}
	return nil
}

func encodeInt(b *bytes.Buffer, n int64) error {
	if n > maxSafeInteger || n < -maxSafeInteger {
		return fmt.Errorf("jcs: integer %d is outside the IEEE double safe range", n)
	}
	b.WriteString(strconv.FormatInt(n, 10))
	return nil
}

// encodeNumber accepts any JSON number whose value is an integer in the safe
// range (so 1e3 and 10.0 canonicalise to 1000 and 10, as RFC 8785 requires).
func encodeNumber(b *bytes.Buffer, n json.Number) error {
	if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
		return encodeInt(b, i)
	}
	r, ok := new(big.Rat).SetString(string(n))
	if !ok {
		return fmt.Errorf("jcs: malformed number %q", n)
	}
	if !r.IsInt() || r.Num().CmpAbs(big.NewInt(maxSafeInteger)) > 0 {
		return fmt.Errorf("jcs: number %s is not an integer in the safe range", n)
	}
	if r.Sign() == 0 {
		b.WriteString("0") // -0 serialises as 0
		return nil
	}
	b.WriteString(r.Num().String())
	return nil
}

// encodeString writes a string as RFC 8785 s3.2.2.2 requires: only '"',
// '\\' and control characters are escaped, with the short forms where JSON
// has them and lowercase \u00xx otherwise. Everything else, including
// U+2028/U+2029 and '<', '>', '&', is written as UTF-8.
func encodeString(b *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return errors.New("jcs: string is not valid UTF-8")
	}
	const hexdigits = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hexdigits[c>>4])
			b.WriteByte(hexdigits[c&0xF])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return nil
}

// compareUTF16 orders object keys by their UTF-16 code units (RFC 8785
// s3.2.3), which differs from Go's byte order for characters above U+FFFF.
func compareUTF16(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	return slices.Compare(ua, ub)
}
