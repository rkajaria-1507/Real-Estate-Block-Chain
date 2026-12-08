package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// State is the subset of the chaincode stub the business rules need. The
// contract adapts shim.ChaincodeStubInterface to it; tests use a map. Keeping
// the rules behind this interface means they are unit-tested without a peer.
type State interface {
	GetState(key string) ([]byte, error)
	PutState(key string, value []byte) error
	CreateCompositeKey(objectType string, attributes []string) (string, error)
	TxTimestamp() (string, error) // RFC 3339 from the proposal, never time.Now()
	SubmitterMSP() (string, error)
}

// AnchorBatchRecord fingerprints ledger entries FromSeq..ToSeq of the
// off-chain hash chain (doc 03 s2.4).
type AnchorBatchRecord struct {
	State        string `json:"state"`
	FromSeq      uint64 `json:"fromSeq"`
	ToSeq        uint64 `json:"toSeq"`
	HeadHash     string `json:"headHash"`
	MerkleRoot   string `json:"merkleRoot"`
	EntryCount   uint32 `json:"entryCount"`
	SubmitterMSP string `json:"submitterMsp"`
	TxTime       string `json:"txTime"`
}

// Head is the last anchored position for a state.
type Head struct {
	LastToSeq    uint64 `json:"lastToSeq"`
	LastHeadHash string `json:"lastHeadHash"`
}

// ReportRecord lets a third party check a report PDF against the chain.
type ReportRecord struct {
	ReportID      string `json:"reportId"`
	Version       uint32 `json:"version"`
	ContentSHA256 string `json:"contentSha256"`
	LedgerSeq     uint64 `json:"ledgerSeq"`
	Status        string `json:"status"`
	IssuerMSP     string `json:"issuerMsp"`
	TxTime        string `json:"txTime"`
	ReasonHash    string `json:"reasonHash,omitempty"`
}

var (
	hexHash   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	stateCode = regexp.MustCompile(`^[A-Z]{2}$`)
	reportID  = regexp.MustCompile(`^[0-9a-f-]{36}$`)
)

// conflict errors are prefixed so the off-chain client can tell "the chain
// disagrees with you, stop" from transient failures.
func conflict(format string, args ...any) error {
	return fmt.Errorf("CONFLICT: "+format, args...)
}

func headKey(s State, state string) (string, error) {
	return s.CreateCompositeKey("head", []string{state})
}

func batchKey(s State, state string, fromSeq uint64) (string, error) {
	// zero-padded so keys sort numerically in range scans
	return s.CreateCompositeKey("batch", []string{state, fmt.Sprintf("%020d", fromSeq)})
}

func reportKey(s State, id string, version uint32) (string, error) {
	return s.CreateCompositeKey("report", []string{id, strconv.FormatUint(uint64(version), 10)})
}

func getJSON[T any](s State, key string) (*T, error) {
	b, err := s.GetState(key)
	if err != nil || b == nil {
		return nil, err
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func putJSON(s State, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.PutState(key, b)
}

// anchorBatch enforces: contiguous ranges (no gaps, no overlaps), identical
// resubmission returns the stored batch (idempotent retry), and a different
// batch for an anchored range is rejected.
func anchorBatch(s State, state string, fromSeq, toSeq uint64, headHash, merkleRoot string, count uint32) (*AnchorBatchRecord, error) {
	if !stateCode.MatchString(state) {
		return nil, errors.New("state must be a two-letter code")
	}
	if !hexHash.MatchString(headHash) || !hexHash.MatchString(merkleRoot) {
		return nil, errors.New("hashes must be 64 lowercase hex characters")
	}
	if fromSeq < 1 || toSeq < fromSeq || uint64(count) != toSeq-fromSeq+1 {
		return nil, errors.New("invalid range or entry count")
	}
	bk, err := batchKey(s, state, fromSeq)
	if err != nil {
		return nil, err
	}
	if existing, err := getJSON[AnchorBatchRecord](s, bk); err != nil {
		return nil, err
	} else if existing != nil {
		if existing.ToSeq == toSeq && existing.HeadHash == headHash && existing.MerkleRoot == merkleRoot && existing.EntryCount == count {
			return existing, nil
		}
		return nil, conflict("a different batch is already anchored from seq %d", fromSeq)
	}
	hk, err := headKey(s, state)
	if err != nil {
		return nil, err
	}
	head, err := getJSON[Head](s, hk)
	if err != nil {
		return nil, err
	}
	var last uint64
	if head != nil {
		last = head.LastToSeq
	}
	if fromSeq != last+1 {
		return nil, conflict("fromSeq %d must equal last anchored seq %d + 1", fromSeq, last)
	}
	msp, err := s.SubmitterMSP()
	if err != nil {
		return nil, err
	}
	ts, err := s.TxTimestamp()
	if err != nil {
		return nil, err
	}
	rec := &AnchorBatchRecord{State: state, FromSeq: fromSeq, ToSeq: toSeq, HeadHash: headHash,
		MerkleRoot: merkleRoot, EntryCount: count, SubmitterMSP: msp, TxTime: ts}
	if err := putJSON(s, bk, rec); err != nil {
		return nil, err
	}
	if err := putJSON(s, hk, Head{LastToSeq: toSeq, LastHeadHash: headHash}); err != nil {
		return nil, err
	}
	return rec, nil
}

func recordReport(s State, id string, version uint32, sha string, ledgerSeq uint64) (*ReportRecord, error) {
	if !reportID.MatchString(id) || !hexHash.MatchString(sha) || version == 0 || ledgerSeq == 0 {
		return nil, errors.New("invalid report arguments")
	}
	k, err := reportKey(s, id, version)
	if err != nil {
		return nil, err
	}
	if existing, err := getJSON[ReportRecord](s, k); err != nil {
		return nil, err
	} else if existing != nil {
		if existing.ContentSHA256 == sha && existing.LedgerSeq == ledgerSeq {
			return existing, nil
		}
		return nil, conflict("report %s v%d is already recorded with different content", id, version)
	}
	msp, err := s.SubmitterMSP()
	if err != nil {
		return nil, err
	}
	ts, err := s.TxTimestamp()
	if err != nil {
		return nil, err
	}
	rec := &ReportRecord{ReportID: id, Version: version, ContentSHA256: sha, LedgerSeq: ledgerSeq,
		Status: "issued", IssuerMSP: msp, TxTime: ts}
	return rec, putJSON(s, k, rec)
}

func withdrawReport(s State, id string, version uint32, reasonHash string) (*ReportRecord, error) {
	if !hexHash.MatchString(reasonHash) {
		return nil, errors.New("reason hash must be 64 lowercase hex characters")
	}
	k, err := reportKey(s, id, version)
	if err != nil {
		return nil, err
	}
	rec, err := getJSON[ReportRecord](s, k)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("report %s v%d not found", id, version)
	}
	if rec.Status == "withdrawn" && rec.ReasonHash == reasonHash {
		return rec, nil
	}
	if rec.Status != "issued" {
		return nil, conflict("report %s v%d is %s", id, version, rec.Status)
	}
	msp, err := s.SubmitterMSP()
	if err != nil {
		return nil, err
	}
	if msp != rec.IssuerMSP {
		return nil, errors.New("only the issuing organisation can withdraw a report")
	}
	ts, err := s.TxTimestamp()
	if err != nil {
		return nil, err
	}
	rec.Status, rec.ReasonHash, rec.TxTime = "withdrawn", reasonHash, ts
	return rec, putJSON(s, k, rec)
}
