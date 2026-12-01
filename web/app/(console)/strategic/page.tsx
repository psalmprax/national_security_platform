'use client';

import React, { Suspense, useMemo } from 'react';
import { Activity, Info, Printer, Siren, Truck } from 'lucide-react';
import { useAlerts, useMissions } from '@/lib/queries';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { cn } from '@/lib/cn';
import { computeAlertStats } from '@/lib/stats';
import { PRIORITY_ORDER, formatNumber, formatPercent, priorityKey, timeAgo } from '@/lib/format';
import { useTabParam } from '@/lib/useTabParam';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader, Panel } from '@/components/ui/panel';
import { Stat } from '@/components/ui/stat';
import { Tabs } from '@/components/ui/tabs';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { BreakdownList, ColumnChart, SplitBar } from '@/components/charts/Charts';
import { NationalMap } from '@/components/maps/NationalMap';
import { AlertList } from '@/components/incidents/AlertList';
import { AlertDrawer, useSelectedAlert } from '@/components/incidents/AlertDrawer';
import { SafetyIndex } from '@/components/registers/SafetyIndex';
import { TipsBoard } from '@/components/registers/TipsBoard';
import { MissingPersonsRegister } from '@/components/registers/MissingPersons';
import { GENERIC_LABELS, useDeployment } from '@/lib/deployment';

const TABS = ['overview', 'safety', 'tips', 'missing'] as const;
type Tab = (typeof TABS)[number];

function StrategicView() {
    const [tab, setTab] = useTabParam<Tab>(TABS, 'overview');
    const alerts = useAlerts();
    const { selectedId, select } = useSelectedAlert();
    const country = useDeployment().data?.country.name;

    return (
        <Workspace
            fill={tab !== 'overview'}
            header={
                <PageHeader
                    eyebrow="Strategic"
                    title="National situation"
                    description={`Incident picture across ${country ?? 'the country'}, derived from verified and unverified reports.`}
                    actions={
                        tab === 'overview' && (
                            <Button variant="outline" icon={<Printer className="h-4 w-4" />} onClick={() => window.print()}>
                                Print brief
                            </Button>
                        )
                    }
                />
            }
            tabs={
                <Tabs<Tab>
                    value={tab}
                    onChange={setTab}
                    items={[
                        { id: 'overview', label: 'Overview' },
                        { id: 'safety', label: 'Safety index' },
                        { id: 'tips', label: 'Public tips' },
                        { id: 'missing', label: 'Missing persons' },
                    ]}
                />
            }
        >
            {tab === 'overview' && <Overview onSelect={select} selectedId={selectedId} />}
            {tab === 'safety' && <SafetyIndex />}
            {tab === 'tips' && <TipsBoard />}
            {tab === 'missing' && <MissingPersonsRegister />}
            <AlertDrawer alerts={alerts.data ?? []} selectedId={selectedId} onClose={() => select(null)} />
        </Workspace>
    );
}

function Overview({ onSelect, selectedId }: { onSelect: (id: string) => void; selectedId: string | null }) {
    const alerts = useAlerts();
    const { permissions } = useAuth();
    const canSeeMissions = can(permissions, 'viewMissions');
    const missions = useMissions({ enabled: canSeeMissions });
    const data = useMemo(() => alerts.data ?? [], [alerts.data]);
    const s = useMemo(() => computeAlertStats(data), [data]);
    const deployment = useDeployment().data;
    const labels = deployment?.labels ?? GENERIC_LABELS;
    const l1 = labels.level1_plural.toLowerCase();
    const l2 = labels.level2_plural.toLowerCase();

    const queue = useMemo(
        () =>
            data
                .filter((a) => ['CRITICAL', 'URGENT'].includes(priorityKey(a.priority_class)))
                .sort((a, b) => PRIORITY_ORDER[priorityKey(a.priority_class)] - PRIORITY_ORDER[priorityKey(b.priority_class)] || +new Date(b.created_at) - +new Date(a.created_at))
                .slice(0, 8),
        [data]
    );

    const points = useMemo(
        () => data.map((a) => ({ id: a.id, lat: a.latitude, lon: a.longitude, priority: a.priority_class, label: `${a.type} · ${a.lga_name || a.state_name || ''}` })),
        [data]
    );

    if (alerts.isError) return <ErrorState description={alerts.error.message} action={<Button onClick={() => alerts.refetch()}>Retry</Button>} />;

    const loading = alerts.isLoading;
    const windowCapped = data.length >= 50;

    return (
        <div className="space-y-4 px-6 py-5">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-fg-subtle">
                <span className="flex items-center gap-1.5">
                    <Activity className="h-3.5 w-3.5" />
                    {s.lastReportAt ? <>Latest report {timeAgo(s.lastReportAt)}</> : 'No reports yet'}
                </span>
                {windowCapped && (
                    <span className="flex items-center gap-1.5">
                        <Info className="h-3.5 w-3.5" />
                        Figures cover the {data.length} most recent reports returned by the API.
                    </span>
                )}
            </div>

            <div className={cn('grid grid-cols-2 gap-3 lg:grid-cols-3', canSeeMissions ? '2xl:grid-cols-6' : '2xl:grid-cols-5')}>
                <Stat label="Reports · 24 h" value={formatNumber(s.last24h.length)} loading={loading} sub={`${formatNumber(s.total)} in view`}>
                    <SplitBar
                        className="mt-2.5"
                        segments={[
                            { name: 'Critical', value: s.byPriority24h.CRITICAL, className: 'bg-critical' },
                            { name: 'Urgent', value: s.byPriority24h.URGENT, className: 'bg-urgent' },
                            { name: 'Routine', value: s.byPriority24h.ROUTINE + s.byPriority24h.UNKNOWN, className: 'bg-routine' },
                        ]}
                    />
                </Stat>
                <Stat label="Critical · 24 h" value={formatNumber(s.critical24h)} tone={s.critical24h > 0 ? 'critical' : 'default'} loading={loading} sub="Highest priority class" />
                <Stat label="Open critical" value={formatNumber(s.openCritical)} tone={s.openCritical > 0 ? 'critical' : 'default'} loading={loading} sub="Not yet resolved" icon={<Siren className="h-4 w-4" />} />
                <Stat label="Corroborated" value={formatPercent(s.verifiedPct)} loading={loading} sub="Reports with ≥1 verification" />
                <Stat
                    label={`${labels.level1_plural} affected · 24 h`}
                    value={`${s.statesAffected24h}`}
                    loading={loading}
                    sub={deployment?.areas.level1 ? `of ${deployment.areas.level1} ${l1}` : undefined}
                />
                {canSeeMissions && (
                    <Stat
                        label="Active missions"
                        value={missions.isError ? '—' : formatNumber(missions.data?.length ?? 0)}
                        loading={missions.isLoading}
                        sub={missions.isError ? 'Mission service unavailable' : 'Assets deployed'}
                        icon={<Truck className="h-4 w-4" />}
                    />
                )}
            </div>

            <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_380px]">
                <Panel
                    title="National picture"
                    description="Reported incidents at their recorded coordinates"
                    padded={false}
                    bodyClassName="frame-corners bg-grid flex items-center justify-center p-6"
                >
                    {loading ? <div className="skeleton h-[440px] w-full max-w-[560px]" /> : <NationalMap points={points} selectedId={selectedId} onSelect={onSelect} className="h-[440px] w-full" />}
                </Panel>

                <Panel title="Priority queue" description="Critical and urgent, newest first" padded={false} bodyClassName="overflow-y-auto">
                    {loading ? (
                        <div className="space-y-2 p-4">
                            {[0, 1, 2, 3].map((i) => (
                                <div key={i} className="skeleton h-12" />
                            ))}
                        </div>
                    ) : queue.length === 0 ? (
                        <EmptyState title="Nothing urgent" description="No critical or urgent reports in view." />
                    ) : (
                        <AlertList alerts={queue} selectedId={selectedId} onSelect={onSelect} />
                    )}
                </Panel>
            </div>

            <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_380px]">
                <Panel
                    title="Reports per hour"
                    description="Last 24 hours, West Africa Time"
                    actions={
                        <div className="flex items-center gap-3 text-xs text-fg-muted">
                            <Legend className="bg-critical" label="Critical" />
                            <Legend className="bg-urgent" label="Urgent" />
                            <Legend className="bg-routine" label="Routine" />
                        </div>
                    }
                >
                    <ColumnChart
                        height={250}
                        bars={s.hourly.map((h) => ({
                            label: h.label,
                            title: `${h.label}:00 — ${h.CRITICAL + h.URGENT + h.ROUTINE + h.UNKNOWN} reports`,
                            segments: [
                                { name: 'Routine', value: h.ROUTINE + h.UNKNOWN, className: 'bg-routine/75' },
                                { name: 'Urgent', value: h.URGENT, className: 'bg-urgent/85' },
                                { name: 'Critical', value: h.CRITICAL, className: 'bg-critical/90' },
                            ],
                        }))}
                    />
                </Panel>
                <Panel title="Incident types" description="All reports in view">
                    <BreakdownList items={s.byType} barClassName="bg-fg-muted/60" />
                </Panel>
            </div>

            <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                <Panel title={`Most affected ${l1}`} description={`Reports in view, by ${labels.level1.toLowerCase()}`}>
                    <BreakdownList items={s.byState} barClassName="bg-accent/70" empty={`No ${labels.level1.toLowerCase()}-level data yet`} />
                </Panel>
                <Panel title={`Most affected ${l2}`} description={`Reports in view, by ${labels.level2.toLowerCase()}`}>
                    <BreakdownList items={s.byLga} barClassName="bg-accent/70" empty={`No ${labels.level2.toLowerCase()}-level data yet`} />
                </Panel>
            </div>
        </div>
    );
}

function Legend({ className, label }: { className: string; label: string }) {
    return (
        <span className="flex items-center gap-1.5">
            <span className={`h-2 w-2 rounded-sm ${className}`} />
            {label}
        </span>
    );
}

export default function StrategicPage() {
    return (
        <Suspense>
            <StrategicView />
        </Suspense>
    );
}
