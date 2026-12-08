-- +goose Up
-- =============================================================================
-- 00002 reference data: administrative geography, units, sources, identifier
-- schemes. Lookup tables (not enums) so a new district or source is an INSERT.
--
-- Reviewed from model-drafts/V2. Changes vs the draft:
--   * source_system gains a `catalog_eligible` flag: only records of public
--     registers obtained by the platform may ever be shared (doc 05 s5, I19).
--   * Reference rows are inserted here so every environment has the same codes.
-- =============================================================================

CREATE TABLE registry.admin_area (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id   uuid REFERENCES registry.admin_area(id),
    level       text NOT NULL CHECK (level IN
                  ('state','district','subdivision','block','municipality','police_station','ward','mouza')),
    name        text NOT NULL,
    lgd_code    text UNIQUE,
    jl_no       text,            -- mouzas only
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT admin_area_jl_only_on_mouza CHECK (jl_no IS NULL OR level = 'mouza'),
    CONSTRAINT admin_area_root_is_state CHECK ((parent_id IS NULL) = (level = 'state')),
    CONSTRAINT admin_area_sibling_name_uq UNIQUE (parent_id, level, name),
    -- lets child tables prove with a plain FK what level an area is
    CONSTRAINT admin_area_id_level_uq UNIQUE (id, level)
);
CREATE UNIQUE INDEX admin_area_mouza_jl_uq ON registry.admin_area (parent_id, jl_no) WHERE level = 'mouza';
CREATE INDEX admin_area_parent_idx ON registry.admin_area (parent_id);

CREATE TABLE registry.area_unit (
    code               text PRIMARY KEY,
    label              text NOT NULL,
    sq_metres_per_unit numeric(18,8) NOT NULL CHECK (sq_metres_per_unit > 0),
    applies_to_state   text            -- NULL = universal
);

CREATE TABLE registry.source_system (
    code              text PRIMARY KEY,
    label             text NOT NULL,
    custodian         text NOT NULL,
    record_kind       text NOT NULL CHECK (record_kind IN
                        ('deed','record_of_rights','municipal_assessment','mutation','charge_registry',
                         'litigation','development_authority','blockchain_registry','customer_document','other')),
    catalog_eligible  boolean NOT NULL DEFAULT false
);

CREATE TABLE registry.identifier_scheme (
    code          text PRIMARY KEY,
    label         text NOT NULL,
    subject_kind  text NOT NULL CHECK (subject_kind IN ('land_parcel','property_unit')),
    scope_level   text NOT NULL,
    value_pattern text,
    CONSTRAINT identifier_scheme_code_kind_level_uq UNIQUE (code, subject_kind, scope_level)
);

CREATE TABLE registry.attribute_definition (
    code        text PRIMARY KEY,
    label       text NOT NULL,
    value_type  text NOT NULL CHECK (value_type IN ('text','numeric','area','date','party','boolean')),
    compare_rule text NOT NULL DEFAULT 'exact'
                 CHECK (compare_rule IN ('exact','normalised_text','numeric_tolerance','set','none')),
    numeric_tolerance numeric(10,4),
    CONSTRAINT attribute_definition_code_type_uq UNIQUE (code, value_type),
    CONSTRAINT attribute_tolerance_only_numeric CHECK
        (numeric_tolerance IS NULL OR compare_rule = 'numeric_tolerance')
);

-- West Bengal area units. 1 katha = 720 sq ft, 1 chatak = 45 sq ft,
-- 1 bigha = 20 katha, 1 decimal = 1/100 acre.
INSERT INTO registry.area_unit (code, label, sq_metres_per_unit, applies_to_state) VALUES
    ('sq_m',    'square metre',  1,            NULL),
    ('sq_ft',   'square foot',   0.09290304,   NULL),
    ('acre',    'acre',          4046.8564224, NULL),
    ('decimal', 'decimal',       40.468564224, NULL),
    ('katha',   'katha (WB)',    66.89018880,  'WB'),
    ('chatak',  'chatak (WB)',   4.18063680,   'WB'),
    ('bigha',   'bigha (WB)',    1337.80377600,'WB');

INSERT INTO registry.source_system (code, label, custodian, record_kind, catalog_eligible) VALUES
    ('wb_enathikaran_deed',  'Registered deed (e-Nathikaran)',        'WB Directorate of Registration and Stamp Revenue', 'deed', true),
    ('wb_banglarbhumi_ror',  'Record of rights (Banglarbhumi)',       'WB Land and Land Reforms Department',             'record_of_rights', true),
    ('kmc_assessment',       'KMC property assessment',               'Kolkata Municipal Corporation',                   'municipal_assessment', true),
    ('kmc_mutation',         'KMC mutation record',                   'Kolkata Municipal Corporation',                   'mutation', true),
    ('nkda_record_of_title', 'NKDA Record of Title (municipal mutation, not a title)', 'New Town Kolkata Development Authority', 'development_authority', true),
    ('cersai',               'CERSAI charge search',                  'Central Registry of Securitisation Asset Reconstruction and Security Interest', 'charge_registry', true),
    ('ecourts',              'eCourts case search',                   'eCourts Services',                                'litigation', true),
    ('nic_property_chain',   'NIC Property Chain',                    'National Informatics Centre',                     'blockchain_registry', false),
    ('customer_document',    'Document supplied by a customer',       'The submitting customer',                         'customer_document', false);

INSERT INTO registry.identifier_scheme (code, label, subject_kind, scope_level, value_pattern) VALUES
    ('wb_rs_dag',        'RS dag (plot) no',       'land_parcel',   'mouza',        '^[0-9]+(/[0-9]+)?$'),
    ('wb_lr_dag',        'LR dag (plot) no',       'land_parcel',   'mouza',        '^[0-9]+(/[0-9]+)?$'),
    ('kmc_premises_no',  'KMC premises no',        'property_unit', 'municipality', NULL),
    ('kmc_assessee_no',  'KMC assessee no',        'property_unit', 'municipality', '^[0-9]{6,15}$');

INSERT INTO registry.attribute_definition (code, label, value_type, compare_rule, numeric_tolerance) VALUES
    ('owner',               'Recorded owner',          'party',   'set',               NULL),
    ('area',                'Area',                    'area',    'numeric_tolerance', 0.02),
    ('khatian_no',          'Khatian no',              'text',    'normalised_text',   NULL),
    ('deed_no',             'Deed no',                 'text',    'normalised_text',   NULL),
    ('land_classification', 'Land classification',     'text',    'normalised_text',   NULL),
    ('charge_registered',   'Charge registered',       'boolean', 'exact',             NULL);

-- West Bengal skeleton. Real public geography; sample wards and mouzas used by
-- the demo seed are added by the seed command and are clearly fictional.
INSERT INTO registry.admin_area (level, name, lgd_code) VALUES ('state', 'West Bengal', '19');
INSERT INTO registry.admin_area (parent_id, level, name)
SELECT id, 'district', d FROM registry.admin_area, unnest(ARRAY['Kolkata','North 24 Parganas','South 24 Parganas','Howrah','Hooghly']) AS d
WHERE level = 'state' AND name = 'West Bengal';
