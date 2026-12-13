package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

func testRootPEM(t *testing.T) string {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// production sets a configuration that Load accepts in production; each
// case then breaks one thing.
func production(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://x@db/registry")
	t.Setenv("BLOB_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("ANCHOR_WITNESSES", "rfc3161,evm")
	t.Setenv("CHECKPOINT_KMS_KEY_ID", "arn:aws:kms:ap-south-1:111122223333:key/ck")
	t.Setenv("TSA_URL", "https://tsa.example.in/tsr")
	t.Setenv("TSA_CA_CERTS", testRootPEM(t))
	t.Setenv("EVM_RPC_URL", "https://base-mainnet.example/v2/key")
	t.Setenv("EVM_CONTRACT", "0x"+strings.Repeat("ab", 20))
	t.Setenv("EVM_KMS_KEY_ID", "arn:aws:kms:ap-south-1:111122223333:key/evm")
	for _, k := range []string{"CHECKPOINT_SIGNING_KEY", "EVM_PRIVATE_KEY", "EVM_CHAIN_ID", "EVM_CONFIRMATIONS", "ANCHOR_BACKEND", "LEDGER_LOG_ID"} {
		t.Setenv(k, "")
	}
}

func TestAnchorProductionAccepted(t *testing.T) {
	production(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	a := c.Anchor
	if a.LogID != "wb-records/prod" || a.EVM.ChainID != BaseMainnetChainID || a.EVM.Confirmations != 10 ||
		!a.Has("rfc3161") || !a.Has("evm") || a.Has("simulated") || a.CronBudget != 50*time.Second {
		t.Fatalf("anchor config = %+v", a)
	}
}

func TestAnchorProductionRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ key, val, want string }{
		"no witnesses":       {"ANCHOR_WITNESSES", "", "ANCHOR_WITNESSES is required"},
		"off":                {"ANCHOR_WITNESSES", "none", "cannot be off"},
		"simulated":          {"ANCHOR_WITNESSES", "rfc3161,simulated", "simulated witness"},
		"unknown":            {"ANCHOR_WITNESSES", "rfc3161,bitcoin", "unknown witness"},
		"env signing key":    {"CHECKPOINT_SIGNING_KEY", "x", "CHECKPOINT_SIGNING_KEY is not allowed"},
		"no kms signing key": {"CHECKPOINT_KMS_KEY_ID", "", "CHECKPOINT_KMS_KEY_ID is required"},
		"no tsa":             {"TSA_URL", "", "TSA_URL is required"},
		"http tsa":           {"TSA_URL", "http://tsa.example.in/tsr", "TSA_URL must be an https URL"},
		"no tsa roots":       {"TSA_CA_CERTS", "", "TSA_CA_CERTS is required"},
		"bad tsa roots":      {"TSA_CA_CERTS", "junk", "PEM certificates"},
		"testnet":            {"EVM_CHAIN_ID", "84532", "Base mainnet"},
		"env evm key":        {"EVM_PRIVATE_KEY", strings.Repeat("11", 32), "not both"},
		"few confirmations":  {"EVM_CONFIRMATIONS", "3", "at least 10 in production"},
		"bad contract":       {"EVM_CONTRACT", "0x1234", "EVM_CONTRACT"},
	} {
		t.Run(name, func(t *testing.T) {
			production(t)
			t.Setenv(tc.key, tc.val)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
			if err != nil && strings.Contains(err.Error(), "/v2/key") {
				t.Fatal("an error must not echo the RPC URL")
			}
		})
	}
}

func TestAnchorEnvEVMKeyOnlyOnTestnet(t *testing.T) {
	production(t)
	t.Setenv("APP_ENV", "preview")
	t.Setenv("EVM_KMS_KEY_ID", "")
	t.Setenv("EVM_PRIVATE_KEY", strings.Repeat("11", 32))
	c, err := Load()
	if err != nil || c.Anchor.EVM.ChainID != BaseSepoliaChainID {
		t.Fatalf("preview with a Sepolia env key: %v %+v", err, c.Anchor.EVM)
	}
	t.Setenv("EVM_CHAIN_ID", "8453")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "only on a testnet") {
		t.Fatalf("mainnet env key must be refused: %v", err)
	}
}

func TestAnchorDefaultsOutsideProduction(t *testing.T) {
	production(t)
	t.Setenv("APP_ENV", "development")
	t.Setenv("ANCHOR_WITNESSES", "")
	t.Setenv("CHECKPOINT_KMS_KEY_ID", "")
	c, err := Load()
	if err != nil || len(c.Anchor.Witnesses) != 1 || !c.Anchor.Has("simulated") || c.Anchor.LogID != "wb-records/development" {
		t.Fatalf("development default: %v %+v", err, c.Anchor)
	}
	t.Setenv("ANCHOR_WITNESSES", "rfc3161")
	t.Setenv("TSA_URL", "")
	c, err = Load()
	if err != nil || c.Anchor.TSAURL != FreeTSAURL {
		t.Fatalf("preview TSA default: %v %q", err, c.Anchor.TSAURL)
	}
	t.Setenv("ANCHOR_BACKEND", "none")
	t.Setenv("ANCHOR_WITNESSES", "")
	if c, err = Load(); err != nil || !c.Anchor.Off {
		t.Fatalf("legacy ANCHOR_BACKEND=none: %v", err)
	}
}
