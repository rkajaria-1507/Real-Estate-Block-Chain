-- +goose Up
-- =============================================================================
-- 00021 authoritative email confirmation for invitation acceptance.
--
-- The access token's email_verified signal can come from user_metadata, which
-- the user can write. When the identity provider's user table lives in this
-- database (Supabase: auth.users), read email and email_confirmed_at from it
-- instead. Elsewhere (CI, other providers) the function reports no source and
-- the API falls back to the token claims (doc 10 §12, ADR 0008).
--
-- SECURITY DEFINER with a fixed search_path: the serving role gets one narrow
-- function, never SELECT on auth.users.
-- =============================================================================

-- +goose StatementBegin
DO $mig$
BEGIN
    IF to_regclass('auth.users') IS NOT NULL THEN
        EXECUTE $f$
        CREATE OR REPLACE FUNCTION iam.idp_email_status(p_subject text)
        RETURNS TABLE (has_source boolean, email text, confirmed boolean)
        LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $body$
            SELECT true, lower(btrim(u.email::text)), u.email_confirmed_at IS NOT NULL
              FROM auth.users u
             WHERE u.id::text = p_subject AND u.deleted_at IS NULL
            UNION ALL
            SELECT true, NULL::text, false
             WHERE NOT EXISTS (SELECT 1 FROM auth.users u WHERE u.id::text = p_subject AND u.deleted_at IS NULL)
        $body$
        $f$;
    ELSE
        EXECUTE $f$
        CREATE OR REPLACE FUNCTION iam.idp_email_status(p_subject text)
        RETURNS TABLE (has_source boolean, email text, confirmed boolean)
        LANGUAGE sql IMMUTABLE AS $body$ SELECT false, NULL::text, false $body$
        $f$;
    END IF;
END
$mig$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION iam.idp_email_status(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION iam.idp_email_status(text) TO registry_app;

-- +goose Down
DROP FUNCTION IF EXISTS iam.idp_email_status(text);
