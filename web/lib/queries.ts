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
    SafetyScore,
    SectorReport,
    SecurityScan,
    SystemStatus,
    TriangulatedAsset,
    apiFetch,
    ensureArray,
    formatLabel,
    normalizeAlert,
} from './api';
import { Geofence, SensorEvent, SensorRegistry } from './sensors';
import type { CapabilitiesResponse } from './capabilities';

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
    users: ['admin', 'users'] as const,
    network: ['system', 'network'] as const,
    uplink: ['system', 'uplink'] as const,
    pipeline: ['system', 'pipeline'] as const,
    roles: ['admin', 'roles'] as const,
    permissions: ['admin', 'permissions'] as const,
    audit: ['admin', 'audit'] as const,
    agencies: ['agencies'] as const,
    agencyMembers: (id: string) => ['agencies', id, 'members'] as const,
    ledger: ['evidence-ledger'] as const,
    capabilities: ['intelligence', 'capabilities'] as const,
    triangulation: (id: string) => ['triangulation', id] as const,
    related: (id: string) => ['related', id] as const,
    sensors: ['sensors'] as const,
    sensorEvents: (id: string) => ['sensors', id, 'events'] as const,
    geofences: ['geofences'] as const,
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

export function useIntelligenceCapabilities(opts?: Opts<CapabilitiesResponse>) {
    return useQuery<CapabilitiesResponse, ApiError>({
        queryKey: qk.capabilities,
        queryFn: () => request<CapabilitiesResponse>('/api/v1/intelligence/capabilities'),
        refetchInterval: 120_000,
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
    /** Agency the user belongs to, or declared in their access request. */
    agency_name?: string;
    /** False while the agency is only declared (confirmed by approval). */
    agency_confirmed?: boolean;
}

export function useUsers(opts?: Opts<AdminUser[]>) {
    return useQuery<AdminUser[], ApiError>({
        queryKey: qk.users,
        queryFn: async () => ensureArray<AdminUser>(await request('/api/v1/admin/users')),
        staleTime: 30_000,
        ...opts,
    });
}

export interface RoleDef {
    name: string;
    description: string;
    is_system: boolean;
    immutable: boolean;
    permissions: string[];
    user_count: number;
    updated_at?: string;
}

export interface PermissionDef {
    name: string;
    group: string;
    description: string;
}

export function useRoles(opts?: Opts<RoleDef[]>) {
    return useQuery<RoleDef[], ApiError>({
        queryKey: qk.roles,
        queryFn: async () =>
            ensureArray<any>(await request('/api/v1/admin/roles')).map((r) => ({
                ...r,
                permissions: Array.isArray(r.permissions) ? r.permissions : [],
            })),
        staleTime: 30_000,
        ...opts,
    });
}

export function usePermissionCatalogue(opts?: Opts<PermissionDef[]>) {
    return useQuery<PermissionDef[], ApiError>({
        queryKey: qk.permissions,
        queryFn: async () => ensureArray<PermissionDef>(await request('/api/v1/admin/permissions')),
        staleTime: 10 * 60_000,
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
            ensureArray<any>(await request('/api/v1/admin/audit-logs?limit=200')).map((l) => ({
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

// ---------------- Measured system status ----------------

export interface NetworkNode {
    id: string;
    name: string;
    kind: string;
    target: string;
    status: 'ONLINE' | 'DEGRADED' | 'OFFLINE' | 'DISABLED';
    latency_ms: number | null;
    detail?: string;
    checked_at: string;
}

export interface FieldSummary {
    total: number;
    online: number;
    recent: number;
    stale: number;
    dormant: number;
    queued_alerts: number;
    last_check_in: string | null;
    online_window: string;
    by_network: Record<string, number>;
    by_state: { state: string; online: number; total: number }[];
    registered_devices: number;
}

export interface NetworkStatus {
    nodes: NetworkNode[];
    online_nodes: number;
    total_nodes: number;
    checked_at: string;
    field: FieldSummary | null;
    field_error?: string;
}

export function useNetworkStatus(opts?: Opts<NetworkStatus>) {
    return useQuery<NetworkStatus, ApiError>({
        queryKey: qk.network,
        queryFn: () => request<NetworkStatus>('/api/v1/system/network'),
        refetchInterval: 15_000,
        ...opts,
    });
}

export interface UplinkSample {
    at: string;
    rx_bps: number | null;
    tx_bps: number | null;
    rtt_ms: number | null;
    loss_pct: number | null;
    jitter_ms: number | null;
}

export interface UplinkStatus {
    status: 'UP' | 'DEGRADED' | 'DOWN' | 'UNKNOWN';
    link_type: string;
    provider: string;
    interface: string;
    source: string;
    targets: string[];
    interval_sec: number;
    current: UplinkSample | null;
    samples: UplinkSample[];
    error?: string;
    started_at: string;
    rx_total_bytes?: number;
    tx_total_bytes?: number;
}

export function useUplink(opts?: Opts<UplinkStatus>) {
    return useQuery<UplinkStatus, ApiError>({
        queryKey: qk.uplink,
        queryFn: () => request<UplinkStatus>('/api/v1/system/uplink'),
        refetchInterval: 10_000,
        ...opts,
    });
}

export interface TierSnapshot {
    name: string;
    description: string;
    completed: number;
    failed: number;
    skipped: number;
    last_run_at: number | null;
    last_success_at: number | null;
    last_error: string | null;
    last_error_at: number | null;
    latency_ms: { p50: number | null; p95: number | null; samples: number };
}

export interface PipelineStatus {
    checked_at: string;
    client: {
        target: string;
        mutual_tls: boolean;
        calls: number;
        failures: number;
        last_call_at: string | null;
        last_success_at: string | null;
        last_error?: string;
        last_error_at?: string | null;
        avg_latency_ms: number;
    } | null;
    client_error?: string;
    backlog?: {
        received: number;
        analysed: number;
        awaiting: number;
        oldest_awaiting: string | null;
        median_latency_sec: number | null;
        p95_latency_sec: number | null;
        last_analysed_at: string | null;
    };
    backlog_error?: string;
    service?: {
        started_at: number;
        uptime_sec: number;
        in_flight: number;
        tiers: Record<'tier1' | 'tier2' | 'persist', TierSnapshot>;
        tier1_model: string | null;
        tier1_ready: boolean;
        tier2_provider: string | null;
        tier2_model: string | null;
        tier2_enabled: boolean;
        persistence_enabled: boolean;
    };
    service_error?: string;
}

export function usePipelineStatus(opts?: Opts<PipelineStatus>) {
    return useQuery<PipelineStatus, ApiError>({
        queryKey: qk.pipeline,
        queryFn: () => request<PipelineStatus>('/api/v1/system/pipeline'),
        refetchInterval: 15_000,
        ...opts,
    });
}

// ---------- Sensors ----------

export function useSensors(opts?: Opts<SensorRegistry>) {
    return useQuery<SensorRegistry, ApiError>({
        queryKey: qk.sensors,
        queryFn: async () => {
            const d = await request<any>('/api/v1/sensors');
            return {
                sensors: ensureArray(d?.sensors),
                device_classes: ensureArray<string>(d?.device_classes),
                tenant: typeof d?.tenant === 'string' ? d.tenant : '',
                summary: d?.summary ?? null,
                broker_logins: d?.broker_logins ?? null,
            };
        },
        refetchInterval: 15_000,
        ...opts,
    });
}

export function useGeofences(opts?: Opts<Geofence[]>) {
    return useQuery<Geofence[], ApiError>({
        queryKey: qk.geofences,
        queryFn: async () => ensureArray<Geofence>((await request<any>('/api/v1/geofences'))?.geofences),
        ...opts,
    });
}

export function useSensorEvents(sensorId: string | null | undefined, opts?: Opts<SensorEvent[]>) {
    return useQuery<SensorEvent[], ApiError>({
        queryKey: qk.sensorEvents(sensorId ?? ''),
        queryFn: async () => ensureArray<SensorEvent>(await request(`/api/v1/sensors/${encodeURIComponent(sensorId ?? '')}/events?limit=50`)),
        enabled: !!sensorId,
        refetchInterval: 15_000,
        ...opts,
    });
}
