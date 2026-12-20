-- +goose Up
-- =============================================================================
-- 00023 keep the migration ledger out of the public Data API.
--
-- goose keeps its version table in public. On Supabase, PostgREST exposes the
-- public schema, and the anon and authenticated roles get default grants on
-- new tables there. So anyone holding the (public) publishable key could
-- read, rewrite or TRUNCATE public.goose_db_version, and the next cold start
-- would re-run every migration against a live database. Supabase's advisor
-- reports it as rls_disabled_in_public (ERROR).
--
-- RLS with no policies denies those roles. The table owner (the migration
-- role) bypasses RLS, so goose is unaffected. Revoke the grants as well, and
-- only where the roles exist: CI and local Postgres have no anon role.
-- =============================================================================
ALTER TABLE public.goose_db_version ENABLE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $mig$
DECLARE r text;
BEGIN
    FOREACH r IN ARRAY ARRAY['anon', 'authenticated'] LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r) THEN
            EXECUTE format('REVOKE ALL ON public.goose_db_version FROM %I', r);
        END IF;
    END LOOP;
END
$mig$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE public.goose_db_version DISABLE ROW LEVEL SECURITY;
