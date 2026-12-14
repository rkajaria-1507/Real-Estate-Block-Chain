-- +goose Up
-- =============================================================================
-- 00007 portal (doc 05): property list, review queue, search requests,
-- document audience, entitlements, access log.
--
-- Billing is deliberately absent. An entitlement records WHICH policy granted
-- it and what that policy charged, but the schema knows nothing about credits,
-- subscriptions or tiers; each pricing model adds its own tables behind the
-- billing.Policy interface (internal/billing). Only the free policy exists.
-- =============================================================================

-- A profile list entry. Never evidence of ownership.
CREATE TABLE portal.account_property (
    organisation_id   uuid NOT NULL REFERENCES registry.organisation(id),
    property_unit_id  uuid NOT NULL REFERENCES registry.property_unit(id),
    relation          text NOT NULL CHECK (relation IN ('added','client_file','watching')),
    added_by          uuid NOT NULL REFERENCES registry.actor(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organisation_id, property_unit_id)
);
CREATE INDEX account_property_unit_idx ON portal.account_property (property_unit_id);

-- Generic state-machine guard: allowed transitions are data, checked on UPDATE.
CREATE TABLE portal.status_transition (
    entity      text NOT NULL,
    from_status text NOT NULL,
    to_status   text NOT NULL,
    PRIMARY KEY (entity, from_status, to_status)
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION portal.guard_transition() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
        SELECT 1 FROM portal.status_transition
         WHERE entity = TG_TABLE_NAME AND from_status = OLD.status AND to_status = NEW.status) THEN
        RAISE EXCEPTION '%: % -> % is not an allowed transition', TG_TABLE_NAME, OLD.status, NEW.status
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- ---------------------------------------------------------------- submissions
CREATE TABLE portal.submission (
    id                uuid PRIMARY KEY,
    organisation_id   uuid NOT NULL REFERENCES registry.organisation(id),
    property_unit_id  uuid NOT NULL REFERENCES registry.property_unit(id),
    created_by        uuid NOT NULL REFERENCES registry.actor(id),
    status            text NOT NULL DEFAULT 'draft' CHECK (status IN
                        ('draft','submitted','in_review','needs_info','accepted','rejected','withdrawn')),
    customer_note     text CHECK (length(customer_note) <= 2000),
    submitted_at      timestamptz,
    due_at            timestamptz,
    reviewer_id       uuid REFERENCES registry.actor(id),
    claimed_at        timestamptz,
    decided_at        timestamptz,
    decision_reason   text CHECK (length(decision_reason) <= 2000),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    row_version       integer NOT NULL DEFAULT 0,
    CONSTRAINT submission_submitted_has_due CHECK
        (status IN ('draft','withdrawn') OR (submitted_at IS NOT NULL AND due_at IS NOT NULL)),
    CONSTRAINT submission_review_has_reviewer CHECK
        (status NOT IN ('in_review','accepted','rejected','needs_info') OR reviewer_id IS NOT NULL),
    CONSTRAINT submission_decided CHECK
        ((status IN ('accepted','rejected')) = (decided_at IS NOT NULL)),
    CONSTRAINT submission_reason_required CHECK
        (status NOT IN ('rejected','needs_info') OR decision_reason IS NOT NULL)
);
CREATE INDEX submission_queue_idx ON portal.submission (due_at) WHERE status IN ('submitted','in_review');
CREATE INDEX submission_org_idx ON portal.submission (organisation_id, created_at DESC);
CREATE TRIGGER submission_touch BEFORE UPDATE ON portal.submission
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();
CREATE TRIGGER submission_transition BEFORE UPDATE OF status ON portal.submission
    FOR EACH ROW EXECUTE FUNCTION portal.guard_transition();

INSERT INTO portal.status_transition (entity, from_status, to_status) VALUES
    ('submission','draft','submitted'),
    ('submission','draft','withdrawn'),
    ('submission','submitted','in_review'),
    ('submission','submitted','withdrawn'),
    ('submission','in_review','submitted'),   -- reviewer releases the claim
    ('submission','in_review','needs_info'),
    ('submission','in_review','accepted'),
    ('submission','in_review','rejected'),
    ('submission','needs_info','submitted'),
    ('submission','needs_info','withdrawn');

-- Files are NOT evidence until the submission is accepted (I21); on acceptance
-- each file becomes a source_snapshot and snapshot_id is filled once.
CREATE TABLE portal.submission_file (
    id                 uuid PRIMARY KEY,
    submission_id      uuid NOT NULL REFERENCES portal.submission(id),
    uploaded_by        uuid NOT NULL REFERENCES registry.actor(id),
    object_key         text NOT NULL,
    encryption_key_id  text NOT NULL,
    content_sha256     bytea NOT NULL CHECK (octet_length(content_sha256) = 32),
    size_bytes         bigint NOT NULL CHECK (size_bytes > 0),
    media_type         text NOT NULL,
    original_filename  text NOT NULL CHECK (length(original_filename) BETWEEN 1 AND 255),
    snapshot_id        uuid REFERENCES registry.source_snapshot(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT submission_file_content_uq UNIQUE (submission_id, content_sha256)
);
CREATE INDEX submission_file_sub_idx ON portal.submission_file (submission_id);
CREATE INDEX submission_file_object_idx ON portal.submission_file (object_key);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION portal.submission_file_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'submission files are not deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF OLD.snapshot_id IS NOT NULL
       OR (to_jsonb(NEW) - 'snapshot_id') IS DISTINCT FROM (to_jsonb(OLD) - 'snapshot_id') THEN
        RAISE EXCEPTION 'submission_file %: only setting snapshot_id once is allowed', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER submission_file_guard BEFORE UPDATE OR DELETE ON portal.submission_file
    FOR EACH ROW EXECUTE FUNCTION portal.submission_file_guard();

-- ------------------------------------------------------------ search requests
CREATE TABLE portal.search_request (
    id                   uuid PRIMARY KEY,
    organisation_id      uuid NOT NULL REFERENCES registry.organisation(id),
    requested_by         uuid NOT NULL REFERENCES registry.actor(id),
    property_unit_id     uuid REFERENCES registry.property_unit(id),
    address_text         text CHECK (length(address_text) <= 1000),
    land_details         text CHECK (length(land_details) <= 2000),
    priority             text NOT NULL CHECK (priority IN ('standard','express')),
    status               text NOT NULL DEFAULT 'open' CHECK (status IN
                           ('open','sourcing','fulfilled','not_found','cancelled')),
    -- no route for paid agents: only lawfully obtained records (doc 05 s3.2)
    route                text CHECK (route IN ('rti','certified_copy','customer_obtained','public_portal_by_customer')),
    assigned_to          uuid REFERENCES registry.actor(id),
    due_at               timestamptz NOT NULL,
    sourcing_cost_paise  bigint CHECK (sourcing_cost_paise >= 0),
    outcome_note         text CHECK (length(outcome_note) <= 2000),
    closed_at            timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    row_version          integer NOT NULL DEFAULT 0,
    CONSTRAINT search_request_has_subject CHECK
        (num_nonnulls(property_unit_id, NULLIF(btrim(address_text), ''), NULLIF(btrim(land_details), '')) > 0),
    CONSTRAINT search_request_sourcing_fields CHECK
        (status IN ('open','cancelled') OR (property_unit_id IS NOT NULL AND route IS NOT NULL AND assigned_to IS NOT NULL)),
    CONSTRAINT search_request_closed CHECK
        ((status IN ('fulfilled','not_found','cancelled')) = (closed_at IS NOT NULL)),
    CONSTRAINT search_request_not_found_note CHECK (status <> 'not_found' OR outcome_note IS NOT NULL)
);
CREATE INDEX search_request_queue_idx ON portal.search_request (due_at) WHERE status IN ('open','sourcing');
CREATE INDEX search_request_org_idx ON portal.search_request (organisation_id, created_at DESC);
CREATE TRIGGER search_request_touch BEFORE UPDATE ON portal.search_request
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();
CREATE TRIGGER search_request_transition BEFORE UPDATE OF status ON portal.search_request
    FOR EACH ROW EXECUTE FUNCTION portal.guard_transition();

INSERT INTO portal.status_transition (entity, from_status, to_status) VALUES
    ('search_request','open','sourcing'),
    ('search_request','open','cancelled'),
    ('search_request','sourcing','fulfilled'),
    ('search_request','sourcing','not_found');

-- ------------------------------------------------------------ document access
-- Which organisations may SEE (not open) a document they do not own. With
-- document sharing off (the default) this is the only way a platform-sourced
-- record reaches a customer: the request that asked for it.
CREATE TABLE portal.document_audience (
    snapshot_id        uuid NOT NULL REFERENCES registry.source_snapshot(id),
    organisation_id    uuid NOT NULL REFERENCES registry.organisation(id),
    reason             text NOT NULL CHECK (reason IN ('search_request','platform_grant')),
    search_request_id  uuid REFERENCES portal.search_request(id),
    granted_by         uuid NOT NULL REFERENCES registry.actor(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (snapshot_id, organisation_id),
    CONSTRAINT document_audience_request CHECK ((reason = 'search_request') = (search_request_id IS NOT NULL))
);
CREATE INDEX document_audience_org_idx ON portal.document_audience (organisation_id);

-- An unlock. Belongs to the organisation (a firm unlocks once, not per
-- associate). Policy-agnostic: `policy` names the billing.Policy that granted
-- it and price_* is what that policy charged, copied so later price changes
-- never rewrite history.
CREATE TABLE portal.entitlement (
    id               uuid PRIMARY KEY,
    organisation_id  uuid NOT NULL REFERENCES registry.organisation(id),
    snapshot_id      uuid NOT NULL REFERENCES registry.source_snapshot(id),
    policy           text NOT NULL CHECK (policy ~ '^[a-z][a-z0-9_]{0,39}$'),
    price_minor      bigint NOT NULL CHECK (price_minor >= 0),
    price_unit       text NOT NULL CHECK (price_unit ~ '^[a-z][a-z0-9_]{0,19}$'),
    policy_ref       text CHECK (length(policy_ref) <= 200),
    idempotency_key  text NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 200),
    unlocked_by      uuid NOT NULL REFERENCES registry.actor(id),
    record_as_of     date NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT entitlement_org_snapshot_uq UNIQUE (organisation_id, snapshot_id),       -- I18
    CONSTRAINT entitlement_org_idem_uq UNIQUE (organisation_id, idempotency_key)
);
CREATE INDEX entitlement_snapshot_idx ON portal.entitlement (snapshot_id);
CREATE TRIGGER entitlement_immutable BEFORE UPDATE OR DELETE ON portal.entitlement
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();

-- Every view and download (DPDP accountability; any dispute). Append-only.
-- Partition by month once it grows (doc 02 s4.6); a plain table is fine for
-- the prototype.
CREATE TABLE portal.access_log (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id         uuid NOT NULL REFERENCES registry.actor(id),
    organisation_id  uuid NOT NULL REFERENCES registry.organisation(id),
    snapshot_id      uuid NOT NULL REFERENCES registry.source_snapshot(id),
    action           text NOT NULL CHECK (action IN ('view','download')),
    purpose          text NOT NULL CHECK (length(purpose) BETWEEN 1 AND 200),
    at               timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX access_log_snapshot_idx ON portal.access_log (snapshot_id, at DESC);
CREATE TRIGGER access_log_immutable BEFORE UPDATE OR DELETE ON portal.access_log
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
