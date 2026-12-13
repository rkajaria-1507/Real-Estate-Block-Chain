package evm

import (
	"context"
	"crypto/ecdsa"
	"encoding/asn1"
	"math/big"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/kmskey"
)

// fakeK1KMS plays an ECC_SECG_P256K1 KMS key. Like KMS it returns DER
// signatures and, every other call, the high-s form, which Ethereum rejects
// unless the signer normalises it.
type fakeK1KMS struct {
	key   *ecdsa.PrivateKey
	calls int
}

func (f *fakeK1KMS) Sign(_ context.Context, in *kms.SignInput, _ ...func(*kms.Options)) (*kms.SignOutput, error) {
	f.calls++
	sig, err := crypto.Sign(in.Message, f.key)
	if err != nil {
		return nil, err
	}
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:64])
	if f.calls%2 == 0 {
		s.Sub(secp256k1N, s)
	}
	der, err := asn1.Marshal(struct{ R, S *big.Int }{r, s})
	return &kms.SignOutput{Signature: der}, err
}

func (f *fakeK1KMS) GetPublicKey(context.Context, *kms.GetPublicKeyInput, ...func(*kms.Options)) (*kms.GetPublicKeyOutput, error) {
	var spki struct {
		Algorithm struct {
			Algorithm  asn1.ObjectIdentifier
			Parameters asn1.ObjectIdentifier
		}
		PublicKey asn1.BitString
	}
	spki.Algorithm.Algorithm = asn1.ObjectIdentifier{1, 2, 840, 10045, 2, 1}
	spki.Algorithm.Parameters = kmskey.OIDSecp256k1
	pt := crypto.FromECDSAPub(&f.key.PublicKey)
	spki.PublicKey = asn1.BitString{Bytes: pt, BitLength: 8 * len(pt)}
	der, err := asn1.Marshal(spki)
	return &kms.GetPublicKeyOutput{PublicKey: der}, err
}

func TestKMSSignerProducesValidTransactions(t *testing.T) {
	key, _ := crypto.GenerateKey()
	f := &fakeK1KMS{key: key}
	s, err := NewKMSSigner(context.Background(), f, "alias/evm-submitter")
	if err != nil {
		t.Fatal(err)
	}
	if s.Address() != crypto.PubkeyToAddress(key.PublicKey) {
		t.Fatal("address must derive from the KMS public key")
	}
	chainID := big.NewInt(BaseSepolia)
	to := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	for i := range uint64(4) { // both the low-s and high-s replies
		tx := types.NewTx(&types.DynamicFeeTx{ChainID: chainID, Nonce: i, GasTipCap: big.NewInt(1), GasFeeCap: big.NewInt(2), Gas: 21000, To: &to})
		signed, err := s.SignTx(context.Background(), tx, chainID)
		if err != nil {
			t.Fatal(err)
		}
		from, err := types.Sender(types.LatestSignerForChainID(chainID), signed)
		if err != nil || from != s.Address() {
			t.Fatalf("tx %d: sender %s, %v", i, from, err)
		}
	}
}

func TestKMSSignerRefusesWrongKey(t *testing.T) {
	key, _ := crypto.GenerateKey()
	other, _ := crypto.GenerateKey()
	f := &fakeK1KMS{key: key}
	s, err := NewKMSSigner(context.Background(), f, "k")
	if err != nil {
		t.Fatal(err)
	}
	f.key = other // KMS now signs with a key that is not the published one
	chainID := big.NewInt(BaseSepolia)
	tx := types.NewTx(&types.DynamicFeeTx{ChainID: chainID, Gas: 21000})
	if _, err := s.SignTx(context.Background(), tx, chainID); err == nil {
		t.Fatal("a signature from another key must be refused")
	}
}
