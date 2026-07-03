-- Cortex schema v10: platform superadmin — a user flag orthogonal to the
-- per-org role (owner|admin|member). A superadmin still belongs to one home
-- org like any user, but can additionally see/create orgs across the whole
-- instance (the "vendor" managing multiple client companies). Never settable
-- via HTTP — only the CLI can promote/demote, so it can't be granted through
-- a compromised session or a bug in the admin API's role checks.
ALTER TABLE users ADD COLUMN IF NOT EXISTS is_superadmin BOOLEAN NOT NULL DEFAULT false;
