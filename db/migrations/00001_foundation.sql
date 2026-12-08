-- +goose Up
-- =============================================================================
-- 00001 foundation: extensions, schemas, tenancy, actors, shared helpers.
--
-- Schema layout
--   registry : property, parcel, identifiers, evidence (business data)
--   pii      : personal data. Erasable. Nothing outside this schema may hold a
--              person's name, email, PAN, phone or address in clear text.
--   ledger   : append-only, hash-chained log + external anchors.
--   portal   : customer portal: review queue, search requests, entitlements.
--   iam      : sessions (no personal data; credentials live in pii).
--
-- Reviewed from model-drafts/V1. Changes vs the draft:
--   * organisation.kind gains 'individual' and 'broker' (doc 05: an individual
--     is a one-person organisation; brokers are the second channel).
--   * actor.role now carries the portal roles from doc 05 section 2. The draft
--     roles (analyst, advocate, lender_viewer, auditor) had no screens behind
--     them yet; add them back when a flow needs them.
--   * BUG FIXED: the draft let a platform role sit on a customer organisation,
--     which would hand a law-firm user the review queue. A trigger now ties
--     platform_* roles to the platform organisation.
-- =============================================================================

CREATE EXTENSION IF NOT EXISTS pgcrypto;    -- digest(), gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS btree_gist;  -- exclusion constraints mixing = and &&

CREATE SCHEMA IF NOT EXISTS registry;
CREATE SCHEMA IF NOT EXISTS pii;
CREATE SCHEMA IF NOT EXISTS ledger;
CREATE SCHEMA IF NOT EXISTS portal;
CREATE SCHEMA IF NOT EXISTS iam;

-- Keeps updated_at honest and bumps the optimistic-lock version on every UPDATE.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.touch_row() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    NEW.row_version := OLD.row_version + 1;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- Used on tables whose rows are evidence: once written they never change.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.forbid_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% on %.% is not allowed: rows are immutable',
        TG_OP, TG_TABLE_SCHEMA, TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END $$;
-- +goose StatementEnd

CREATE TABLE registry.organisation (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind         text NOT NULL CHECK (kind IN
                   ('platform','lender','law_firm','broker','government','developer','individual')),
    legal_name   text NOT NULL,
    short_code   text NOT NULL UNIQUE CHECK (short_code ~ '^[A-Z0-9_]{2,20}$'),
    is_active    boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    row_version  integer NOT NULL DEFAULT 0
);
-- Exactly one platform organisation: the platform roles and catalog ownership
-- below assume it.
CREATE UNIQUE INDEX organisation_single_platform ON registry.organisation ((true)) WHERE kind = 'platform';
CREATE TRIGGER organisation_touch BEFORE UPDATE ON registry.organisation
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

-- An actor is anyone or anything that writes data. Name and contact live in
-- pii.party so erasing a person keeps the audit trail intact.
CREATE TABLE registry.actor (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organisation_id  uuid NOT NULL REFERENCES registry.organisation(id),
    kind             text NOT NULL CHECK (kind IN ('user','service')),
    role             text NOT NULL CHECK (role IN
                       ('customer_admin','customer_member',
                        'platform_admin','platform_reviewer','platform_sourcer','system')),
    external_subject text,            -- OIDC sub, once an identity provider exists
    party_id         uuid,            -- FK added in 00003 once pii.party exists
    is_active        boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    row_version      integer NOT NULL DEFAULT 0,
    CONSTRAINT actor_subject_uq UNIQUE (organisation_id, external_subject)
);
CREATE INDEX actor_org_idx ON registry.actor (organisation_id);
CREATE TRIGGER actor_touch BEFORE UPDATE ON registry.actor
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.actor_role_matches_org() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE org_kind text;
BEGIN
    SELECT kind INTO org_kind FROM registry.organisation WHERE id = NEW.organisation_id;
    IF (NEW.role LIKE 'platform\_%' OR NEW.role = 'system') <> (org_kind = 'platform') THEN
        RAISE EXCEPTION 'role % is not allowed in an organisation of kind %', NEW.role, org_kind
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER actor_role_guard BEFORE INSERT OR UPDATE OF role, organisation_id ON registry.actor
    FOR EACH ROW EXECUTE FUNCTION registry.actor_role_matches_org();

-- Changing an organisation's kind would silently re-legitimise or orphan its
-- actors' roles, so kind is fixed at creation.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.organisation_kind_fixed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind IS DISTINCT FROM OLD.kind THEN
        RAISE EXCEPTION 'organisation.kind cannot change' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER organisation_kind_guard BEFORE UPDATE OF kind ON registry.organisation
    FOR EACH ROW EXECUTE FUNCTION registry.organisation_kind_fixed();
