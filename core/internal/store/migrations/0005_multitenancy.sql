-- Cortex schema v5: multi-tenancy. orgs are the tenant boundary; api_keys grant
-- org-wide access with a role; projects belong to an org. Idempotent.

CREATE TABLE IF NOT EXISTS orgs (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS api_keys (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       UUID NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,        -- sha256(plaintext token), hex
    label        TEXT,
    role         TEXT NOT NULL,               -- admin | write | read
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);
-- Partial index: auth lookups only ever match active keys.
CREATE INDEX IF NOT EXISTS api_keys_active_hash_idx
    ON api_keys (token_hash) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS api_keys_org_idx ON api_keys (org_id);

-- Backfill existing data into a "default" org.
INSERT INTO orgs (name) VALUES ('default') ON CONFLICT (name) DO NOTHING;

ALTER TABLE projects ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES orgs(id) ON DELETE CASCADE;
UPDATE projects SET org_id = (SELECT id FROM orgs WHERE name = 'default') WHERE org_id IS NULL;
ALTER TABLE projects ALTER COLUMN org_id SET NOT NULL;

-- Project name is now unique PER ORG, not globally. The original UNIQUE(name)
-- constraint is auto-named projects_name_key by Postgres.
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_name_key;
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'projects_org_name_uniq'
    ) THEN
        ALTER TABLE projects ADD CONSTRAINT projects_org_name_uniq UNIQUE (org_id, name);
    END IF;
END $$;
