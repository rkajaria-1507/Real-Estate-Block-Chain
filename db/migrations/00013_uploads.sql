-- +goose Up
-- =============================================================================
-- 00013 chunked uploads (ADR 0009).
--
-- Vercel caps request bodies at 4.5 MB; scanned deeds are up to 25 MB. A
-- client creates an upload, PUTs parts of at most 4 MiB, then completes it.
-- Parts are sealed with the blob envelope (AES-256-GCM, fresh data key,
-- bound to "upload/<id>/<n>") so plaintext never rests in the database.
-- On completion the server reassembles, recomputes SHA-256, sniffs the type,
-- stores the object through blob.Store under upl/<id>, and deletes the parts.
-- An upload is owned by the actor who created it and is single-use: the
-- first submission file or sourced document that takes it marks it consumed.
-- The sweeper deletes uploads 24 h after creation unless consumed.
-- =============================================================================

CREATE TABLE blobstore.upload (
    id                 uuid PRIMARY KEY,
    owner_actor_id     uuid NOT NULL REFERENCES registry.actor(id),
    filename           text NOT NULL CHECK (length(filename) BETWEEN 1 AND 255),
    declared_size      bigint NOT NULL CHECK (declared_size BETWEEN 1 AND 26214400),
    declared_sha256    bytea CHECK (octet_length(declared_sha256) = 32),
    content_type_hint  text CHECK (length(content_type_hint) <= 100),
    part_size          integer NOT NULL CHECK (part_size BETWEEN 1 AND 4194304),
    part_count         integer NOT NULL CHECK (part_count BETWEEN 1 AND 10000),
    status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','completed','consumed')),
    object_key         text,
    content_sha256     bytea CHECK (octet_length(content_sha256) = 32),
    size_bytes         bigint,
    media_type         text,
    encryption_key_id  text,
    consumed_by        text CHECK (consumed_by ~ '^[a-z_]+:[0-9a-f-]{36}$'),
    created_at         timestamptz NOT NULL DEFAULT now(),
    completed_at       timestamptz,
    expires_at         timestamptz NOT NULL,
    CONSTRAINT upload_completed_fields CHECK (
        (status = 'pending') = (object_key IS NULL AND content_sha256 IS NULL AND completed_at IS NULL)),
    CONSTRAINT upload_completed_complete CHECK (
        status = 'pending' OR (size_bytes IS NOT NULL AND media_type IS NOT NULL AND encryption_key_id IS NOT NULL)),
    CONSTRAINT upload_consumed CHECK ((status = 'consumed') = (consumed_by IS NOT NULL))
);
CREATE INDEX upload_owner_idx ON blobstore.upload (owner_actor_id, created_at DESC);
CREATE INDEX upload_expiry_idx ON blobstore.upload (expires_at) WHERE status <> 'consumed';
CREATE INDEX upload_object_idx ON blobstore.upload (object_key) WHERE object_key IS NOT NULL;

CREATE TABLE blobstore.upload_part (
    upload_id    uuid NOT NULL REFERENCES blobstore.upload(id) ON DELETE CASCADE,
    part_number  integer NOT NULL CHECK (part_number >= 1),
    size_bytes   integer NOT NULL CHECK (size_bytes BETWEEN 1 AND 4194304),
    sha256       bytea NOT NULL CHECK (octet_length(sha256) = 32),
    sealed       bytea NOT NULL CHECK (octet_length(sealed) > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (upload_id, part_number)
);
ALTER TABLE blobstore.upload_part ALTER COLUMN sealed SET STORAGE EXTERNAL;

GRANT SELECT, INSERT, UPDATE, DELETE ON blobstore.upload, blobstore.upload_part TO registry_app;
