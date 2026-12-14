// Package tsa is the RFC 3161 witness: a trusted timestamp authority signs
// "this checkpoint hash existed at genTime" (anchoring spec s1). Production
// uses a CCA-licensed Indian CA's TSA; development and preview use FreeTSA.
package tsa

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/digitorus/pkcs7"
	"github.com/digitorus/timestamp"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
)

// FreeTSA is the default TSA outside production.
const FreeTSA = "https://freetsa.org/tsr"

// maxResponse bounds a TimeStampResp (a token with a certificate chain is a
// few KiB).
const maxResponse = 64 << 10

// Witness requests RFC 3161 tokens over HTTP.
type Witness struct {
	url   string
	http  *http.Client
	roots *x509.CertPool // nil: signature checked, chain not pinned (development only)
	now   func() time.Time
}

// New builds a TSA witness. roots pins the TSA's CA; config requires it in
// production so a man in the middle cannot hand us a self-made token.
func New(url string, roots *x509.CertPool, client *http.Client) *Witness {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Witness{url: url, http: client, roots: roots, now: time.Now}
}

// Method implements chain.Witness.
func (w *Witness) Method() string { return chain.MethodRFC3161 }

// Stamp implements chain.Witness. A TSA request has no side effect worth
// guarding (a retry just gets another token), so the row goes from pending
// straight to confirmed, and only after the token verifies.
func (w *Witness) Stamp(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, _ chain.Store) error {
	nonce, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 63))
	if err != nil {
		return err
	}
	req := timestamp.Request{HashAlgorithm: crypto.SHA256, HashedMessage: cp.Hash[:], Certificates: true, Nonce: nonce}
	der, err := req.Marshal()
	if err != nil {
		return err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(der))
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/timestamp-query")
	hreq.Header.Set("Accept", "application/timestamp-reply")
	res, err := w.http.Do(hreq)
	if err != nil {
		return fmt.Errorf("tsa request: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("tsa response: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("tsa answered HTTP %d", res.StatusCode)
	}
	if len(body) > maxResponse {
		return errors.New("tsa response is too large")
	}
	tok, err := Verify(body, cp.Hash, w.roots)
	if err != nil {
		return fmt.Errorf("tsa token rejected: %w", err)
	}
	if tok.Nonce == nil || tok.Nonce.Cmp(nonce) != 0 {
		return errors.New("tsa token rejected: nonce does not match the request (replayed or misdirected response)")
	}
	if skew := tok.GenTime.Sub(w.now()); skew > 5*time.Minute || skew < -5*time.Minute {
		return fmt.Errorf("tsa token rejected: genTime %s is %s away from our clock", tok.GenTime.Format(time.RFC3339), skew.Round(time.Second))
	}
	now := w.now().UTC()
	r.Status, r.Evidence, r.ConfirmedAt, r.SubmittedAt = chain.StatusConfirmed, body, &now, &now
	r.ExternalRef = "serial:" + tok.Serial
	r.Proof = map[string]any{"tsa": tok.TSA, "gen_time": tok.GenTime.UTC().Format(time.RFC3339Nano),
		"serial": tok.Serial, "policy": tok.Policy, "chain_checked": w.roots != nil}
	return nil
}

// Token is a verified timestamp.
type Token struct {
	GenTime time.Time
	Serial  string // hex
	Policy  string
	TSA     string // signer certificate subject common name
	Nonce   *big.Int
	Signer  *x509.Certificate
	// ChainChecked: the signer chains to the given roots with the
	// timeStamping extended key usage at GenTime.
	ChainChecked bool
}

// Verify checks a DER TimeStampResp: granted status, a CMS signature that
// verifies, a SHA-256 messageImprint equal to want, and (with roots) a
// signer certificate that chains to roots for time stamping at genTime.
// It is shared by the worker and the offline verifier (spec s5 step 6).
func Verify(resp []byte, want [32]byte, roots *x509.CertPool) (*Token, error) {
	// The BER parser of the pkcs7 version we can use on Go 1.26 has a known
	// memory-exhaustion bug on child lengths that overrun their parent
	// (fixed upstream in a release that needs Go 1.27). A conforming TSA
	// sends DER, so anything that is not strict DER is refused before that
	// parser sees it.
	if err := strictDER(resp, 0); err != nil {
		return nil, fmt.Errorf("response is not DER: %w", err)
	}
	ts, err := timestamp.ParseResponse(resp)
	if err != nil {
		return nil, err
	}
	if len(ts.Certificates) == 0 {
		return nil, errors.New("token carries no certificates, so its signature cannot be checked")
	}
	if ts.HashAlgorithm != crypto.SHA256 {
		return nil, fmt.Errorf("messageImprint uses %v, want SHA-256", ts.HashAlgorithm)
	}
	if !bytes.Equal(ts.HashedMessage, want[:]) {
		return nil, fmt.Errorf("messageImprint %x is not the checkpoint hash %x", ts.HashedMessage, want)
	}
	p7, err := pkcs7.Parse(ts.RawToken)
	if err != nil {
		return nil, err
	}
	signer := p7.GetOnlySigner()
	if signer == nil {
		return nil, errors.New("token must have exactly one signer")
	}
	tok := &Token{GenTime: ts.Time, Policy: ts.Policy.String(), TSA: signer.Subject.CommonName, Nonce: ts.Nonce, Signer: signer}
	if ts.SerialNumber != nil {
		tok.Serial = hex.EncodeToString(ts.SerialNumber.Bytes())
	}
	if !slices.Contains(signer.ExtKeyUsage, x509.ExtKeyUsageTimeStamping) {
		return nil, errors.New("signer certificate is not for time stamping")
	}
	if roots != nil {
		inter := x509.NewCertPool()
		for _, c := range ts.Certificates {
			inter.AddCert(c)
		}
		if _, err := signer.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: ts.Time,
			KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}}); err != nil {
			return nil, fmt.Errorf("signer does not chain to the trusted TSA root: %w", err)
		}
		tok.ChainChecked = true
	}
	return tok, nil
}

// strictDER walks every TLV and requires definite, minimal lengths and
// children that exactly fill their parent. encoding/asn1 enforces the
// length rules per element; the walk enforces nesting.
func strictDER(b []byte, depth int) error {
	if depth > 32 {
		return errors.New("nesting too deep")
	}
	for len(b) > 0 {
		var v asn1.RawValue
		rest, err := asn1.Unmarshal(b, &v)
		if err != nil {
			return err
		}
		if v.IsCompound {
			if err := strictDER(v.Bytes, depth+1); err != nil {
				return err
			}
		}
		if depth == 0 && len(rest) != 0 {
			return errors.New("trailing data")
		}
		b = rest
	}
	return nil
}
