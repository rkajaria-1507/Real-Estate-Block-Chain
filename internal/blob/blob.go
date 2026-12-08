// Package blob stores document bytes, encrypted, outside the database.
//
// The Store interface is what services use; FSStore is the local-disk
// implementation used by the prototype and docker-compose. An S3/MinIO
// implementation slots in behind the same interface (doc 01 s5).
package blob

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// Stored describes an object after Put.
type Stored struct {
	Key           string
	SHA256        [32]byte // of the plaintext
	Size          int64
	EncryptionKID string
	MediaType     string // sniffed from the content, not taken from the client
}

// Store is the object-store contract.
type Store interface {
	// Put reads at most maxBytes from r, encrypts and stores it under key.
	Put(ctx context.Context, key string, r io.Reader, maxBytes int64) (Stored, error)
	// Get returns the decrypted content. GCM authentication means tampered
	// ciphertext fails here instead of returning altered bytes.
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	// Walk calls fn for every stored key with its modification time.
	Walk(ctx context.Context, fn func(key string, modTime time.Time) error) error
}

var keyPattern = regexp.MustCompile(`^[a-z]+/[0-9a-f-]{36}$`)

// FSStore writes encrypted objects under a directory.
//
// Envelope encryption: every object gets a fresh 256-bit data key; the data
// key is wrapped with the master key (from config, a KMS later). Both layers
// are AES-256-GCM, and the object key is bound in as additional data so an
// attacker with disk access cannot swap two files' contents unnoticed.
type FSStore struct {
	dir    string
	master cipher.AEAD
	kid    string
}

// NewFSStore creates the directory if needed.
func NewFSStore(dir string, masterKey []byte, kid string) (*FSStore, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("blob: master key must be 32 bytes")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	aead, err := newGCM(masterKey)
	if err != nil {
		return nil, err
	}
	return &FSStore{dir: dir, master: aead, kid: kid}, nil
}

var magic = []byte("REB1")

// AllowedMediaTypes are the document types the portal accepts.
var AllowedMediaTypes = map[string]bool{
	"application/pdf": true,
	"image/jpeg":      true,
	"image/png":       true,
}

func (s *FSStore) path(key string) (string, error) {
	if !keyPattern.MatchString(key) {
		return "", fmt.Errorf("blob: invalid key %q", key)
	}
	return filepath.Join(s.dir, filepath.FromSlash(key)), nil
}

// Put implements Store. The whole object is held in memory; uploads are
// capped (MAX_UPLOAD_BYTES, 20 MB default) so this is bounded. Switch to
// chunked encryption before raising the cap substantially.
func (s *FSStore) Put(ctx context.Context, key string, r io.Reader, maxBytes int64) (Stored, error) {
	p, err := s.path(key)
	if err != nil {
		return Stored{}, err
	}
	plain, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Stored{}, fmt.Errorf("blob: read upload: %w", err)
	}
	if int64(len(plain)) > maxBytes {
		return Stored{}, apperr.TooLarge("file is larger than %d MB", maxBytes>>20)
	}
	if len(plain) == 0 {
		return Stored{}, apperr.Invalid("file is empty")
	}
	media := sniff(plain)
	if !AllowedMediaTypes[media] {
		return Stored{}, apperr.Invalid("only PDF, JPEG and PNG files are accepted")
	}
	if err := ctx.Err(); err != nil {
		return Stored{}, err
	}

	dataKey := make([]byte, 32)
	if _, err := rand.Read(dataKey); err != nil {
		return Stored{}, err
	}
	wrapped, err := seal(s.master, dataKey, []byte(key))
	if err != nil {
		return Stored{}, err
	}
	dk, err := newGCM(dataKey)
	if err != nil {
		return Stored{}, err
	}
	body, err := seal(dk, plain, []byte(key))
	if err != nil {
		return Stored{}, err
	}

	var buf bytes.Buffer
	buf.Write(magic)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(s.kid)))
	buf.WriteString(s.kid)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(wrapped)))
	buf.Write(wrapped)
	buf.Write(body)

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Stored{}, err
	}
	// write-then-rename so a crash never leaves a half-written object
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return Stored{}, err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return Stored{}, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return Stored{}, err
	}
	if err := tmp.Close(); err != nil {
		return Stored{}, err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return Stored{}, err
	}
	return Stored{Key: key, SHA256: sha256.Sum256(plain), Size: int64(len(plain)), EncryptionKID: s.kid, MediaType: media}, nil
}

// Get implements Store.
func (s *FSStore) Get(_ context.Context, key string) ([]byte, error) {
	p, err := s.path(key)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperr.NotFound("document content is no longer available")
	}
	if err != nil {
		return nil, err
	}
	rd := bytes.NewReader(raw)
	hdr := make([]byte, len(magic))
	if _, err := io.ReadFull(rd, hdr); err != nil || !bytes.Equal(hdr, magic) {
		return nil, errors.New("blob: bad header")
	}
	kid, err := readLV(rd)
	if err != nil {
		return nil, err
	}
	if string(kid) != s.kid {
		// key rotation would look the KEK up by id; one key for now
		return nil, fmt.Errorf("blob: object encrypted with unknown key %q", kid)
	}
	wrapped, err := readLV(rd)
	if err != nil {
		return nil, err
	}
	dataKey, err := open(s.master, wrapped, []byte(key))
	if err != nil {
		return nil, fmt.Errorf("blob: unwrap data key: %w", err)
	}
	dk, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}
	rest, _ := io.ReadAll(rd)
	return open(dk, rest, []byte(key))
}

// Delete implements Store. Deleting a missing object is not an error.
func (s *FSStore) Delete(_ context.Context, key string) error {
	p, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Walk implements Store.
func (s *FSStore) Walk(ctx context.Context, fn func(key string, modTime time.Time) error) error {
	return filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if !keyPattern.MatchString(key) {
			return nil // temp files and anything foreign
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return fn(key, info.ModTime())
	})
}

func readLV(r io.Reader) ([]byte, error) {
	var n uint16
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return nil, errors.New("blob: truncated header")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, errors.New("blob: truncated header")
	}
	return b, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seal(a cipher.AEAD, plain, ad []byte) ([]byte, error) {
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, plain, ad), nil
}

func open(a cipher.AEAD, sealed, ad []byte) ([]byte, error) {
	if len(sealed) < a.NonceSize() {
		return nil, errors.New("blob: ciphertext too short")
	}
	return a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], ad)
}
