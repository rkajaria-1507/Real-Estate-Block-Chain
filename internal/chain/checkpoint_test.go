package chain

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

func testBody() Body {
	b := Body{LogID: "wb-records/prod", FromSeq: 1001, ToSeq: 1500, EntryCount: 500,
		IssuedAt: time.Date(2026, 12, 13, 6, 40, 0, 0, time.UTC)}
	b.HeadHash[0], b.MerkleRoot[31] = 0xab, 0xcd
	return b
}

// The body is the spec s2 object in RFC 8785 form: keys sorted, no spaces,
// times in whole seconds UTC. This pins the bytes every signature covers.
func TestBodyCanonicalBytes(t *testing.T) {
	raw, err := testBody().Canonical()
	if err != nil {
		t.Fatal(err)
	}
	z := strings.Repeat("0", 64)
	want := `{"entry_count":500,"from_seq":1001,"head_hash":"ab` + z[2:] + `","issued_at":"2026-12-13T06:40:00Z",` +
		`"log_id":"wb-records/prod","merkle_root":"` + z[2:] + `cd","prev_checkpoint_hash":"` + z + `","to_seq":1500,"v":1}`
	if string(raw) != want {
		t.Fatalf("canonical body\n got %s\nwant %s", raw, want)
	}
	back, err := ParseBody(raw)
	if err != nil || back != testBody() {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

func TestParseBodyIsStrict(t *testing.T) {
	raw, _ := testBody().Canonical()
	for name, mut := range map[string]string{
		"whitespace":  strings.Replace(string(raw), ",", ", ", 1),
		"extra field": strings.Replace(string(raw), `"v":1}`, `"v":1,"x":1}`, 1),
		"version":     strings.Replace(string(raw), `"v":1}`, `"v":2}`, 1),
		"bad count":   strings.Replace(string(raw), `"entry_count":500`, `"entry_count":499`, 1),
		"upper hex":   strings.Replace(string(raw), `"head_hash":"ab`, `"head_hash":"AB`, 1),
		"local time":  strings.Replace(string(raw), `06:40:00Z`, `12:10:00+05:30`, 1),
	} {
		if _, err := ParseBody([]byte(mut)); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
}

func TestSignAndVerify(t *testing.T) {
	s, err := NewEphemeralSigner()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := Sign(context.Background(), s, testBody())
	if err != nil {
		t.Fatal(err)
	}
	if cp.Hash != sha256.Sum256(cp.Raw) || !VerifySignature(s.Public(), cp.Hash, cp.Signature) {
		t.Fatal("signature must verify over SHA-256 of the canonical body")
	}
	other, _ := NewEphemeralSigner()
	if VerifySignature(other.Public(), cp.Hash, cp.Signature) {
		t.Fatal("another key must not verify")
	}
	if !strings.HasPrefix(s.KeyID(), "ck-") || len(s.KeyID()) != 19 {
		t.Fatalf("key id = %q", s.KeyID())
	}
	if _, err := Sign(context.Background(), badSigner{s}, testBody()); err == nil {
		t.Fatal("a signer whose output does not verify must be caught at signing time")
	}
}

type badSigner struct{ *KeySigner }

func (b badSigner) SignDigest(ctx context.Context, d [32]byte) ([]byte, error) {
	d[0] ^= 1
	return b.KeySigner.SignDigest(ctx, d)
}

func TestParseSigningKeyForms(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pk8, _ := x509.MarshalPKCS8PrivateKey(k)
	sec1, _ := x509.MarshalECPrivateKey(k)
	for name, in := range map[string]string{
		"pkcs8 pem":            string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk8})),
		"sec1 pem":             string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1})),
		"base64 der":           base64.StdEncoding.EncodeToString(pk8),
		"escaped newlines pem": strings.ReplaceAll(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk8})), "\n", `\n`),
	} {
		got, err := ParseSigningKey(in)
		if err != nil || !got.Equal(k) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(p384)
	if _, err := ParseSigningKey(base64.StdEncoding.EncodeToString(der)); err == nil {
		t.Fatal("P-384 must be refused")
	}
	if _, err := ParseSigningKey("not a key"); err == nil {
		t.Fatal("garbage must be refused")
	}
}

func TestJWK(t *testing.T) {
	s, _ := NewEphemeralSigner()
	j, err := JWKOf(s.Public(), s.KeyID())
	if err != nil || j.Kty != "EC" || j.Crv != "P-256" || len(j.X) != 43 || len(j.Y) != 43 || j.Alg != "ES256" {
		t.Fatalf("jwk = %+v %v", j, err)
	}
}

func TestRedactorAndPermanent(t *testing.T) {
	r := Redactor{"https://base-sepolia.example/v2/SECRETKEY123", ""}
	msg := r.Redact(errors.New(`Post "https://base-sepolia.example/v2/SECRETKEY123": dial tcp: timeout`))
	if strings.Contains(msg, "SECRETKEY123") {
		t.Fatalf("secret leaked: %s", msg)
	}
	if !IsPermanent(Permanent(errors.New("x"))) || !IsPermanent(ErrConflict) || IsPermanent(errors.New("y")) {
		t.Fatal("permanence classification")
	}
}
