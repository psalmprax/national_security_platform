/**
 * Field sensors: the registry API's shapes and how the dashboard judges a
 * sensor's health from what it last reported.
 */

export interface Sensor {
    id: string;
    tenant: string;
    device_class: string;
    name: string;
    latitude?: number | null;
    longitude?: number | null;
    status: 'ACTIVE' | 'DISABLED' | 'RETIRED' | string;
    threshold?: number | null;
    armed: boolean;
    connection: 'ONLINE' | 'OFFLINE' | 'UNKNOWN' | string;
    last_seen_at?: string | null;
    battery_pct?: number | null;
    signal_dbm?: number | null;
    firmware?: string | null;
    /** The vehicle or vessel a tracker is fitted to. */
    asset_id?: string | null;
    created_at: string;
    updated_at: string;
}

/** A zone trackers must stay in (KEEP_IN) or out of (KEEP_OUT). */
export interface Geofence {
    id: string;
    tenant: string;
    name: string;
    kind: 'KEEP_IN' | 'KEEP_OUT';
    area: unknown;
    sensor_ids?: string[] | null;
    active: boolean;
    created_at: string;
}

export interface SensorIngestStats {
    accepted: Record<string, number>;
    rejected: Record<string, number>;
    incidents_opened: number;
    detections_attached: number;
    duplicates: number;
    last_message_at?: string | null;
}

/** Totals for the last 24 hours across every server. */
export interface SensorSummary {
    since: string;
    accepted: number;
    rejected: Record<string, number>;
    retried: number;
    incidents_opened: number;
    detections_attached: number;
    detections: number;
}

export interface SensorRegistry {
    sensors: Sensor[];
    device_classes: string[];
    /** The deployment's tenant; sensors are registered for it only. */
    tenant: string;
    summary?: SensorSummary | null;
    broker_logins?: { allowed: number; denied: number } | null;
}

/** Result of re-verifying a stored detection's signed message. */
export interface SensorProof {
    sensor_id: string;
    event_id: string;
    envelope_sha256: string;
    secret_version: number;
    verified: boolean;
    detail: string;
}

export interface SensorEvent {
    event_id: string;
    kind: string;
    observed_at: string;
    received_at: string;
    confidence?: number | null;
    latitude: number;
    longitude: number;
    value?: number | null;
    unit?: string | null;
    alert_id?: string | null;
}

/** What the registration call returns, shown to the operator once. */
export interface SensorCredentials {
    sensor: Sensor;
    secret: string;
    mqtt?: Record<string, string>;
    login?: { username: string; password: string };
}

export type SensorHealth = 'online' | 'silent' | 'offline' | 'never' | 'disabled';

/** A sensor that says it is online but has sent nothing for this long is silent. */
export const SILENT_AFTER_MS = 30 * 60_000;

export function sensorHealth(s: Pick<Sensor, 'status' | 'connection' | 'last_seen_at'>, now: number = Date.now()): SensorHealth {
    if (s.status !== 'ACTIVE') return 'disabled';
    const seen = s.last_seen_at ? Date.parse(s.last_seen_at) : NaN;
    if (Number.isNaN(seen)) return s.connection === 'ONLINE' ? 'online' : 'never';
    if (s.connection === 'OFFLINE') return 'offline';
    return now - seen > SILENT_AFTER_MS ? 'silent' : 'online';
}

export const HEALTH_LABEL: Record<SensorHealth, string> = {
    online: 'Online',
    silent: 'Silent',
    offline: 'Offline',
    never: 'Never connected',
    disabled: 'Not active',
};

export const HEALTH_TONE: Record<SensorHealth, 'success' | 'warning' | 'danger' | 'neutral'> = {
    online: 'success',
    silent: 'warning',
    offline: 'danger',
    never: 'neutral',
    disabled: 'neutral',
};

/** Sensors that need someone to look at them: offline, silent or low on battery. */
export function needsAttention(s: Sensor, now: number = Date.now()): boolean {
    const h = sensorHealth(s, now);
    return h === 'offline' || h === 'silent' || (s.status === 'ACTIVE' && (s.battery_pct ?? 100) < 20);
}

export function rejectedTotal(stats?: { rejected?: Record<string, number> } | null): number {
    if (!stats) return 0;
    return Object.entries(stats.rejected ?? {})
        .filter(([reason]) => reason !== 'retry')
        .reduce((sum, [, n]) => sum + n, 0);
}

/** Counts of sensors by health, for summaries elsewhere in the dashboard. */
export function healthCounts(sensors: Sensor[], now: number = Date.now()): { active: number; online: number; attention: number } {
    const c = { active: 0, online: 0, attention: 0 };
    for (const s of sensors) {
        if (s.status === 'ACTIVE') c.active++;
        if (sensorHealth(s, now) === 'online') c.online++;
        if (needsAttention(s, now)) c.attention++;
    }
    return c;
}

export const SENSOR_ID_PATTERN = /^[a-z0-9][a-z0-9_-]{2,63}$/;
export const TENANT_PATTERN = /^[a-z][a-z0-9-]{1,15}$/;

/** Classes whose readings are compared with a threshold. */
export const THRESHOLD_CLASSES = new Set(['water_level', 'rain_gauge', 'air_quality', 'camera_analytics']);

/** Sensor types fitted to a vehicle or vessel, which they move on the map. */
export const TRACKER_CLASSES = new Set(['vehicle_tracker', 'crash_detector']);

/** Builds the request body for a new geofence from the form, or says what is wrong. */
export function geofenceBody(form: GeofenceForm): { body?: Record<string, unknown>; error?: string } {
    const name = form.name.trim();
    if (!name) return { error: 'Give the zone a name' };
    const sensor_ids = form.sensors
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
    const base = { name, kind: form.kind, ...(sensor_ids.length ? { sensor_ids } : {}) };
    if (form.shape === 'circle') {
        const lat = Number(form.lat);
        const lon = Number(form.lon);
        const radius_m = Number(form.radius);
        if (!form.lat.trim() || !form.lon.trim() || !Number.isFinite(lat) || !Number.isFinite(lon) || Math.abs(lat) > 90 || Math.abs(lon) > 180) {
            return { error: 'Centre must be a latitude and longitude' };
        }
        if (!Number.isFinite(radius_m) || radius_m < 10) return { error: 'Radius must be at least 10 m' };
        return { body: { ...base, circle: { lat, lon, radius_m } } };
    }
    try {
        const g = JSON.parse(form.geojson);
        const area = g?.type === 'Feature' ? g.geometry : g;
        if (area?.type !== 'Polygon' && area?.type !== 'MultiPolygon') return { error: 'Paste a GeoJSON Polygon or MultiPolygon' };
        return { body: { ...base, area } };
    } catch {
        return { error: 'That is not valid GeoJSON' };
    }
}

export interface GeofenceForm {
    name: string;
    kind: Geofence['kind'];
    shape: 'circle' | 'polygon';
    lat: string;
    lon: string;
    radius: string;
    geojson: string;
    sensors: string;
}
