package proof

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm/anchorcontract"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/jcs"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
)

// Step outcomes.
const (
	Pass = "pass"
	Fail = "fail"
	Skip = "skip" // could not be checked with what was given
)

// Step is the outcome of one of the seven verification steps.
type Step struct {
	N      int    `json:"step"`
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail"`
}

// Report is the outcome of verifying a bundle.
type Report struct {
	Steps []Step `json:"steps"`
}

// Failed reports whether any step failed.
func (r Report) Failed() bool {
	for _, s := range r.Steps {
		if s.Result == Fail {
			return true
		}
	}
	return false
}

// Complete reports whether every step passed.
func (r Report) Complete() bool {
	for _, s := range r.Steps {
		if s.Result != Pass {
			return false
		}
	}
	return true
}

// EVMReader is the read-only JSON-RPC surface step 7 needs; any public RPC.
type EVMReader interface {
	ethereum.ContractCaller
	ChainID(ctx context.Context) (*big.Int, error)
	TransactionReceipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error)
}

// VerifyOptions supplies what the offline steps cannot know.
type VerifyOptions struct {
	File     []byte         // the document itself (step 1); nil: not given
	Keys     *LedgerKeys    // published keys (step 5); nil: signature not checked
	TSARoots *x509.CertPool // trusted TSA roots (step 6); nil: chain not checked
	RPC      EVMReader      // step 7; nil: not checked
}

// Verify runs the seven steps of anchoring spec s5. Each step is
// independent, so one failure does not hide the others.
func Verify(ctx context.Context, b *Bundle, o VerifyOptions) Report {
	var r Report
	add := func(n int, name, result, format string, args ...any) {
		r.Steps = append(r.Steps, Step{N: n, Name: name, Result: result, Detail: fmt.Sprintf(format, args...)})
	}
	if b.V != BundleVersion {
		add(0, "bundle format", Fail, "unsupported bundle version %d", b.V)
		return r
	}

	// Payload, canonical, shared by steps 1 and 2.
	var payload map[string]any
	var payloadErr error
	if len(b.Payload) > 0 {
		v, err := jcs.Parse(b.Payload)
		m, ok := v.(map[string]any)
		switch {
		case err != nil:
			payloadErr = err
		case !ok:
			payloadErr = errors.New("payload is not a JSON object")
		default:
			payload = m
		}
	}

	// 1. SHA-256(file) == payload.content_sha256 == subject.file_sha256
	const s1 = "file hash matches the recorded payload"
	switch {
	case b.Subject == nil || payload == nil:
		add(1, s1, Skip, "bundle has no subject or payload (a bare ledger entry)")
	default:
		recorded, _ := payload["contentSha256"].(string)
		if recorded == "" {
			recorded, _ = payload["content_sha256"].(string)
		}
		switch {
		case recorded == "" || !strings.EqualFold(recorded, b.Subject.FileSHA256):
			add(1, s1, Fail, "payload content hash %q differs from subject.file_sha256 %q", recorded, b.Subject.FileSHA256)
		case o.File == nil:
			add(1, s1, Skip, "payload and subject agree (%s); pass --file to check the document itself", recorded)
		default:
			sum := sha256.Sum256(o.File)
			if got := hex.EncodeToString(sum[:]); strings.EqualFold(got, recorded) {
				add(1, s1, Pass, "SHA-256(file) = %s", got)
			} else {
				add(1, s1, Fail, "SHA-256(file) = %s, recorded %s: this is not the recorded document", got, recorded)
			}
		}
	}

	// 2. SHA-256(JCS(payload)) == entry.payload_sha256
	const s2 = "payload hash matches the ledger entry"
	switch {
	case payloadErr != nil:
		add(2, s2, Fail, "payload: %v", payloadErr)
	case payload == nil:
		add(2, s2, Skip, "bundle carries no payload")
	default:
		canon, err := jcs.Marshal(payload)
		sum := sha256.Sum256(canon)
		if err == nil && hex.EncodeToString(sum[:]) == strings.ToLower(b.Entry.PayloadSHA256) {
			add(2, s2, Pass, "SHA-256(JCS(payload)) = %s", b.Entry.PayloadSHA256)
		} else {
			add(2, s2, Fail, "SHA-256(JCS(payload)) = %x, entry says %s (%v)", sum, b.Entry.PayloadSHA256, err)
		}
	}

	// 3. entry_hash recomputed with the doc 03 encoding
	const s3 = "ledger entry hash recomputes"
	entryHash, err3 := func() ([32]byte, error) {
		ph, err := hex32(b.Entry.PayloadSHA256)
		if err != nil {
			return [32]byte{}, err
		}
		prev, err := hex32(b.Entry.PrevHash)
		if err != nil {
			return [32]byte{}, err
		}
		claimed, err := hex32(b.Entry.EntryHash)
		if err != nil {
			return [32]byte{}, err
		}
		h, err := ledger.ComputeHash(prev, b.Entry.Seq, b.Entry.RecordedAt, b.Entry.EntityType, b.Entry.EntityID, b.Entry.Event, ph)
		if err != nil {
			return [32]byte{}, err
		}
		if h != claimed {
			return [32]byte{}, fmt.Errorf("recomputed %x, bundle says %s", h, b.Entry.EntryHash)
		}
		return h, nil
	}()
	if err3 != nil {
		add(3, s3, Fail, "%v", err3)
	} else {
		add(3, s3, Pass, "entry %d hash %x", b.Entry.Seq, entryHash)
	}

	// The body is needed by steps 4 to 7.
	body, bodyErr := chain.ParseBody(b.Checkpoint.Body)
	cpHash := sha256.Sum256(b.Checkpoint.Body)

	// 4. RFC 6962 inclusion of entry_hash at leaf_index in tree_size -> merkle_root
	const s4 = "entry is in the checkpoint's Merkle tree"
	switch {
	case bodyErr != nil:
		add(4, s4, Fail, "checkpoint body: %v", bodyErr)
	case err3 != nil:
		add(4, s4, Fail, "entry hash did not verify (step 3)")
	case int64(b.Inclusion.LeafIndex) != b.Entry.Seq-body.FromSeq || b.Inclusion.TreeSize != body.EntryCount:
		add(4, s4, Fail, "leaf %d of %d does not place seq %d in checkpoint %d..%d",
			b.Inclusion.LeafIndex, b.Inclusion.TreeSize, b.Entry.Seq, body.FromSeq, body.ToSeq)
	default:
		path := make([][32]byte, len(b.Inclusion.AuditPath))
		var perr error
		for i, p := range b.Inclusion.AuditPath {
			if path[i], perr = hex32(p); perr != nil {
				break
			}
		}
		if perr == nil && ledger.VerifyMerkleProof(entryHash, b.Inclusion.LeafIndex, b.Inclusion.TreeSize, path, body.MerkleRoot) {
			add(4, s4, Pass, "audit path of %d hashes leads to root %x", len(path), body.MerkleRoot)
		} else {
			add(4, s4, Fail, "audit path does not lead to merkle_root %x", body.MerkleRoot)
		}
	}

	// 5. checkpoint hash and signature
	const s5 = "checkpoint hash and signature"
	func() {
		if bodyErr != nil {
			add(5, s5, Fail, "checkpoint body: %v", bodyErr)
			return
		}
		if hex.EncodeToString(cpHash[:]) != strings.ToLower(b.Checkpoint.Hash) {
			add(5, s5, Fail, "SHA-256(body) = %x, bundle says %s", cpHash, b.Checkpoint.Hash)
			return
		}
		if o.Keys == nil {
			add(5, s5, Skip, "hash %x checks; pass --keys ledger-keys.json to check the signature", cpHash)
			return
		}
		key := findKey(o.Keys, b.Checkpoint.Sig.KeyID)
		if key == nil || key.Alg != chain.Alg || b.Checkpoint.Sig.Alg != chain.Alg {
			add(5, s5, Fail, "key %q (%s) is not a published %s key", b.Checkpoint.Sig.KeyID, b.Checkpoint.Sig.Alg, chain.Alg)
			return
		}
		if body.IssuedAt.Before(key.ValidFrom) || (key.ValidTo != nil && !body.IssuedAt.Before(*key.ValidTo)) {
			add(5, s5, Fail, "key %s was not valid at issued_at %s", key.KeyID, body.IssuedAt.Format("2006-01-02T15:04:05Z"))
			return
		}
		pub, err := parsePEMKey(key.PublicKeyPEM)
		if err != nil {
			add(5, s5, Fail, "published key %s: %v", key.KeyID, err)
			return
		}
		sig, err := base64.StdEncoding.DecodeString(b.Checkpoint.Sig.Value)
		if err != nil || !chain.VerifySignature(pub, cpHash, sig) {
			add(5, s5, Fail, "signature does not verify under key %s", key.KeyID)
			return
		}
		add(5, s5, Pass, "hash %x signed by %s, valid at %s", cpHash, key.KeyID, body.IssuedAt.Format("2006-01-02T15:04:05Z"))
	}()

	// 6. RFC 3161 token
	const s6 = "RFC 3161 timestamp"
	stamps := 0
	for _, w := range b.Witnesses {
		if w.Type != chain.MethodRFC3161 {
			continue
		}
		stamps++
		der, err := base64.StdEncoding.DecodeString(w.TokenDERB64)
		if err != nil {
			add(6, s6, Fail, "token is not base64")
			continue
		}
		tok, err := tsa.Verify(der, cpHash, o.TSARoots)
		switch {
		case err != nil:
			add(6, s6, Fail, "%v", err)
		case !tok.ChainChecked:
			add(6, s6, Skip, "imprint = checkpoint hash and signature by %q verify, genTime %s; pass --tsa-roots to check the CA chain",
				tok.TSA, tok.GenTime.UTC().Format("2006-01-02T15:04:05Z"))
		default:
			add(6, s6, Pass, "stamped by %q at %s, chained to a trusted root", tok.TSA, tok.GenTime.UTC().Format("2006-01-02T15:04:05Z"))
		}
	}
	if stamps == 0 {
		add(6, s6, Skip, "bundle has no RFC 3161 witness")
	}

	// 7. anchoredAt(checkpoint hash) on the named chain and contract
	const s7 = "public chain anchor"
	anchors := 0
	for _, w := range b.Witnesses {
		if w.Type != chain.MethodEVM {
			continue
		}
		anchors++
		if o.RPC == nil {
			add(7, s7, Skip, "chain %d contract %s tx %s; pass --rpc to check it", w.ChainID, w.Contract, w.TxHash)
			continue
		}
		if err := verifyEVM(ctx, o.RPC, w, cpHash, o.Keys); err != nil {
			add(7, s7, Fail, "%v", err)
		} else {
			add(7, s7, Pass, "anchoredAt != 0 on chain %d contract %s; Anchored event in tx %s from %s",
				w.ChainID, w.Contract, w.TxHash, w.Submitter)
		}
	}
	if anchors == 0 {
		add(7, s7, Skip, "bundle has no EVM witness")
	}
	for _, w := range b.Witnesses {
		if w.Type == chain.MethodSimulated {
			add(7, "simulated witness", Skip, "a development stand-in (%s); it proves nothing", w.Ref)
		}
	}
	return r
}

func verifyEVM(ctx context.Context, rpc EVMReader, w BundleWitness, h [32]byte, keys *LedgerKeys) error {
	id, err := rpc.ChainID(ctx)
	if err != nil {
		return fmt.Errorf("chain id: %w", err)
	}
	if id.Int64() != w.ChainID {
		return fmt.Errorf("RPC serves chain %d, bundle names %d", id.Int64(), w.ChainID)
	}
	if !common.IsHexAddress(w.Contract) {
		return fmt.Errorf("contract %q is not an address", w.Contract)
	}
	contract := common.HexToAddress(w.Contract)
	at, err := evm.AnchoredAt(ctx, rpc, contract, h, nil)
	if err != nil {
		return err
	}
	if at == 0 {
		return fmt.Errorf("anchoredAt(%x) is 0: not anchored on this contract", h)
	}
	if keys != nil {
		listed := false
		for _, s := range keys.EVM {
			if s.ChainID == w.ChainID && strings.EqualFold(s.Contract, w.Contract) && strings.EqualFold(s.Submitter, w.Submitter) {
				listed = true
			}
		}
		if !listed {
			return fmt.Errorf("submitter %s is not published for chain %d contract %s", w.Submitter, w.ChainID, w.Contract)
		}
	}
	if w.TxHash == "" {
		return nil // anchored by a transaction the operator did not record; anchoredAt is the evidence
	}
	rc, err := rpc.TransactionReceipt(ctx, common.HexToHash(w.TxHash))
	if err != nil {
		return fmt.Errorf("receipt %s: %w", w.TxHash, err)
	}
	if rc.Status != types.ReceiptStatusSuccessful {
		return fmt.Errorf("transaction %s failed", w.TxHash)
	}
	if w.BlockNumber != 0 && rc.BlockNumber.Uint64() != w.BlockNumber {
		return fmt.Errorf("transaction is in block %d, bundle says %d", rc.BlockNumber.Uint64(), w.BlockNumber)
	}
	abi := anchorcontract.NewCheckpointAnchor()
	for _, l := range rc.Logs {
		if l.Address != contract {
			continue
		}
		ev, err := abi.UnpackAnchoredEvent(l)
		if err != nil || ev.CheckpointHash != h {
			continue
		}
		if !strings.EqualFold(ev.Submitter.Hex(), w.Submitter) {
			return fmt.Errorf("the Anchored event names submitter %s, bundle says %s", ev.Submitter.Hex(), w.Submitter)
		}
		return nil
	}
	return fmt.Errorf("transaction %s has no Anchored(%x) event from %s", w.TxHash, h, w.Contract)
}

func findKey(k *LedgerKeys, id string) *PublishedKey {
	for i := range k.Keys {
		if k.Keys[i].KeyID == id {
			return &k.Keys[i]
		}
	}
	return nil
}

func parsePEMKey(s string) (*ecdsa.PublicKey, error) {
	blk, _ := pem.Decode([]byte(s))
	if blk == nil || blk.Type != "PUBLIC KEY" {
		return nil, errors.New("not a PEM public key")
	}
	return chain.ParsePublicKeyDER(blk.Bytes)
}

func hex32(s string) ([32]byte, error) {
	var out [32]byte
	d, err := hex.DecodeString(s)
	if err != nil || len(d) != 32 {
		return out, fmt.Errorf("%q is not a 32-byte hex hash", s)
	}
	copy(out[:], d)
	return out, nil
}

// ParseBundle reads bundle JSON strictly (unknown fields are refused, so a
// typo cannot silently drop a check).
func ParseBundle(raw []byte) (*Bundle, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var b Bundle
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("bundle: %w", err)
	}
	return &b, nil
}
