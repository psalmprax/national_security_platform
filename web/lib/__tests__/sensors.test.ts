import { geofenceBody, healthCounts, needsAttention, rejectedTotal, Sensor, SENSOR_ID_PATTERN, sensorHealth, SILENT_AFTER_MS } from '../sensors';

const now = Date.parse('2026-12-01T12:00:00Z');
const base: Sensor = {
    id: 'lagos-ac-001',
    tenant: 'ng',
    device_class: 'acoustic',
    name: 'Ikeja junction',
    status: 'ACTIVE',
    armed: true,
    connection: 'ONLINE',
    last_seen_at: new Date(now - 60_000).toISOString(),
    created_at: '2026-11-30T00:00:00Z',
    updated_at: '2026-11-30T00:00:00Z',
};

describe('sensorHealth', () => {
    it('is online when the sensor reported recently', () => {
        expect(sensorHealth(base, now)).toBe('online');
    });
    it('is silent when an online sensor has not reported for a while', () => {
        expect(sensorHealth({ ...base, last_seen_at: new Date(now - SILENT_AFTER_MS - 1).toISOString() }, now)).toBe('silent');
    });
    it('follows the last will when the sensor dropped off', () => {
        expect(sensorHealth({ ...base, connection: 'OFFLINE' }, now)).toBe('offline');
    });
    it('distinguishes never connected and not active', () => {
        expect(sensorHealth({ ...base, connection: 'UNKNOWN', last_seen_at: null }, now)).toBe('never');
        expect(sensorHealth({ ...base, status: 'DISABLED' }, now)).toBe('disabled');
    });
});

describe('needsAttention', () => {
    it('flags offline, silent and low-battery sensors', () => {
        expect(needsAttention(base, now)).toBe(false);
        expect(needsAttention({ ...base, connection: 'OFFLINE' }, now)).toBe(true);
        expect(needsAttention({ ...base, battery_pct: 12 }, now)).toBe(true);
        expect(needsAttention({ ...base, status: 'RETIRED', battery_pct: 3 }, now)).toBe(false);
    });
});

it('counts rejected messages but not retries', () => {
    expect(rejectedTotal({ rejected: { signature: 2, stale: 1, retry: 9 } })).toBe(3);
    expect(rejectedTotal(null)).toBe(0);
});

it('counts sensors by health', () => {
    expect(healthCounts([base, { ...base, id: 'b', connection: 'OFFLINE' }, { ...base, id: 'c', status: 'DISABLED' }], now)).toEqual({
        active: 2,
        online: 1,
        attention: 1,
    });
});

it('accepts the same sensor IDs as the API', () => {
    expect(SENSOR_ID_PATTERN.test('lagos-ac-014')).toBe(true);
    expect(SENSOR_ID_PATTERN.test('Lagos AC')).toBe(false);
    expect(SENSOR_ID_PATTERN.test('ab')).toBe(false);
});

describe('geofenceBody', () => {
    const base = { name: ' Apapa port ', kind: 'KEEP_OUT' as const, shape: 'circle' as const, lat: '6.44', lon: '3.36', radius: '500', geojson: '', sensors: '' };

    it('builds a circle for every tracker', () => {
        expect(geofenceBody(base)).toEqual({ body: { name: 'Apapa port', kind: 'KEEP_OUT', circle: { lat: 6.44, lon: 3.36, radius_m: 500 } } });
    });

    it('limits a zone to chosen trackers', () => {
        expect(geofenceBody({ ...base, sensors: 'trk-1, trk-2,' }).body?.sensor_ids).toEqual(['trk-1', 'trk-2']);
    });

    it('says what is wrong', () => {
        expect(geofenceBody({ ...base, name: ' ' }).error).toMatch(/name/);
        expect(geofenceBody({ ...base, lat: '' }).error).toMatch(/latitude/);
        expect(geofenceBody({ ...base, lat: '95' }).error).toMatch(/latitude/);
        expect(geofenceBody({ ...base, radius: '2' }).error).toMatch(/10 m/);
        expect(geofenceBody({ ...base, shape: 'polygon', geojson: '{nope' }).error).toMatch(/GeoJSON/);
        expect(geofenceBody({ ...base, shape: 'polygon', geojson: '{"type":"Point","coordinates":[0,0]}' }).error).toMatch(/Polygon/);
    });

    it('accepts a polygon or a feature holding one', () => {
        const poly = { type: 'Polygon', coordinates: [[[3, 6], [4, 6], [4, 7], [3, 6]]] };
        expect(geofenceBody({ ...base, shape: 'polygon', geojson: JSON.stringify(poly) }).body?.area).toEqual(poly);
        expect(geofenceBody({ ...base, shape: 'polygon', geojson: JSON.stringify({ type: 'Feature', geometry: poly }) }).body?.area).toEqual(poly);
    });
});
