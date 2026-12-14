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

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// envelope is the storage-independent half of every Store: validation,
// sniffing and envelope encryption. Each object gets a fresh 256-bit data
// key; the data key is wrapped with the master key (from config, a KMS
// later). Both layers are AES-256-GCM, and the object key is bound in as
// additional data so whoever can write the backing store cannot swap two
// objects' contents unnoticed. The sealed format is identical across
// backends, so objects can be copied between them byte for byte.
type envelope struct {
	master cipher.AEAD
	kid    string
}

var magic = []byte("REB1")

func newEnvelope(masterKey []byte, kid string) (*envelope, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("blob: master key must be 32 bytes")
	}
	aead, err := newGCM(masterKey)
	if err != nil {
		return nil, err
	}
	return &envelope{master: aead, kid: kid}, nil
}

// sealObject reads at most maxBytes from r, validates and encrypts it.
func (e *envelope) sealObject(ctx context.Context, key string, r io.Reader, maxBytes int64) ([]byte, Stored, error) {
	if !keyPattern.MatchString(key) {
		return nil, Stored{}, fmt.Errorf("blob: invalid key %q", key)
	}
	plain, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, Stored{}, fmt.Errorf("blob: read upload: %w", err)
	}
	if int64(len(plain)) > maxBytes {
		return nil, Stored{}, apperr.TooLarge("file is larger than %d MB", maxBytes>>20)
	}
	if len(plain) == 0 {
		return nil, Stored{}, apperr.Invalid("file is empty")
	}
	media := sniff(plain)
	if !AllowedMediaTypes[media] {
		return nil, Stored{}, apperr.Invalid("only PDF, JPEG, PNG and TIFF files are accepted").WithCode("upload_type_not_allowed")
	}
	if err := ctx.Err(); err != nil {
		return nil, Stored{}, err
	}

	dataKey := make([]byte, 32)
	if _, err := rand.Read(dataKey); err != nil {
		return nil, Stored{}, err
	}
	wrapped, err := seal(e.master, dataKey, []byte(key))
	if err != nil {
		return nil, Stored{}, err
	}
	dk, err := newGCM(dataKey)
	if err != nil {
		return nil, Stored{}, err
	}
	body, err := seal(dk, plain, []byte(key))
	if err != nil {
		return nil, Stored{}, err
	}

	var buf bytes.Buffer
	buf.Write(magic)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(e.kid)))
	buf.WriteString(e.kid)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(wrapped)))
	buf.Write(wrapped)
	buf.Write(body)
	return buf.Bytes(), Stored{Key: key, SHA256: sha256.Sum256(plain), Size: int64(len(plain)), EncryptionKID: e.kid, MediaType: media}, nil
}

// openObject authenticates and decrypts a sealed object.
func (e *envelope) openObject(key string, raw []byte) ([]byte, error) {
	rd := bytes.NewReader(raw)
	hdr := make([]byte, len(magic))
	if _, err := io.ReadFull(rd, hdr); err != nil || !bytes.Equal(hdr, magic) {
		return nil, errors.New("blob: bad header")
	}
	kid, err := readLV(rd)
	if err != nil {
		return nil, err
	}
	if string(kid) != e.kid {
		// key rotation would look the KEK up by id; one key for now
		return nil, fmt.Errorf("blob: object encrypted with unknown key %q", kid)
	}
	wrapped, err := readLV(rd)
	if err != nil {
		return nil, err
	}
	dataKey, err := open(e.master, wrapped, []byte(key))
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

// Sealer encrypts opaque byte strings (upload parts) with the same envelope
// as stored objects: a fresh data key per message, wrapped by the master key,
// with a caller-chosen binding string as additional data so a sealed value
// cannot be moved to another slot unnoticed.
type Sealer struct{ env *envelope }

// NewSealer builds a sealer.
func NewSealer(masterKey []byte, kid string) (*Sealer, error) {
	env, err := newEnvelope(masterKey, kid)
	if err != nil {
		return nil, err
	}
	return &Sealer{env: env}, nil
}

// Seal encrypts plain, bound to binding.
func (s *Sealer) Seal(binding string, plain []byte) ([]byte, error) {
	dataKey := make([]byte, 32)
	if _, err := rand.Read(dataKey); err != nil {
		return nil, err
	}
	wrapped, err := seal(s.env.master, dataKey, []byte(binding))
	if err != nil {
		return nil, err
	}
	dk, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}
	body, err := seal(dk, plain, []byte(binding))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.Write(magic)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(s.env.kid)))
	buf.WriteString(s.env.kid)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(wrapped)))
	buf.Write(wrapped)
	buf.Write(body)
	return buf.Bytes(), nil
}

// Open decrypts a value sealed with the same binding.
func (s *Sealer) Open(binding string, sealed []byte) ([]byte, error) {
	return s.env.openObject(binding, sealed)
}
