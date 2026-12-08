package blob

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFSStoreRoundTripAndTamper(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	s, err := NewFSStore(dir, key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	body := []byte("%PDF-1.4 hello")
	st, err := s.Put(ctx, "obj/01a25343-67dd-75d5-8531-8e9e6ad64c64", bytes.NewReader(body), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.MediaType != "application/pdf" || st.Size != int64(len(body)) {
		t.Fatalf("stored = %+v", st)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "obj", "01a25343-67dd-75d5-8531-8e9e6ad64c64"))
	if bytes.Contains(raw, []byte("hello")) {
		t.Fatal("content must be encrypted at rest")
	}
	got, err := s.Get(ctx, st.Key)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("round trip failed: %v", err)
	}
	// flip one byte of ciphertext: GCM must refuse it
	raw[len(raw)-1] ^= 1
	_ = os.WriteFile(filepath.Join(dir, "obj", "01a25343-67dd-75d5-8531-8e9e6ad64c64"), raw, 0o600)
	if _, err := s.Get(ctx, st.Key); err == nil {
		t.Fatal("tampered ciphertext must not decrypt")
	}
}

func TestFSStoreRejects(t *testing.T) {
	s, _ := NewFSStore(t.TempDir(), bytes.Repeat([]byte{1}, 32), "k1")
	ctx := context.Background()
	if _, err := s.Put(ctx, "../etc/passwd", bytes.NewReader([]byte("%PDF-")), 100); err == nil {
		t.Fatal("path traversal key must be rejected")
	}
	if _, err := s.Put(ctx, "obj/01a25343-67dd-75d5-8531-8e9e6ad64c65", bytes.NewReader([]byte("<html><script>")), 100); err == nil {
		t.Fatal("HTML must be rejected whatever the client claims")
	}
	if _, err := s.Put(ctx, "obj/01a25343-67dd-75d5-8531-8e9e6ad64c66", bytes.NewReader(bytes.Repeat([]byte("%PDF-"), 100)), 100); err == nil {
		t.Fatal("oversize upload must be rejected")
	}
}
