-- +goose Up
-- =============================================================================
-- 00020 signed checkpoints and their witnesses (ADR 0011, ADR 0012,
-- docs/research/anchoring-spec.md s2).
--
-- One method-independent checkpoint per batch of ledger entries; every
-- witness (RFC 3161 TSA, EVM anchor on Base, ...) stamps the SAME checkpoint
-- hash, so a proof bundle names one checkpoint and any number of witnesses.
--
-- ledger.anchor (one batch per method, unsigned) is retired: it is kept,
-- read-only, as history. Its rows were produced by the simulated witness on
-- the demo and prove nothing outside our database, so they are not converted
-- into signed checkpoints (that would back-date a signature). Checkpoints
-- start again at seq 1 and cover the whole ledger.
-- =============================================================================

-- Public keys that have signed checkpoints. The worker registers its key
-- before the first signature; /.well-known/ledger-keys.json publishes them.
CREATE TABLE ledger.signing_key (
    key_id         text PRIMARY KEY CHECK (key_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$'),
    alg            text NOT NULL CHECK (alg = 'ES256'),
    public_key_der bytea NOT NULL UNIQUE CHECK (octet_length(public_key_der) BETWEEN 59 AND 200),
    valid_from     timestamptz NOT NULL,
    valid_to       timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT signing_key_window CHECK (valid_to IS NULL OR valid_to > valid_from)
);

-- Only valid_to may change (to retire a key); the key itself never does.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.signing_key_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'ledger.signing_key rows are permanent' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.key_id <> OLD.key_id OR NEW.alg <> OLD.alg OR NEW.public_key_der <> OLD.public_key_der
       OR NEW.valid_from <> OLD.valid_from OR NEW.created_at <> OLD.created_at
       OR (OLD.valid_to IS NOT NULL AND NEW.valid_to IS DISTINCT FROM OLD.valid_to) THEN
        RAISE EXCEPTION 'ledger.signing_key: only an open valid_to may be set' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER signing_key_guard BEFORE UPDATE OR DELETE ON ledger.signing_key
    FOR EACH ROW EXECUTE FUNCTION ledger.signing_key_guard();

CREATE TABLE ledger.checkpoint (
    id                   uuid PRIMARY KEY,
    log_id               text NOT NULL CHECK (log_id ~ '^[a-z0-9][a-z0-9._/-]{0,99}$'),
    from_seq             bigint NOT NULL CHECK (from_seq >= 1),
    to_seq               bigint NOT NULL,
    entry_count          integer NOT NULL,
    head_hash            bytea NOT NULL CHECK (octet_length(head_hash) = 32),
    merkle_root          bytea NOT NULL CHECK (octet_length(merkle_root) = 32),
    prev_checkpoint_hash bytea NOT NULL CHECK (octet_length(prev_checkpoint_hash) = 32),
    issued_at            timestamptz NOT NULL,
    -- The exact RFC 8785 (JCS) bytes that were hashed and signed. Kept as
    -- bytes, not jsonb, because jsonb would re-serialise them.
    body                 bytea NOT NULL CHECK (octet_length(body) BETWEEN 2 AND 4096),
    checkpoint_hash      bytea NOT NULL UNIQUE CHECK (octet_length(checkpoint_hash) = 32),
    signature            bytea NOT NULL CHECK (octet_length(signature) BETWEEN 8 AND 80),
    key_id               text NOT NULL REFERENCES ledger.signing_key(key_id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT checkpoint_range_valid CHECK (to_seq >= from_seq AND entry_count = to_seq - from_seq + 1),
    CONSTRAINT checkpoint_hash_of_body CHECK (checkpoint_hash = pg_catalog.sha256(body)),
    CONSTRAINT checkpoint_from_uq UNIQUE (from_seq),
    -- Two checkpoints can never claim the same predecessor: no forks.
    CONSTRAINT checkpoint_prev_uq UNIQUE (prev_checkpoint_hash)
);
CREATE INDEX checkpoint_to_idx ON ledger.checkpoint (to_seq);

-- Contiguity: the first checkpoint starts at seq 1 with a zero predecessor;
-- every later one starts right after the newest and names its hash. The
-- unique constraints above make a concurrent second insert fail instead of
-- forking the chain of checkpoints.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.checkpoint_contiguous() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE prev ledger.checkpoint;
BEGIN
    SELECT * INTO prev FROM ledger.checkpoint ORDER BY to_seq DESC LIMIT 1;
    IF prev.id IS NULL THEN
        IF NEW.from_seq <> 1 OR NEW.prev_checkpoint_hash <> '\x0000000000000000000000000000000000000000000000000000000000000000'::bytea THEN
            RAISE EXCEPTION 'checkpoint: the first checkpoint must start at seq 1 with a zero predecessor'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSIF NEW.from_seq <> prev.to_seq + 1 OR NEW.prev_checkpoint_hash <> prev.checkpoint_hash THEN
        RAISE EXCEPTION 'checkpoint: from_seq % must follow % and name its hash', NEW.from_seq, prev.to_seq
            USING ERRCODE = 'check_violation';
    ELSIF NEW.issued_at < prev.issued_at THEN
        RAISE EXCEPTION 'checkpoint: issued_at goes backwards' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.to_seq > (SELECT last_seq FROM ledger.head WHERE id = 1) THEN
        RAISE EXCEPTION 'checkpoint: to_seq % is past the ledger head', NEW.to_seq USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.head_hash <> (SELECT entry_hash FROM ledger.entry WHERE seq = NEW.to_seq) THEN
        RAISE EXCEPTION 'checkpoint: head_hash is not entry_hash at %', NEW.to_seq USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER checkpoint_contiguous BEFORE INSERT ON ledger.checkpoint
    FOR EACH ROW EXECUTE FUNCTION ledger.checkpoint_contiguous();
CREATE TRIGGER checkpoint_immutable BEFORE UPDATE OR DELETE ON ledger.checkpoint
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
CREATE TRIGGER checkpoint_no_truncate BEFORE TRUNCATE ON ledger.checkpoint
    FOR EACH STATEMENT EXECUTE FUNCTION registry.forbid_mutation();

-- One row per (checkpoint, witness method). The status machine:
--
--   pending -> submitting -> submitted -> confirmed
--        \          \  ^        |  \
--         \          \  \_______/   \ (replacement tx: submitted -> submitting)
--          `----------`-------------`--> failed -> pending (operator retry)
--
-- 'submitting' means a signed request (EVM: raw transaction) is stored and
-- may or may not have reached the witness; a retry re-sends exactly it.
CREATE TABLE ledger.witness (
    id              uuid PRIMARY KEY,
    checkpoint_id   uuid NOT NULL REFERENCES ledger.checkpoint(id),
    method          text NOT NULL CHECK (method IN ('rfc3161','evm','fabric','simulated')),
    status          text NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','submitting','submitted','confirmed','failed')),
    external_ref    text CHECK (octet_length(external_ref) <= 200),
    proof           jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- RFC 3161: the DER TimeStampResp. Kept as bytes so it verifies as issued.
    evidence        bytea CHECK (octet_length(evidence) <= 65536),
    -- EVM: the latest signed transaction, every hash ever broadcast for this
    -- checkpoint (replacements included) and the nonce they share.
    raw_tx          bytea CHECK (octet_length(raw_tx) <= 4096),
    tx_hashes       text[] NOT NULL DEFAULT '{}',
    nonce           bigint CHECK (nonce >= 0),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error      text CHECK (octet_length(last_error) <= 1000),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    submitted_at    timestamptz,
    confirmed_at    timestamptz,
    CONSTRAINT witness_checkpoint_method_uq UNIQUE (checkpoint_id, method),
    CONSTRAINT witness_confirmed_complete CHECK (
        (status = 'confirmed') = (confirmed_at IS NOT NULL) AND
        (status <> 'confirmed' OR external_ref IS NOT NULL)),
    CONSTRAINT witness_submitting_has_tx CHECK (
        method <> 'evm' OR status NOT IN ('submitting','submitted') OR (raw_tx IS NOT NULL AND nonce IS NOT NULL
            AND cardinality(tx_hashes) >= 1))
);
CREATE INDEX witness_open_idx ON ledger.witness (method, next_attempt_at) WHERE status NOT IN ('confirmed','failed');
CREATE INDEX witness_checkpoint_idx ON ledger.witness (checkpoint_id);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.witness_transition() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'ledger.witness rows are permanent' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.id <> OLD.id OR NEW.checkpoint_id <> OLD.checkpoint_id OR NEW.method <> OLD.method
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'ledger.witness: identity columns are immutable' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.status = 'confirmed' THEN
        RAISE EXCEPTION 'ledger.witness: a confirmed witness is final' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NOT (
        NEW.status = OLD.status
        OR (OLD.status = 'pending'    AND NEW.status IN ('submitting','submitted','confirmed','failed'))
        OR (OLD.status = 'submitting' AND NEW.status IN ('submitted','confirmed','failed','pending'))
        OR (OLD.status = 'submitted'  AND NEW.status IN ('submitting','confirmed','failed','pending'))
        OR (OLD.status = 'failed'     AND NEW.status = 'pending')) THEN
        RAISE EXCEPTION 'ledger.witness: % -> % is not allowed', OLD.status, NEW.status
            USING ERRCODE = 'check_violation';
    END IF;
    -- Every transaction hash ever broadcast stays on record.
    IF NEW.tx_hashes[1:cardinality(OLD.tx_hashes)] IS DISTINCT FROM OLD.tx_hashes THEN
        RAISE EXCEPTION 'ledger.witness: tx_hashes is append-only' USING ERRCODE = 'check_violation';
    END IF;
    NEW.updated_at := now();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER witness_transition BEFORE UPDATE OR DELETE ON ledger.witness
    FOR EACH ROW EXECUTE FUNCTION ledger.witness_transition();

-- Retire ledger.anchor: history only.
CREATE TRIGGER anchor_immutable BEFORE UPDATE OR DELETE ON ledger.anchor
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
REVOKE INSERT, UPDATE ON ledger.anchor FROM registry_app;
COMMENT ON TABLE ledger.anchor IS 'Retired by 00020 (ledger.checkpoint + ledger.witness). Read-only history.';

-- Least privilege for the serving role (pattern of 00008): it may add keys,
-- checkpoints and witness rows and move witnesses through their states; it
-- cannot rewrite a checkpoint or delete anything.
GRANT SELECT, INSERT ON ledger.signing_key TO registry_app;
GRANT UPDATE (valid_to) ON ledger.signing_key TO registry_app;
GRANT SELECT, INSERT ON ledger.checkpoint TO registry_app;
GRANT SELECT, INSERT ON ledger.witness TO registry_app;
GRANT UPDATE (status, external_ref, proof, evidence, raw_tx, tx_hashes, nonce, attempts, last_error,
              next_attempt_at, submitted_at, confirmed_at) ON ledger.witness TO registry_app;

-- +goose Down
DROP TABLE ledger.witness;
DROP TABLE ledger.checkpoint;
DROP TABLE ledger.signing_key;
DROP FUNCTION ledger.witness_transition();
DROP FUNCTION ledger.checkpoint_contiguous();
DROP FUNCTION ledger.signing_key_guard();
DROP TRIGGER anchor_immutable ON ledger.anchor;
GRANT INSERT, UPDATE ON ledger.anchor TO registry_app;
