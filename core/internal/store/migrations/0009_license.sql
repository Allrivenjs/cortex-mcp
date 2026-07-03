-- Cortex schema v9: licensing / remote kill-switch state. Single row
-- (id fixed at 1) — this instance has exactly one license at a time.
-- Idempotent. Absent CORTEX_LICENSE config, this table stays empty and
-- the instance runs unrestricted (free self-host mode).

CREATE TABLE IF NOT EXISTS license_state (
    id            INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    payload       TEXT,                       -- the applied License File JSON (payload+signature)
    status        TEXT NOT NULL DEFAULT 'active', -- active | grace | locked
    locked_reason TEXT,
    last_check    TIMESTAMPTZ NOT NULL DEFAULT now()
);
