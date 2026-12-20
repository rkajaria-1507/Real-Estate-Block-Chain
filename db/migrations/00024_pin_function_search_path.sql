-- +goose Up
-- =============================================================================
-- 00024 pin search_path on every function in the application schemas.
--
-- Supabase's advisor (function_search_path_mutable) flags functions whose
-- search_path is taken from the caller. Every function here schema-qualifies
-- what it touches and uses only pg_catalog built-ins, so an empty-ish path is
-- safe and removes a search-path hijack class from trigger and helper
-- functions. SECURITY DEFINER functions already set their own path and are
-- skipped (proconfig IS NOT NULL).
--
-- Functions created by later migrations must carry SET search_path themselves;
-- re-running this block would also catch them.
-- =============================================================================
-- +goose StatementBegin
DO $mig$
DECLARE f record;
BEGIN
    FOR f IN
        SELECT p.oid::regprocedure AS sig
          FROM pg_proc p
          JOIN pg_namespace n ON n.oid = p.pronamespace
         WHERE n.nspname IN ('registry', 'pii', 'ledger', 'portal', 'iam')
           AND p.prokind = 'f'
           AND p.proconfig IS NULL
    LOOP
        EXECUTE format('ALTER FUNCTION %s SET search_path = pg_catalog, pg_temp', f.sig);
    END LOOP;
END
$mig$;
-- +goose StatementEnd

-- +goose Down
-- Forward-only: no down step.
