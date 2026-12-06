import { GENERIC_LABELS, inSentence, normalizeDeployment, phonePlaceholder } from '../deployment';

const ghana = {
    country: { iso2: 'GH', iso3: 'GHA', name: 'Ghana' },
    map: { center: [-1.03, 7.72], bounds: [-3.24, 4.76, 1.19, 11.17], style_url: '' },
    outline: { type: 'Polygon', coordinates: [] },
    outline_source: 'geoboundaries',
    labels: { level1: 'Region', level1_plural: 'Regions', level2: 'District', level2_plural: 'Districts' },
    areas: { level1: 16, level2: 260, sources: ['geoboundaries'] },
    language: 'en',
    tenant: 'gh',
    timezone: 'Africa/Accra',
    calling_code: 233,
};

describe('deployment', () => {
    it('reads what the server sends', () => {
        const d = normalizeDeployment(ghana)!;
        expect(d.country.name).toBe('Ghana');
        expect(d.map.style_url).toBeUndefined();
        expect(d.areas.level2).toBe(260);
        expect(phonePlaceholder(d)).toBe('+233 …');
        expect(d.traditional_rulers).toBe(false);
        expect(d.identity).toBeUndefined();
        expect(normalizeDeployment({ ...ghana, traditional_rulers: true, identity: { code: 'NIN', label: 'x', length: 11 } })!.identity?.code).toBe('NIN');
    });
    it('fills gaps and rejects nonsense', () => {
        expect(normalizeDeployment(null)).toBeNull();
        expect(normalizeDeployment({ country: { name: 'X' }, map: { bounds: [1, 2] } })).toBeNull();
        const d = normalizeDeployment({ ...ghana, labels: undefined, areas: undefined, calling_code: 0, timezone: undefined })!;
        expect(d.labels).toEqual(GENERIC_LABELS);
        expect(d.areas).toEqual({ level1: 0, level2: 0, sources: [] });
        expect(d.timezone).toBe('');
        expect(phonePlaceholder(d)).toBe('+…');
        expect(phonePlaceholder(null)).toBe('+…');
    });
});

describe('inSentence', () => {
    it('lowercases ordinary names and keeps acronyms', () => {
        expect(inSentence('Districts')).toBe('districts');
        expect(inSentence('Local government areas')).toBe('local government areas');
        expect(inSentence('LGAs')).toBe('LGAs');
        expect(inSentence('CDs')).toBe('CDs');
        expect(inSentence('')).toBe('');
    });
});
