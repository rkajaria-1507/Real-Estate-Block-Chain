-- +goose Up
-- =============================================================================
-- 00030 credits (ADR 0013): the first pricing policy with state.
--
-- A balance-based policy for the document bank. An organisation holds credits;
-- unlocking a document spends them. Everything about money lives here and in
-- internal/billing; portal.entitlement still knows nothing about credits
-- (ADR 0006).
--
--   credit_account   one row per organisation, the cached balance
--   credit_entry     append-only ledger of signed amounts (the truth)
--   credit_pack      what an organisation can buy (data, not code)
--   credit_purchase  one payment attempt for a pack; price and credits are
--                    copied at creation so a later price change cannot rewrite it
--   payment_event    provider webhook deliveries already processed (dedupe)
--
-- Invariants (checked by tests and by billing.Reconcile):
--   B1  credit_account.balance = SUM(credit_entry.amount) for the organisation
--   B2  balance >= 0 at all times
--   B3  an (organisation, idempotency_key) pair is applied at most once
--   B4  credit_entry rows are never updated or deleted
-- Amounts are integer credits and integer paise. Never floats.
-- =============================================================================

CREATE TABLE portal.credit_account (
    organisation_id  uuid PRIMARY KEY REFERENCES registry.organisation(id),
    balance          bigint NOT NULL DEFAULT 0 CHECK (balance >= 0),            -- B2
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE portal.credit_entry (
    id               uuid PRIMARY KEY,
    -- Order of application per organisation: inserts for one organisation are
    -- serialised by the account row lock, so seq order is apply order (created_at
    -- is the transaction start and can tie).
    seq              bigint GENERATED ALWAYS AS IDENTITY,
    organisation_id  uuid NOT NULL REFERENCES portal.credit_account(organisation_id),
    kind             text NOT NULL CHECK (kind IN
                       ('grant','purchase','unlock','refund','expiry','adjustment')),
    amount           bigint NOT NULL CHECK (amount <> 0),
    balance_after    bigint NOT NULL CHECK (balance_after >= 0),
    reference        text CHECK (length(reference) <= 200),   -- entitlement, purchase or grant id
    reason           text CHECK (length(reason) <= 500),      -- staff text; never personal data
    actor_id         uuid REFERENCES registry.actor(id),      -- null for system and webhook entries
    idempotency_key  text NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 200),
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credit_entry_idem_uq UNIQUE (organisation_id, idempotency_key),  -- B3
    CONSTRAINT credit_entry_sign CHECK (
        CASE kind
            WHEN 'grant'    THEN amount > 0
            WHEN 'purchase' THEN amount > 0
            WHEN 'refund'   THEN amount > 0
            WHEN 'unlock'   THEN amount < 0
            WHEN 'expiry'   THEN amount < 0
            ELSE true                               -- adjustment: either direction
        END),
    CONSTRAINT credit_entry_adjustment_reason CHECK (kind <> 'adjustment' OR reason IS NOT NULL)
);
CREATE UNIQUE INDEX credit_entry_org_seq_idx ON portal.credit_entry (organisation_id, seq DESC);

CREATE TRIGGER credit_entry_immutable BEFORE UPDATE OR DELETE ON portal.credit_entry   -- B4
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();

-- Moves the balance in the same statement as the entry, so the two cannot
-- drift. The application locks the account row and computes balance_after;
-- this trigger refuses any entry that does not follow from the locked balance
-- (a caller that skipped the lock, or raced), then applies it. It runs AFTER
-- INSERT on purpose: ON CONFLICT DO NOTHING for a replayed idempotency key
-- never fires it, so a replay cannot move the balance twice.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION portal.credit_entry_apply() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE cur bigint;
BEGIN
    SELECT balance INTO cur FROM portal.credit_account
     WHERE organisation_id = NEW.organisation_id FOR UPDATE;
    IF cur IS NULL THEN
        RAISE EXCEPTION 'credit_entry: no account for organisation %', NEW.organisation_id
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF cur + NEW.amount <> NEW.balance_after THEN
        RAISE EXCEPTION 'credit_entry: balance_after % does not follow from balance % and amount %',
            NEW.balance_after, cur, NEW.amount USING ERRCODE = 'serialization_failure';
    END IF;
    UPDATE portal.credit_account SET balance = NEW.balance_after, updated_at = now()
     WHERE organisation_id = NEW.organisation_id;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER credit_entry_apply AFTER INSERT ON portal.credit_entry
    FOR EACH ROW EXECUTE FUNCTION portal.credit_entry_apply();

-- Packs are data so pricing can change without a deploy. Prices were an
-- example in the 6 Dec meeting and are not settled: the rows below are
-- placeholders and INACTIVE, so nothing can be bought until staff enable a
-- pack on purpose (POST /billing/packs).
CREATE TABLE portal.credit_pack (
    code         text PRIMARY KEY CHECK (code ~ '^[a-z][a-z0-9_]{1,39}$'),
    label        text NOT NULL CHECK (length(label) BETWEEN 1 AND 80),
    credits      bigint NOT NULL CHECK (credits > 0),
    price_paise  bigint NOT NULL CHECK (price_paise > 0),
    currency     text NOT NULL DEFAULT 'INR' CHECK (currency = 'INR'),
    is_active    boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
INSERT INTO portal.credit_pack (code, label, credits, price_paise) VALUES
    ('starter',  'Starter (placeholder price)',  10,  500000),
    ('standard', 'Standard (placeholder price)', 50, 2000000),
    ('firm',     'Firm (placeholder price)',    200, 6000000);

CREATE TABLE portal.credit_purchase (
    id                 uuid PRIMARY KEY,
    organisation_id    uuid NOT NULL REFERENCES registry.organisation(id),
    pack_code          text NOT NULL REFERENCES portal.credit_pack(code),
    credits            bigint NOT NULL CHECK (credits > 0),
    amount_paise       bigint NOT NULL CHECK (amount_paise > 0),
    currency           text NOT NULL CHECK (currency = 'INR'),
    provider           text NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_]{0,19}$'),
    provider_order_id  text NOT NULL CHECK (length(provider_order_id) BETWEEN 1 AND 200),
    status             text NOT NULL DEFAULT 'created' CHECK (status IN ('created','paid','failed')),
    checkout           jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(checkout) = 'object'),  -- what the browser needs; no secrets
    created_by         uuid NOT NULL REFERENCES registry.actor(id),
    idempotency_key    text NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 200),
    created_at         timestamptz NOT NULL DEFAULT now(),
    settled_at         timestamptz,
    CONSTRAINT credit_purchase_idem_uq UNIQUE (organisation_id, idempotency_key),
    CONSTRAINT credit_purchase_order_uq UNIQUE (provider, provider_order_id),
    CONSTRAINT credit_purchase_settled CHECK ((status = 'created') = (settled_at IS NULL))   -- paid is terminal; failed may still turn paid
);
CREATE INDEX credit_purchase_org_idx ON portal.credit_purchase (organisation_id, created_at DESC, id DESC);
CREATE TRIGGER credit_purchase_transition BEFORE UPDATE OF status ON portal.credit_purchase
    FOR EACH ROW EXECUTE FUNCTION portal.guard_transition();
-- A purchase is a financial record: only status and settled_at may change.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION portal.credit_purchase_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'credit purchases are not deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF (to_jsonb(NEW) - 'status' - 'settled_at') IS DISTINCT FROM (to_jsonb(OLD) - 'status' - 'settled_at') THEN
        RAISE EXCEPTION 'credit_purchase %: only status and settled_at may change', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER credit_purchase_immutable BEFORE UPDATE OR DELETE ON portal.credit_purchase
    FOR EACH ROW EXECUTE FUNCTION portal.credit_purchase_guard();

INSERT INTO portal.status_transition (entity, from_status, to_status) VALUES
    ('credit_purchase','created','paid'),
    ('credit_purchase','created','failed'),
    ('credit_purchase','failed','paid');       -- gateways let a customer retry a failed attempt on the same order

-- Webhook deliveries are at-least-once and may arrive out of order. The
-- primary key is the dedupe: the first delivery of an event id wins.
CREATE TABLE portal.payment_event (
    provider      text NOT NULL,
    event_id      text NOT NULL CHECK (length(event_id) BETWEEN 1 AND 200),
    event_type    text NOT NULL CHECK (length(event_type) <= 100),
    purchase_id   uuid REFERENCES portal.credit_purchase(id),
    received_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, event_id)
);
CREATE TRIGGER payment_event_immutable BEFORE UPDATE OR DELETE ON portal.payment_event
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();

GRANT SELECT, INSERT, UPDATE ON portal.credit_account TO registry_app;
GRANT SELECT, INSERT ON portal.credit_entry TO registry_app;
GRANT SELECT, INSERT, UPDATE ON portal.credit_pack TO registry_app;
GRANT SELECT, INSERT, UPDATE ON portal.credit_purchase TO registry_app;
GRANT SELECT, INSERT ON portal.payment_event TO registry_app;

-- +goose Down
DROP TABLE portal.payment_event;
DROP TABLE portal.credit_purchase;
DROP TABLE portal.credit_pack;
DROP TABLE portal.credit_entry;
DROP TABLE portal.credit_account;
DROP FUNCTION portal.credit_purchase_guard();
DROP FUNCTION portal.credit_entry_apply();
DELETE FROM portal.status_transition WHERE entity = 'credit_purchase';
