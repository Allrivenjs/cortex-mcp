-- Cortex schema v2: feature state and architecture decisions. Idempotent.

CREATE TABLE IF NOT EXISTS features (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    status           TEXT,                 -- active | done | planned | deprecated
    description      TEXT,
    related_patterns TEXT[] NOT NULL DEFAULT '{}',
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS decisions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title        TEXT NOT NULL,
    status       TEXT,                      -- proposed | accepted | deprecated
    context      TEXT,
    decision     TEXT,
    consequences TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS features_project_idx  ON features (project_id);
CREATE INDEX IF NOT EXISTS decisions_project_idx ON decisions (project_id);
