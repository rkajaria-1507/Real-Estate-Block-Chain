package chain

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hyperledger/fabric-gateway/pkg/client"
	"github.com/hyperledger/fabric-gateway/pkg/hash"
	"github.com/hyperledger/fabric-gateway/pkg/identity"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
)

// Fabric anchors through the Fabric Gateway (Fabric 2.4+) to the
// `recordanchor` chaincode in chaincode/recordanchor.
//
// Not on the launch path (ADR 0012): it is optional and off unless
// ANCHOR_WITNESSES lists "fabric", which needs a second organisation
// running a peer to add anything over the public-chain anchor. It plugs in
// through AnchorerWitness.
type Fabric struct {
	conn     *grpc.ClientConn
	gw       *client.Gateway
	contract *client.Contract
}

// NewFabric connects to a gateway peer.
func NewFabric(c config.FabricConfig) (*Fabric, error) {
	if c.TLSCertPath == "" || c.CertPath == "" || c.KeyPath == "" {
		return nil, errors.New("fabric: FABRIC_TLS_CERT, FABRIC_CERT and FABRIC_KEY are required")
	}
	tlsPEM, err := os.ReadFile(c.TLSCertPath)
	if err != nil {
		return nil, fmt.Errorf("fabric: read TLS cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(tlsPEM) {
		return nil, errors.New("fabric: TLS cert is not valid PEM")
	}
	conn, err := grpc.NewClient(c.PeerEndpoint,
		grpc.WithTransportCredentials(credentials.NewClientTLSFromCert(pool, c.GatewayPeer)))
	if err != nil {
		return nil, fmt.Errorf("fabric: dial: %w", err)
	}
	certPEM, err := os.ReadFile(c.CertPath)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("fabric: read cert: %w", err)
	}
	cert, err := identity.CertificateFromPEM(certPEM)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	id, err := identity.NewX509Identity(c.MSPID, cert)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	keyPEM, err := os.ReadFile(c.KeyPath)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("fabric: read key: %w", err)
	}
	key, err := identity.PrivateKeyFromPEM(keyPEM)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	sign, err := identity.NewPrivateKeySign(key)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	gw, err := client.Connect(id,
		client.WithSign(sign),
		client.WithHash(hash.SHA256),
		client.WithClientConnection(conn),
		client.WithEvaluateTimeout(10*time.Second),
		client.WithEndorseTimeout(30*time.Second),
		client.WithSubmitTimeout(10*time.Second),
		client.WithCommitStatusTimeout(2*time.Minute),
	)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	contract := gw.GetNetwork(c.Channel).GetContract(c.Chaincode)
	return &Fabric{conn: conn, gw: gw, contract: contract}, nil
}

// Close releases the connection.
func (f *Fabric) Close() {
	_ = f.gw.Close()
	_ = f.conn.Close()
}

// Method implements Anchorer.
func (f *Fabric) Method() string { return "fabric" }

// AnchorBatch implements Anchorer. The chaincode returns the stored batch for
// an identical resubmission, so retries after a crash are safe.
func (f *Fabric) AnchorBatch(ctx context.Context, b Batch) (Receipt, error) {
	proposal, err := f.contract.NewProposal("AnchorBatch", client.WithArguments(
		b.State,
		strconv.FormatInt(b.FromSeq, 10),
		strconv.FormatInt(b.ToSeq, 10),
		hex.EncodeToString(b.HeadHash[:]),
		hex.EncodeToString(b.MerkleRoot[:]),
		strconv.Itoa(b.EntryCount),
	))
	if err != nil {
		return Receipt{}, err
	}
	tx, err := proposal.EndorseWithContext(ctx)
	if err != nil {
		if isConflict(err) {
			return Receipt{}, fmt.Errorf("%w: %w", ErrConflict, err)
		}
		return Receipt{}, fmt.Errorf("fabric endorse: %w", err)
	}
	commit, err := tx.SubmitWithContext(ctx)
	if err != nil {
		return Receipt{}, fmt.Errorf("fabric submit: %w", err)
	}
	status, err := commit.StatusWithContext(ctx)
	if err != nil {
		return Receipt{}, fmt.Errorf("fabric commit status: %w", err)
	}
	if !status.Successful {
		return Receipt{}, fmt.Errorf("fabric: transaction %s failed validation with code %d", status.TransactionID, int32(status.Code))
	}
	var stored map[string]any
	_ = json.Unmarshal(tx.Result(), &stored)
	return Receipt{
		ExternalRef: status.TransactionID,
		Proof:       map[string]any{"blockNumber": status.BlockNumber, "batch": stored},
	}, nil
}

// The chaincode prefixes non-retryable rejections with "CONFLICT:".
func isConflict(err error) bool { return strings.Contains(err.Error(), "CONFLICT:") }
