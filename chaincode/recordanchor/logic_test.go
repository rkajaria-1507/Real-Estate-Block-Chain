package main

import (
	"strings"
	"testing"
)

type memState struct {
	kv  map[string][]byte
	msp string
}

func newMem() *memState { return &memState{kv: map[string][]byte{}, msp: "PlatformMSP"} }

func (m *memState) GetState(k string) ([]byte, error) { return m.kv[k], nil }
func (m *memState) PutState(k string, v []byte) error { m.kv[k] = v; return nil }
func (m *memState) CreateCompositeKey(t string, a []string) (string, error) {
	return "\x00" + t + "\x00" + strings.Join(a, "\x00") + "\x00", nil
}
func (m *memState) TxTimestamp() (string, error)  { return "2026-12-08T00:00:00Z", nil }
func (m *memState) SubmitterMSP() (string, error) { return m.msp, nil }

var (
	h1 = strings.Repeat("a", 64)
	h2 = strings.Repeat("b", 64)
	h3 = strings.Repeat("c", 64)
)

func TestAnchorBatchContiguityAndIdempotency(t *testing.T) {
	s := newMem()
	if _, err := anchorBatch(s, "WB", 2, 3, h1, h2, 2); err == nil || !strings.Contains(err.Error(), "CONFLICT") {
		t.Fatalf("first batch must start at 1, got %v", err)
	}
	rec, err := anchorBatch(s, "WB", 1, 3, h1, h2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if rec.SubmitterMSP != "PlatformMSP" || rec.TxTime == "" {
		t.Fatalf("identity and time must come from the stub: %+v", rec)
	}
	// identical retry succeeds and returns the original
	again, err := anchorBatch(s, "WB", 1, 3, h1, h2, 3)
	if err != nil || again.TxTime != rec.TxTime {
		t.Fatalf("identical retry should be idempotent: %v", err)
	}
	// a different batch for the same range is a conflict
	if _, err := anchorBatch(s, "WB", 1, 4, h3, h2, 4); err == nil || !strings.Contains(err.Error(), "CONFLICT") {
		t.Fatalf("different batch over an anchored range must conflict, got %v", err)
	}
	// gap
	if _, err := anchorBatch(s, "WB", 5, 6, h1, h2, 2); err == nil {
		t.Fatal("gap must be rejected")
	}
	// overlap
	if _, err := anchorBatch(s, "WB", 3, 6, h1, h2, 4); err == nil {
		t.Fatal("overlap must be rejected")
	}
	if _, err := anchorBatch(s, "WB", 4, 6, h3, h1, 3); err != nil {
		t.Fatalf("next contiguous batch: %v", err)
	}
	// states are independent
	if _, err := anchorBatch(s, "OD", 1, 1, h1, h1, 1); err != nil {
		t.Fatalf("other state: %v", err)
	}
}

func TestAnchorBatchValidation(t *testing.T) {
	s := newMem()
	cases := []struct {
		name              string
		state, head, root string
		from, to          uint64
		count             uint32
	}{
		{"uppercase hex", "WB", strings.ToUpper(h1), h2, 1, 1, 1},
		{"short hash", "WB", "abc", h2, 1, 1, 1},
		{"bad state", "wb", h1, h2, 1, 1, 1},
		{"count mismatch", "WB", h1, h2, 1, 3, 2},
		{"reversed range", "WB", h1, h2, 3, 1, 1},
		{"zero from", "WB", h1, h2, 0, 0, 1},
	}
	for _, c := range cases {
		if _, err := anchorBatch(s, c.state, c.from, c.to, c.head, c.root, c.count); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}

func TestReportLifecycle(t *testing.T) {
	s := newMem()
	id := "0190f3a2-0000-7000-8000-000000000001"
	if _, err := recordReport(s, id, 1, h1, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := recordReport(s, id, 1, h1, 10); err != nil {
		t.Fatalf("identical record must be idempotent: %v", err)
	}
	if _, err := recordReport(s, id, 1, h2, 10); err == nil {
		t.Fatal("rewriting a report version must fail")
	}
	s.msp = "OtherMSP"
	if _, err := withdrawReport(s, id, 1, h3); err == nil {
		t.Fatal("only the issuer may withdraw")
	}
	s.msp = "PlatformMSP"
	rec, err := withdrawReport(s, id, 1, h3)
	if err != nil || rec.Status != "withdrawn" {
		t.Fatalf("withdraw: %v %+v", err, rec)
	}
	if _, err := withdrawReport(s, id, 1, h1); err == nil {
		t.Fatal("withdrawn report cannot be withdrawn again with a different reason")
	}
}
