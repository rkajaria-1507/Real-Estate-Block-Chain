// Package kmskey signs with asymmetric keys held in AWS KMS (anchoring spec
// s6): an ECC_NIST_P256 key for checkpoints and an ECC_SECG_P256K1 key for
// the EVM submitter. The private keys never leave KMS.
//
// On Vercel the function reaches AWS by OIDC federation, with no static AWS
// keys: set AWS_ROLE_ARN to a role whose trust policy accepts the Vercel
// OIDC issuer. The token comes from VERCEL_OIDC_TOKEN, or from the
// x-vercel-oidc-token request header (see TokenSource), or from
// AWS_WEB_IDENTITY_TOKEN_FILE through the SDK's default chain.
package kmskey

import (
	"context"
	"crypto/ecdsa"
	"encoding/asn1"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
)

// API is the part of the KMS client used here (a fake in tests).
type API interface {
	Sign(ctx context.Context, in *kms.SignInput, optFns ...func(*kms.Options)) (*kms.SignOutput, error)
	GetPublicKey(ctx context.Context, in *kms.GetPublicKeyInput, optFns ...func(*kms.Options)) (*kms.GetPublicKeyOutput, error)
}

// TokenSource holds the latest OIDC token. Vercel functions receive it per
// request in the x-vercel-oidc-token header; the cron handler stores it here
// so the credential provider can exchange it with STS.
type TokenSource struct {
	mu  sync.Mutex
	tok string
}

// Set records a fresh token.
func (t *TokenSource) Set(tok string) {
	if tok == "" {
		return
	}
	t.mu.Lock()
	t.tok = tok
	t.mu.Unlock()
}

// GetIdentityToken implements stscreds.IdentityTokenRetriever.
func (t *TokenSource) GetIdentityToken() ([]byte, error) {
	t.mu.Lock()
	tok := t.tok
	t.mu.Unlock()
	if tok == "" {
		tok = os.Getenv("VERCEL_OIDC_TOKEN")
	}
	if tok == "" {
		return nil, errors.New("kms: no OIDC token (VERCEL_OIDC_TOKEN or x-vercel-oidc-token)")
	}
	return []byte(tok), nil
}

// NewClient builds a KMS client for region. With roleARN set it assumes the
// role with the web identity token from tokens; otherwise it uses the SDK's
// default credential chain.
func NewClient(ctx context.Context, region, roleARN string, tokens *TokenSource) (*kms.Client, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("kms: aws config: %w", err)
	}
	if roleARN != "" {
		cfg.Credentials = aws.NewCredentialsCache(stscreds.NewWebIdentityRoleProvider(
			sts.NewFromConfig(cfg), roleARN, tokens, func(o *stscreds.WebIdentityRoleOptions) {
				o.RoleSessionName = "ledger-anchor"
			}))
	}
	return kms.NewFromConfig(cfg), nil
}

// SignDigest asks KMS for an ECDSA signature over a 32-byte digest and
// returns it in ASN.1 DER.
func SignDigest(ctx context.Context, api API, keyID string, digest []byte) ([]byte, error) {
	if len(digest) != 32 {
		return nil, errors.New("kms: digest must be 32 bytes")
	}
	out, err := api.Sign(ctx, &kms.SignInput{
		KeyId: aws.String(keyID), Message: digest,
		MessageType: kmstypes.MessageTypeDigest, SigningAlgorithm: kmstypes.SigningAlgorithmSpecEcdsaSha256,
	})
	if err != nil {
		return nil, fmt.Errorf("kms sign: %w", err)
	}
	return out.Signature, nil
}

// PublicKeyDER returns the key's DER SubjectPublicKeyInfo.
func PublicKeyDER(ctx context.Context, api API, keyID string) ([]byte, error) {
	out, err := api.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		return nil, fmt.Errorf("kms get public key: %w", err)
	}
	return out.PublicKey, nil
}

// P256Signer signs checkpoints with a KMS ECC_NIST_P256 key.
type P256Signer struct {
	api   API
	keyID string // KMS key id or ARN
	kid   string // published key id
	pub   *ecdsa.PublicKey
}

// NewP256Signer fetches and checks the public key once.
func NewP256Signer(ctx context.Context, api API, kmsKeyID, publishedKeyID string) (*P256Signer, error) {
	der, err := PublicKeyDER(ctx, api, kmsKeyID)
	if err != nil {
		return nil, err
	}
	pub, err := chain.ParsePublicKeyDER(der)
	if err != nil {
		return nil, fmt.Errorf("kms checkpoint key: %w (create it as ECC_NIST_P256, SIGN_VERIFY)", err)
	}
	if publishedKeyID == "" {
		if publishedKeyID, err = chain.DefaultKeyID(pub); err != nil {
			return nil, err
		}
	}
	return &P256Signer{api: api, keyID: kmsKeyID, kid: publishedKeyID, pub: pub}, nil
}

// KeyID implements chain.Signer.
func (s *P256Signer) KeyID() string { return s.kid }

// Public implements chain.Signer.
func (s *P256Signer) Public() *ecdsa.PublicKey { return s.pub }

// SignDigest implements chain.Signer.
func (s *P256Signer) SignDigest(ctx context.Context, d [32]byte) ([]byte, error) {
	return SignDigest(ctx, s.api, s.keyID, d[:])
}

// SPKIPoint extracts the raw EC point from a DER SubjectPublicKeyInfo of any
// named curve. x509.ParsePKIXPublicKey does not know secp256k1, which the
// EVM key uses, so the EVM signer parses it with this.
func SPKIPoint(der []byte) ([]byte, error) {
	var spki struct {
		Algorithm struct {
			Algorithm  asn1.ObjectIdentifier
			Parameters asn1.ObjectIdentifier
		}
		PublicKey asn1.BitString
	}
	rest, err := asn1.Unmarshal(der, &spki)
	if err != nil || len(rest) != 0 {
		return nil, errors.New("kms: public key is not a DER SubjectPublicKeyInfo")
	}
	if !spki.Algorithm.Algorithm.Equal(oidECPublicKey) {
		return nil, errors.New("kms: public key is not an EC key")
	}
	if !spki.Algorithm.Parameters.Equal(OIDSecp256k1) {
		return nil, errors.New("kms: EC key is not on secp256k1 (create it as ECC_SECG_P256K1)")
	}
	return spki.PublicKey.RightAlign(), nil
}

var (
	oidECPublicKey = asn1.ObjectIdentifier{1, 2, 840, 10045, 2, 1}
	// OIDSecp256k1 names the secp256k1 curve (SEC 2).
	OIDSecp256k1 = asn1.ObjectIdentifier{1, 3, 132, 0, 10}
)
