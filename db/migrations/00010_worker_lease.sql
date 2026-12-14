-- +goose Up
-- =============================================================================
-- 00010 pooler-safe lease for the anchoring worker.
--
-- Replaces the session advisory lock the worker took in 00006's era. Session
-- advisory locks are tied to one server connection; behind a transaction-mode
-- pooler (Supabase Supavisor, PgBouncer) the lock and the unlock can run on
-- different connections, so the lock leaks and anchoring stops for good. A row
-- with an expiry works through any pooler and survives a crashed holder.
-- =============================================================================

CREATE TABLE ledger.worker_lease (
    name       text PRIMARY KEY,
    holder     uuid,
    expires_at timestamptz NOT NULL DEFAULT '-infinity'
);

INSERT INTO ledger.worker_lease (name) VALUES ('anchor');

GRANT SELECT, UPDATE (holder, expires_at) ON ledger.worker_lease TO registry_app;
