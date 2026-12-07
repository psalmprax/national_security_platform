import { CapabilityResult, areaLabel, figuresFor, maturityCounts, maturityMeta, statusLabel } from '../capabilities';

describe('areaLabel', () => {
    it('turns a coarse cell into degrees with hemispheres', () => {
        expect(areaLabel('lat[11.8,12.0),lon[8.4,8.6)')).toBe('11.8–12.0° N, 8.4–8.6° E');
        expect(areaLabel('lat[-4.2,-4.0),lon[-1.0,-0.8)')).toBe('4.0–4.2° S, 0.8–1.0° W');
        expect(areaLabel('lat[-0.2,0.0),lon[-0.2,0.0)')).toBe('0.0–0.2° S, 0.0–0.2° W');
    });

    it('leaves unknown labels alone', () => {
        expect(areaLabel('somewhere')).toBe('somewhere');
        expect(areaLabel(undefined)).toBe('');
    });
});

describe('maturity', () => {
    it('counts each state and treats unknown values as proposed', () => {
        const caps = [{ maturity: 'IMPLEMENTED' }, { maturity: 'PARTIALLY_IMPLEMENTED' }, { maturity: 'PARTIALLY_IMPLEMENTED' }, { maturity: 'SOMETHING' }] as CapabilityResult[];
        expect(maturityCounts(caps)).toEqual({ IMPLEMENTED: 1, PARTIALLY_IMPLEMENTED: 2, PROPOSED: 1 });
        expect(maturityMeta('SOMETHING').label).toBe('Proposed');
        expect(maturityMeta('PARTIALLY_IMPLEMENTED').label).toBe('Partially implemented');
    });

    it('says when there is not enough data', () => {
        expect(statusLabel('INSUFFICIENT_DATA')).toBe('Not enough data');
        expect(statusLabel('READY')).toBe('Results');
    });
});

describe('figuresFor', () => {
    it('reads the headline numbers each capability returns', () => {
        const tve = figuresFor({ code: 'TVE', data: { alerts_observed: 189, alerts_with_2plus_distinct_noncoerced_verifier_accounts: 91, alerts_with_3plus_legacy_verification_marks: 50 } });
        expect(tve.map((f) => f.value)).toEqual(['189', '91 (48%)', '50']);
        expect(tve[1].label).toBe('2+ confirming accounts');
        const nepr = figuresFor({ code: 'NEPR', data: { spike_candidates: [{ change_percent: 466.7 }, { change_percent: 176.9 }] } });
        expect(nepr[1].value).toBe('+467%');
    });

    it('says plainly when the governance register was not checked and when infrastructure is not connected', () => {
        expect(figuresFor({ code: 'SDGA', data: { governance_register: { status: 'NOT_CHECKED' }, evidence_integrity: {} } })[0].value).toBe('Not checked');
        expect(figuresFor({ code: 'SDGA', data: { governance_register: { status: 'VERIFIED_AT_STARTUP', review_overdue: true } } })[0].value).toBe('Review overdue');
        expect(figuresFor({ code: 'NCIX', data: { infrastructure_systems_connected: 0 } })[0].value).toBe('0');
    });

    it('copes with missing data', () => {
        expect(figuresFor({ code: 'NIFE', data: {} }).map((f) => f.value)).toEqual(['0', '0', '0']);
    });
});
