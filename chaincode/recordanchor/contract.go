// Command recordanchor is the Hyperledger Fabric chaincode that witnesses the
// platform's off-chain hash chain (doc 03 s2.4). It stores fingerprints only:
// hashes, sequence numbers and ids. Never documents, never personal data.
//
// Determinism rules (endorsing peers must compute identical results): no
// time.Now, no randomness, no map iteration order in outputs, no I/O. Time
// comes from the transaction timestamp and identity from the client cert.
package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// RecordAnchor is the contract.
type RecordAnchor struct {
	contractapi.Contract
}

type stubState struct {
	ctx contractapi.TransactionContextInterface
}

func (s stubState) GetState(k string) ([]byte, error) { return s.ctx.GetStub().GetState(k) }
func (s stubState) PutState(k string, v []byte) error { return s.ctx.GetStub().PutState(k, v) }
func (s stubState) CreateCompositeKey(t string, a []string) (string, error) {
	return s.ctx.GetStub().CreateCompositeKey(t, a)
}
func (s stubState) TxTimestamp() (string, error) {
	ts, err := s.ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return "", err
	}
	return ts.AsTime().UTC().Format(time.RFC3339Nano), nil
}
func (s stubState) SubmitterMSP() (string, error) { return s.ctx.GetClientIdentity().GetMSPID() }

func parseU64(name, v string) (uint64, error) {
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return n, nil
}

// AnchorBatch records a batch. Arguments are strings so the off-chain client
// and the peer CLI pass them identically.
func (c *RecordAnchor) AnchorBatch(ctx contractapi.TransactionContextInterface,
	state, fromSeq, toSeq, headHash, merkleRoot, entryCount string) (*AnchorBatchRecord, error) {
	from, err := parseU64("fromSeq", fromSeq)
	if err != nil {
		return nil, err
	}
	to, err := parseU64("toSeq", toSeq)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(entryCount, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("entryCount must be an integer")
	}
	return anchorBatch(stubState{ctx}, state, from, to, headHash, merkleRoot, uint32(n))
}

// GetBatch returns the batch that starts at fromSeq.
func (c *RecordAnchor) GetBatch(ctx contractapi.TransactionContextInterface, state, fromSeq string) (*AnchorBatchRecord, error) {
	from, err := parseU64("fromSeq", fromSeq)
	if err != nil {
		return nil, err
	}
	s := stubState{ctx}
	k, err := batchKey(s, state, from)
	if err != nil {
		return nil, err
	}
	return getJSON[AnchorBatchRecord](s, k)
}

// GetHead returns the last anchored position for a state.
func (c *RecordAnchor) GetHead(ctx contractapi.TransactionContextInterface, state string) (*Head, error) {
	s := stubState{ctx}
	k, err := headKey(s, state)
	if err != nil {
		return nil, err
	}
	return getJSON[Head](s, k)
}

// RecordReport records an issued report's fingerprint; write-once per version.
func (c *RecordAnchor) RecordReport(ctx contractapi.TransactionContextInterface, reportID, version, sha256Hex, ledgerSeq string) (*ReportRecord, error) {
	v, err := strconv.ParseUint(version, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("version must be an integer")
	}
	seq, err := parseU64("ledgerSeq", ledgerSeq)
	if err != nil {
		return nil, err
	}
	return recordReport(stubState{ctx}, reportID, uint32(v), sha256Hex, seq)
}

// WithdrawReport marks a report withdrawn; the reason text stays off-chain.
func (c *RecordAnchor) WithdrawReport(ctx contractapi.TransactionContextInterface, reportID, version, reasonHash string) (*ReportRecord, error) {
	v, err := strconv.ParseUint(version, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("version must be an integer")
	}
	return withdrawReport(stubState{ctx}, reportID, uint32(v), reasonHash)
}

// GetReport returns a report record.
func (c *RecordAnchor) GetReport(ctx contractapi.TransactionContextInterface, reportID, version string) (*ReportRecord, error) {
	v, err := strconv.ParseUint(version, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("version must be an integer")
	}
	s := stubState{ctx}
	k, err := reportKey(s, reportID, uint32(v))
	if err != nil {
		return nil, err
	}
	return getJSON[ReportRecord](s, k)
}

func main() {
	cc, err := contractapi.NewChaincode(&RecordAnchor{})
	if err != nil {
		panic(fmt.Sprintf("create chaincode: %v", err))
	}
	cc.Info.Title = "recordanchor"
	cc.Info.Version = "0.1.0"
	if err := cc.Start(); err != nil {
		panic(fmt.Sprintf("start chaincode: %v", err))
	}
}
