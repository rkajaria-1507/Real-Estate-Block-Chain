package config

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AnchorConfig configures signed checkpoints and their witnesses (ADR 0012).
type AnchorConfig struct {
	// Off disables the anchoring worker entirely (ANCHOR_WITNESSES=none).
	Off bool
	// Witnesses are the enabled methods: rfc3161, evm, fabric, simulated.
	Witnesses []string
	// LogID names this ledger in every checkpoint ("wb-records/prod").
	LogID string
	// AlertAfter: error-level log when entries stay unwitnessed this long.
	AlertAfter time.Duration
	// CronBudget bounds one /internal/cron/anchor call.
	CronBudget time.Duration

	// Checkpoint signing: a KMS key in production, else an env key (or an
	// ephemeral one in development).
	SigningKey         string // CHECKPOINT_SIGNING_KEY, PEM or base64 DER; never in production
	KeyID              string // CHECKPOINT_KEY_ID, published key id; default derived from the key
	CheckpointKMSKeyID string // CHECKPOINT_KMS_KEY_ID
	AWSRegion          string // AWS_REGION
	AWSRoleARN         string // AWS_ROLE_ARN, assumed with the Vercel OIDC token

	TSAURL     string // TSA_URL
	TSACACerts string // TSA_CA_CERTS, PEM roots the TSA must chain to

	EVM EVMConfig
}

// EVMConfig configures the Base anchor.
type EVMConfig struct {
	RPCURL        string // EVM_RPC_URL (may embed a provider API key: never log it)
	ChainID       int64  // EVM_CHAIN_ID
	Contract      string // EVM_CONTRACT
	PrivateKey    string // EVM_PRIVATE_KEY, testnets only
	KMSKeyID      string // EVM_KMS_KEY_ID, ECC_SECG_P256K1
	Confirmations uint64 // EVM_CONFIRMATIONS
	StartBlock    uint64 // EVM_START_BLOCK, the contract's deployment block
	MaxFeeGwei    int    // EVM_MAX_FEE_GWEI
	ReplaceAfter  time.Duration
}

// FreeTSAURL is the default timestamp authority outside production.
const FreeTSAURL = "https://freetsa.org/tsr"

// Chain ids the config knows. Keys in environment variables are allowed
// only on testnets, whose coins are worthless.
const (
	BaseMainnetChainID = 8453
	BaseSepoliaChainID = 84532
)

var testnetChainIDs = []int64{BaseSepoliaChainID, 11155111, 1337, 31337}

var (
	logIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,99}$`)
	addressPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
)

func loadAnchor(c *Config, errs *[]error) {
	a := AnchorConfig{
		LogID:              str("LEDGER_LOG_ID", "wb-records/"+envSuffix(c.Env)),
		AlertAfter:         duration("ANCHOR_ALERT_AFTER", time.Hour, errs),
		CronBudget:         duration("ANCHOR_CRON_BUDGET", 50*time.Second, errs),
		SigningKey:         str("CHECKPOINT_SIGNING_KEY", ""),
		KeyID:              str("CHECKPOINT_KEY_ID", ""),
		CheckpointKMSKeyID: str("CHECKPOINT_KMS_KEY_ID", ""),
		AWSRegion:          str("AWS_REGION", "ap-south-1"),
		AWSRoleARN:         str("AWS_ROLE_ARN", ""),
		TSAURL:             str("TSA_URL", ""),
		TSACACerts:         strings.ReplaceAll(str("TSA_CA_CERTS", ""), `\n`, "\n"),
		EVM: EVMConfig{
			RPCURL:        str("EVM_RPC_URL", ""),
			Contract:      str("EVM_CONTRACT", ""),
			PrivateKey:    str("EVM_PRIVATE_KEY", ""),
			KMSKeyID:      str("EVM_KMS_KEY_ID", ""),
			Confirmations: uint64(max(integer("EVM_CONFIRMATIONS", 10, errs), 0)), //nolint:gosec // clamped
			StartBlock:    uint64(max(integer("EVM_START_BLOCK", 0, errs), 0)),    //nolint:gosec // clamped
			MaxFeeGwei:    integer("EVM_MAX_FEE_GWEI", 50, errs),
			ReplaceAfter:  duration("EVM_REPLACE_AFTER", 3*time.Minute, errs),
		},
	}
	prod := c.Env == "production"
	local := c.Env == "development" || c.Env == "test"

	// Which witnesses. ANCHOR_BACKEND is the older single-method setting.
	raw, set := strings.TrimSpace(str("ANCHOR_WITNESSES", "")), false
	if raw != "" {
		set = true
	} else if b := str("ANCHOR_BACKEND", ""); b != "" {
		raw, set = b, true
	}
	switch {
	case !set && prod:
		*errs = append(*errs, errors.New("ANCHOR_WITNESSES is required in production (for example rfc3161,evm)"))
	case !set:
		a.Witnesses = []string{"simulated"}
	case raw == "none":
		a.Off = true
	default:
		for _, m := range strings.Split(raw, ",") {
			m = strings.TrimSpace(m)
			switch m {
			case "rfc3161", "evm", "fabric", "simulated":
			default:
				*errs = append(*errs, fmt.Errorf("ANCHOR_WITNESSES: unknown witness %q (rfc3161, evm, fabric, simulated or none)", m))
				continue
			}
			if slices.Contains(a.Witnesses, m) {
				*errs = append(*errs, fmt.Errorf("ANCHOR_WITNESSES lists %q twice", m))
				continue
			}
			a.Witnesses = append(a.Witnesses, m)
		}
	}
	if prod && (a.Off || len(a.Witnesses) == 0) {
		*errs = append(*errs, errors.New("anchoring cannot be off in production"))
	}
	if prod && a.Has("simulated") {
		*errs = append(*errs, errors.New("the simulated witness is not allowed in production"))
	}
	if !logIDPattern.MatchString(a.LogID) {
		*errs = append(*errs, errors.New("LEDGER_LOG_ID must be lowercase letters, digits and ._/- (max 100)"))
	}
	if a.CronBudget > 5*time.Minute {
		*errs = append(*errs, errors.New("ANCHOR_CRON_BUDGET must be at most 5m"))
	}

	// Checkpoint signing key.
	switch {
	case prod && a.SigningKey != "":
		*errs = append(*errs, errors.New("CHECKPOINT_SIGNING_KEY is not allowed in production; use CHECKPOINT_KMS_KEY_ID"))
	case prod && a.CheckpointKMSKeyID == "" && !a.Off:
		*errs = append(*errs, errors.New("CHECKPOINT_KMS_KEY_ID is required in production"))
	case a.SigningKey != "" && a.CheckpointKMSKeyID != "":
		*errs = append(*errs, errors.New("set CHECKPOINT_SIGNING_KEY or CHECKPOINT_KMS_KEY_ID, not both"))
	}
	if a.KeyID != "" && !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`).MatchString(a.KeyID) {
		*errs = append(*errs, errors.New("CHECKPOINT_KEY_ID must be letters, digits and ._:- (max 100)"))
	}

	if a.Has("rfc3161") {
		if a.TSAURL == "" {
			if prod {
				*errs = append(*errs, errors.New("TSA_URL is required in production (a CCA-licensed TSA)"))
			} else {
				a.TSAURL = FreeTSAURL
			}
		}
		checkURL("TSA_URL", a.TSAURL, local, errs)
		if a.TSACACerts != "" {
			if !x509.NewCertPool().AppendCertsFromPEM([]byte(a.TSACACerts)) {
				*errs = append(*errs, errors.New("TSA_CA_CERTS must hold PEM certificates"))
			}
		} else if prod {
			*errs = append(*errs, errors.New("TSA_CA_CERTS is required in production: pin the TSA's root CA"))
		}
	}

	if a.Has("evm") {
		e := &a.EVM
		def := int64(BaseSepoliaChainID)
		if prod {
			def = BaseMainnetChainID
		}
		if v := str("EVM_CHAIN_ID", ""); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				*errs = append(*errs, errors.New("EVM_CHAIN_ID must be a positive integer"))
			}
			e.ChainID = n
		} else {
			e.ChainID = def
		}
		testnet := slices.Contains(testnetChainIDs, e.ChainID)
		if prod && e.ChainID != BaseMainnetChainID {
			*errs = append(*errs, fmt.Errorf("EVM_CHAIN_ID must be %d (Base mainnet) in production", BaseMainnetChainID))
		}
		if e.RPCURL == "" {
			*errs = append(*errs, errors.New("EVM_RPC_URL is required for the evm witness"))
		} else {
			checkURL("EVM_RPC_URL", e.RPCURL, local, errs)
		}
		if !addressPattern.MatchString(e.Contract) {
			*errs = append(*errs, errors.New("EVM_CONTRACT must be a 0x-prefixed 20-byte address"))
		}
		switch {
		case e.PrivateKey != "" && e.KMSKeyID != "":
			*errs = append(*errs, errors.New("set EVM_PRIVATE_KEY or EVM_KMS_KEY_ID, not both"))
		case e.PrivateKey != "" && (prod || !testnet):
			*errs = append(*errs, fmt.Errorf("EVM_PRIVATE_KEY is allowed only on a testnet (chain %d is not); use EVM_KMS_KEY_ID", e.ChainID))
		case e.PrivateKey == "" && e.KMSKeyID == "":
			*errs = append(*errs, errors.New("the evm witness needs EVM_KMS_KEY_ID (or EVM_PRIVATE_KEY on a testnet)"))
		}
		if e.Confirmations < 1 || (prod && e.Confirmations < 10) {
			*errs = append(*errs, errors.New("EVM_CONFIRMATIONS must be at least 1, and at least 10 in production"))
		}
		if e.MaxFeeGwei < 1 || e.MaxFeeGwei > 10000 {
			*errs = append(*errs, errors.New("EVM_MAX_FEE_GWEI must be between 1 and 10000"))
		}
	}
	c.Anchor = a
}

// Has reports whether witness method m is enabled.
func (a AnchorConfig) Has(m string) bool { return slices.Contains(a.Witnesses, m) }

func envSuffix(env string) string {
	if env == "production" {
		return "prod"
	}
	return env
}

func checkURL(name, raw string, plainHTTPAllowed bool, errs *[]error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && (!plainHTTPAllowed || u.Scheme != "http")) {
		// Do not echo the value: RPC URLs carry API keys.
		*errs = append(*errs, fmt.Errorf("%s must be an https URL", name))
	}
}
