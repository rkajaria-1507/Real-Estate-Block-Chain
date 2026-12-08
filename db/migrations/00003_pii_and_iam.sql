-- +goose Up
-- =============================================================================
-- 00003 personal data (DPDP Act 2023) and login.
--
--   * No Aadhaar, ever. There is deliberately no column for it.
--   * PAN only as a keyed HMAC (pepper outside the database).
--   * Erasure scrubs in place and stamps erased_at; ids survive so foreign
--     keys and ledger hashes stay valid.
--
-- Reviewed from model-drafts/V3. Changes vs the draft:
--   * Login email + password hash added in pii.login_credential: an email is
--     personal data, so it lives in the erasable schema.
--   * BUG FIXED: erase_party left the person's login working. Erasure now also
--     deletes credentials, revokes sessions and deactivates the actor.
-- =============================================================================

CREATE TABLE pii.party (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind              text NOT NULL CHECK (kind IN ('individual','company','trust','government','other')),
    display_name      text,
    name_normalised   text,
    name_vernacular   text,
    father_or_spouse  text,
    pan_hmac          bytea,
    contact_email     text,
    contact_phone     text,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    row_version       integer NOT NULL DEFAULT 0,
    erased_at         timestamptz,
    erasure_reason    text,
    CONSTRAINT party_erased_is_empty CHECK (
        erased_at IS NULL OR (display_name IS NULL AND name_normalised IS NULL AND name_vernacular IS NULL
                              AND father_or_spouse IS NULL AND pan_hmac IS NULL
                              AND contact_email IS NULL AND contact_phone IS NULL)),
    CONSTRAINT party_live_has_name CHECK (erased_at IS NOT NULL OR display_name IS NOT NULL)
);
CREATE INDEX party_name_norm_idx ON pii.party (name_normalised) WHERE erased_at IS NULL;
CREATE INDEX party_pan_idx ON pii.party (pan_hmac) WHERE pan_hmac IS NOT NULL;
CREATE TRIGGER party_touch BEFORE UPDATE ON pii.party
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pii.forbid_unerase() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.erased_at IS NOT NULL AND NEW.erased_at IS DISTINCT FROM OLD.erased_at THEN
        RAISE EXCEPTION 'party % was erased on % and cannot be restored', OLD.id, OLD.erased_at
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER party_no_unerase BEFORE UPDATE ON pii.party
    FOR EACH ROW EXECUTE FUNCTION pii.forbid_unerase();

ALTER TABLE registry.actor
    ADD CONSTRAINT actor_party_fk FOREIGN KEY (party_id) REFERENCES pii.party(id);

-- One login per user actor. Email compared case-insensitively.
CREATE TABLE pii.login_credential (
    actor_id       uuid PRIMARY KEY REFERENCES registry.actor(id),
    email          text NOT NULL CHECK (email = lower(btrim(email)) AND position('@' IN email) > 1),
    password_hash  text NOT NULL,            -- bcrypt; never the password
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    row_version    integer NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX login_credential_email_uq ON pii.login_credential (email);
CREATE TRIGGER login_credential_touch BEFORE UPDATE ON pii.login_credential
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

-- Server-side sessions. Only a SHA-256 of the cookie token is stored, so a
-- leaked database dump cannot be replayed as live sessions.
CREATE TABLE iam.session (
    token_hash    bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    actor_id      uuid NOT NULL REFERENCES registry.actor(id),
    csrf_token    text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    CONSTRAINT session_expiry_after_create CHECK (expires_at > created_at)
);
CREATE INDEX session_actor_idx ON iam.session (actor_id) WHERE revoked_at IS NULL;
CREATE INDEX session_expires_idx ON iam.session (expires_at);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pii.erase_party(p_id uuid, p_reason text) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE pii.party
       SET display_name = NULL, name_normalised = NULL, name_vernacular = NULL,
           father_or_spouse = NULL, pan_hmac = NULL, contact_email = NULL, contact_phone = NULL,
           erased_at = now(), erasure_reason = p_reason
     WHERE id = p_id AND erased_at IS NULL;

    UPDATE iam.session SET revoked_at = now()
     WHERE revoked_at IS NULL AND actor_id IN (SELECT id FROM registry.actor WHERE party_id = p_id);
    DELETE FROM pii.login_credential
     WHERE actor_id IN (SELECT id FROM registry.actor WHERE party_id = p_id);
    UPDATE registry.actor SET is_active = false WHERE party_id = p_id AND is_active;
END $$;
-- +goose StatementEnd
