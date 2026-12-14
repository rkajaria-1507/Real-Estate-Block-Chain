package evm

import (
	"context"
	"crypto/ecdsa"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/kmskey"
)

// KeySigner holds the submitter key in process memory. Config allows it only
// on testnets (IsTestnet); mainnet needs KMSSigner.
type KeySigner struct {
	key *ecdsa.PrivateKey
}

// NewKeySigner parses a hex private key (with or without 0x).
func NewKeySigner(hexKey string) (*KeySigner, error) {
	k, err := crypto.HexToECDSA(strings.TrimPrefix(strings.TrimSpace(hexKey), "0x"))
	if err != nil {
		return nil, errors.New("EVM_PRIVATE_KEY is not a valid secp256k1 key in hex")
	}
	return &KeySigner{key: k}, nil
}

// NewKeySignerFrom wraps an existing key (tests).
func NewKeySignerFrom(k *ecdsa.PrivateKey) *KeySigner { return &KeySigner{key: k} }

// Address implements TxSigner.
func (s *KeySigner) Address() common.Address { return crypto.PubkeyToAddress(s.key.PublicKey) }

// SignTx implements TxSigner.
func (s *KeySigner) SignTx(_ context.Context, tx *types.Transaction, chainID *big.Int) (*types.Transaction, error) {
	return types.SignTx(tx, types.LatestSignerForChainID(chainID), s.key)
}

// KMSSigner signs with an AWS KMS ECC_SECG_P256K1 key. KMS returns a DER
// (r, s) signature over the transaction's Keccak digest; Ethereum needs s in
// the lower half of the curve order (EIP-2) and a recovery id, which is
// found by trying both and comparing with the known public key.
type KMSSigner struct {
	api   kmskey.API
	keyID string
	pub   *ecdsa.PublicKey
	addr  common.Address
}

// NewKMSSigner fetches the public key and derives the address.
func NewKMSSigner(ctx context.Context, api kmskey.API, keyID string) (*KMSSigner, error) {
	der, err := kmskey.PublicKeyDER(ctx, api, keyID)
	if err != nil {
		return nil, err
	}
	point, err := kmskey.SPKIPoint(der)
	if err != nil {
		return nil, err
	}
	pub, err := crypto.UnmarshalPubkey(point)
	if err != nil {
		return nil, fmt.Errorf("kms evm key: %w", err)
	}
	return &KMSSigner{api: api, keyID: keyID, pub: pub, addr: crypto.PubkeyToAddress(*pub)}, nil
}

// Address implements TxSigner.
func (s *KMSSigner) Address() common.Address { return s.addr }

var secp256k1N = crypto.S256().Params().N

// SignTx implements TxSigner.
func (s *KMSSigner) SignTx(ctx context.Context, tx *types.Transaction, chainID *big.Int) (*types.Transaction, error) {
	signer := types.LatestSignerForChainID(chainID)
	digest := signer.Hash(tx)
	der, err := kmskey.SignDigest(ctx, s.api, s.keyID, digest[:])
	if err != nil {
		return nil, err
	}
	sig, err := recoverable(der, digest[:], s.pub)
	if err != nil {
		return nil, err
	}
	return tx.WithSignature(signer, sig)
}

// recoverable converts a DER ECDSA signature to Ethereum's 65-byte
// r || s || v form with low s.
func recoverable(der, digest []byte, pub *ecdsa.PublicKey) ([]byte, error) {
	var rs struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &rs)
	if err != nil || len(rest) != 0 || rs.R == nil || rs.S == nil {
		return nil, errors.New("kms: signature is not DER (r, s)")
	}
	halfN := new(big.Int).Rsh(secp256k1N, 1)
	if rs.S.Cmp(halfN) > 0 {
		rs.S = new(big.Int).Sub(secp256k1N, rs.S)
	}
	sig := make([]byte, 65)
	rs.R.FillBytes(sig[0:32])
	rs.S.FillBytes(sig[32:64])
	want := crypto.FromECDSAPub(pub)
	for v := byte(0); v < 2; v++ {
		sig[64] = v
		got, err := crypto.Ecrecover(digest, sig)
		if err == nil && string(got) == string(want) {
			return sig, nil
		}
	}
	return nil, errors.New("kms: signature does not recover to the key's public key")
}
