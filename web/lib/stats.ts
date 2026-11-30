import { Alert } from './api';
import { PriorityKey, humanize, priorityKey, toDate } from './format';
import { nearestCapital } from './geo';

const HOUR = 3_600_000;

export interface AlertStats {
    total: number;
    last24h: Alert[];
    byPriority24h: Record<PriorityKey, number>;
    critical24h: number;
    openCritical: number;
    verifiedPct: number | null;
    statesAffected24h: number;
    hourly: { label: string; start: number; CRITICAL: number; URGENT: number; ROUTINE: number; UNKNOWN: number }[];
    byType: { label: string; value: number }[];
    byState: { label: string; value: number }[];
    byLga: { label: string; value: number; sub?: string }[];
    lastReportAt: number | null;
}

const CLOSED = new Set(['RESOLVED', 'CLOSED', 'COMPLETED', 'DISMISSED']);

/** An alert is open until it is resolved, closed or dismissed (verified alerts stay open). */
export function isOpen(a: Pick<Alert, 'status'>): boolean {
    return !CLOSED.has(String(a.status || '').toUpperCase());
}

export function stateOf(a: Alert): string {
    if (a.state_name && a.state_name !== 'Unknown') return a.state_name;
    if (a.latitude || a.longitude) return nearestCapital(a.longitude, a.latitude)?.state ?? 'Unknown';
    return 'Unknown';
}

/** Every number on the strategic overview is derived here, from the alerts the API returned. */
export function computeAlertStats(alerts: Alert[], now: number = Date.now()): AlertStats {
    const since = now - 24 * HOUR;
    const last24h = alerts.filter((a) => (toDate(a.created_at)?.getTime() ?? 0) >= since);

    const byPriority24h: Record<PriorityKey, number> = { CRITICAL: 0, URGENT: 0, ROUTINE: 0, UNKNOWN: 0 };
    last24h.forEach((a) => (byPriority24h[priorityKey(a.priority_class)] += 1));

    const hourStart = Math.floor(now / HOUR) * HOUR;
    const hourly = Array.from({ length: 24 }, (_, i) => {
        const start = hourStart - (23 - i) * HOUR;
        const d = new Date(start);
        const label = d.toLocaleTimeString('en-GB', { timeZone: 'Africa/Lagos', hour: '2-digit', hour12: false });
        return { label, start, CRITICAL: 0, URGENT: 0, ROUTINE: 0, UNKNOWN: 0 };
    });
    last24h.forEach((a) => {
        const t = toDate(a.created_at)?.getTime() ?? 0;
        const idx = Math.floor((t - (hourStart - 23 * HOUR)) / HOUR);
        if (idx >= 0 && idx < 24) hourly[idx][priorityKey(a.priority_class)] += 1;
    });

    const count = (keyFn: (a: Alert) => string, list: Alert[]) => {
        const m = new Map<string, number>();
        list.forEach((a) => {
            const k = keyFn(a);
            m.set(k, (m.get(k) || 0) + 1);
        });
        return [...m.entries()].map(([label, value]) => ({ label, value }));
    };

    const verified = alerts.filter((a) => (a.verification_count || 0) > 0).length;
    const states24h = new Set(last24h.map(stateOf).filter((s) => s !== 'Unknown'));

    const lgaMap = new Map<string, { value: number; state: string }>();
    alerts.forEach((a) => {
        if (!a.lga_name || a.lga_name === 'Unknown') return;
        const key = `${a.lga_name}|${stateOf(a)}`;
        const cur = lgaMap.get(key) || { value: 0, state: stateOf(a) };
        cur.value += 1;
        lgaMap.set(key, cur);
    });

    const lastReportAt = alerts.reduce<number | null>((m, a) => {
        const t = toDate(a.created_at)?.getTime();
        return t && (!m || t > m) ? t : m;
    }, null);

    return {
        total: alerts.length,
        last24h,
        byPriority24h,
        critical24h: byPriority24h.CRITICAL,
        openCritical: alerts.filter((a) => priorityKey(a.priority_class) === 'CRITICAL' && isOpen(a)).length,
        verifiedPct: alerts.length ? (verified / alerts.length) * 100 : null,
        statesAffected24h: states24h.size,
        hourly,
        byType: count((a) => humanize(a.alert_type), alerts),
        byState: count(stateOf, alerts).filter((s) => s.label !== 'Unknown'),
        byLga: [...lgaMap.entries()].map(([k, v]) => ({ label: k.split('|')[0], value: v.value, sub: v.state })),
        lastReportAt,
    };
}
