-- +goose Up
-- =============================================================================
-- 00006 ledger: hash chain and anchors (doc 03).
--
-- The chain is appended ONLY through ledger.append(), which computes the hash
-- in the database under the head row lock. Application code never inserts into
-- ledger.entry directly, so a bug in Go cannot fork or corrupt the chain, and
-- the Go implementation (internal/ledger) is used to verify, not to write.
--
-- entry_hash = SHA-256( prev_hash || be64(seq) || be64(recorded_at unix micros)
--                     || be16(len(entity_type)) || entity_type
--                     || entity_id (16 bytes)
--                     || be16(len(event)) || event
--                     || payload_sha256 )
-- =============================================================================

CREATE TABLE ledger.head (
    id         smallint PRIMARY KEY CHECK (id = 1),
    last_seq   bigint NOT NULL CHECK (last_seq >= 0),
    last_hash  bytea NOT NULL CHECK (octet_length(last_hash) = 32)
);
INSERT INTO ledger.head VALUES (1, 0, '\x0000000000000000000000000000000000000000000000000000000000000000');

CREATE TABLE ledger.entry (
    seq             bigint PRIMARY KEY CHECK (seq >= 1),
    recorded_at     timestamptz NOT NULL,
    entity_type     text NOT NULL CHECK (entity_type ~ '^[a-z][a-z_]{0,39}$'),
    entity_id       uuid NOT NULL,
    event           text NOT NULL CHECK (event ~ '^[a-z][a-z_]{0,39}$'),
    payload_sha256  bytea NOT NULL CHECK (octet_length(payload_sha256) = 32),
    prev_hash       bytea NOT NULL CHECK (octet_length(prev_hash) = 32),
    entry_hash      bytea NOT NULL CHECK (octet_length(entry_hash) = 32),
    actor_id        uuid REFERENCES registry.actor(id)
);
CREATE INDEX ledger_entry_entity_idx ON ledger.entry (entity_type, entity_id);

CREATE TRIGGER ledger_entry_immutable BEFORE UPDATE OR DELETE ON ledger.entry
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
CREATE TRIGGER ledger_entry_no_truncate BEFORE TRUNCATE ON ledger.entry
    FOR EACH STATEMENT EXECUTE FUNCTION registry.forbid_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.compute_hash(
    p_prev bytea, p_seq bigint, p_at timestamptz, p_entity_type text,
    p_entity_id uuid, p_event text, p_payload bytea) RETURNS bytea
LANGUAGE sql IMMUTABLE STRICT AS $$
    -- pg_catalog.sha256 (PG 11+), not pgcrypto's digest(): managed hosts such
    -- as Supabase install pgcrypto in their own schema, so public.digest would
    -- not exist there.
    SELECT pg_catalog.sha256(
          p_prev
       || int8send(p_seq)
       || int8send((extract(epoch FROM p_at) * 1000000)::bigint)
       || int2send(octet_length(convert_to(p_entity_type, 'UTF8'))::smallint) || convert_to(p_entity_type, 'UTF8')
       || uuid_send(p_entity_id)
       || int2send(octet_length(convert_to(p_event, 'UTF8'))::smallint) || convert_to(p_event, 'UTF8')
       || p_payload)
$$;
-- +goose StatementEnd

-- Appends one entry. The SELECT ... FOR UPDATE on the single head row
-- serialises appenders; under READ COMMITTED a waiter re-reads the committed
-- head after the lock is released, so the chain cannot fork and seq stays
-- gap-free (a rollback undoes the head update too). Call it as the LAST
-- statement of a business transaction to keep the lock short.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.append(
    p_entity_type text, p_entity_id uuid, p_event text, p_payload_sha256 bytea, p_actor_id uuid)
RETURNS ledger.entry
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
DECLARE
    h ledger.head;
    e ledger.entry;
BEGIN
    SELECT * INTO STRICT h FROM ledger.head WHERE id = 1 FOR UPDATE;
    e.seq            := h.last_seq + 1;
    e.recorded_at    := date_trunc('microseconds', clock_timestamp());
    e.entity_type    := p_entity_type;
    e.entity_id      := p_entity_id;
    e.event          := p_event;
    e.payload_sha256 := p_payload_sha256;
    e.prev_hash      := h.last_hash;
    e.actor_id       := p_actor_id;
    e.entry_hash     := ledger.compute_hash(e.prev_hash, e.seq, e.recorded_at, e.entity_type,
                                            e.entity_id, e.event, e.payload_sha256);
    INSERT INTO ledger.entry SELECT e.*;
    UPDATE ledger.head SET last_seq = e.seq, last_hash = e.entry_hash WHERE id = 1;
    RETURN e;
END $$;
-- +goose StatementEnd

-- Returns the first seq whose link or hash does not check out (NULL if the
-- range is intact) and how many entries were checked. Also checks that the
-- head row agrees with the last entry when the range runs to the end.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.verify_chain(p_from bigint DEFAULT 1, p_to bigint DEFAULT NULL)
RETURNS TABLE (first_bad_seq bigint, checked bigint)
LANGUAGE plpgsql STABLE AS $$
DECLARE
    r ledger.entry;
    prev bytea;
    expected bigint := GREATEST(p_from, 1);
    n bigint := 0;
    h ledger.head;
BEGIN
    IF expected = 1 THEN
        prev := '\x0000000000000000000000000000000000000000000000000000000000000000';
    ELSE
        SELECT entry_hash INTO prev FROM ledger.entry WHERE seq = expected - 1;
        IF prev IS NULL THEN first_bad_seq := expected - 1; checked := 0; RETURN NEXT; RETURN; END IF;
    END IF;
    FOR r IN SELECT * FROM ledger.entry WHERE seq >= expected AND (p_to IS NULL OR seq <= p_to) ORDER BY seq LOOP
        IF r.seq <> expected OR r.prev_hash <> prev
           OR r.entry_hash <> ledger.compute_hash(r.prev_hash, r.seq, r.recorded_at, r.entity_type,
                                                  r.entity_id, r.event, r.payload_sha256) THEN
            first_bad_seq := LEAST(r.seq, expected); checked := n; RETURN NEXT; RETURN;
        END IF;
        prev := r.entry_hash; expected := r.seq + 1; n := n + 1;
    END LOOP;
    IF p_to IS NULL THEN
        SELECT * INTO h FROM ledger.head WHERE id = 1;
        IF h.last_seq <> expected - 1 OR h.last_hash <> prev THEN
            first_bad_seq := h.last_seq; checked := n; RETURN NEXT; RETURN;
        END IF;
    END IF;
    first_bad_seq := NULL; checked := n; RETURN NEXT;
END $$;
-- +goose StatementEnd

-- An anchor fingerprints entries from_seq..to_seq on an external witness.
-- The row is written as 'submitting' BEFORE the external call, so a crashed
-- worker resumes with exactly the same range (see internal/chain/worker.go).
CREATE TABLE ledger.anchor (
    id            uuid PRIMARY KEY,
    method        text NOT NULL CHECK (method IN ('fabric','simulated','rfc3161','nic_property_chain')),
    from_seq      bigint NOT NULL CHECK (from_seq >= 1),
    to_seq        bigint NOT NULL,
    head_hash     bytea NOT NULL CHECK (octet_length(head_hash) = 32),
    merkle_root   bytea NOT NULL CHECK (octet_length(merkle_root) = 32),
    entry_count   integer NOT NULL CHECK (entry_count > 0),
    status        text NOT NULL CHECK (status IN ('submitting','confirmed')),
    external_ref  text,
    proof         jsonb,
    attempts      integer NOT NULL DEFAULT 0,
    last_error    text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    confirmed_at  timestamptz,
    CONSTRAINT anchor_range_valid CHECK (to_seq >= from_seq AND entry_count = to_seq - from_seq + 1),
    CONSTRAINT anchor_confirmed_has_ref CHECK ((status = 'confirmed') = (confirmed_at IS NOT NULL AND external_ref IS NOT NULL)),
    CONSTRAINT anchor_method_from_uq UNIQUE (method, from_seq)
);
CREATE UNIQUE INDEX anchor_one_inflight ON ledger.anchor (method) WHERE status = 'submitting';
CREATE INDEX anchor_range_idx ON ledger.anchor (method, to_seq);

-- Ranges per method must be contiguous: no gaps, no overlaps.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.anchor_contiguous() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE last_to bigint;
BEGIN
    SELECT COALESCE(max(to_seq), 0) INTO last_to FROM ledger.anchor WHERE method = NEW.method;
    IF NEW.from_seq <> last_to + 1 THEN
        RAISE EXCEPTION 'anchor %: from_seq % must follow %', NEW.method, NEW.from_seq, last_to
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER anchor_contiguous BEFORE INSERT ON ledger.anchor
    FOR EACH ROW EXECUTE FUNCTION ledger.anchor_contiguous();
