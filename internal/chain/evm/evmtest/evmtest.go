// Package evmtest runs the CheckpointAnchor contract on go-ethereum's
// simulated backend, so tests exercise the real contract bytecode and the
// real JSON-RPC client paths without any network.
package evmtest

import (
	"crypto/ecdsa"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
	"github.com/ethereum/go-ethereum/params"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm/anchorcontract"
)

// Chain is a simulated chain with the contract deployed; the submitter key
// is generated per test and never leaves memory.
type Chain struct {
	Sim      *simulated.Backend
	Client   simulated.Client
	Key      *ecdsa.PrivateKey
	Contract common.Address
}

// New deploys CheckpointAnchor with a fresh admin and submitter.
func New(t testing.TB) *Chain {
	t.Helper()
	key, _ := crypto.GenerateKey()
	admin, _ := crypto.GenerateKey()
	sim := simulated.NewBackend(types.GenesisAlloc{
		crypto.PubkeyToAddress(key.PublicKey): {Balance: new(big.Int).Mul(big.NewInt(100), big.NewInt(params.Ether))},
	})
	t.Cleanup(func() { _ = sim.Close() })
	c := &Chain{Sim: sim, Client: sim.Client(), Key: key}
	abi := anchorcontract.NewCheckpointAnchor()
	addr, _, err := bind.DeployContract(bind.NewKeyedTransactor(key, big.NewInt(evm.SimulatedEVM)),
		common.FromHex(anchorcontract.CheckpointAnchorMetaData.Bin), c.Client,
		abi.PackConstructor(crypto.PubkeyToAddress(admin.PublicKey), crypto.PubkeyToAddress(key.PublicKey)))
	if err != nil {
		t.Fatal(err)
	}
	sim.Commit()
	c.Contract = addr
	return c
}

// Witness returns an EVM witness for this chain.
func (c *Chain) Witness(t testing.TB, confirmations uint64) *evm.Witness {
	t.Helper()
	w, err := evm.New(c.Client, evm.NewKeySignerFrom(c.Key), evm.Config{ChainID: evm.SimulatedEVM, Contract: c.Contract,
		Confirmations: confirmations, ReplaceAfter: time.Hour, PollInterval: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// Commit mines n blocks.
func (c *Chain) Commit(n int) {
	for range n {
		c.Sim.Commit()
	}
}

// Sent is how many transactions the submitter has had mined.
func (c *Chain) Sent(t testing.TB) uint64 {
	t.Helper()
	n, err := c.Client.NonceAt(t.Context(), crypto.PubkeyToAddress(c.Key.PublicKey), nil)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
