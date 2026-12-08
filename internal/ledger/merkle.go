package ledger

import "crypto/sha256"

// MerkleRoot computes the RFC 6962 Merkle tree hash over leaves, with domain
// separation (0x00 for leaves, 0x01 for nodes) so a leaf can never be passed
// off as an inner node. An empty list has the hash of the empty string.
func MerkleRoot(leaves [][32]byte) [32]byte {
	if len(leaves) == 0 {
		return sha256.Sum256(nil)
	}
	if len(leaves) == 1 {
		return leafHash(leaves[0])
	}
	k := splitPoint(len(leaves))
	return nodeHash(MerkleRoot(leaves[:k]), MerkleRoot(leaves[k:]))
}

// MerkleProof returns the audit path for leaves[index] (RFC 6962 s2.1.1),
// ordered from the leaf upwards.
func MerkleProof(leaves [][32]byte, index int) [][32]byte {
	if len(leaves) <= 1 {
		return nil
	}
	k := splitPoint(len(leaves))
	if index < k {
		return append(MerkleProof(leaves[:k], index), MerkleRoot(leaves[k:]))
	}
	return append(MerkleProof(leaves[k:], index-k), MerkleRoot(leaves[:k]))
}

// VerifyMerkleProof checks that leaf at index of a tree of size n hashes to root.
func VerifyMerkleProof(leaf [32]byte, index, n int, proof [][32]byte, root [32]byte) bool {
	if index < 0 || index >= n {
		return false
	}
	h, ok := rebuild(leafHash(leaf), index, n, proof)
	return ok && h == root
}

func rebuild(h [32]byte, index, n int, proof [][32]byte) ([32]byte, bool) {
	if n == 1 {
		return h, len(proof) == 0
	}
	if len(proof) == 0 {
		return [32]byte{}, false
	}
	k := splitPoint(n)
	last := proof[len(proof)-1]
	rest := proof[:len(proof)-1]
	if index < k {
		sub, ok := rebuild(h, index, k, rest)
		return nodeHash(sub, last), ok
	}
	sub, ok := rebuild(h, index-k, n-k, rest)
	return nodeHash(last, sub), ok
}

// splitPoint is the largest power of two strictly less than n.
func splitPoint(n int) int {
	k := 1
	for k<<1 < n {
		k <<= 1
	}
	return k
}

func leafHash(l [32]byte) [32]byte {
	var b [33]byte
	b[0] = 0x00
	copy(b[1:], l[:])
	return sha256.Sum256(b[:])
}

func nodeHash(l, r [32]byte) [32]byte {
	var b [65]byte
	b[0] = 0x01
	copy(b[1:], l[:])
	copy(b[33:], r[:])
	return sha256.Sum256(b[:])
}
