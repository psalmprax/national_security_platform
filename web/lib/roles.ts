/**
 * Permission-based navigation and actions.
 *
 * The API decides what each role may do (roles and their permissions are
 * stored in the database and edited under Access control → Roles). The
 * dashboard reads the signed-in user's permissions from /api/v1/auth/me and
 * uses these helpers to decide which workspaces and buttons to show. The API
 * enforces the same permissions on every request.
 */

export type SectionId = 'strategic' | 'intelligence' | 'tactical' | 'agency' | 'sensors' | 'access' | 'system';

export type Permissions = readonly string[] | undefined | null;

export function normalizeRole(role: string | null | undefined): string {
    return (role || '').trim().toUpperCase().replace(/[\s-]+/g, '_');
}

/** Workspace order also decides where a user lands after signing in. */
const SECTION_ORDER: SectionId[] = ['strategic', 'intelligence', 'tactical', 'agency', 'sensors', 'access', 'system'];

export const SECTION_PERMISSION: Record<SectionId, string> = {
    strategic: 'view.strategic',
    intelligence: 'view.intelligence',
    tactical: 'view.tactical',
    agency: 'view.agency',
    sensors: 'sensors.read',
    access: 'view.access',
    system: 'view.system',
};

export const SECTION_PATHS: Record<SectionId, string> = {
    strategic: '/strategic',
    intelligence: '/intelligence',
    tactical: '/tactical',
    agency: '/agency/portal',
    sensors: '/sensors',
    access: '/access',
    system: '/system',
};

export function sectionsFor(perms: Permissions): SectionId[] {
    const set = new Set(perms ?? []);
    return SECTION_ORDER.filter((s) => set.has(SECTION_PERMISSION[s]));
}

export function canAccess(perms: Permissions, section: SectionId): boolean {
    return (perms ?? []).includes(SECTION_PERMISSION[section]);
}

export function defaultPathFor(perms: Permissions): string | null {
    const first = sectionsFor(perms)[0];
    return first ? SECTION_PATHS[first] : null;
}

export function sectionForPath(pathname: string): SectionId | null {
    const match = (Object.entries(SECTION_PATHS) as [SectionId, string][]).find(
        ([, p]) => pathname === p || pathname.startsWith(p + '/')
    );
    return match ? match[0] : null;
}

/** UI actions and the permissions (any of) that allow them. */
const ACTIONS = {
    verifyAlert: ['alerts.verify'],
    classifyAlert: ['alerts.classify'],
    dispatchAsset: ['assets.dispatch'],
    viewAssets: ['assets.read', 'assets.agency'],
    createMission: ['missions.manage'],
    viewMissions: ['missions.read', 'missions.agency'],
    updateMission: ['missions.manage', 'missions.agency'],
    abortMission: ['missions.manage'],
    reviewTips: ['tips.review'],
    broadcastPublicAlert: ['public_alerts.broadcast'],
    manageUsers: ['users.manage'],
    manageRoles: ['roles.manage'],
    readAudit: ['audit.read'],
    manageAgencies: ['agencies.manage'],
    readSystem: ['system.read'],
    viewSensors: ['sensors.read', 'sensors.manage'],
    manageSensors: ['sensors.manage'],
    shareWithPartners: ['exchange.share'],
    managePartners: ['exchange.manage'],
    readCapabilities: ['intelligence.read'],
} as const;

export type Action = keyof typeof ACTIONS;

export function can(perms: Permissions, action: Action): boolean {
    const set = new Set(perms ?? []);
    return ACTIONS[action].some((p) => set.has(p));
}

export const ROLE_LABELS: Record<string, string> = {
    ADMIN: 'Administrator',
    SYSTEM_ADMIN: 'System administrator',
    SECURITY_OFFICER: 'Security officer',
    CYBER_ANALYST: 'Intelligence analyst',
    STRATEGIC_PLANNER: 'Strategic planner',
    TACTICAL_COMMAND: 'Tactical commander',
    AGENCY_OFFICER: 'Agency officer',
    TRADITIONAL_RULER: 'Traditional ruler',
    GOVT_OFFICIAL: 'Government official',
    CITIZEN: 'Citizen',
};

export function roleLabel(role: string | null | undefined): string {
    const r = normalizeRole(role);
    return ROLE_LABELS[r] ?? (r ? r.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase()) : 'Unknown');
}

/**
 * Mirrors core-api rbac.Grantable: operational permissions may be handed out
 * by anyone allowed to manage users or roles; administrative ones only by
 * someone who holds them. `administrative` comes from the permission
 * catalogue (the "Administration" group). The API enforces the same rule.
 */
export const ADMINISTRATIVE_GROUP = 'Administration';

export function grantable(want: readonly string[], have: Permissions, administrative: ReadonlySet<string>): boolean {
    const mine = new Set(have ?? []);
    return want.every((p) => !administrative.has(p) || mine.has(p));
}
