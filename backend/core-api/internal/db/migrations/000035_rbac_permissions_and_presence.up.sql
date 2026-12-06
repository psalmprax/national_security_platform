-- Role definitions and their permissions. Route guards in core-api read these
-- tables (cached for 30 s), so roles created or edited in the dashboard take
-- effect without a deploy. DDL only; seed data is in 000036 (CockroachDB runs
-- schema changes and DML on new tables in separate transactions).

CREATE TABLE IF NOT EXISTS rbac_roles (
    name STRING PRIMARY KEY,
    description STRING NOT NULL DEFAULT '',
    is_system BOOL NOT NULL DEFAULT false,
    created_by UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS rbac_role_permissions (
    role_name STRING NOT NULL REFERENCES rbac_roles (name) ON DELETE CASCADE,
    permission STRING NOT NULL,
    PRIMARY KEY (role_name, permission)
);

-- Last check-in from each field user's app (mobile heartbeat).
CREATE TABLE IF NOT EXISTS field_presence (
    user_id UUID PRIMARY KEY,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    platform STRING NULL,
    app_version STRING NULL,
    network_type STRING NULL,
    queued_alerts INT NOT NULL DEFAULT 0,
    battery_pct INT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_field_presence_last_seen ON field_presence (last_seen_at DESC);

-- Approval decisions on access requests.
ALTER TABLE users ADD COLUMN IF NOT EXISTS reviewed_by UUID NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS reviewed_at TIMESTAMPTZ NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS review_note STRING NULL;

-- When automated analysis finished for an alert (set by the intelligence service).
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS analysed_at TIMESTAMPTZ NULL;
