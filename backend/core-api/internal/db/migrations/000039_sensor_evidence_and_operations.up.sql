-- Evidence, secret history, shared counters, notifications and retention for
-- sensors; push tokens and language for app users.

-- The signed message as received, and which secret signed it, so an event
-- can be re-verified later.
ALTER TABLE sensor_events ADD COLUMN IF NOT EXISTS envelope STRING NULL;
ALTER TABLE sensor_events ADD COLUMN IF NOT EXISTS secret_version INT NULL;
ALTER TABLE sensors ADD COLUMN IF NOT EXISTS secret_version INT NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS sensor_secret_history (
    sensor_id STRING NOT NULL REFERENCES sensors (id),
    version INT NOT NULL,
    secret_enc STRING NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    retired_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (sensor_id, version)
);

-- When an offline sensor or a low battery was last reported, so each is
-- reported once until it recovers.
ALTER TABLE sensors ADD COLUMN IF NOT EXISTS offline_notified_at TIMESTAMPTZ NULL;
ALTER TABLE sensors ADD COLUMN IF NOT EXISTS battery_notified_at TIMESTAMPTZ NULL;

-- Ingest counts from every core-api replica, per hour.
CREATE TABLE IF NOT EXISTS sensor_ingest_counts (
    bucket TIMESTAMPTZ NOT NULL,
    key STRING NOT NULL,
    n INT8 NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket, key)
);

-- Phones that receive push notifications (one row per app install).
CREATE TABLE IF NOT EXISTS push_tokens (
    token STRING PRIMARY KEY,
    user_id UUID NOT NULL,
    platform STRING NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    INDEX idx_push_tokens_user (user_id)
);

-- Language for messages sent to the user (en, fr, ...).
ALTER TABLE users ADD COLUMN IF NOT EXISTS preferred_language STRING NULL;

-- Retention (CockroachDB row-level TTL, checked daily). Events that opened or
-- joined an incident are evidence and are kept for ten years; others for 90
-- days, which is far longer than the 24 hours an event may take to arrive, so
-- replays stay blocked.
-- Expressions add intervals in UTC: CockroachDB does not allow time-zone
-- dependent arithmetic in a TTL expression.
ALTER TABLE sensor_events SET (ttl_expiration_expression = '((received_at AT TIME ZONE ''UTC'') + CASE WHEN alert_id IS NULL THEN INTERVAL ''90 days'' ELSE INTERVAL ''3650 days'' END) AT TIME ZONE ''UTC''', ttl_job_cron = '@daily');
ALTER TABLE inbox_messages SET (ttl_expiration_expression = '((created_at AT TIME ZONE ''UTC'') + INTERVAL ''180 days'') AT TIME ZONE ''UTC''', ttl_job_cron = '@daily');
ALTER TABLE sensor_ingest_counts SET (ttl_expiration_expression = '((bucket AT TIME ZONE ''UTC'') + INTERVAL ''30 days'') AT TIME ZONE ''UTC''', ttl_job_cron = '@daily');
