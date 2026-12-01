-- Rules for trackers, air-quality sensors and camera analytics
-- (internal/sensors/rules.go).

-- A tracker is fitted to a vehicle or vessel: its positions move that asset.
ALTER TABLE sensors ADD COLUMN IF NOT EXISTS asset_id UUID REFERENCES assets(id) ON DELETE SET NULL;

-- Geofences: a tracker leaving a KEEP_IN zone, or entering a KEEP_OUT one,
-- opens an incident. sensor_ids NULL means every tracker of the tenant.
CREATE TABLE IF NOT EXISTS geofences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant STRING NOT NULL,
    name STRING NOT NULL,
    kind STRING NOT NULL CHECK (kind IN ('KEEP_IN', 'KEEP_OUT')),
    area GEOMETRY(GEOMETRY, 4326) NOT NULL,
    sensor_ids STRING[],
    active BOOL NOT NULL DEFAULT true,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant, name)
);
CREATE INDEX IF NOT EXISTS geofences_area_idx ON geofences USING GIST (area);

-- Whether each tracker was last inside each zone, so a breach is reported
-- when it happens, not at every position after it.
CREATE TABLE IF NOT EXISTS geofence_presence (
    sensor_id STRING NOT NULL,
    geofence_id UUID NOT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    inside BOOL NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (sensor_id, geofence_id)
);

-- Send the new incident types to the agencies that respond to them.
INSERT INTO agency_alert_types (agency_id, alert_type)
SELECT a.id, t.alert_type
FROM agencies a
JOIN (VALUES
    ('POLICE', 'WEAPON'), ('MILITARY', 'WEAPON'),
    ('POLICE', 'CROWD'), ('DISASTER', 'CROWD'),
    ('DISASTER', 'AIR_QUALITY'),
    ('POLICE', 'GEOFENCE_BREACH'),
    ('POLICE', 'TRACKER_TAMPER'),
    ('POLICE', 'WATCHLIST_VEHICLE'),
    ('TRAFFIC', 'ROAD_CRASH'), ('MEDICAL', 'ROAD_CRASH'), ('FIRE', 'ROAD_CRASH')
) AS t (agency_type, alert_type) ON upper(a.type) = t.agency_type
ON CONFLICT (agency_id, alert_type) DO NOTHING;
