import { can, canAccess, defaultPathFor, normalizeRole, roleLabel, sectionForPath, sectionsFor } from '../roles';

describe('normalizeRole', () => {
    it('accepts the spellings the API and UI have used', () => {
        expect(normalizeRole('TACTICAL COMMAND')).toBe('TACTICAL_COMMAND');
        expect(normalizeRole('tactical-command')).toBe('TACTICAL_COMMAND');
        expect(normalizeRole(undefined)).toBe('');
    });
});

describe('section access', () => {
    it('gives each operational role exactly its own workspace', () => {
        expect(sectionsFor('TACTICAL_COMMAND')).toEqual(['tactical']);
        expect(sectionsFor('CYBER_ANALYST')).toEqual(['intelligence']);
        expect(sectionsFor('SECURITY_OFFICER')).toEqual(['access']);
        expect(sectionsFor('AGENCY_OFFICER')).toEqual(['agency']);
    });
    it('lets administrators reach everything', () => {
        expect(sectionsFor('ADMIN')).toHaveLength(6);
    });
    it('gives reporters and unknown roles no dashboard', () => {
        expect(sectionsFor('TRADITIONAL_RULER')).toEqual([]);
        expect(defaultPathFor('TRADITIONAL_RULER')).toBeNull();
        expect(canAccess('GUEST', 'strategic')).toBe(false);
    });
    it('routes each role to its first workspace', () => {
        expect(defaultPathFor('STRATEGIC PLANNER')).toBe('/strategic');
        expect(defaultPathFor('SYSTEM_ADMIN')).toBe('/system');
        expect(defaultPathFor('AGENCY_OFFICER')).toBe('/agency/portal');
    });
    it('maps paths, including sub-paths, to sections', () => {
        expect(sectionForPath('/tactical')).toBe('tactical');
        expect(sectionForPath('/agency/portal')).toBe('agency');
        expect(sectionForPath('/access/anything')).toBe('access');
        expect(sectionForPath('/login')).toBeNull();
        expect(sectionForPath('/tacticalx')).toBeNull();
    });
});

describe('actions mirror the API route guards', () => {
    it('only lets security officers and admins classify alerts', () => {
        expect(can('SECURITY_OFFICER', 'classifyAlert')).toBe(true);
        expect(can('CYBER_ANALYST', 'classifyAlert')).toBe(false);
    });
    it('keeps analysts from verifying alerts (API forbids it)', () => {
        expect(can('CYBER_ANALYST', 'verifyAlert')).toBe(false);
        expect(can('TACTICAL_COMMAND', 'verifyAlert')).toBe(true);
    });
    it('keeps agency officers out of mission routes they cannot call', () => {
        expect(can('AGENCY_OFFICER', 'viewMissions')).toBe(false);
        expect(can('AGENCY_OFFICER', 'dispatchAsset')).toBe(true);
    });
});

describe('roleLabel', () => {
    it('uses friendly names and falls back gracefully', () => {
        expect(roleLabel('CYBER_ANALYST')).toBe('Intelligence analyst');
        expect(roleLabel('FIELD_MEDIC')).toBe('Field medic');
        expect(roleLabel(null)).toBe('Unknown');
    });
});
