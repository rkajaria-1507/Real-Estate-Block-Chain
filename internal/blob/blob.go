// Package blob stores document bytes, encrypted, outside the business tables.
//
// The Store interface is what services use. FSStore is the local-disk
// implementation used by docker-compose; PGStore keeps objects in Postgres for
// hosts without durable disk (the Vercel demo). An S3/MinIO implementation
// slots in behind the same interface (doc 01 s5).
package blob

import (
	"context"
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

// FSStore writes encrypted objects under a directory, using the shared
// envelope format (see envelope.go).
type FSStore struct {
	dir string
	env *envelope
}

// NewFSStore creates the directory if needed.
func NewFSStore(dir string, masterKey []byte, kid string) (*FSStore, error) {
	env, err := newEnvelope(masterKey, kid)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &FSStore{dir: dir, env: env}, nil
}

// AllowedMediaTypes are the document types the platform accepts (scanned
// deeds arrive as PDF, JPEG, PNG or TIFF).
var AllowedMediaTypes = map[string]bool{
	"application/pdf": true,
	"image/jpeg":      true,
	"image/png":       true,
	"image/tiff":      true,
}

// Sniff decides the media type of a document from its first bytes.
func Sniff(b []byte) string { return sniff(b) }

func (s *FSStore) path(key string) (string, error) {
	if !keyPattern.MatchString(key) {
		return "", fmt.Errorf("blob: invalid key %q", key)
	}
	return filepath.Join(s.dir, filepath.FromSlash(key)), nil
}

// Put implements Store. The whole object is held in memory; uploads are
// capped (25 MB, ADR 0009) so this is bounded. Switch to chunked
// encryption before raising the cap substantially.
func (s *FSStore) Put(ctx context.Context, key string, r io.Reader, maxBytes int64) (Stored, error) {
	p, err := s.path(key)
	if err != nil {
		return Stored{}, err
	}
	sealed, st, err := s.env.sealObject(ctx, key, r, maxBytes)
	if err != nil {
		return Stored{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Stored{}, err
	}
	// write-then-rename so a crash never leaves a half-written object
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return Stored{}, err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(sealed); err != nil {
		_ = tmp.Close()
		return Stored{}, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return Stored{}, err
	}
	if err := tmp.Close(); err != nil {
		return Stored{}, err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return Stored{}, err
	}
	return st, nil
}

// Get implements Store.
func (s *FSStore) Get(_ context.Context, key string) ([]byte, error) {
	p, err := s.path(key)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p) //nolint:gosec // G304: p comes from s.path, which validates the key and keeps it under the root

	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperr.NotFound("document content is no longer available")
	}
	if err != nil {
		return nil, err
	}
	return s.env.openObject(key, raw)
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
