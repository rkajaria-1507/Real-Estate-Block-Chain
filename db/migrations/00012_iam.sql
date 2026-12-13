-- +goose Up
-- =============================================================================
-- 00012 invitations, access requests and the administrative audit trail.
--
-- Invitations (doc 10 s3): sign-up is closed; an account exists only because
-- someone with authority invited that email. Only SHA-256 of the token is
-- stored, so a database dump cannot be replayed as join links. The invited
-- email is personal data outside the pii schema, so it is scrubbed when the
-- invitation is used, and by the sweeper 30 days after it lapses.
--
-- Access requests come from the public site and hold a name and an email,
-- so they live in pii and are purged by the sweeper once triaged and old.
--
-- iam.audit_event records every privileged action (organisation and member
-- changes, invitations, access-request triage). portal.access_log is the
-- wrong shape for this: it is keyed to a document and limited to view or
-- download. Audit rows carry ids and codes, never personal data.
-- =============================================================================

CREATE TABLE iam.invitation (
    id                 uuid PRIMARY KEY,
    organisation_id    uuid NOT NULL REFERENCES registry.organisation(id),
    email_normalised   text CHECK (email_normalised = lower(btrim(email_normalised))
                                   AND length(email_normalised) BETWEEN 3 AND 254
                                   AND position('@' IN email_normalised) > 1),
    role               text NOT NULL CHECK (role IN
                         ('customer_admin','customer_member','platform_admin','platform_reviewer','platform_sourcer')),
    token_hash         bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    invited_by         uuid NOT NULL REFERENCES registry.actor(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    accepted_at        timestamptz,
    accepted_actor_id  uuid REFERENCES registry.actor(id),
    revoked_at         timestamptz,
    revoked_by         uuid REFERENCES registry.actor(id),
    scrubbed_at        timestamptz,
    CONSTRAINT invitation_expiry_after_create CHECK (expires_at > created_at),
    CONSTRAINT invitation_accepted_consistent CHECK ((accepted_at IS NULL) = (accepted_actor_id IS NULL)),
    CONSTRAINT invitation_not_both CHECK (accepted_at IS NULL OR revoked_at IS NULL),
    CONSTRAINT invitation_email_present CHECK (email_normalised IS NOT NULL OR scrubbed_at IS NOT NULL)
);
CREATE INDEX invitation_org_idx ON iam.invitation (organisation_id, created_at DESC, id DESC);
-- one live invitation per email per organisation (lapsed ones are revoked first)
CREATE UNIQUE INDEX invitation_pending_uq ON iam.invitation (organisation_id, email_normalised)
    WHERE accepted_at IS NULL AND revoked_at IS NULL AND email_normalised IS NOT NULL;

-- Role must fit the organisation, exactly as for actors.
-- +goose StatementBegin
CREATE FUNCTION iam.invitation_role_matches_org() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE org_kind text;
BEGIN
    SELECT kind INTO org_kind FROM registry.organisation WHERE id = NEW.organisation_id;
    IF (NEW.role LIKE 'platform\_%') <> (org_kind = 'platform') THEN
        RAISE EXCEPTION 'role % is not allowed in an organisation of kind %', NEW.role, org_kind
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER invitation_role_guard BEFORE INSERT ON iam.invitation
    FOR EACH ROW EXECUTE FUNCTION iam.invitation_role_matches_org();

CREATE TABLE pii.access_request (
    id            uuid PRIMARY KEY,
    name          text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    email         text NOT NULL CHECK (email = lower(btrim(email)) AND length(email) BETWEEN 3 AND 254),
    organisation  text NOT NULL CHECK (length(btrim(organisation)) BETWEEN 1 AND 200),
    segment       text NOT NULL CHECK (segment IN ('law_firm','lender','broker','developer','government','individual','other')),
    message       text CHECK (length(message) <= 2000),
    status        text NOT NULL DEFAULT 'new' CHECK (status IN ('new','contacted','invited','declined','spam')),
    note          text CHECK (length(note) <= 2000),
    created_at    timestamptz NOT NULL DEFAULT now(),
    triaged_at    timestamptz,
    triaged_by    uuid REFERENCES registry.actor(id),
    CONSTRAINT access_request_triaged CHECK ((status = 'new') = (triaged_at IS NULL))
);
CREATE INDEX access_request_list_idx ON pii.access_request (created_at DESC, id DESC);
CREATE INDEX access_request_status_idx ON pii.access_request (status, created_at DESC, id DESC);

CREATE TABLE iam.audit_event (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at               timestamptz NOT NULL DEFAULT now(),
    actor_id         uuid REFERENCES registry.actor(id),           -- NULL: operator CLI
    action           text NOT NULL CHECK (action ~ '^[a-z][a-z_.]{2,60}$'),
    organisation_id  uuid REFERENCES registry.organisation(id),    -- organisation acted upon
    target_type      text NOT NULL CHECK (target_type ~ '^[a-z][a-z_]{1,40}$'),
    target_id        uuid,
    detail           jsonb NOT NULL DEFAULT '{}'::jsonb,
    request_id       text CHECK (length(request_id) <= 64)
);
CREATE INDEX audit_event_org_idx ON iam.audit_event (organisation_id, at DESC);
CREATE INDEX audit_event_target_idx ON iam.audit_event (target_type, target_id);
CREATE TRIGGER audit_event_immutable BEFORE UPDATE OR DELETE ON iam.audit_event
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();

GRANT SELECT, INSERT, UPDATE ON iam.invitation TO registry_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON pii.access_request TO registry_app;
GRANT SELECT, INSERT ON iam.audit_event TO registry_app;
