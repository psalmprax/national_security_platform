import { healthCounts, needsAttention, rejectedTotal, Sensor, SENSOR_ID_PATTERN, sensorHealth, SILENT_AFTER_MS } from '../sensors';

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
