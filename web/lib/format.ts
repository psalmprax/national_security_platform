/**
 * Display helpers shared by every screen: priority, classification and status
 * vocabularies, plus time and number formatting.
 */

const norm = (s: string | null | undefined) => (s || '').trim().toUpperCase().replace(/[\s-]+/g, '_');

// ---------- Priority ----------

export type PriorityKey = 'CRITICAL' | 'URGENT' | 'ROUTINE' | 'UNKNOWN';

export const PRIORITY_ORDER: Record<PriorityKey, number> = { CRITICAL: 0, URGENT: 1, ROUTINE: 2, UNKNOWN: 3 };

/** Maps backend priority classes (and legacy HIGH/MEDIUM/LOW) onto three tiers. */
export function priorityKey(p: string | null | undefined): PriorityKey {
    switch (norm(p)) {
        case 'CRITICAL':
        case 'IMMEDIATE':
            return 'CRITICAL';
        case 'URGENT':
        case 'HIGH':
            return 'URGENT';
        case 'ROUTINE':
        case 'MEDIUM':
        case 'LOW':
            return 'ROUTINE';
        default:
            return 'UNKNOWN';
    }
}

export const PRIORITY_META: Record<PriorityKey, { label: string; text: string; bg: string; dot: string; hex: string }> = {
    CRITICAL: { label: 'Critical', text: 'text-critical', bg: 'bg-critical/12', dot: 'bg-critical', hex: 'rgb(var(--critical))' },
    URGENT: { label: 'Urgent', text: 'text-urgent', bg: 'bg-urgent/12', dot: 'bg-urgent', hex: 'rgb(var(--urgent))' },
    ROUTINE: { label: 'Routine', text: 'text-routine', bg: 'bg-routine/12', dot: 'bg-routine', hex: 'rgb(var(--routine))' },
    UNKNOWN: { label: 'Unrated', text: 'text-fg-subtle', bg: 'bg-fg-subtle/10', dot: 'bg-fg-subtle', hex: 'rgb(var(--fg-subtle))' },
};

// ---------- Classification ----------

export type ClassificationKey = 'UNCLASSIFIED' | 'RESTRICTED' | 'CONFIDENTIAL' | 'SECRET' | 'TOP_SECRET';

export const CLASSIFICATION_LEVELS: ClassificationKey[] = ['UNCLASSIFIED', 'RESTRICTED', 'CONFIDENTIAL', 'SECRET', 'TOP_SECRET'];

export function classificationKey(c: string | null | undefined): ClassificationKey {
    const k = norm(c) as ClassificationKey;
    return CLASSIFICATION_LEVELS.includes(k) ? k : 'UNCLASSIFIED';
}

export const CLASSIFICATION_META: Record<ClassificationKey, { label: string; short: string; text: string; bg: string; solid: string }> = {
    UNCLASSIFIED: { label: 'Unclassified', short: 'U', text: 'text-cls-unclassified', bg: 'bg-cls-unclassified/12', solid: 'bg-cls-unclassified' },
    RESTRICTED: { label: 'Restricted', short: 'R', text: 'text-cls-restricted', bg: 'bg-cls-restricted/12', solid: 'bg-cls-restricted' },
    CONFIDENTIAL: { label: 'Confidential', short: 'C', text: 'text-cls-confidential', bg: 'bg-cls-confidential/12', solid: 'bg-cls-confidential' },
    SECRET: { label: 'Secret', short: 'S', text: 'text-cls-secret', bg: 'bg-cls-secret/12', solid: 'bg-cls-secret' },
    TOP_SECRET: { label: 'Top secret', short: 'TS', text: 'text-cls-topsecret', bg: 'bg-cls-topsecret/12', solid: 'bg-cls-topsecret' },
};

// ---------- Mission / alert status ----------

export type Tone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger' | 'info' | 'critical' | 'urgent' | 'routine';

export const MISSION_FLOW = ['ASSIGNED', 'EN_ROUTE', 'ON_SITE', 'COMPLETED'] as const;

export function statusTone(status: string | null | undefined): Tone {
    switch (norm(status)) {
        case 'PENDING':
        case 'ASSIGNED':
        case 'NEW':
            return 'warning';
        case 'VERIFIED':
        case 'ACTIVE':
        case 'AVAILABLE':
        case 'OPERATIONAL':
        case 'COMPLETED':
        case 'RESOLVED':
        case 'PASSED':
        case 'PASS':
        case 'FOUND':
            return 'success';
        case 'EN_ROUTE':
        case 'DISPATCHED':
        case 'DEPLOYED':
        case 'IN_PROGRESS':
            return 'info';
        case 'ON_SITE':
        case 'ENGAGED':
            return 'accent';
        case 'ABORTED':
        case 'REJECTED':
        case 'FAILED':
        case 'OFFLINE':
        case 'SUSPENDED':
        case 'MISSING':
            return 'danger';
        case 'DEGRADED':
        case 'MAINTENANCE':
            return 'warning';
        default:
            return 'neutral';
    }
}

export function humanize(s: string | null | undefined): string {
    if (!s) return '—';
    const t = s.replace(/_/g, ' ').trim().toLowerCase();
    return t.charAt(0).toUpperCase() + t.slice(1);
}

// ---------- Time ----------

export function toDate(v: string | number | Date | null | undefined): Date | null {
    if (v === null || v === undefined || v === '') return null;
    const d = v instanceof Date ? v : new Date(v);
    return isNaN(d.getTime()) ? null : d;
}

export function timeAgo(v: string | number | Date | null | undefined, now: number = Date.now()): string {
    const d = toDate(v);
    if (!d) return '—';
    const s = Math.round((now - d.getTime()) / 1000);
    if (s < 0) return 'just now';
    if (s < 45) return `${s}s ago`;
    const m = Math.round(s / 60);
    if (m < 60) return `${m}m ago`;
    const h = Math.round(m / 60);
    if (h < 48) return `${h}h ago`;
    const days = Math.round(h / 24);
    if (days < 60) return `${days}d ago`;
    return formatDate(d);
}

// Times are shown in the deployment's time zone (set from GET
// /api/v1/deployment); until it is known, or if it is not set, in the
// viewer's own.
let displayTimeZone: string | undefined;

export function setDisplayTimeZone(tz: string | undefined) {
    if (tz) {
        try {
            new Intl.DateTimeFormat('en-GB', { timeZone: tz });
        } catch {
            tz = undefined; // not a zone this browser knows
        }
    }
    displayTimeZone = tz || undefined;
}

export function getDisplayTimeZone(): string | undefined {
    return displayTimeZone;
}

/** Short name of a time zone at a moment, e.g. "GMT+1" or "EAT". */
export function zoneLabel(timeZone: string | undefined, at: Date = new Date()): string {
    try {
        const part = new Intl.DateTimeFormat('en-GB', { timeZone, timeZoneName: 'short' }).formatToParts(at).find((p) => p.type === 'timeZoneName');
        return part?.value || 'Local';
    } catch {
        return 'Local';
    }
}

export function formatDateTime(v: string | number | Date | null | undefined, opts: { seconds?: boolean } = {}): string {
    const d = toDate(v);
    if (!d) return '—';
    return d.toLocaleString('en-GB', {
        timeZone: displayTimeZone,
        day: '2-digit',
        month: 'short',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        second: opts.seconds ? '2-digit' : undefined,
        hour12: false,
    });
}

export function formatDate(v: string | number | Date | null | undefined): string {
    const d = toDate(v);
    if (!d) return '—';
    return d.toLocaleDateString('en-GB', { timeZone: displayTimeZone, day: '2-digit', month: 'short', year: 'numeric' });
}

export function formatClock(d: Date, timeZone: string | undefined = displayTimeZone): string {
    return d.toLocaleTimeString('en-GB', { timeZone, hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

// ---------- Numbers & geo ----------

export function formatNumber(n: number | null | undefined, digits = 0): string {
    if (n === null || n === undefined || isNaN(n)) return '—';
    return n.toLocaleString('en-GB', { maximumFractionDigits: digits, minimumFractionDigits: digits });
}

export function formatPercent(n: number | null | undefined, digits = 0): string {
    if (n === null || n === undefined || isNaN(n)) return '—';
    return `${formatNumber(n, digits)}%`;
}

export function formatCoord(lat: number | null | undefined, lng: number | null | undefined): string {
    if (lat === null || lat === undefined || lng === null || lng === undefined) return '—';
    const ns = lat >= 0 ? 'N' : 'S';
    const ew = lng >= 0 ? 'E' : 'W';
    return `${Math.abs(lat).toFixed(4)}°${ns} ${Math.abs(lng).toFixed(4)}°${ew}`;
}

export function formatDistance(m: number | null | undefined): string {
    if (m === null || m === undefined || isNaN(m)) return '—';
    return m < 1000 ? `${Math.round(m)} m` : `${(m / 1000).toFixed(m < 10000 ? 1 : 0)} km`;
}

export function shortId(id: string | null | undefined): string {
    if (!id) return '—';
    return id.replace(/-/g, '').slice(0, 8).toUpperCase();
}

/** Bits per second → "12.4 Mbps". */
export function formatBitRate(bps: number | null | undefined): string {
    if (bps === null || bps === undefined || isNaN(bps)) return '—';
    const units = ['bps', 'kbps', 'Mbps', 'Gbps'];
    let v = bps;
    let i = 0;
    while (v >= 1000 && i < units.length - 1) {
        v /= 1000;
        i += 1;
    }
    return `${v.toFixed(v < 10 && i > 0 ? 1 : 0)} ${units[i]}`;
}

/** Bytes → "3.2 GB". */
export function formatBytes(bytes: number | null | undefined): string {
    if (bytes === null || bytes === undefined || isNaN(bytes)) return '—';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let v = bytes;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) {
        v /= 1024;
        i += 1;
    }
    return `${v.toFixed(v < 10 && i > 0 ? 1 : 0)} ${units[i]}`;
}

/** Milliseconds → "42 ms" / "1.3 s". */
export function formatMs(ms: number | null | undefined): string {
    if (ms === null || ms === undefined || isNaN(ms)) return '—';
    if (ms < 1) return `${ms.toFixed(2)} ms`;
    if (ms < 1000) return `${Math.round(ms)} ms`;
    return `${(ms / 1000).toFixed(1)} s`;
}

/** Seconds → "45 s" / "3 min" / "2.5 h". */
export function formatDuration(sec: number | null | undefined): string {
    if (sec === null || sec === undefined || isNaN(sec)) return '—';
    if (sec < 60) return `${Math.round(sec)} s`;
    if (sec < 3600) return `${Math.round(sec / 60)} min`;
    return `${(sec / 3600).toFixed(1)} h`;
}
