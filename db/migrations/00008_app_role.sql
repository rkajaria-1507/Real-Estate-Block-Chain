-- +goose Up
-- =============================================================================
-- 00008 least-privilege application role.
--
-- Migrations run as the schema owner. The running service should log in as a
-- role that is granted `registry_app`, so it cannot write the ledger except
-- through ledger.append() (SECURITY DEFINER) and cannot alter schema.
-- In local development the service may use the owner role; production must
-- not (see README, "Database roles").
-- =============================================================================

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'registry_app') THEN
        CREATE ROLE registry_app NOLOGIN;
    END IF;
END $$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA registry, pii, ledger, portal, iam TO registry_app;
GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA registry, pii, portal, iam TO registry_app;
GRANT DELETE ON pii.login_credential, iam.session TO registry_app;
GRANT SELECT ON ALL TABLES IN SCHEMA ledger TO registry_app;
GRANT INSERT, UPDATE ON ledger.anchor TO registry_app;
GRANT EXECUTE ON FUNCTION ledger.append(text, uuid, text, bytea, uuid) TO registry_app;
GRANT EXECUTE ON FUNCTION ledger.verify_chain(bigint, bigint) TO registry_app;
GRANT EXECUTE ON FUNCTION pii.erase_party(uuid, text) TO registry_app;
REVOKE EXECUTE ON FUNCTION ledger.append(text, uuid, text, bytea, uuid) FROM PUBLIC;
