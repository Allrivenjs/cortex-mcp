-- Cortex schema v1 (slice vertical). Idempotent: safe to run on every startup.

CREATE EXTENSION IF NOT EXISTS "pgcrypto"; -- gen_random_uuid()

CREATE TABLE IF NOT EXISTS projects (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL UNIQUE,
    description TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS repositories (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    remote_url      TEXT,
    default_branch  TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS commits (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    repository_id   UUID NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    sha             TEXT NOT NULL,
    branch          TEXT,
    author          TEXT,
    files_changed   TEXT[]      NOT NULL DEFAULT '{}',
    diff_stat       TEXT,
    committed_at    TIMESTAMPTZ,
    -- semantic fields written by the agent
    what            TEXT,
    why             TEXT,
    decisions       TEXT,
    risks           TEXT,
    features        TEXT[]      NOT NULL DEFAULT '{}',
    patterns        TEXT[]      NOT NULL DEFAULT '{}',
    status          TEXT,
    breaking        BOOLEAN     NOT NULL DEFAULT false,
    search_vector   tsvector GENERATED ALWAYS AS (
        to_tsvector('english',
            coalesce(what, '')      || ' ' ||
            coalesce(why, '')       || ' ' ||
            coalesce(decisions, '') || ' ' ||
            coalesce(risks, '')
        )
    ) STORED,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (repository_id, sha)
);

CREATE INDEX IF NOT EXISTS commits_search_vector_idx ON commits USING GIN (search_vector);
CREATE INDEX IF NOT EXISTS commits_repository_idx    ON commits (repository_id);
