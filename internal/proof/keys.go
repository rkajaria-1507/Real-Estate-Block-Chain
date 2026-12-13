package proof

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// LedgerKeys is /.well-known/ledger-keys.json: every key that has signed
// checkpoints, with its validity window, and the EVM submitter accounts.
type LedgerKeys struct {
	LogID string         `json:"log_id"`
	Keys  []PublishedKey `json:"keys"`
	EVM   []EVMSubmitter `json:"evm"`
}

// PublishedKey is one checkpoint verification key.
type PublishedKey struct {
	KeyID        string     `json:"key_id"`
	Alg          string     `json:"alg"`
	PublicKeyPEM string     `json:"public_key_pem"`
	JWK          chain.JWK  `json:"jwk"`
	ValidFrom    time.Time  `json:"valid_from"`
	ValidTo      *time.Time `json:"valid_to"`
}

// EVMSubmitter is the account that anchors on a chain's contract.
type EVMSubmitter struct {
	ChainID   int64  `json:"chain_id"`
	Contract  string `json:"contract"`
	Submitter string `json:"submitter"`
}

// Keys reads the published keys.
func Keys(ctx context.Context, q db.DBTX, logID string, evm []EVMSubmitter) (LedgerKeys, error) {
	out := LedgerKeys{LogID: logID, Keys: []PublishedKey{}, EVM: evm}
	if out.EVM == nil {
		out.EVM = []EVMSubmitter{}
	}
	rows, err := q.Query(ctx, `SELECT key_id, alg, public_key_der, valid_from, valid_to FROM ledger.signing_key ORDER BY valid_from, key_id`)
	if err != nil {
		return out, err
	}
	type row struct {
		id, alg string
		der     []byte
		from    time.Time
		to      *time.Time
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.id, &x.alg, &x.der, &x.from, &x.to)
		return x, err
	})
	if err != nil {
		return out, err
	}
	for _, x := range l {
		pub, err := chain.ParsePublicKeyDER(x.der)
		if err != nil {
			return out, fmt.Errorf("signing key %s: %w", x.id, err)
		}
		pemText, err := chain.PublicKeyPEM(pub)
		if err != nil {
			return out, err
		}
		jwk, err := chain.JWKOf(pub, x.id)
		if err != nil {
			return out, err
		}
		out.Keys = append(out.Keys, PublishedKey{KeyID: x.id, Alg: x.alg, PublicKeyPEM: pemText, JWK: jwk,
			ValidFrom: x.from.UTC(), ValidTo: x.to})
	}
	return out, nil
}

// ReadKeysFile loads a saved ledger-keys.json (the verifier's --keys).
func ReadKeysFile(path string) (*LedgerKeys, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // operator-supplied path
	if err != nil {
		return nil, err
	}
	var k LedgerKeys
	if err := json.Unmarshal(raw, &k); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &k, nil
}
