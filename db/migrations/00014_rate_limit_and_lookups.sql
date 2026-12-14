-- +goose Up
-- =============================================================================
-- 00014 shared rate limiting and the public document check.
--
-- Serverless instances share no memory, so the per-process limiter of the
-- prototype gave an attacker N times the budget. Counters live in Postgres:
-- one row per (bucket, key, window), bumped with an UPSERT. The key is a
-- SHA-256 of the client identifier (IP, subject), so no address is stored.
--
-- The public check looks documents up by content hash across organisations,
-- which the (organisation_id, content_sha256) unique index cannot serve.
-- =============================================================================

CREATE TABLE iam.rate_limit (
    bucket        text NOT NULL CHECK (bucket ~ '^[a-z][a-z0-9_.]{1,40}$'),
    key_hash      bytea NOT NULL CHECK (octet_length(key_hash) = 32),
    window_start  timestamptz NOT NULL,
    hits          integer NOT NULL CHECK (hits >= 1),
    PRIMARY KEY (bucket, key_hash, window_start)
);
CREATE INDEX rate_limit_window_idx ON iam.rate_limit (window_start);

CREATE INDEX source_snapshot_content_idx ON registry.source_snapshot (content_sha256);

GRANT SELECT, INSERT, UPDATE, DELETE ON iam.rate_limit TO registry_app;
