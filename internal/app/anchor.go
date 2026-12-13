package app

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/kmskey"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
)

// anchoring holds the checkpoint signer and witnesses, built on first use
// and kept for the life of the process: an ephemeral development key must
// stay the same across cron calls, and RPC and KMS clients are reusable.
type anchoring struct {
	mu        sync.Mutex
	built     bool
	signer    chain.Signer
	witnesses []chain.Witness
	evm       *evm.Witness
	closers   []func()
	tokens    kmskey.TokenSource
	override  []chain.Witness // tests
	overrides bool
}

// OIDCTokens is where the cron handler stores the Vercel OIDC token for the
// KMS credential exchange.
func (a *App) OIDCTokens() *kmskey.TokenSource { return &a.anchoring.tokens }

// SetWitnesses replaces the configured witnesses (tests: a TSA on
// httptest, an EVM witness on the simulated backend).
func (a *App) SetWitnesses(ws ...chain.Witness) {
	a.anchoring.mu.Lock()
	defer a.anchoring.mu.Unlock()
	a.anchoring.override, a.anchoring.overrides, a.anchoring.witnesses = ws, true, ws
	a.anchoring.evm = nil
	for _, w := range ws {
		if e, ok := w.(*evm.Witness); ok {
			a.anchoring.evm = e
		}
	}
}

func (a *App) closeAnchoring() {
	a.anchoring.mu.Lock()
	defer a.anchoring.mu.Unlock()
	for _, c := range a.anchoring.closers {
		c()
	}
	a.anchoring.closers, a.anchoring.built = nil, false
}

// Redactor hides configured secrets (RPC and TSA URLs) in error text.
func (a *App) Redactor() chain.Redactor {
	return chain.Redactor{a.Cfg.Anchor.EVM.RPCURL, a.Cfg.Anchor.TSAURL}
}

func (a *App) anchorParts(ctx context.Context) (chain.Signer, []chain.Witness, error) {
	s := &a.anchoring
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.built {
		return s.signer, s.witnesses, nil
	}
	cfg := a.Cfg.Anchor
	var closers []func()
	fail := func(err error) (chain.Signer, []chain.Witness, error) {
		for _, c := range closers {
			c()
		}
		return nil, nil, err
	}
	var kmsAPI kmskey.API
	kmsClient := func() (kmskey.API, error) {
		if kmsAPI == nil {
			c, err := kmskey.NewClient(ctx, cfg.AWSRegion, cfg.AWSRoleARN, &s.tokens)
			if err != nil {
				return nil, err
			}
			kmsAPI = c
		}
		return kmsAPI, nil
	}

	var signer chain.Signer
	switch {
	case cfg.CheckpointKMSKeyID != "":
		api, err := kmsClient()
		if err != nil {
			return fail(err)
		}
		if signer, err = kmskey.NewP256Signer(ctx, api, cfg.CheckpointKMSKeyID, cfg.KeyID); err != nil {
			return fail(err)
		}
	case cfg.SigningKey != "":
		k, err := chain.ParseSigningKey(cfg.SigningKey)
		if err != nil {
			return fail(err)
		}
		if signer, err = chain.NewKeySigner(k, cfg.KeyID); err != nil {
			return fail(err)
		}
	case a.Cfg.IsProduction():
		return fail(errors.New("production needs CHECKPOINT_KMS_KEY_ID"))
	default:
		k, err := chain.NewEphemeralSigner()
		if err != nil {
			return fail(err)
		}
		signer = k
		a.Log.Warn("no CHECKPOINT_SIGNING_KEY: signing checkpoints with an ephemeral key for this process",
			"key_id", k.KeyID())
	}

	witnesses := s.override
	if !s.overrides {
		witnesses = nil
		for _, m := range cfg.Witnesses {
			switch m {
			case chain.MethodSimulated:
				witnesses = append(witnesses, chain.NewSimulated())
			case chain.MethodRFC3161:
				var roots *x509.CertPool
				if cfg.TSACACerts != "" {
					roots = x509.NewCertPool()
					roots.AppendCertsFromPEM([]byte(cfg.TSACACerts))
				}
				witnesses = append(witnesses, tsa.New(cfg.TSAURL, roots, nil))
			case chain.MethodEVM:
				w, closeFn, err := a.buildEVM(ctx, kmsClient)
				if err != nil {
					return fail(err)
				}
				closers = append(closers, closeFn)
				witnesses = append(witnesses, w)
				s.evm = w
			case chain.MethodFabric:
				f, err := chain.NewFabric(a.Cfg.Fabric)
				if err != nil {
					return fail(err)
				}
				closers = append(closers, f.Close)
				witnesses = append(witnesses, chain.AnchorerWitness{A: f, State: a.Cfg.Fabric.StateCode})
			default:
				return fail(fmt.Errorf("unknown witness %q", m))
			}
		}
	}
	s.signer, s.witnesses, s.closers, s.built = signer, witnesses, closers, true
	return signer, witnesses, nil
}

func (a *App) buildEVM(ctx context.Context, kmsClient func() (kmskey.API, error)) (*evm.Witness, func(), error) {
	e := a.Cfg.Anchor.EVM
	var signer evm.TxSigner
	if e.KMSKeyID != "" {
		api, err := kmsClient()
		if err != nil {
			return nil, nil, err
		}
		if signer, err = evm.NewKMSSigner(ctx, api, e.KMSKeyID); err != nil {
			return nil, nil, err
		}
	} else {
		if !evm.IsTestnet(e.ChainID) {
			return nil, nil, fmt.Errorf("refusing an environment key on chain %d", e.ChainID)
		}
		k, err := evm.NewKeySigner(e.PrivateKey)
		if err != nil {
			return nil, nil, err
		}
		signer = k
	}
	client, err := ethclient.DialContext(ctx, e.RPCURL)
	if err != nil {
		return nil, nil, errors.New(a.Redactor().Redact(fmt.Errorf("evm: dial RPC: %w", err)))
	}
	w, err := evm.New(client, signer, evm.Config{
		ChainID: e.ChainID, Contract: common.HexToAddress(e.Contract), Confirmations: e.Confirmations,
		ReplaceAfter: e.ReplaceAfter, StartBlock: e.StartBlock,
		MaxFeePerGas: new(big.Int).Mul(big.NewInt(int64(e.MaxFeeGwei)), big.NewInt(1_000_000_000)),
	})
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	return w, client.Close, nil
}

// AnchorWorker builds the checkpoint worker; nil when anchoring is off.
func (a *App) AnchorWorker(ctx context.Context) (*chain.Worker, error) {
	if a.Cfg.Anchor.Off {
		return nil, nil
	}
	signer, ws, err := a.anchorParts(ctx)
	if err != nil {
		return nil, err
	}
	return chain.NewWorker(a.Pool, signer, ws, chain.WorkerOptions{
		LogID: a.Cfg.Anchor.LogID, BatchMax: a.Cfg.AnchorBatchMax, MaxWait: a.Cfg.AnchorMaxWait,
		AlertAfter: a.Cfg.Anchor.AlertAfter, Redact: a.Redactor(),
	}, a.Log)
}

// LedgerKeys is the document served at /.well-known/ledger-keys.json.
func (a *App) LedgerKeys(ctx context.Context) (proof.LedgerKeys, error) {
	var submitters []proof.EVMSubmitter
	if !a.Cfg.Anchor.Off {
		if _, _, err := a.anchorParts(ctx); err != nil {
			a.Log.Warn("ledger keys: anchoring is misconfigured", "err", a.Redactor().Redact(err))
		}
		a.anchoring.mu.Lock()
		if w := a.anchoring.evm; w != nil {
			submitters = append(submitters, proof.EVMSubmitter{ChainID: w.ChainID(),
				Contract: strings.ToLower(w.Contract().Hex()), Submitter: strings.ToLower(w.Submitter().Hex())})
		}
		a.anchoring.mu.Unlock()
	}
	return proof.Keys(ctx, a.Pool, a.Cfg.Anchor.LogID, submitters)
}
