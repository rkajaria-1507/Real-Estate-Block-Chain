-- +goose Up
-- =============================================================================
-- 00005 evidence: immutable source snapshots (one per document as retrieved).
--
-- Observations, mismatches and reports (doc 02 s4.3-4.4) come in the next
-- migration set together with the diligence module; the portal prototype only
-- needs the documents themselves.
-- =============================================================================

CREATE TABLE registry.source_snapshot (
    id                  uuid PRIMARY KEY,
    source_system_code  text NOT NULL REFERENCES registry.source_system(code),
    organisation_id     uuid NOT NULL REFERENCES registry.organisation(id),  -- who holds it
    property_unit_id    uuid REFERENCES registry.property_unit(id),
    land_parcel_id      uuid REFERENCES registry.land_parcel(id),
    title               text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 200),
    retrieved_by        uuid NOT NULL REFERENCES registry.actor(id),
    retrieved_at        timestamptz NOT NULL,
    retrieval_method    text NOT NULL CHECK (retrieval_method IN
                          ('customer_upload','certified_copy','rti','public_portal_by_customer','api')),
    source_record_ref   text CHECK (length(source_record_ref) <= 200),
    record_as_of        date NOT NULL,
    object_key          text NOT NULL,
    content_sha256      bytea NOT NULL CHECK (octet_length(content_sha256) = 32),
    size_bytes          bigint NOT NULL CHECK (size_bytes > 0),
    media_type          text NOT NULL,
    encryption_key_id   text NOT NULL,
    legal_basis         text NOT NULL CHECK (legal_basis IN ('customer_consent','public_record','contract')),
    visibility          text NOT NULL CHECK (visibility IN ('private','catalog')),
    series_key          bytea NOT NULL CHECK (octet_length(series_key) = 32),
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT source_snapshot_one_subject CHECK (num_nonnulls(property_unit_id, land_parcel_id) = 1),
    -- I6: the same organisation cannot store the same bytes twice
    CONSTRAINT source_snapshot_org_content_uq UNIQUE (organisation_id, content_sha256),
    -- a record cannot be "as of" a day after we retrieved it (dates in IST)
    CONSTRAINT source_snapshot_as_of_not_future CHECK (record_as_of <= (retrieved_at AT TIME ZONE 'Asia/Kolkata')::date)
);
CREATE INDEX source_snapshot_unit_idx   ON registry.source_snapshot (property_unit_id) WHERE property_unit_id IS NOT NULL;
CREATE INDEX source_snapshot_parcel_idx ON registry.source_snapshot (land_parcel_id) WHERE land_parcel_id IS NOT NULL;
CREATE INDEX source_snapshot_series_idx ON registry.source_snapshot (series_key, record_as_of DESC);
CREATE INDEX source_snapshot_org_idx    ON registry.source_snapshot (organisation_id);
CREATE INDEX source_snapshot_object_idx ON registry.source_snapshot (object_key);

-- I5: never updated or deleted.
CREATE TRIGGER source_snapshot_immutable BEFORE UPDATE OR DELETE ON registry.source_snapshot
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
CREATE TRIGGER source_snapshot_no_truncate BEFORE TRUNCATE ON registry.source_snapshot
    FOR EACH STATEMENT EXECUTE FUNCTION registry.forbid_mutation();

-- I19: only platform-obtained copies of public registers may be shared.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.snapshot_catalog_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.visibility = 'catalog' AND (
          NEW.retrieval_method = 'customer_upload'
       OR NOT EXISTS (SELECT 1 FROM registry.source_system s
                       WHERE s.code = NEW.source_system_code AND s.catalog_eligible)
       OR NOT EXISTS (SELECT 1 FROM registry.organisation o
                       WHERE o.id = NEW.organisation_id AND o.kind = 'platform')) THEN
        RAISE EXCEPTION 'snapshot %: only platform-obtained public records can be catalog', NEW.id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER source_snapshot_catalog_guard BEFORE INSERT ON registry.source_snapshot
    FOR EACH ROW EXECUTE FUNCTION registry.snapshot_catalog_guard();

-- Withdrawal is a separate append-only fact, so the snapshot stays immutable.
CREATE TABLE registry.snapshot_withdrawal (
    snapshot_id   uuid PRIMARY KEY REFERENCES registry.source_snapshot(id),
    reason        text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 1000),
    withdrawn_by  uuid NOT NULL REFERENCES registry.actor(id),
    withdrawn_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER snapshot_withdrawal_immutable BEFORE UPDATE OR DELETE ON registry.snapshot_withdrawal
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();

ALTER TABLE registry.identifier
    ADD CONSTRAINT identifier_snapshot_fk FOREIGN KEY (source_snapshot_id) REFERENCES registry.source_snapshot(id);
ALTER TABLE registry.parcel_lineage
    ADD CONSTRAINT parcel_lineage_snapshot_fk FOREIGN KEY (evidence_snapshot_id) REFERENCES registry.source_snapshot(id);
