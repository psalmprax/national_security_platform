/**
 * Role-based navigation. The API enforces access; this only decides which
 * sections the UI offers. Roles arrive from the API in several spellings
 * ("TACTICAL COMMAND", "tactical_command"), so always normalise first.
 */

export type SectionId = 'strategic' | 'intelligence' | 'tactical' | 'agency' | 'access' | 'system';

export type Role =
    | 'ADMIN'
    | 'SYSTEM_ADMIN'
    | 'SECURITY_OFFICER'
    | 'CYBER_ANALYST'
    | 'STRATEGIC_PLANNER'
    | 'TACTICAL_COMMAND'
    | 'AGENCY_OFFICER';

export function normalizeRole(role: string | null | undefined): string {
    return (role || '').trim().toUpperCase().replace(/[\s-]+/g, '_');
}

const ACCESS: Record<Role, SectionId[]> = {
    ADMIN: ['strategic', 'intelligence', 'tactical', 'agency', 'access', 'system'],
    STRATEGIC_PLANNER: ['strategic'],
    CYBER_ANALYST: ['intelligence'],
    SYSTEM_ADMIN: ['system', 'intelligence'],
    TACTICAL_COMMAND: ['tactical'],
    SECURITY_OFFICER: ['access'],
    AGENCY_OFFICER: ['agency'],
};

export const SECTION_PATHS: Record<SectionId, string> = {
    strategic: '/strategic',
    intelligence: '/intelligence',
    tactical: '/tactical',
    agency: '/agency/portal',
    access: '/access',
    system: '/system',
};

export function sectionsFor(role: string | null | undefined): SectionId[] {
    return ACCESS[normalizeRole(role) as Role] ?? [];
}

export function canAccess(role: string | null | undefined, section: SectionId): boolean {
    return sectionsFor(role).includes(section);
}

export function defaultPathFor(role: string | null | undefined): string | null {
    const first = sectionsFor(role)[0];
    return first ? SECTION_PATHS[first] : null;
}

export function sectionForPath(pathname: string): SectionId | null {
    const match = (Object.entries(SECTION_PATHS) as [SectionId, string][]).find(
        ([, p]) => pathname === p || pathname.startsWith(p + '/')
    );
    return match ? match[0] : null;
}

/** Actions and the roles the API allows to perform them (mirrors core-api route guards). */
const ACTIONS = {
    verifyAlert: ['ADMIN', 'AGENCY_OFFICER', 'TACTICAL_COMMAND', 'SECURITY_OFFICER', 'SYSTEM_ADMIN'],
    dispatchAsset: ['ADMIN', 'AGENCY_OFFICER', 'TACTICAL_COMMAND', 'SECURITY_OFFICER', 'SYSTEM_ADMIN'],
    createMission: ['ADMIN', 'TACTICAL_COMMAND', 'SECURITY_OFFICER', 'SYSTEM_ADMIN'],
    // Mission read/update routes exclude AGENCY_OFFICER in core-api today.
    viewMissions: ['ADMIN', 'TACTICAL_COMMAND', 'SECURITY_OFFICER', 'SYSTEM_ADMIN'],
    updateMission: ['ADMIN', 'TACTICAL_COMMAND', 'SECURITY_OFFICER', 'SYSTEM_ADMIN'],
    classifyAlert: ['ADMIN', 'SECURITY_OFFICER'],
    manageUsers: ['ADMIN', 'SECURITY_OFFICER'],
    broadcastPublicAlert: ['ADMIN', 'SYSTEM_ADMIN', 'SECURITY_OFFICER', 'TACTICAL_COMMAND', 'STRATEGIC_PLANNER', 'CYBER_ANALYST'],
    reviewTips: ['ADMIN', 'SYSTEM_ADMIN', 'CYBER_ANALYST', 'TACTICAL_COMMAND'],
} as const;

export type Action = keyof typeof ACTIONS;

export function can(role: string | null | undefined, action: Action): boolean {
    return (ACTIONS[action] as readonly string[]).includes(normalizeRole(role));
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
};

export function roleLabel(role: string | null | undefined): string {
    const r = normalizeRole(role);
    return ROLE_LABELS[r] ?? (r ? r.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase()) : 'Unknown');
}
