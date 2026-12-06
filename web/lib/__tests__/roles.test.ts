import { can, canAccess, defaultPathFor, grantable, normalizeRole, roleLabel, sectionForPath, sectionsFor } from '../roles';

// Permission sets as the API returns them for the built-in roles (core-api internal/rbac Defaults).
const TACTICAL = ['view.tactical', 'alerts.read', 'alerts.verify', 'assets.read', 'assets.dispatch', 'missions.read', 'missions.manage', 'public_alerts.broadcast'];
const ANALYST = ['view.intelligence', 'alerts.read', 'tips.read', 'tips.review', 'public_alerts.broadcast'];
const AGENCY = ['view.agency', 'alerts.read', 'alerts.verify', 'assets.agency', 'assets.dispatch', 'missions.agency', 'tips.read'];
const SYSADMIN = ['view.system', 'view.intelligence', 'alerts.read', 'system.read'];
const SECURITY = ['view.access', 'users.manage', 'roles.manage', 'audit.read', 'alerts.classify'];

describe('normalizeRole', () => {
    it('accepts the spellings the API and UI have used', () => {
        expect(normalizeRole('TACTICAL COMMAND')).toBe('TACTICAL_COMMAND');
        expect(normalizeRole('tactical-command')).toBe('TACTICAL_COMMAND');
        expect(normalizeRole(undefined)).toBe('');
    });
});

describe('workspaces come from view.* permissions', () => {
    it('shows each role only the workspaces it holds', () => {
        expect(sectionsFor(TACTICAL)).toEqual(['tactical']);
        expect(sectionsFor(ANALYST)).toEqual(['intelligence']);
        expect(sectionsFor(AGENCY)).toEqual(['agency']);
        expect(sectionsFor(SECURITY)).toEqual(['access']);
    });
    it('supports custom roles with any combination', () => {
        expect(sectionsFor(['view.system', 'view.strategic'])).toEqual(['strategic', 'system']);
    });
    it('gives sessions with no view permissions no dashboard', () => {
        expect(sectionsFor([])).toEqual([]);
        expect(sectionsFor(undefined)).toEqual([]);
        expect(defaultPathFor(['alerts.read'])).toBeNull();
        expect(canAccess(null, 'strategic')).toBe(false);
    });
    it('lands each user on their first workspace', () => {
        expect(defaultPathFor(['view.strategic'])).toBe('/strategic');
        expect(defaultPathFor(SYSADMIN)).toBe('/intelligence');
        expect(defaultPathFor(AGENCY)).toBe('/agency/portal');
    });
    it('maps paths, including sub-paths, to sections', () => {
        expect(sectionForPath('/tactical')).toBe('tactical');
        expect(sectionForPath('/agency/portal')).toBe('agency');
        expect(sectionForPath('/access/anything')).toBe('access');
        expect(sectionForPath('/login')).toBeNull();
        expect(sectionForPath('/tacticalx')).toBeNull();
    });
});

describe('actions follow permissions', () => {
    it('only offers classification to holders of alerts.classify', () => {
        expect(can(SECURITY, 'classifyAlert')).toBe(true);
        expect(can(ANALYST, 'classifyAlert')).toBe(false);
    });
    it('lets agency officers see and progress their own missions but not create or abort them', () => {
        expect(can(AGENCY, 'viewMissions')).toBe(true);
        expect(can(AGENCY, 'updateMission')).toBe(true);
        expect(can(AGENCY, 'createMission')).toBe(false);
        expect(can(AGENCY, 'abortMission')).toBe(false);
    });
    it('treats any one of several permissions as enough', () => {
        expect(can(['assets.agency'], 'viewAssets')).toBe(true);
        expect(can(['assets.read'], 'viewAssets')).toBe(true);
        expect(can([], 'viewAssets')).toBe(false);
    });
});

describe('roleLabel', () => {
    it('uses friendly names and falls back gracefully', () => {
        expect(roleLabel('CYBER_ANALYST')).toBe('Intelligence analyst');
        expect(roleLabel('FIELD_MEDIC')).toBe('Field medic');
        expect(roleLabel(null)).toBe('Unknown');
    });
});

describe('grantable', () => {
    const ADMIN_PERMS = new Set(['users.manage', 'roles.manage', 'audit.read', 'system.read']);
    it('lets an access officer staff operational roles they do not work in', () => {
        expect(grantable(TACTICAL, SECURITY, ADMIN_PERMS)).toBe(true);
        expect(grantable(AGENCY, SECURITY, ADMIN_PERMS)).toBe(true);
    });
    it('refuses administrative permissions the granter does not hold', () => {
        expect(grantable(SYSADMIN, SECURITY, ADMIN_PERMS)).toBe(false);
        expect(grantable(['roles.manage'], ['users.manage'], ADMIN_PERMS)).toBe(false);
        expect(grantable(['audit.read'], SECURITY, ADMIN_PERMS)).toBe(true);
    });
});
