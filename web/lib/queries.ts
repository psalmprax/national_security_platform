'use client';

/**
 * Data layer. Every server resource has exactly one query hook here, so a
 * resource is fetched once and shared by every component that shows it.
 * Polling pauses automatically when the tab is hidden, and failures surface
 * as errors instead of silently becoming empty lists.
 */

import { QueryCache, QueryClient, useQuery, UseQueryOptions } from '@tanstack/react-query';
import {
    Agency,
    Alert,
    AnonymousTip,
    Asset,
    EvidenceLedgerEntry,
    MissingPerson,
    Mission,
    Permission,
    Role,
    SafetyScore,
    SectorReport,
    SecurityScan,
    ServiceHealth,
    SystemStatus,
    TriangulatedAsset,
    apiFetch,
    ensureArray,
    formatLabel,
    normalizeAlert,
} from './api';

export class ApiError extends Error {
    constructor(public status: number, message: string) {
        super(message);
    }
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
    let res: Response;
    try {
        res = await apiFetch(path, init);
    } catch {
        throw new ApiError(0, 'Network unavailable');
    }
    if (!res.ok) {
        let msg = `Request failed (${res.status})`;
        try {
            const body = await res.clone().json();
            msg = body?.message || body?.error || msg;
        } catch {
            try {
                const text = (await res.text()).trim();
                if (text && text.length < 200) msg = text;
            } catch {
                /* ignore */
            }
        }
        throw new ApiError(res.status, msg);
    }
    if (res.status === 204) return undefined as T;
    const text = await res.text();
    return (text ? JSON.parse(text) : undefined) as T;
}

export function createQueryClient() {
    return new QueryClient({
        queryCache: new QueryCache({
            // An expired session anywhere sends the user back to sign in.
            onError: (err) => {
                if ((err as ApiError)?.status === 401 && typeof window !== 'undefined' && !window.location.pathname.startsWith('/login')) {
                    window.location.href = '/login?expired=1';
                }
            },
        }),
        defaultOptions: {
            queries: {
                staleTime: 10_000,
                refetchOnWindowFocus: true,
                refetchIntervalInBackground: false,
                retry: (count, err) => {
                    const status = (err as ApiError)?.status;
                    if (status && [401, 403, 404].includes(status)) return false;
                    return count < 2;
                },
            },
        },
    });
}

type Opts<T> = Omit<UseQueryOptions<T, ApiError>, 'queryKey' | 'queryFn'>;

// ---------- Alerts ----------

export const qk = {
    alerts: ['alerts'] as const,
    missions: ['missions', 'active'] as const,
    assets: ['assets'] as const,
    sector: ['sector-report'] as const,
    systemStatus: ['system-status'] as const,
    safety: ['safety-scores'] as const,
    tips: ['tips'] as const,
    missing: ['missing-persons'] as const,
    scans: ['security-scans'] as const,
    health: (s: string) => ['health', s] as const,
    users: ['admin', 'users'] as const,
    roles: ['admin', 'roles'] as const,
    permissions: ['admin', 'permissions'] as const,
    audit: ['admin', 'audit'] as const,
    agencies: ['agencies'] as const,
    agencyMembers: (id: string) => ['agencies', id, 'members'] as const,
    ledger: ['evidence-ledger'] as const,
    triangulation: (id: string) => ['triangulation', id] as const,
    related: (id: string) => ['related', id] as const,
};

export function useAlerts(opts?: Opts<Alert[]>) {
    return useQuery<Alert[], ApiError>({
        queryKey: qk.alerts,
        queryFn: async () => ensureArray<any>(await request('/api/v1/alerts')).map(normalizeAlert),
        refetchInterval: 30_000, // the live stream pushes new alerts in between
        ...opts,
    });
}

export function useTriangulation(alertId: string | null | undefined) {
    return useQuery<TriangulatedAsset[], ApiError>({
        queryKey: qk.triangulation(alertId || ''),
        queryFn: async () => ensureArray<TriangulatedAsset>(await request(`/api/v1/alerts/${alertId}/triangulation`)),
        enabled: !!alertId,
        staleTime: 30_000,
    });
}

export function useRelatedAlerts(alertId: string | null | undefined) {
    return useQuery<any[], ApiError>({
        queryKey: qk.related(alertId || ''),
        queryFn: async () => {
            const data = await request<any>(`/api/v1/alerts/${alertId}/related?radius=5000&window=24`);
            return ensureArray<any>(data?.alerts ?? data);
        },
        enabled: !!alertId,
        staleTime: 60_000,
    });
}

// ---------- Operations ----------

export function useMissions(opts?: Opts<Mission[]>) {
    return useQuery<Mission[], ApiError>({
        queryKey: qk.missions,
        queryFn: async () => ensureArray<Mission>(await request('/api/v1/missions/active')),
        refetchInterval: 15_000,
        ...opts,
    });
}

export function useAssets(opts?: Opts<Asset[]>) {
    return useQuery<Asset[], ApiError>({
        queryKey: qk.assets,
        queryFn: async () => ensureArray<Asset>(await request('/api/v1/assets')),
        refetchInterval: 30_000,
        ...opts,
    });
}

export function useSectorReport(opts?: Opts<SectorReport | null>) {
    return useQuery<SectorReport | null, ApiError>({
        queryKey: qk.sector,
        queryFn: () => request<SectorReport | null>('/api/v1/system/reports/sector'),
        refetchInterval: 60_000,
        ...opts,
    });
}

export function useSystemStatus(opts?: Opts<SystemStatus | null>) {
    return useQuery<SystemStatus | null, ApiError>({
        queryKey: qk.systemStatus,
        queryFn: () => request<SystemStatus | null>('/api/v1/system/status'),
        refetchInterval: 60_000,
        ...opts,
    });
}

// ---------- Strategic ----------

export function useSafetyScores(opts?: Opts<SafetyScore[]>) {
    return useQuery<SafetyScore[], ApiError>({
        queryKey: qk.safety,
        queryFn: async () => ensureArray<SafetyScore>(await request('/api/v1/analytics/safety-scores')),
        staleTime: 5 * 60_000,
        ...opts,
    });
}

export function useTips(opts?: Opts<AnonymousTip[]>) {
    return useQuery<AnonymousTip[], ApiError>({
        queryKey: qk.tips,
        queryFn: async () =>
            ensureArray<any>(await request('/api/v1/tips')).map((t) => ({
                ...t,
                verification_status: String(t.verification_status || 'pending').toLowerCase(),
            })),
        refetchInterval: 30_000,
        ...opts,
    });
}

export function useMissingPersons(opts?: Opts<MissingPerson[]>) {
    return useQuery<MissingPerson[], ApiError>({
        queryKey: qk.missing,
        queryFn: async () => {
            const data = await request<any>('/api/v1/missing-persons');
            return ensureArray<MissingPerson>(data?.persons ?? data);
        },
        refetchInterval: 60_000,
        ...opts,
    });
}

// ---------- System ----------

export function useSecurityScans(opts?: Opts<SecurityScan[]>) {
    return useQuery<SecurityScan[], ApiError>({
        queryKey: qk.scans,
        queryFn: async () => ensureArray<SecurityScan>(await request('/api/v1/system/security-scans?page=1&limit=50')),
        refetchInterval: 60_000,
        ...opts,
    });
}

const HEALTH_PATHS = { core: '/health/core', intelligence: '/health/intelligence', sentinel: '/health/sentinel' } as const;

export function useServiceHealth(service: keyof typeof HEALTH_PATHS) {
    return useQuery<ServiceHealth & { latency_ms?: number }, ApiError>({
        queryKey: qk.health(service),
        queryFn: async () => {
            const started = performance.now();
            try {
                const res = await fetch(HEALTH_PATHS[service], { cache: 'no-store' });
                const latency = Math.round(performance.now() - started);
                if (!res.ok) return { status: 'OFFLINE', service, latency_ms: latency };
                const body = await res.json().catch(() => ({}));
                return {
                    service,
                    ...body,
                    status: String(body?.status || 'OPERATIONAL').toUpperCase() as ServiceHealth['status'],
                    latency_ms: latency,
                };
            } catch {
                return { status: 'OFFLINE', service };
            }
        },
        refetchInterval: 30_000,
    });
}

export function useEvidenceLedger(opts?: Opts<EvidenceLedgerEntry[]>) {
    return useQuery<EvidenceLedgerEntry[], ApiError>({
        queryKey: qk.ledger,
        queryFn: async () => {
            const data = await request<any>('/api/v1/evidence/ledger');
            return ensureArray<EvidenceLedgerEntry>(data?.entries ?? data);
        },
        refetchInterval: 60_000,
        ...opts,
    });
}

// ---------- Access control ----------

export interface AdminUser {
    id: string;
    phone_number: string;
    email?: string;
    full_name?: string;
    role: string;
    clearance_level: string;
    status: string;
    nin_verified?: boolean;
    biometric_enrolled?: boolean;
    trust_score?: number;
    created_at?: string;
}

export function useUsers(opts?: Opts<AdminUser[]>) {
    return useQuery<AdminUser[], ApiError>({
        queryKey: qk.users,
        queryFn: async () => ensureArray<AdminUser>(await request('/api/v1/admin/users')),
        staleTime: 30_000,
        ...opts,
    });
}

export function useRoles(opts?: Opts<Role[]>) {
    return useQuery<Role[], ApiError>({
        queryKey: qk.roles,
        queryFn: async () =>
            ensureArray<any>(await request('/api/v1/admin/roles')).map((r) => ({
                ...r,
                permissions: Array.isArray(r.permissions) ? r.permissions : [],
            })),
        staleTime: 5 * 60_000,
        ...opts,
    });
}

export function usePermissions(opts?: Opts<Permission[]>) {
    return useQuery<Permission[], ApiError>({
        queryKey: qk.permissions,
        queryFn: async () => ensureArray<Permission>(await request('/api/v1/admin/permissions')),
        staleTime: 5 * 60_000,
        ...opts,
    });
}

export interface AuditRecord {
    id: string;
    entity_id?: string;
    action: string;
    actor_id?: string;
    timestamp: string;
    changes?: unknown;
    classification_level?: string;
}

/** The API serialises `changes` as base64 JSON bytes; decode it for display. */
function decodeChanges(raw: unknown): unknown {
    if (typeof raw !== 'string' || !raw) return raw;
    try {
        const decoded = typeof atob === 'function' ? atob(raw) : raw;
        return JSON.parse(decoded);
    } catch {
        try {
            return JSON.parse(raw);
        } catch {
            return raw;
        }
    }
}

export function useAuditLog(opts?: Opts<AuditRecord[]>) {
    return useQuery<AuditRecord[], ApiError>({
        queryKey: qk.audit,
        queryFn: async () =>
            ensureArray<any>(await request('/api/v1/admin/audit-logs')).map((l) => ({
                ...l,
                timestamp: l.timestamp || l.created_at,
                changes: decodeChanges(l.changes),
            })),
        refetchInterval: 60_000,
        ...opts,
    });
}

export function useAgencies(opts?: Opts<Agency[]>) {
    return useQuery<Agency[], ApiError>({
        queryKey: qk.agencies,
        queryFn: async () => ensureArray<Agency>(await request('/api/v1/agencies')),
        staleTime: 5 * 60_000,
        ...opts,
    });
}

export { formatLabel };
