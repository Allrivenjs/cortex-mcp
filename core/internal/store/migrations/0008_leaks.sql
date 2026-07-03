-- Cortex schema v8: leak detection — per-org rules (builtin + custom) and the
-- alerts they raise when an agent registers something that looks like a
-- secret. Idempotent. Builtin rules are seeded from Go (internal/leaks),
-- not from SQL, so there's one source of truth for the regexes.

CREATE TABLE IF NOT EXISTS leak_rules (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     UUID NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    pattern    TEXT NOT NULL,
    severity   TEXT NOT NULL DEFAULT 'medium',
    enabled    BOOL NOT NULL DEFAULT true,
    builtin    BOOL NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (org_id, name)
);
CREATE INDEX IF NOT EXISTS leak_rules_org_enabled_idx ON leak_rules (org_id) WHERE enabled;

-- rule_id is nullable + ON DELETE SET NULL: an alert must survive its rule
-- being deleted later (the rule_name/severity are copied onto the alert at
-- scan time so history stays readable either way).
CREATE TABLE IF NOT EXISTS leak_alerts (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     UUID NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rule_id    UUID REFERENCES leak_rules(id) ON DELETE SET NULL,
    rule_name  TEXT NOT NULL,
    severity   TEXT NOT NULL,
    source     TEXT NOT NULL,              -- commit | knowledge | decision
    source_id  UUID NOT NULL,
    excerpt    TEXT NOT NULL,               -- redacted match, never the full secret
    status     TEXT NOT NULL DEFAULT 'open', -- open | dismissed | resolved
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS leak_alerts_org_status_idx ON leak_alerts (org_id, status, created_at DESC);
