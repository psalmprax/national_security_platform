/**
 * The eight intelligence capabilities (GET /api/v1/intelligence/capabilities).
 * Names, purposes and maturity come from the API; this file only types the
 * response and turns its values into labels.
 */

export type CapabilityCode = 'NIFE' | 'NEPR' | 'NSAE' | 'IACN' | 'NEWRE' | 'TVE' | 'NCIX' | 'SDGA';
export type Maturity = 'IMPLEMENTED' | 'PARTIALLY_IMPLEMENTED' | 'PROPOSED';

export interface CapabilityResult {
    code: CapabilityCode;
    name: string;
    purpose: string;
    maturity: Maturity;
    remaining: string[];
    status: 'READY' | 'INSUFFICIENT_DATA' | string;
    generated_at: string;
    source_records: number;
    requires_human_review: boolean;
    data: Record<string, any>;
    caveats: string[];
}

export interface CapabilitiesResponse {
    generated_at: string;
    window: string;
    classification_ceiling: string;
    data_scope: string;
    records_loaded: number;
    record_limit: number;
    capabilities: CapabilityResult[];
    operational_mode: string;
    automatic_dispatch: boolean;
    automatic_public_broadcast: boolean;
    validation_status?: string;
}

export const MATURITY_META: Record<Maturity, { label: string; tone: 'success' | 'warning' | 'neutral'; description: string }> = {
    IMPLEMENTED: {
        label: 'Implemented',
        tone: 'success',
        description: 'Working code, integrated into the platform, for the stated purpose.',
    },
    PARTIALLY_IMPLEMENTED: {
        label: 'Partially implemented',
        tone: 'warning',
        description: 'Part of the stated purpose works; what remains is listed on the card.',
    },
    PROPOSED: {
        label: 'Proposed',
        tone: 'neutral',
        description: 'Defined in the architecture; no working code yet.',
    },
};

export function maturityMeta(m: string | null | undefined) {
    return MATURITY_META[(m ?? '') as Maturity] ?? MATURITY_META.PROPOSED;
}

export function maturityCounts(caps: readonly CapabilityResult[]): Record<Maturity, number> {
    const out: Record<Maturity, number> = { IMPLEMENTED: 0, PARTIALLY_IMPLEMENTED: 0, PROPOSED: 0 };
    for (const c of caps) {
        const key = (c.maturity in MATURITY_META ? c.maturity : 'PROPOSED') as Maturity;
        out[key] += 1;
    }
    return out;
}

/**
 * "lat[11.8,12.0),lon[8.4,8.6)" → "11.8–12.0° N, 8.4–8.6° E". Cells are about
 * 20 km across; unknown formats are shown as they are.
 */
export function areaLabel(cell: string | null | undefined): string {
    const m = /^lat\[(-?[\d.]+),(-?[\d.]+)\),lon\[(-?[\d.]+),(-?[\d.]+)\)$/.exec(String(cell ?? '').trim());
    if (!m) return String(cell ?? '');
    const [lat0, lat1, lon0, lon1] = m.slice(1).map(Number);
    const span = (a: number, b: number, pos: string, neg: string) => {
        if (a >= 0) return `${a.toFixed(1)}–${b.toFixed(1)}° ${pos}`;
        if (b <= 0) return `${Math.abs(b).toFixed(1)}–${Math.abs(a).toFixed(1)}° ${neg}`;
        return `${Math.abs(a).toFixed(1)}° ${neg}–${b.toFixed(1)}° ${pos}`;
    };
    return `${span(lat0, lat1, 'N', 'S')}, ${span(lon0, lon1, 'E', 'W')}`;
}

export function statusLabel(status: string): string {
    if (status === 'READY') return 'Results';
    if (status === 'INSUFFICIENT_DATA') return 'Not enough data';
    return status.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase());
}

export interface Figure {
    label: string;
    value: string;
    tone?: 'critical' | 'urgent' | 'success' | 'muted';
}

const n = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
const fmt = (v: unknown): string => n(v).toLocaleString('en-GB');
const sum = (items: unknown, key: string): number =>
    Array.isArray(items) ? items.reduce((acc: number, it: any) => acc + n(it?.[key]), 0) : 0;
const len = (items: unknown): number => (Array.isArray(items) ? items.length : 0);

/** The headline numbers of one capability, read from its data. */
export function figuresFor(cap: Pick<CapabilityResult, 'code' | 'data'>): Figure[] {
    const d = cap.data ?? {};
    switch (cap.code) {
        case 'NIFE':
            return [
                { label: 'Clusters, 24 h', value: fmt(len(d.clusters)) },
                { label: 'Reports in clusters', value: fmt(sum(d.clusters, 'record_count')) },
                { label: 'Backed by sensors', value: fmt(sum(d.clusters, 'sensor_backed_alerts')) },
            ];
        case 'NEPR': {
            const rises = Array.isArray(d.spike_candidates) ? d.spike_candidates : [];
            const top = rises.reduce((m: number, r: any) => Math.max(m, n(r?.change_percent)), 0);
            return [
                { label: 'Areas rising', value: fmt(rises.length), tone: rises.length ? 'urgent' : undefined },
                { label: 'Largest rise', value: rises.length ? `+${Math.round(top)}%` : '—' },
            ];
        }
        case 'NSAE': {
            const partner = n(d.source_mix_90d?.PARTNER_EXCHANGE) + n(d.source_mix_90d?.EXCHANGE);
            return [
                { label: 'Last 24 h', value: fmt(d.records_last_24h) },
                { label: 'Last 7 days', value: fmt(d.records_last_7d) },
                { label: 'Critical, 7 days', value: fmt(d.priority_mix_7d?.CRITICAL), tone: n(d.priority_mix_7d?.CRITICAL) ? 'critical' : undefined },
                { label: 'From partners, 90 days', value: fmt(partner) },
            ];
        }
        case 'IACN':
            return [
                { label: 'Missions active', value: fmt(d.active_missions) },
                { label: 'Completed', value: fmt(d.missions_by_status?.COMPLETED) },
                { label: 'Partners linked', value: `${fmt(d.active_partner_connections)} of ${fmt(d.configured_trusted_partners)}` },
            ];
        case 'NEWRE':
            return [
                { label: 'Candidates', value: fmt(d.candidate_count), tone: n(d.candidate_count) ? 'urgent' : undefined },
                { label: 'Automatic broadcast', value: d.automatic_broadcast ? 'On' : 'Off', tone: 'muted' },
                { label: 'Automatic dispatch', value: d.automatic_dispatch ? 'On' : 'Off', tone: 'muted' },
            ];
        case 'TVE': {
            const observed = n(d.alerts_observed);
            const two = n(d.alerts_with_2plus_distinct_noncoerced_verifier_accounts);
            return [
                { label: 'Alerts looked at', value: fmt(observed) },
                { label: '2+ confirming accounts', value: observed ? `${fmt(two)} (${Math.round((two / observed) * 100)}%)` : fmt(two) },
                { label: '3+ old-style marks', value: fmt(d.alerts_with_3plus_legacy_verification_marks) },
            ];
        }
        case 'NCIX':
            return [
                { label: 'Infrastructure systems', value: fmt(d.infrastructure_systems_connected), tone: 'muted' },
                { label: 'Partners active', value: `${fmt(d.active_partners)} of ${fmt(d.configured_partners)}` },
                { label: 'Received, 24 h', value: fmt(d.received_last_24h) },
                { label: 'Failed to send', value: fmt(d.outbox_failed), tone: n(d.outbox_failed) ? 'critical' : undefined },
            ];
        case 'SDGA': {
            const reg = d.governance_register ?? {};
            const ev = d.evidence_integrity ?? {};
            const verified = reg.status === 'VERIFIED_AT_STARTUP';
            return [
                {
                    label: 'Governance register',
                    value: verified ? (reg.review_overdue ? 'Review overdue' : 'Verified') : 'Not checked',
                    tone: verified ? (reg.review_overdue ? 'critical' : 'success') : 'muted',
                },
                { label: 'Signed evidence', value: fmt(ev.signed_records) },
                { label: 'Unsigned (legacy)', value: fmt(ev.legacy_unsigned_records) },
                { label: 'Revoked keys', value: fmt(ev.revoked_signing_keys), tone: n(ev.revoked_signing_keys) ? 'urgent' : undefined },
            ];
        }
        default:
            return [];
    }
}
