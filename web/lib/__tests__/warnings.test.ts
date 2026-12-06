import { EMPTY_WARNING, warningActive, warningRequest } from '../warnings';

const base = { ...EMPTY_WARNING, event: 'Flooding', headline: 'Flooding: keep away from the river', areas: ['a1'] };

describe('warningRequest', () => {
    it('builds a warning for areas', () => {
        const { body } = warningRequest({ ...base, response: 'Avoid', relatedAlertId: 'x' });
        expect(body).toMatchObject({ event: 'Flooding', areas: ['a1'], response_type: 'Avoid', related_alert_id: 'x', status: 'Actual', expires_in_hours: 6 });
    });

    it('builds a circle, the whole country or an exercise', () => {
        expect(warningRequest({ ...base, where: 'circle', lat: '5.6', lon: '-0.2', radiusKm: '3' }).body?.circle).toEqual({ lat: 5.6, lon: -0.2, radius_km: 3 });
        expect(warningRequest({ ...base, where: 'country' }).body?.whole_country).toBe(true);
        expect(warningRequest({ ...base, exercise: true }).body?.status).toBe('Exercise');
    });

    it('says what is missing', () => {
        expect(warningRequest({ ...base, event: ' ' }).error).toMatch(/about/);
        expect(warningRequest({ ...base, headline: '' }).error).toMatch(/headline/);
        expect(warningRequest({ ...base, headline: 'x'.repeat(161) }).error).toMatch(/160/);
        expect(warningRequest({ ...base, hours: '0' }).error).toMatch(/168/);
        expect(warningRequest({ ...base, areas: [] }).error).toMatch(/area/);
        expect(warningRequest({ ...base, where: 'circle', lat: '', lon: '1' }).error).toMatch(/latitude/);
        expect(warningRequest({ ...base, where: 'circle', lat: '1', lon: '1', radiusKm: '0' }).error).toMatch(/Radius/);
    });
});

describe('warningActive', () => {
    const now = Date.parse('2026-12-01T12:00:00Z');
    it('is in force until it expires or is withdrawn', () => {
        expect(warningActive({ expires: '2026-12-01T13:00:00Z' }, now)).toBe(true);
        expect(warningActive({ expires: '2026-12-01T11:00:00Z' }, now)).toBe(false);
        expect(warningActive({ expires: '2026-12-01T13:00:00Z', cancelled_at: '2026-12-01T11:30:00Z' }, now)).toBe(false);
    });
});
