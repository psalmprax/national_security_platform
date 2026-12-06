-- Public warnings for areas of the country, modelled on CAP 1.2 (OASIS
-- Common Alerting Protocol): the platform's own warnings, and warnings
-- received from other agencies' CAP feeds (internal/warnings).
CREATE TABLE IF NOT EXISTS warnings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant STRING NOT NULL,
    identifier STRING NOT NULL,
    sender STRING NOT NULL,
    sent TIMESTAMPTZ NOT NULL,
    status STRING NOT NULL,
    msg_type STRING NOT NULL,
    scope STRING NOT NULL DEFAULT 'Public',
    refs STRING,
    category STRING[] NOT NULL,
    event STRING NOT NULL,
    response_type STRING[],
    urgency STRING NOT NULL,
    severity STRING NOT NULL,
    certainty STRING NOT NULL,
    sender_name STRING,
    headline STRING,
    description STRING,
    instruction STRING,
    language STRING,
    web STRING,
    contact STRING,
    onset TIMESTAMPTZ,
    expires TIMESTAMPTZ NOT NULL,
    area_desc STRING NOT NULL,
    area GEOMETRY(GEOMETRY, 4326),
    area_ids STRING[],
    source STRING NOT NULL DEFAULT 'LOCAL',
    source_url STRING,
    cap_xml STRING,
    cancelled_at TIMESTAMPTZ,
    delivered_count INT NOT NULL DEFAULT 0,
    delivered_at TIMESTAMPTZ,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    related_alert_id UUID REFERENCES alerts(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (sender, identifier)
);
CREATE INDEX IF NOT EXISTS warnings_area_idx ON warnings USING GIST (area);
CREATE INDEX IF NOT EXISTS warnings_active_idx ON warnings (tenant, expires DESC);
