-- +goose Up
-- =============================================================================
-- 00004 the physical world: land parcels, property units, identifiers.
--
-- Reviewed from model-drafts/V4. Changes vs the draft:
--   * BUG FIXED: an identifier's scope area was not tied to its scheme's scope
--     level, so an LR dag could be scoped to a district instead of its mouza and
--     the overlap constraint would then compare it against the wrong set. The
--     identifier now carries scope_level with composite FKs to both the scheme
--     and the admin area.
--   * BUG FIXED: property_unit_nesting only checked the child's kind, so a flat
--     could have another flat (or a plot) as its parent. A trigger now requires
--     the parent to be a building.
--   * property_unit gains `provenance`: a customer's "Add New" creates a stub
--     that is never evidence of anything (doc 05 s3.1).
-- =============================================================================

CREATE TABLE registry.land_parcel (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mouza_id      uuid NOT NULL,
    mouza_level   text NOT NULL DEFAULT 'mouza' CHECK (mouza_level = 'mouza'),
    status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','retired')),
    retired_at    timestamptz,
    created_by    uuid NOT NULL REFERENCES registry.actor(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    row_version   integer NOT NULL DEFAULT 0,
    CONSTRAINT land_parcel_mouza_fk FOREIGN KEY (mouza_id, mouza_level)
        REFERENCES registry.admin_area (id, level),
    CONSTRAINT land_parcel_retired_consistent CHECK ((status = 'retired') = (retired_at IS NOT NULL))
);
CREATE INDEX land_parcel_mouza_idx ON registry.land_parcel (mouza_id);
CREATE TRIGGER land_parcel_touch BEFORE UPDATE ON registry.land_parcel
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

CREATE TABLE registry.parcel_lineage (
    parent_parcel_id  uuid NOT NULL REFERENCES registry.land_parcel(id),
    child_parcel_id   uuid NOT NULL REFERENCES registry.land_parcel(id),
    event             text NOT NULL CHECK (event IN ('split','merge')),
    effective_on      date NOT NULL,
    evidence_snapshot_id uuid,     -- FK added in 00005
    created_by        uuid NOT NULL REFERENCES registry.actor(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (parent_parcel_id, child_parcel_id),
    CONSTRAINT parcel_lineage_not_self CHECK (parent_parcel_id <> child_parcel_id)
);
CREATE INDEX parcel_lineage_child_idx ON registry.parcel_lineage (child_parcel_id);

CREATE TABLE registry.property_unit (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind                text NOT NULL CHECK (kind IN ('flat','building','independent_house','commercial_unit','plot')),
    parent_unit_id      uuid REFERENCES registry.property_unit(id),
    label               text NOT NULL CHECK (length(btrim(label)) BETWEEN 1 AND 200),
    floor_no            smallint,
    carpet_area_sqm     numeric(12,4) CHECK (carpet_area_sqm > 0),
    built_up_area_sqm   numeric(12,4) CHECK (built_up_area_sqm > 0),
    address_line        text CHECK (length(address_line) <= 500),
    locality_area_id    uuid REFERENCES registry.admin_area(id),
    provenance          text NOT NULL DEFAULT 'customer_stub'
                          CHECK (provenance IN ('customer_stub','platform_curated')),
    status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active','demolished','merged')),
    created_by          uuid NOT NULL REFERENCES registry.actor(id),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    row_version         integer NOT NULL DEFAULT 0,
    CONSTRAINT property_unit_not_own_parent CHECK (parent_unit_id IS DISTINCT FROM id),
    CONSTRAINT property_unit_nesting CHECK (kind IN ('flat','commercial_unit') OR parent_unit_id IS NULL),
    CONSTRAINT property_unit_floor_only_inside CHECK (floor_no IS NULL OR kind IN ('flat','commercial_unit'))
);
CREATE INDEX property_unit_parent_idx ON registry.property_unit (parent_unit_id);
CREATE TRIGGER property_unit_touch BEFORE UPDATE ON registry.property_unit
    FOR EACH ROW EXECUTE FUNCTION registry.touch_row();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.property_unit_parent_is_building() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.parent_unit_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM registry.property_unit WHERE id = NEW.parent_unit_id AND kind = 'building') THEN
        RAISE EXCEPTION 'parent of a % must be a building', NEW.kind USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER property_unit_parent_guard BEFORE INSERT OR UPDATE OF parent_unit_id ON registry.property_unit
    FOR EACH ROW EXECUTE FUNCTION registry.property_unit_parent_is_building();

CREATE TABLE registry.unit_parcel (
    property_unit_id  uuid NOT NULL REFERENCES registry.property_unit(id),
    land_parcel_id    uuid NOT NULL REFERENCES registry.land_parcel(id),
    undivided_share   numeric(12,10) CHECK (undivided_share > 0 AND undivided_share <= 1),
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (property_unit_id, land_parcel_id)
);
CREATE INDEX unit_parcel_parcel_idx ON registry.unit_parcel (land_parcel_id);

CREATE TABLE registry.identifier (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    scheme_code        text NOT NULL,
    subject_kind       text NOT NULL,
    scope_level        text NOT NULL,
    land_parcel_id     uuid REFERENCES registry.land_parcel(id),
    property_unit_id   uuid REFERENCES registry.property_unit(id),
    scope_area_id      uuid NOT NULL,
    value_raw          text NOT NULL,
    value_normalised   text NOT NULL CHECK (length(value_normalised) BETWEEN 1 AND 100),
    valid_during       daterange NOT NULL DEFAULT daterange(CURRENT_DATE, NULL, '[)'),
    source_snapshot_id uuid,                   -- FK added in 00005
    created_by         uuid NOT NULL REFERENCES registry.actor(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identifier_scheme_fk FOREIGN KEY (scheme_code, subject_kind, scope_level)
        REFERENCES registry.identifier_scheme (code, subject_kind, scope_level),
    CONSTRAINT identifier_scope_fk FOREIGN KEY (scope_area_id, scope_level)
        REFERENCES registry.admin_area (id, level),
    CONSTRAINT identifier_subject_matches_kind CHECK (
        CASE subject_kind
            WHEN 'land_parcel'   THEN land_parcel_id IS NOT NULL AND property_unit_id IS NULL
            WHEN 'property_unit' THEN property_unit_id IS NOT NULL AND land_parcel_id IS NULL
        END),
    CONSTRAINT identifier_range_not_empty CHECK (NOT isempty(valid_during)),
    CONSTRAINT identifier_no_overlap EXCLUDE USING gist (
        scheme_code WITH =, scope_area_id WITH =, value_normalised WITH =, valid_during WITH &&)
);
CREATE INDEX identifier_parcel_idx ON registry.identifier (land_parcel_id) WHERE land_parcel_id IS NOT NULL;
CREATE INDEX identifier_unit_idx   ON registry.identifier (property_unit_id) WHERE property_unit_id IS NOT NULL;
CREATE INDEX identifier_lookup_idx ON registry.identifier (scheme_code, scope_area_id, value_normalised);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION registry.identifier_only_close() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF (to_jsonb(NEW) - 'valid_during') IS DISTINCT FROM (to_jsonb(OLD) - 'valid_during')
       OR NOT upper_inf(OLD.valid_during)
       OR lower(NEW.valid_during) IS DISTINCT FROM lower(OLD.valid_during)
       OR upper_inf(NEW.valid_during) THEN
        RAISE EXCEPTION 'identifier %: only closing an open validity range is allowed', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER identifier_update_guard BEFORE UPDATE ON registry.identifier
    FOR EACH ROW EXECUTE FUNCTION registry.identifier_only_close();
CREATE TRIGGER identifier_no_delete BEFORE DELETE ON registry.identifier
    FOR EACH ROW EXECUTE FUNCTION registry.forbid_mutation();
