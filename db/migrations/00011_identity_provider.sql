-- +goose Up
-- =============================================================================
-- 00011 identity moves to an external provider (ADR 0008).
--
-- Supabase Auth issues sessions; the API verifies its JWTs and maps the token
-- subject to registry.actor.external_subject. The prototype's own login
-- (bcrypt credentials, cookie sessions) is removed.
--
--   * pii.login_credential and iam.session are dropped. pii.erase_party no
--     longer touches them; erasure now also clears external_subject so the
--     provider account, even if it were not deleted, resolves to nothing.
--   * One ACTIVE actor per subject (partial unique index). A person can hold
--     a deactivated actor in one organisation and an active one in another;
--     the request path resolves the active one.
--   * BUG FIXED: actor_subject_uq (organisation_id, external_subject) blocked
--     re-inviting a deactivated member to the same organisation. The
--     acceptance path now reactivates that actor instead, so the constraint
--     stays and keeps the audit trail on one actor id.
-- =============================================================================

DROP FUNCTION pii.erase_party(uuid, text);
DROP TABLE iam.session;
DROP TABLE pii.login_credential;

ALTER TABLE registry.actor
    ADD CONSTRAINT actor_subject_shape CHECK (external_subject IS NULL OR length(external_subject) BETWEEN 1 AND 255);
CREATE UNIQUE INDEX actor_active_subject_uq ON registry.actor (external_subject)
    WHERE is_active AND external_subject IS NOT NULL;
CREATE INDEX actor_subject_idx ON registry.actor (external_subject) WHERE external_subject IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION pii.erase_party(p_id uuid, p_reason text) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE pii.party
       SET display_name = NULL, name_normalised = NULL, name_vernacular = NULL,
           father_or_spouse = NULL, pan_hmac = NULL, contact_email = NULL, contact_phone = NULL,
           erased_at = now(), erasure_reason = p_reason
     WHERE id = p_id AND erased_at IS NULL;

    UPDATE registry.actor SET is_active = false, external_subject = NULL
     WHERE party_id = p_id AND (is_active OR external_subject IS NOT NULL);
END $$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION pii.erase_party(uuid, text) TO registry_app;
