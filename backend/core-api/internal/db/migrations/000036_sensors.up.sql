-- Field sensors that send detections over MQTT, and what they sent.
-- DDL only; grants for the new permissions are in 000037.

CREATE TABLE IF NOT EXISTS sensors (
    id STRING PRIMARY KEY,                       -- the ID used in the sensor's MQTT topic
    tenant STRING NOT NULL,                      -- country or organisation code
    device_class STRING NOT NULL,                -- acoustic, panic_button, water_level, ...
    name STRING NOT NULL,
    latitude FLOAT8 NULL,                        -- registered position of a fixed sensor
    longitude FLOAT8 NULL,
    status STRING NOT NULL DEFAULT 'ACTIVE',     -- ACTIVE, DISABLED, RETIRED
    secret_enc STRING NOT NULL,                  -- HMAC secret, encrypted with the master key
    threshold FLOAT8 NULL,                       -- for threshold rules (water level)
    armed BOOL NOT NULL DEFAULT true,            -- threshold rule may fire again
    connection STRING NOT NULL DEFAULT 'UNKNOWN',-- ONLINE, OFFLINE, UNKNOWN
    status_at TIMESTAMPTZ NULL,                  -- timestamp of the last status message applied
    last_seen_at TIMESTAMPTZ NULL,
    battery_pct INT NULL,
    signal_dbm INT NULL,
    firmware STRING NULL,
    created_by UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    INDEX idx_sensors_tenant (tenant, created_at DESC)
);

CREATE TABLE IF NOT EXISTS sensor_events (
    sensor_id STRING NOT NULL REFERENCES sensors (id),
    event_id STRING NOT NULL,                    -- the device's eid; the key also stops replays
    tenant STRING NOT NULL,
    kind STRING NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    confidence FLOAT8 NULL,
    latitude FLOAT8 NOT NULL,
    longitude FLOAT8 NOT NULL,
    value FLOAT8 NULL,
    unit STRING NULL,
    seq INT8 NULL,
    data JSONB NULL,
    alert_id UUID NULL,                          -- incident this detection opened or joined
    PRIMARY KEY (sensor_id, event_id),
    INDEX idx_sensor_events_recent (tenant, kind, observed_at DESC),
    INDEX idx_sensor_events_sensor (sensor_id, observed_at DESC),
    INDEX idx_sensor_events_alert (alert_id)
);
