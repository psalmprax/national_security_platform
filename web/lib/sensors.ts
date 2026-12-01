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
    created_at: string;
    updated_at: string;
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
export const THRESHOLD_CLASSES = new Set(['water_level', 'rain_gauge', 'air_quality']);
