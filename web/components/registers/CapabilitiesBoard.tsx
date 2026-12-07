'use client';

import React from 'react';
import { CircleDashed, FlaskConical, ShieldCheck, UserCheck } from 'lucide-react';
import { cn } from '@/lib/cn';
import { useIntelligenceCapabilities } from '@/lib/queries';
import {
    CapabilityResult,
    Figure,
    MATURITY_META,
    Maturity,
    areaLabel,
    figuresFor,
    maturityCounts,
    maturityMeta,
    statusLabel,
} from '@/lib/capabilities';
import { formatDateTime, formatNumber, humanize, timeAgo } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState, Notice } from '@/components/ui/feedback';

const FIGURE_TONE: Record<NonNullable<Figure['tone']>, string> = {
    critical: 'text-critical',
    urgent: 'text-urgent',
    success: 'text-success',
    muted: 'text-fg-muted',
};

/**
 * The eight intelligence capabilities: what each is for, how much of it
 * exists, and what it returns for the records this user may see.
 */
export function CapabilitiesBoard() {
    const q = useIntelligenceCapabilities();

    if (q.isError) {
        const unavailable = q.error.status === 503;
        return (
            <ErrorState
                title={unavailable ? 'A data source is unavailable' : 'Capabilities could not be loaded'}
                description={
                    unavailable
                        ? 'The API refuses to show a partial picture as complete. Try again shortly, or check System → Health.'
                        : q.error.message
                }
                action={<Button onClick={() => q.refetch()}>Retry</Button>}
            />
        );
    }
    if (q.isLoading || !q.data) {
        return (
            <div className="grid gap-3 p-4 lg:grid-cols-2">
                {Array.from({ length: 8 }, (_, i) => (
                    <div key={i} className="skeleton h-56" />
                ))}
            </div>
        );
    }

    const data = q.data;
    const caps = data.capabilities ?? [];
    if (caps.length === 0) return <EmptyState title="No capabilities returned" />;
    const counts = maturityCounts(caps);

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex-none space-y-3 border-b border-line p-4">
                <Notice tone="warning" icon={<FlaskConical className="h-4 w-4" />} title="Decision support, not yet validated">
                    None of these capabilities has been tested against independently labelled data. They return aggregate counts for
                    people to review; nothing here dispatches responders or sends public warnings.
                </Notice>
                <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
                    <span className="text-fg-muted">
                        Records at or below <span className="font-medium text-fg">{humanize(data.classification_ceiling)}</span> ·{' '}
                        {formatNumber(data.records_loaded)} reports from the last 90 days · updated{' '}
                        <span title={formatDateTime(data.generated_at, { seconds: true })}>{timeAgo(data.generated_at)}</span>
                    </span>
                    <div className="ml-auto flex flex-wrap items-center gap-2">
                        {(Object.keys(MATURITY_META) as Maturity[]).map((m) => (
                            <span key={m} title={MATURITY_META[m].description}>
                                <Badge tone={MATURITY_META[m].tone} dot>
                                    {MATURITY_META[m].label} {counts[m]}
                                </Badge>
                            </span>
                        ))}
                    </div>
                </div>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-4">
                <div className="grid gap-3 lg:grid-cols-2">
                    {caps.map((c) => (
                        <CapabilityCard key={c.code} cap={c} />
                    ))}
                </div>
            </div>
        </div>
    );
}

function CapabilityCard({ cap }: { cap: CapabilityResult }) {
    const maturity = maturityMeta(cap.maturity);
    const figures = figuresFor(cap);
    const ready = cap.status === 'READY';
    return (
        <article className="flex min-w-0 flex-col rounded-md border border-line bg-surface" aria-labelledby={`cap-${cap.code}`}>
            <header className="flex items-start gap-3 border-b border-line px-4 py-3">
                <span className="mt-0.5 flex-none rounded-sm border border-line-strong bg-raised px-1.5 py-0.5 font-mono text-xs font-semibold text-fg">
                    {cap.code}
                </span>
                <div className="min-w-0 flex-1">
                    <h2 id={`cap-${cap.code}`} className="text-sm font-semibold leading-snug text-fg">
                        {cap.name}
                    </h2>
                    <p className="mt-0.5 text-xs leading-relaxed text-fg-muted">{cap.purpose}</p>
                </div>
                <div className="flex flex-none flex-col items-end gap-1">
                    <Badge tone={maturity.tone} dot>
                        {maturity.label}
                    </Badge>
                    {cap.requires_human_review && (
                        <Badge tone="urgent">
                            <UserCheck className="h-3 w-3" aria-hidden /> Human review
                        </Badge>
                    )}
                </div>
            </header>

            <div className="flex-1 space-y-3 px-4 py-3">
                {ready ? (
                    <dl className="grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-4">
                        {figures.map((f) => (
                            <div key={f.label} className="min-w-0">
                                <dt className="truncate text-xs text-fg-subtle" title={f.label}>
                                    {f.label}
                                </dt>
                                <dd className={cn('mt-0.5 font-mono text-lg font-semibold tabular', f.tone ? FIGURE_TONE[f.tone] : 'text-fg')}>
                                    {f.value}
                                </dd>
                            </div>
                        ))}
                    </dl>
                ) : (
                    <div className="flex items-center gap-2 text-sm text-fg-muted">
                        <CircleDashed className="h-4 w-4 flex-none text-fg-subtle" aria-hidden />
                        {statusLabel(cap.status)}: below the minimum sample, so nothing is shown. This is not a sign of low risk.
                    </div>
                )}
                {ready && <Details cap={cap} />}
            </div>

            {(cap.remaining?.length ?? 0) > 0 && (
                <div className="border-t border-line px-4 py-3">
                    <div className="mb-1 text-xs font-medium text-warning">Still to build</div>
                    <ul className="space-y-1 text-xs leading-relaxed text-fg-muted">
                        {cap.remaining.map((r) => (
                            <li key={r} className="flex gap-2">
                                <span className="mt-1.5 h-1 w-1 flex-none rounded-full bg-warning" aria-hidden />
                                {r}
                            </li>
                        ))}
                    </ul>
                </div>
            )}

            {(cap.caveats?.length ?? 0) > 0 && (
                <details className="group border-t border-line px-4 py-2.5 text-xs">
                    <summary className="cursor-pointer select-none text-fg-subtle hover:text-fg-muted">
                        Limits of this result ({cap.caveats.length})
                    </summary>
                    <ul className="mt-2 space-y-1 leading-relaxed text-fg-muted">
                        {cap.caveats.map((c) => (
                            <li key={c}>{c}</li>
                        ))}
                    </ul>
                </details>
            )}
        </article>
    );
}

function Rows({ items }: { items: { key: string; left: React.ReactNode; right: React.ReactNode }[] }) {
    if (items.length === 0) return null;
    return (
        <ul className="divide-y divide-line rounded border border-line text-xs">
            {items.map((it) => (
                <li key={it.key} className="flex items-center justify-between gap-3 px-2.5 py-1.5">
                    <span className="min-w-0 truncate text-fg-muted">{it.left}</span>
                    <span className="flex-none font-mono tabular text-fg">{it.right}</span>
                </li>
            ))}
        </ul>
    );
}

function Bars({ cells }: { cells: { area_cell: string; reports: number }[] }) {
    const max = Math.max(1, ...cells.map((c) => c.reports));
    return (
        <ul className="space-y-1 text-xs">
            {cells.map((c) => (
                <li key={c.area_cell} className="flex items-center gap-2">
                    <span className="w-[170px] flex-none truncate text-fg-muted">{areaLabel(c.area_cell)}</span>
                    <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-raised">
                        <span className="block h-full rounded-full bg-accent" style={{ width: `${(c.reports / max) * 100}%` }} />
                    </span>
                    <span className="w-8 flex-none text-right font-mono tabular text-fg">{c.reports}</span>
                </li>
            ))}
        </ul>
    );
}

/** The few rows behind the headline numbers. Coarse areas only. */
function Details({ cap }: { cap: CapabilityResult }) {
    const d = cap.data ?? {};
    switch (cap.code) {
        case 'NIFE':
            return (
                <Rows
                    items={(d.clusters ?? []).slice(0, 4).map((c: any) => ({
                        key: `${c.area_cell}-${c.incident_type}`,
                        left: `${humanize(c.incident_type)} · ${areaLabel(c.area_cell)}`,
                        right: `${c.record_count} reports`,
                    }))}
                />
            );
        case 'NEPR':
        case 'NEWRE': {
            const list = cap.code === 'NEPR' ? d.spike_candidates : d.candidates;
            return (
                <Rows
                    items={(list ?? []).slice(0, 4).map((s: any) => ({
                        key: s.area_cell,
                        left: areaLabel(s.area_cell),
                        right: `${s.current_7d} vs ${formatNumber(s.baseline_per_7d, 1)} a week · +${Math.round(s.change_percent)}%`,
                    }))}
                />
            );
        }
        case 'NSAE':
            return Array.isArray(d.area_cells) && d.area_cells.length > 0 ? (
                <div>
                    <div className="mb-1.5 text-xs text-fg-subtle">Busiest areas, 30 days (about 20 km cells)</div>
                    <Bars cells={d.area_cells.slice(0, 5)} />
                </div>
            ) : null;
        case 'IACN':
            return (
                <Rows
                    items={Object.entries(d.missions_by_status ?? {}).map(([k, v]) => ({ key: k, left: humanize(k), right: String(v) }))}
                />
            );
        case 'NCIX':
            return (
                <div className="flex items-start gap-2 rounded border border-dashed border-line-strong px-2.5 py-2 text-xs text-fg-muted">
                    <CircleDashed className="mt-0.5 h-3.5 w-3.5 flex-none" aria-hidden />
                    No power, water, telecoms or transport system is connected yet. The figures above are the partner-exchange part only.
                </div>
            );
        case 'SDGA': {
            const reg = d.governance_register ?? {};
            const ev = d.evidence_integrity ?? {};
            const rows = [
                reg.status === 'VERIFIED_AT_STARTUP'
                    ? {
                          key: 'reg',
                          left: `Register ${reg.register_id} · ${formatNumber(reg.approved_sources)} approved sources`,
                          right: `review ${formatDateTime(reg.review_due_at).split(',')[0]}`,
                      }
                    : { key: 'reg', left: 'Governance register', right: 'checked only in production' },
                {
                    key: 'signed',
                    left: 'Evidence records signed',
                    right: `${Math.round((ev.signed_share ?? 0) * 100)}%`,
                },
                {
                    key: 'keys',
                    left: 'Signing keys: active · retired · revoked',
                    right: `${formatNumber(ev.active_signing_keys)} · ${formatNumber(ev.retired_signing_keys)} · ${formatNumber(ev.revoked_signing_keys)}`,
                },
                { key: 'access', left: 'Access compliance checks', right: 'not built yet' },
            ];
            return (
                <div className="space-y-2">
                    <Rows items={rows} />
                    {ev.chain_starts_from_legacy_anchor && (
                        <div className="flex items-start gap-2 text-xs text-fg-muted">
                            <ShieldCheck className="mt-0.5 h-3.5 w-3.5 flex-none text-fg-subtle" aria-hidden />
                            The signed chain starts from older, unsigned records; those can&apos;t be proven unaltered.
                        </div>
                    )}
                </div>
            );
        }
        default:
            return null;
    }
}
