-- Messages for app users (assignments, the status of their reports). The app
-- receives each one live over MQTT and catches up from this table.
CREATE TABLE IF NOT EXISTS inbox_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    kind STRING NOT NULL,            -- assignment, assignment_update, report_status
    title STRING NOT NULL,
    body STRING NOT NULL DEFAULT '',
    alert_id UUID NULL,
    mission_id UUID NULL,
    status STRING NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at TIMESTAMPTZ NULL,
    INDEX idx_inbox_user (user_id, created_at DESC)
);
