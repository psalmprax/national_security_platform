import { Alert } from '../api';
import { computeAlertStats, isAcrossBorder, isOpen, placeOf, stateOf } from '../stats';

const NOW = Date.parse('2026-11-30T12:00:00Z');
const H = 3_600_000;

function alert(p: Partial<Alert>): Alert {
    return {
        id: Math.random().toString(36).slice(2),
        user_id: 'u',
        status: 'PENDING',
        priority_class: 'ROUTINE',
        latitude: 9.05,
        longitude: 7.45,
        impact_radius_meters: 100,
        alert_type: 'FIRE',
        content_text: null,
        content_media_url: null,
        verification_count: 0,
        created_at: new Date(NOW - H).toISOString(),
        updated_at: new Date(NOW - H).toISOString(),
        type: 'FIRE',
        content: '',
        location: '',
        location_source: 'GPS',
        severity: 0.4,
        timestamp: '',
        isTrusted: false,
        ...p,
    } as Alert;
}

describe('computeAlertStats', () => {
    const alerts = [
        alert({ priority_class: 'CRITICAL', state_name: 'Kaduna', lga_name: 'Chikun', verification_count: 1 }),
        alert({ priority_class: 'CRITICAL', state_name: 'Kaduna', lga_name: 'Chikun', status: 'RESOLVED' }),
        alert({ priority_class: 'URGENT', state_name: 'Borno', created_at: new Date(NOW - 3 * H).toISOString() }),
        alert({ priority_class: 'ROUTINE', state_name: 'Lagos', created_at: new Date(NOW - 30 * H).toISOString() }),
    ];
    const s = computeAlertStats(alerts, NOW);

    it('counts only the last 24 hours in the 24 h figures', () => {
        expect(s.last24h).toHaveLength(3);
        expect(s.byPriority24h).toMatchObject({ CRITICAL: 2, URGENT: 1, ROUTINE: 0 });
        expect(s.statesAffected24h).toBe(2);
    });

    it('treats resolved alerts as closed', () => {
        expect(s.openCritical).toBe(1);
    });

    it('computes corroboration over everything in view', () => {
        expect(s.verifiedPct).toBe(25);
    });

    it('buckets reports into 24 hourly columns ending now', () => {
        expect(s.hourly).toHaveLength(24);
        const total = s.hourly.reduce((n, h) => n + h.CRITICAL + h.URGENT + h.ROUTINE + h.UNKNOWN, 0);
        expect(total).toBe(3);
    });

    it('ranks states and LGAs', () => {
        expect(s.byState.find((x) => x.label === 'Kaduna')?.value).toBe(2);
        expect(s.byLga).toEqual([{ label: 'Chikun', value: 2, sub: 'Kaduna' }]);
    });

    it('handles an empty feed without dividing by zero', () => {
        const e = computeAlertStats([], NOW);
        expect(e.verifiedPct).toBeNull();
        expect(e.lastReportAt).toBeNull();
    });
});

describe('helpers', () => {
    it('isOpen keeps verified alerts open', () => {
        expect(isOpen({ status: 'VERIFIED' })).toBe(true);
        expect(isOpen({ status: 'dismissed' })).toBe(false);
    });
    it('stateOf uses the area the server placed the alert in, and never guesses', () => {
        expect(stateOf(alert({ state_name: 'Greater Accra', latitude: 5.6, longitude: -0.19 }))).toBe('Greater Accra');
        expect(stateOf(alert({ state_name: undefined, latitude: 12.0, longitude: 8.5 }))).toBe('Unknown');
        expect(stateOf(alert({ state_name: 'Unknown', latitude: 0, longitude: 0 }))).toBe('Unknown');
    });
});

describe('incidents across the border', () => {
    it('are named after the other country and not counted as home areas', () => {
        const across = alert({ state_name: 'Unknown', lga_name: 'Unknown', country_code: 'TG', country_name: 'Togo' });
        const home = alert({ state_name: 'Volta Region', lga_name: 'Ho Municipal' });
        expect(placeOf(across)).toBe('Togo (across the border)');
        expect(placeOf(home)).toBe('Ho Municipal, Volta Region');
        expect(placeOf(alert({ state_name: 'Unknown', lga_name: 'Unknown' }))).toBe('');
        expect(isAcrossBorder(across)).toBe(true);
        const s = computeAlertStats([across, home], Date.parse(home.created_at) + 1000);
        expect(s.statesAffected24h).toBe(1);
        expect(s.byState.map((b) => b.label).sort()).toEqual(['Togo (across the border)', 'Volta Region']);
    });
});
