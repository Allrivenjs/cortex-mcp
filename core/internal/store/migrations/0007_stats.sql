-- Cortex schema v7: daily activity rollups for the dashboard "stacks" panels,
-- plus configurable panels. Idempotent.

CREATE TABLE IF NOT EXISTS stats_daily (
    org_id        UUID NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    project_id    UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    day           DATE NOT NULL,
    commits       INT NOT NULL DEFAULT 0,
    knowledge     INT NOT NULL DEFAULT 0,
    decisions     INT NOT NULL DEFAULT 0,
    features      INT NOT NULL DEFAULT 0,
    breaking      INT NOT NULL DEFAULT 0,
    agents_active INT NOT NULL DEFAULT 0,
    PRIMARY KEY (org_id, project_id, day)
);
CREATE INDEX IF NOT EXISTS stats_daily_org_day_idx ON stats_daily (org_id, day);

-- Which api_key touched which project on which day — the set backing the
-- agents_active counter (a blind increment would overcount an agent that
-- writes more than once a day; this table makes it an exact distinct count).
CREATE TABLE IF NOT EXISTS stats_daily_agents (
    org_id     UUID NOT NULL,
    project_id UUID NOT NULL,
    day        DATE NOT NULL,
    key_id     UUID NOT NULL,
    PRIMARY KEY (org_id, project_id, day, key_id)
);

-- Configurable dashboard panels. `kind` is one of a small predefined set
-- (counter | top_projects | timeseries) — deliberately NOT free-form SQL, to
-- keep this endpoint safe for org admins to self-serve without a query
-- injection surface.
CREATE TABLE IF NOT EXISTS panels (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     UUID NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    kind       TEXT NOT NULL,
    params     JSONB NOT NULL DEFAULT '{}',
    position   INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS panels_org_idx ON panels (org_id, position);

-- One-shot backfill of historical commit counts (the primary signal) so the
-- panels aren't empty on upgrade. ON CONFLICT DO NOTHING makes this safe to
-- run on every startup: once a day's row exists — whether from this backfill
-- or from live increments — it's left alone. Knowledge/decisions/features
-- counts are not backfilled (they start accruing from this migration
-- forward); commit history is what matters most for "who's been active".
INSERT INTO stats_daily (org_id, project_id, day, commits, breaking)
SELECT p.org_id, r.project_id, date(c.committed_at), count(*), count(*) FILTER (WHERE c.breaking)
FROM commits c
JOIN repositories r ON r.id = c.repository_id
JOIN projects p     ON p.id = r.project_id
WHERE c.committed_at IS NOT NULL
GROUP BY p.org_id, r.project_id, date(c.committed_at)
ON CONFLICT (org_id, project_id, day) DO NOTHING;
