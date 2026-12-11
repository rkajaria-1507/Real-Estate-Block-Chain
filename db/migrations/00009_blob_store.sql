-- +goose Up
-- =============================================================================
-- 00009 Postgres-backed object store (BLOB_BACKEND=postgres).
--
-- For hosts without durable disk (Vercel functions). Rows hold the same
-- sealed envelope FSStore writes to files: AES-256-GCM ciphertext with a
-- wrapped data key, so the database never sees document plaintext.
-- Production should use S3-compatible storage instead (doc 01 s5); this
-- table then stays empty.
-- =============================================================================

CREATE SCHEMA IF NOT EXISTS blobstore;

CREATE TABLE blobstore.object (
    key        text PRIMARY KEY CHECK (key ~ '^[a-z]+/[0-9a-f-]{36}$'),
    sealed     bytea NOT NULL CHECK (octet_length(sealed) > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Ciphertext does not compress; skip the TOAST compression attempt.
ALTER TABLE blobstore.object ALTER COLUMN sealed SET STORAGE EXTERNAL;

GRANT USAGE ON SCHEMA blobstore TO registry_app;
GRANT SELECT, INSERT, DELETE ON blobstore.object TO registry_app;

