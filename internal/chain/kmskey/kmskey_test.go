package kmskey

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
)

// fakeKMS holds a P-256 key and checks that requests are digest-mode
// ECDSA_SHA_256 signs of the configured key.
type fakeKMS struct {
	key   *ecdsa.PrivateKey
	keyID string
	calls int
}

func (f *fakeKMS) Sign(_ context.Context, in *kms.SignInput, _ ...func(*kms.Options)) (*kms.SignOutput, error) {
	f.calls++
	if *in.KeyId != f.keyID || in.MessageType != kmstypes.MessageTypeDigest ||
		in.SigningAlgorithm != kmstypes.SigningAlgorithmSpecEcdsaSha256 || len(in.Message) != 32 {
		return nil, errors.New("fake kms: unexpected sign request")
	}
	sig, err := ecdsa.SignASN1(rand.Reader, f.key, in.Message)
	return &kms.SignOutput{Signature: sig}, err
}

func (f *fakeKMS) GetPublicKey(_ context.Context, in *kms.GetPublicKeyInput, _ ...func(*kms.Options)) (*kms.GetPublicKeyOutput, error) {
	if *in.KeyId != f.keyID {
		return nil, errors.New("fake kms: no such key")
	}
	der, err := x509.MarshalPKIXPublicKey(&f.key.PublicKey)
	return &kms.GetPublicKeyOutput{PublicKey: der}, err
}

func TestP256SignerSignsVerifiableCheckpoints(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	f := &fakeKMS{key: k, keyID: "alias/ledger-checkpoint"}
	s, err := NewP256Signer(context.Background(), f, f.keyID, "")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := chain.DefaultKeyID(&k.PublicKey)
	if s.KeyID() != want {
		t.Fatalf("key id %q, want %q", s.KeyID(), want)
	}
	d := sha256.Sum256([]byte("checkpoint"))
	sig, err := s.SignDigest(context.Background(), d)
	if err != nil || !chain.VerifySignature(s.Public(), d, sig) || f.calls != 1 {
		t.Fatalf("sign: %v", err)
	}
	if s, _ := NewP256Signer(context.Background(), f, f.keyID, "ck-2026-01"); s.KeyID() != "ck-2026-01" {
		t.Fatal("published key id must be kept")
	}
}

func TestP256SignerRefusesOtherCurves(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	f := &fakeKMS{key: k, keyID: "k"}
	if _, err := NewP256Signer(context.Background(), f, "k", ""); err == nil {
		t.Fatal("a P-384 KMS key must be refused")
	}
}

func TestSPKIPoint(t *testing.T) {
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&p256.PublicKey)
	if _, err := SPKIPoint(der); err == nil {
		t.Fatal("P-256 is not secp256k1")
	}
	point := append([]byte{4}, make([]byte, 64)...)
	der = secp256k1SPKI(t, point)
	got, err := SPKIPoint(der)
	if err != nil || string(got) != string(point) {
		t.Fatalf("secp256k1 point: %v", err)
	}
	if _, err := SPKIPoint(append(der, 0)); err == nil {
		t.Fatal("trailing bytes must be refused")
	}
}

func secp256k1SPKI(t *testing.T, point []byte) []byte {
	t.Helper()
	var spki struct {
		Algorithm struct {
			Algorithm  asn1.ObjectIdentifier
			Parameters asn1.ObjectIdentifier
		}
		PublicKey asn1.BitString
	}
	spki.Algorithm.Algorithm = oidECPublicKey
	spki.Algorithm.Parameters = OIDSecp256k1
	spki.PublicKey = asn1.BitString{Bytes: point, BitLength: 8 * len(point)}
	der, err := asn1.Marshal(spki)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestTokenSource(t *testing.T) {
	t.Setenv("VERCEL_OIDC_TOKEN", "")
	var ts TokenSource
	if _, err := ts.GetIdentityToken(); err == nil {
		t.Fatal("no token must be an error")
	}
	ts.Set("tok-1")
	if b, err := ts.GetIdentityToken(); err != nil || string(b) != "tok-1" {
		t.Fatalf("token = %q %v", b, err)
	}
}
