package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A fixed vector pins the encoding: if anyone changes field order, widths or
// prefixes, every historical hash would stop verifying, so this must fail.
func TestComputeHashVector(t *testing.T) {
	var prev [32]byte
	payload := sha256.Sum256([]byte("x"))
	at := time.Date(2026, 12, 1, 10, 30, 0, 123456000, time.UTC)
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	h, err := ComputeHash(prev, 1, at, "test", id, "recorded", payload)
	if err != nil {
		t.Fatal(err)
	}
	// Independently assembled byte string for the same inputs.
	buf := make([]byte, 0, 128)
	buf = append(buf, prev[:]...)
	buf = append(buf, 0, 0, 0, 0, 0, 0, 0, 1)
	micros := at.UnixMicro()
	for i := 7; i >= 0; i-- {
		buf = append(buf, byte(micros>>(8*i)))
	}
	buf = append(buf, 0, 4)
	buf = append(buf, "test"...)
	buf = append(buf, id[:]...)
	buf = append(buf, 0, 8)
	buf = append(buf, "recorded"...)
	buf = append(buf, payload[:]...)
	want := sha256.Sum256(buf)
	if h != want {
		t.Fatalf("hash = %x, want %x", h, want)
	}
}

func TestComputeHashIsInjectiveOnFieldBoundaries(t *testing.T) {
	var prev, payload [32]byte
	at := time.Unix(0, 0)
	id := uuid.New()
	a, _ := ComputeHash(prev, 1, at, "ab", id, "c", payload)
	b, _ := ComputeHash(prev, 1, at, "a", id, "bc", payload)
	if a == b {
		t.Fatal("moving a byte between fields must change the hash (length prefixes)")
	}
}

func TestPayloadHashCanonical(t *testing.T) {
	h1, b1, err := PayloadHash(map[string]any{"b": "2", "a": "<x&y>", "n": 5})
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != `{"a":"<x&y>","b":"2","n":5}` {
		t.Fatalf("canonical form = %s", b1)
	}
	h2, _, _ := PayloadHash(map[string]any{"n": 5, "a": "<x&y>", "b": "2"})
	if h1 != h2 {
		t.Fatal("key order must not matter")
	}
	if _, _, err := PayloadHash(map[string]any{"f": 1.5}); err == nil {
		t.Fatal("floats must be rejected")
	}
	if _, _, err := PayloadHash(map[string]any{"t": time.Now()}); err == nil {
		t.Fatal("unsupported types must be rejected")
	}
	// RFC 8785: U+2028 stays literal (encoding/json escapes it) and keys sort
	// by UTF-16 code units, so "\uE000" sorts after "\U0001F600".
	_, b3, err := PayloadHash(map[string]any{"\uE000": "x", "\U0001F600": "a\u2028b"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"\U0001F600\":\"a\u2028b\",\"\uE000\":\"x\"}"; string(b3) != want {
		t.Fatalf("canonical form = %q, want %q", b3, want)
	}
}

func TestMerkleProofsAllSizes(t *testing.T) {
	for n := 1; n <= 33; n++ {
		leaves := make([][32]byte, n)
		for i := range leaves {
			leaves[i] = sha256.Sum256([]byte{byte(i), byte(n)})
		}
		root := MerkleRoot(leaves)
		for i := range leaves {
			p := MerkleProof(leaves, i)
			if !VerifyMerkleProof(leaves[i], i, n, p, root) {
				t.Fatalf("n=%d i=%d: proof does not verify", n, i)
			}
			// a proof must not verify a different leaf or position
			other := sha256.Sum256([]byte("other"))
			if VerifyMerkleProof(other, i, n, p, root) {
				t.Fatalf("n=%d i=%d: proof verified a wrong leaf", n, i)
			}
			if n > 1 && VerifyMerkleProof(leaves[i], (i+1)%n, n, p, root) {
				t.Fatalf("n=%d i=%d: proof verified at the wrong index", n, i)
			}
		}
	}
}

func TestMerkleRFC6962EmptyAndSingle(t *testing.T) {
	empty := MerkleRoot(nil)
	if hex.EncodeToString(empty[:]) != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatal("empty tree must hash to SHA-256 of the empty string")
	}
	leaf := sha256.Sum256([]byte("a"))
	if MerkleRoot([][32]byte{leaf}) != leafHash(leaf) {
		t.Fatal("single leaf root is the leaf hash")
	}
}
