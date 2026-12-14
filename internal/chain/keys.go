package chain

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// KeySigner signs with an in-process ECDSA P-256 key. It is for development
// and preview only: config refuses it in production, where the key lives in
// AWS KMS (kmskey.P256Signer).
type KeySigner struct {
	key   *ecdsa.PrivateKey
	keyID string
}

// NewKeySigner wraps a P-256 private key. An empty keyID derives one from
// the public key (DefaultKeyID).
func NewKeySigner(k *ecdsa.PrivateKey, keyID string) (*KeySigner, error) {
	if k == nil || k.Curve != elliptic.P256() {
		return nil, errors.New("checkpoint signing key must be ECDSA P-256")
	}
	if keyID == "" {
		id, err := DefaultKeyID(&k.PublicKey)
		if err != nil {
			return nil, err
		}
		keyID = id
	}
	return &KeySigner{key: k, keyID: keyID}, nil
}

// NewEphemeralSigner generates a throwaway key (development and tests).
// Proofs signed by it stay checkable only while ledger.signing_key keeps
// its public half, which the worker registers before the first signature.
func NewEphemeralSigner() (*KeySigner, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return NewKeySigner(k, "")
}

// ParseSigningKey reads a P-256 private key given as PEM (PKCS#8 or SEC 1)
// or as base64 of the DER, the forms an environment variable can carry.
func ParseSigningKey(s string) (*ecdsa.PrivateKey, error) {
	s = strings.TrimSpace(s)
	var der []byte
	if blk, _ := pem.Decode([]byte(strings.ReplaceAll(s, `\n`, "\n"))); blk != nil {
		der = blk.Bytes
	} else {
		d, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, errors.New("CHECKPOINT_SIGNING_KEY must be a PEM or base64 DER EC private key")
		}
		der = d
	}
	if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		ek, ok := k.(*ecdsa.PrivateKey)
		if !ok || ek.Curve != elliptic.P256() {
			return nil, errors.New("CHECKPOINT_SIGNING_KEY must be an ECDSA P-256 key")
		}
		return ek, nil
	}
	k, err := x509.ParseECPrivateKey(der)
	if err != nil {
		return nil, errors.New("CHECKPOINT_SIGNING_KEY is not a valid EC private key")
	}
	if k.Curve != elliptic.P256() {
		return nil, errors.New("CHECKPOINT_SIGNING_KEY must be an ECDSA P-256 key")
	}
	return k, nil
}

// KeyID implements Signer.
func (s *KeySigner) KeyID() string { return s.keyID }

// Public implements Signer.
func (s *KeySigner) Public() *ecdsa.PublicKey { return &s.key.PublicKey }

// SignDigest implements Signer.
func (s *KeySigner) SignDigest(_ context.Context, d [32]byte) ([]byte, error) {
	return ecdsa.SignASN1(rand.Reader, s.key, d[:])
}

// DefaultKeyID is "ck-" and the first 16 hex characters of the SHA-256 of
// the DER SubjectPublicKeyInfo: stable for a key, different across keys.
func DefaultKeyID(pub *ecdsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(der)
	return "ck-" + hex.EncodeToString(sum[:8]), nil
}

// ParsePublicKeyDER reads a P-256 SubjectPublicKeyInfo.
func ParsePublicKeyDER(der []byte) (*ecdsa.PublicKey, error) {
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PublicKey)
	if !ok || ek.Curve != elliptic.P256() {
		return nil, fmt.Errorf("public key is %T, want ECDSA P-256", k)
	}
	return ek, nil
}

// JWK is the RFC 7517 form of a P-256 verification key.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

// JWKOf converts a P-256 public key.
func JWKOf(pub *ecdsa.PublicKey, kid string) (JWK, error) {
	raw, err := pub.Bytes() // 0x04 || X || Y
	if err != nil {
		return JWK{}, err
	}
	b64 := base64.RawURLEncoding.EncodeToString
	return JWK{Kty: "EC", Crv: "P-256", X: b64(raw[1:33]), Y: b64(raw[33:65]), Kid: kid, Alg: Alg, Use: "sig"}, nil
}

// PublicKeyPEM encodes a public key as a PEM "PUBLIC KEY" block.
func PublicKeyPEM(pub *ecdsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}
