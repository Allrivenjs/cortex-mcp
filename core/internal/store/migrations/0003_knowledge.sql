-- Cortex schema v3: free-form knowledge entries (not tied to a commit). Idempotent.

CREATE TABLE IF NOT EXISTS knowledge (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title         TEXT NOT NULL,
    content       TEXT NOT NULL,
    source        TEXT,                       -- agent | manual
    tags          TEXT[] NOT NULL DEFAULT '{}',
    search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('english',
            coalesce(title, '') || ' ' || coalesce(content, ''))
    ) STORED,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS knowledge_search_vector_idx ON knowledge USING GIN (search_vector);
CREATE INDEX IF NOT EXISTS knowledge_project_idx       ON knowledge (project_id);
