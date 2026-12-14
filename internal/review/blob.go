package review

import "github.com/rkajaria-1507/real-estate-block-chain/internal/blob"

func blobStored(key string, sha [32]byte, size int64, kid, media string) blob.Stored {
	return blob.Stored{Key: key, SHA256: sha, Size: size, EncryptionKID: kid, MediaType: media}
}
