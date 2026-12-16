-- +goose Up
-- =============================================================================
-- 00022 demo seed completion marker.
--
-- The demo seed runs in two steps: a base transaction (organisations, members)
-- and a story built through the services, each with its own transactions. If
-- the story failed after the base committed, the next cold start saw the
-- platform organisation, skipped the seed and served a half-built demo with
-- no error. The seed now records completion here, so a partial seed is
-- detected and reported instead of silently skipped.
-- =============================================================================
CREATE TABLE registry.demo_seed (
    singleton    boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    completed_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT ON registry.demo_seed TO registry_app;

-- Databases seeded before this marker existed: keep the old behaviour (treat
-- the seed as done) rather than flag every existing demo as incomplete.
INSERT INTO registry.demo_seed (completed_at)
SELECT now() WHERE EXISTS (SELECT 1 FROM registry.organisation WHERE kind = 'platform');

-- +goose Down
DROP TABLE registry.demo_seed;
