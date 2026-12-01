'use client';

import React, { Suspense, useMemo, useState } from 'react';
import {
    BrainCircuit,
    ChevronDown,
    ChevronRight,
    Database,
    HardDrive,
    Lock,
    MessagesSquare,
    RefreshCw,
    Satellite,
    Server,
    ShieldCheck,
    ShieldX,
    Smartphone,
    Zap,
} from 'lucide-react';
import Link from 'next/link';
import { SecurityScan } from '@/lib/api';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { healthCounts, rejectedTotal } from '@/lib/sensors';
import { cn } from '@/lib/cn';
import {
    NetworkNode,
    TierSnapshot,
    useNetworkStatus,
    usePipelineStatus,
    useSecurityScans,
    useSensors,
    useSystemStatus,
    useUplink,
} from '@/lib/queries';
import {
    formatBitRate,
    formatBytes,
    formatDateTime,
    formatDuration,
    formatMs,
    formatNumber,
    formatPercent,
    getDisplayTimeZone,
    humanize,
    statusTone,
    timeAgo,
} from '@/lib/format';
import { useTabParam } from '@/lib/useTabParam';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader, Panel, Field } from '@/components/ui/panel';
import { Badge, StatusBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Stat } from '@/components/ui/stat';
import { Tabs } from '@/components/ui/tabs';
import { EmptyState, ErrorState, LiveDot, Notice } from '@/components/ui/feedback';
import { BreakdownList, LineChart, SplitBar } from '@/components/charts/Charts';

const TABS = ['network', 'uplink', 'pipeline', 'scans'] as const;
type Tab = (typeof TABS)[number];

const NODE_ICON: Record<string, React.ElementType> = {
    database: Database,
    cache: Zap,
    messaging: MessagesSquare,
    storage: HardDrive,
    service: Server,
};

function nodeTone(status: string) {
    return status === 'ONLINE' ? 'success' : status === 'DEGRADED' ? 'warning' : status === 'DISABLED' ? 'neutral' : 'danger';
}

function SystemView() {
    const [tab, setTab] = useTabParam<Tab>(TABS, 'network');
    const network = useNetworkStatus();
    const uplink = useUplink();
    const pipeline = usePipelineStatus();
    const scans = useSecurityScans();
    const status = useSystemStatus();

    const latestScans = useMemo(() => {
        const m = new Map<string, SecurityScan>();
        [...(scans.data ?? [])].sort((a, b) => +new Date(b.scan_time) - +new Date(a.scan_time)).forEach((s) => !m.has(s.target_service) && m.set(s.target_service, s));
        return [...m.values()];
    }, [scans.data]);
    const failing = latestScans.filter((s) => statusTone(s.status) === 'danger').length;

    const refreshing = network.isFetching || uplink.isFetching || pipeline.isFetching || scans.isFetching;

    return (
        <Workspace
            header={
                <PageHeader
                    eyebrow="Administration"
                    title="System"
                    description="Every figure on this page is measured live by the platform — nothing is simulated."
                    actions={
                        <Button
                            variant="outline"
                            icon={<RefreshCw className={cn('h-4 w-4', refreshing && 'animate-spin')} />}
                            onClick={() => {
                                network.refetch();
                                uplink.refetch();
                                pipeline.refetch();
                                scans.refetch();
                                status.refetch();
                            }}
                        >
                            Refresh
                        </Button>
                    }
                />
            }
            tabs={
                <Tabs<Tab>
                    value={tab}
                    onChange={setTab}
                    items={[
                        { id: 'network', label: 'Network' },
                        { id: 'uplink', label: 'Uplink' },
                        { id: 'pipeline', label: 'Analysis pipeline' },
                        { id: 'scans', label: 'Security scans', count: scans.data?.length },
                    ]}
                />
            }
        >
            <div className="space-y-4 px-6 py-5">
                <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
                    <Stat
                        label="Services reachable"
                        value={network.data ? `${network.data.online_nodes}/${network.data.total_nodes}` : '—'}
                        tone={network.data && network.data.online_nodes < network.data.total_nodes ? 'urgent' : 'success'}
                        loading={network.isLoading}
                        icon={<Server className="h-4 w-4" />}
                    />
                    <Stat
                        label="Field devices online"
                        value={network.data?.field ? formatNumber(network.data.field.online) : '—'}
                        sub={network.data?.field ? `of ${formatNumber(network.data.field.total)} that have checked in` : 'No check-ins yet'}
                        loading={network.isLoading}
                        icon={<Smartphone className="h-4 w-4" />}
                    />
                    <Stat
                        label="Uplink"
                        value={uplink.data ? humanize(uplink.data.status) : '—'}
                        tone={uplink.data?.status === 'UP' ? 'success' : uplink.data?.status === 'DOWN' ? 'critical' : uplink.data?.status === 'DEGRADED' ? 'urgent' : 'default'}
                        sub={uplink.data?.current?.rtt_ms != null ? `${formatMs(uplink.data.current.rtt_ms)} round trip` : 'Measuring…'}
                        loading={uplink.isLoading}
                        icon={<Satellite className="h-4 w-4" />}
                    />
                    <Stat
                        label="Awaiting analysis · 24 h"
                        value={pipeline.data?.backlog ? formatNumber(pipeline.data.backlog.awaiting) : '—'}
                        tone={(pipeline.data?.backlog?.awaiting ?? 0) > 0 ? 'urgent' : 'default'}
                        sub={pipeline.data?.backlog ? `${formatNumber(pipeline.data.backlog.analysed)} analysed` : undefined}
                        loading={pipeline.isLoading}
                        icon={<BrainCircuit className="h-4 w-4" />}
                    />
                    <Stat
                        label="Failing latest scan"
                        value={scans.data ? `${failing}/${latestScans.length}` : '—'}
                        tone={failing > 0 ? 'critical' : 'success'}
                        loading={scans.isLoading}
                        icon={<ShieldCheck className="h-4 w-4" />}
                    />
                </div>

                {tab === 'network' && <NetworkTab q={network} alertsToday={status.data?.active_alerts} />}
                {tab === 'uplink' && <UplinkTab q={uplink} />}
                {tab === 'pipeline' && <PipelineTab q={pipeline} />}
                {tab === 'scans' && <ScansTab q={scans} />}
            </div>
        </Workspace>
    );
}

// ---------------- Network ----------------

function NetworkTab({ q, alertsToday }: { q: ReturnType<typeof useNetworkStatus>; alertsToday?: number }) {
    if (q.isError) return <ErrorState description={q.error.message} />;
    const f = q.data?.field;
    return (
        <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)]">
            <Panel
                title="Platform services"
                description={q.data ? `Probed by the core API ${timeAgo(q.data.checked_at)} · refreshes every 15 s` : 'Probing…'}
                padded={false}
            >
                {q.isLoading ? (
                    <div className="space-y-2 p-4">
                        {[0, 1, 2, 3, 4, 5].map((i) => (
                            <div key={i} className="skeleton h-12" />
                        ))}
                    </div>
                ) : (
                    <ul className="divide-y divide-line">
                        <li className="flex items-center gap-3 px-4 py-3">
                            <span className="flex h-8 w-8 flex-none items-center justify-center rounded border border-line bg-raised text-fg-muted">
                                <Server className="h-4 w-4" />
                            </span>
                            <div className="min-w-0 flex-1">
                                <div className="text-sm font-medium text-fg">Core API</div>
                                <div className="truncate text-xs text-fg-subtle">Answered this request{alertsToday != null ? ` · ${alertsToday} alerts in the last 24 h` : ''}</div>
                            </div>
                            <NodeStatus status="ONLINE" />
                            <span className="w-20 text-right font-mono text-sm text-fg-subtle">—</span>
                        </li>
                        {(q.data?.nodes ?? []).map((n) => (
                            <NodeRow key={n.id} node={n} />
                        ))}
                    </ul>
                )}
            </Panel>

            <Panel title="Field devices" description="Check-ins from the mobile app (every 5 minutes while it is open)">
                {q.isLoading ? (
                    <div className="skeleton h-48" />
                ) : !f ? (
                    <EmptyState icon={<Smartphone className="h-5 w-5" />} title="Field presence unavailable" description={q.data?.field_error} />
                ) : f.total === 0 ? (
                    <EmptyState
                        icon={<Smartphone className="h-5 w-5" />}
                        title="No devices have checked in yet"
                        description="Devices appear here once reporters open an updated mobile app."
                    />
                ) : (
                    <div className="space-y-5">
                        <div>
                            <div className="flex items-baseline gap-2">
                                <span className="font-mono text-3xl font-semibold text-fg tabular">{formatNumber(f.online)}</span>
                                <span className="text-sm text-fg-muted">online now · seen in the last {f.online_window}</span>
                            </div>
                            <SplitBar
                                className="mt-3 h-2"
                                segments={[
                                    { name: 'Online', value: f.online, className: 'bg-success' },
                                    { name: 'Last 24 h', value: f.recent, className: 'bg-routine' },
                                    { name: 'Last 7 days', value: f.stale, className: 'bg-warning' },
                                    { name: 'Dormant', value: f.dormant, className: 'bg-fg-subtle/40' },
                                ]}
                            />
                            <dl className="mt-3 grid grid-cols-4 gap-2 text-xs">
                                <Legend dot="bg-success" label="Online" value={f.online} />
                                <Legend dot="bg-routine" label="< 24 h" value={f.recent} />
                                <Legend dot="bg-warning" label="< 7 days" value={f.stale} />
                                <Legend dot="bg-fg-subtle/40" label="Dormant" value={f.dormant} />
                            </dl>
                        </div>
                        <dl className="grid grid-cols-3 gap-3 border-t border-line pt-4">
                            <Field label="Reports queued on devices">
                                <span className={cn('font-mono', f.queued_alerts > 0 && 'text-warning')}>{formatNumber(f.queued_alerts)}</span>
                            </Field>
                            <Field label="Last check-in">{f.last_check_in ? timeAgo(f.last_check_in) : '—'}</Field>
                            <Field label="Hardware-bound devices">
                                <span className="font-mono">{formatNumber(f.registered_devices)}</span>
                            </Field>
                        </dl>
                        {f.by_state.length > 0 && (
                            <div className="border-t border-line pt-4">
                                <div className="eyebrow mb-3">Online by state</div>
                                <BreakdownList
                                    items={f.by_state.map((s) => ({ label: s.state, value: s.online, sub: `${s.total}` }))}
                                    barClassName="bg-success/70"
                                    max={8}
                                />
                            </div>
                        )}
                    </div>
                )}
            </Panel>
            <FieldSensorsPanel />
        </div>
    );
}

/** Sensors at a glance, for those who may see them; details on the Sensors page. */
function FieldSensorsPanel() {
    const { permissions } = useAuth();
    const allowed = can(permissions, 'viewSensors');
    const q = useSensors({ enabled: allowed });
    if (!allowed) return null;
    const sensors = q.data?.sensors ?? [];
    const c = healthCounts(sensors, q.dataUpdatedAt || 0);
    const summary = q.data?.summary;
    return (
        <Panel
            title="Field sensors"
            description="Devices reporting over MQTT; offline, silent and low-battery sensors are also sent to sensor managers"
            className="xl:col-span-2"
            actions={
                <Link href="/sensors" className="text-sm font-medium text-accent hover:underline">
                    Open sensors
                </Link>
            }
        >
            {q.isError ? (
                <ErrorState description={q.error.message} />
            ) : (
                <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
                    <Field label="Online / active">
                        <span className="font-mono">
                            {c.online} / {c.active}
                        </span>
                    </Field>
                    <Field label="Need attention">
                        <span className={cn('font-mono', c.attention > 0 && 'text-warning')}>{c.attention}</span>
                    </Field>
                    <Field label="Detections (24 h)">
                        <span className="font-mono">{formatNumber(summary?.detections ?? 0)}</span>
                    </Field>
                    <Field label="Rejected messages (24 h)">
                        <span className={cn('font-mono', rejectedTotal(summary) > 0 && 'text-critical')}>{formatNumber(rejectedTotal(summary))}</span>
                    </Field>
                </dl>
            )}
        </Panel>
    );
}
function Legend({ dot, label, value }: { dot: string; label: string; value: number }) {
    return (
        <div>
            <dt className="flex items-center gap-1.5 text-fg-subtle">
                <span className={cn('h-2 w-2 rounded-sm', dot)} />
                {label}
            </dt>
            <dd className="mt-0.5 font-mono text-sm text-fg tabular">{formatNumber(value)}</dd>
        </div>
    );
}

function NodeStatus({ status }: { status: string }) {
    const tone = nodeTone(status);
    return (
        <span className="flex w-24 items-center gap-2 text-sm">
            <LiveDot tone={tone === 'neutral' ? 'neutral' : (tone as 'success' | 'warning' | 'danger')} pulse={tone === 'success'} />
            <span className={cn(tone === 'success' ? 'text-success' : tone === 'warning' ? 'text-warning' : tone === 'danger' ? 'text-danger' : 'text-fg-subtle')}>
                {humanize(status)}
            </span>
        </span>
    );
}

function NodeRow({ node }: { node: NetworkNode }) {
    const Icon = NODE_ICON[node.kind] ?? Server;
    return (
        <li className="flex items-center gap-3 px-4 py-3">
            <span className="flex h-8 w-8 flex-none items-center justify-center rounded border border-line bg-raised text-fg-muted">
                <Icon className="h-4 w-4" />
            </span>
            <div className="min-w-0 flex-1">
                <div className="text-sm font-medium text-fg">{node.name}</div>
                <div className="truncate font-mono text-xs text-fg-subtle" title={node.target}>
                    {node.detail ? <span className="font-sans">{node.detail} · </span> : null}
                    {node.target}
                </div>
            </div>
            <NodeStatus status={node.status} />
            <span className="w-20 text-right font-mono text-sm text-fg-muted tabular">{formatMs(node.latency_ms)}</span>
        </li>
    );
}

// ---------------- Uplink ----------------

function UplinkTab({ q }: { q: ReturnType<typeof useUplink> }) {
    if (q.isError) return <ErrorState description={q.error.message} />;
    if (q.isLoading || !q.data) return <div className="skeleton h-72" />;
    const u = q.data;
    const c = u.current;
    const labels = u.samples.map((s) => new Date(s.at).toLocaleTimeString('en-GB', { timeZone: getDisplayTimeZone(), hour: '2-digit', minute: '2-digit' }));

    return (
        <div className="space-y-4">
            <Panel
                title={
                    <span className="flex items-center gap-2">
                        {u.link_type ? `${u.link_type} uplink` : 'Server uplink'}
                        <Badge tone={u.status === 'UP' ? 'success' : u.status === 'DOWN' ? 'critical' : u.status === 'DEGRADED' ? 'warning' : 'neutral'}>{humanize(u.status)}</Badge>
                    </span>
                }
                description={`Measured by the core API every ${u.interval_sec} s since ${formatDateTime(u.started_at)}`}
            >
                {!u.link_type && (
                    <Notice tone="neutral" className="mb-4" title="Link type not declared">
                        Set <span className="font-mono">UPLINK_TYPE</span> (for example VSAT, Starlink or Fibre) and <span className="font-mono">UPLINK_PROVIDER</span> on
                        the core API so this view names the link. Measurements below are taken either way.
                    </Notice>
                )}
                {u.error && (
                    <Notice tone="warning" className="mb-4" title="Some measurements are unavailable">
                        {u.error}
                    </Notice>
                )}
                <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
                    <Metric label="Download" value={formatBitRate(c?.rx_bps)} />
                    <Metric label="Upload" value={formatBitRate(c?.tx_bps)} />
                    <Metric label="Round trip" value={formatMs(c?.rtt_ms)} warn={(c?.rtt_ms ?? 0) > 800} />
                    <Metric label="Probe loss" value={formatPercent(c?.loss_pct)} warn={(c?.loss_pct ?? 0) > 20} />
                    <Metric label="Jitter" value={formatMs(c?.jitter_ms)} />
                </div>
                <dl className="mt-4 grid grid-cols-2 gap-3 border-t border-line pt-4 lg:grid-cols-4">
                    <Field label="Provider">{u.provider || 'Not declared'}</Field>
                    <Field label="Interface" mono>
                        {u.interface || 'auto'}
                    </Field>
                    <Field label="Probe targets" mono>
                        {u.targets.length ? u.targets.join(', ') : 'none'}
                    </Field>
                    <Field label="Since interface start">
                        <span className="font-mono">
                            ↓ {formatBytes(u.rx_total_bytes)} · ↑ {formatBytes(u.tx_total_bytes)}
                        </span>
                    </Field>
                </dl>
            </Panel>

            <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                <Panel
                    title="Throughput"
                    description="Bits per second on the interface"
                    actions={
                        <div className="flex gap-3 text-xs text-fg-muted">
                            <span className="flex items-center gap-1.5">
                                <span className="h-0.5 w-3 bg-accent" />
                                Down
                            </span>
                            <span className="flex items-center gap-1.5">
                                <span className="h-0.5 w-3 bg-routine" />
                                Up
                            </span>
                        </div>
                    }
                >
                    <LineChart
                        labels={labels}
                        formatY={(v) => formatBitRate(v)}
                        series={[
                            { name: 'Download', values: u.samples.map((s) => s.rx_bps), stroke: 'rgb(var(--accent))' },
                            { name: 'Upload', values: u.samples.map((s) => s.tx_bps), stroke: 'rgb(var(--routine))' },
                        ]}
                    />
                </Panel>
                <Panel title="Latency" description="Median TCP connect time to the probe targets">
                    <LineChart
                        labels={labels}
                        formatY={(v) => `${Math.round(v)} ms`}
                        series={[{ name: 'Round trip', values: u.samples.map((s) => s.rtt_ms), stroke: 'rgb(var(--urgent))' }]}
                    />
                </Panel>
            </div>
            <p className="text-xs text-fg-subtle">
                Throughput comes from the interface byte counters in <span className="font-mono">{u.source}</span>. Inside a container this is the container’s own
                link; mount the host’s counters to measure the site uplink (see the core API README).
            </p>
        </div>
    );
}

function Metric({ label, value, warn }: { label: string; value: string; warn?: boolean }) {
    return (
        <div className="rounded border border-line bg-raised/40 px-3 py-2.5">
            <div className="text-xs text-fg-subtle">{label}</div>
            <div className={cn('mt-0.5 font-mono text-xl font-semibold tabular', warn ? 'text-warning' : 'text-fg')}>{value}</div>
        </div>
    );
}

// ---------------- Analysis pipeline ----------------

function PipelineTab({ q }: { q: ReturnType<typeof usePipelineStatus> }) {
    if (q.isError) return <ErrorState description={q.error.message} />;
    if (q.isLoading || !q.data) return <div className="skeleton h-72" />;
    const p = q.data;
    const s = p.service;
    const b = p.backlog;

    return (
        <div className="space-y-4">
            {p.service_error && (
                <Notice tone="warning" title="Intelligence service not reporting">
                    {p.service_error}. Backlog and call figures below are still measured by the core API.
                </Notice>
            )}

            <Panel title="Backlog · last 24 hours" description="From the alerts table: when each report was received and when its analysis was stored">
                {b ? (
                    <dl className="grid grid-cols-2 gap-4 lg:grid-cols-6">
                        <Field label="Received">
                            <span className="font-mono text-lg">{formatNumber(b.received)}</span>
                        </Field>
                        <Field label="Analysed">
                            <span className="font-mono text-lg text-success">{formatNumber(b.analysed)}</span>
                        </Field>
                        <Field label="Awaiting">
                            <span className={cn('font-mono text-lg', b.awaiting > 0 && 'text-warning')}>{formatNumber(b.awaiting)}</span>
                        </Field>
                        <Field label="Oldest waiting">{b.oldest_awaiting ? timeAgo(b.oldest_awaiting) : '—'}</Field>
                        <Field label="Time to analysis · median">
                            <span className="font-mono">{formatDuration(b.median_latency_sec)}</span>
                        </Field>
                        <Field label="Time to analysis · 95th pct.">
                            <span className="font-mono">{formatDuration(b.p95_latency_sec)}</span>
                        </Field>
                    </dl>
                ) : (
                    <p className="text-sm text-fg-subtle">{p.backlog_error ?? 'Unavailable'}</p>
                )}
            </Panel>

            <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
                <TierCard
                    tier={s?.tiers.tier1}
                    title="Tier 1 · keyword and entity extraction"
                    state={s ? (s.tier1_ready ? 'Ready' : 'Model not loaded') : 'Unknown'}
                    ok={!!s?.tier1_ready}
                    detail={s?.tier1_model ? `Model ${s.tier1_model}` : undefined}
                />
                <TierCard
                    tier={s?.tiers.tier2}
                    title="Tier 2 · LLM deep analysis"
                    state={s ? (s.tier2_enabled ? 'Enabled' : 'Not configured') : 'Unknown'}
                    ok={!!s?.tier2_enabled}
                    detail={s?.tier2_enabled ? `${humanize(s.tier2_provider)} · ${s.tier2_model ?? 'default model'}` : 'Set LLM_PROVIDER on the intelligence service to enable'}
                />
                <TierCard
                    tier={s?.tiers.persist}
                    title="Write-back to alerts"
                    state={s ? (s.persistence_enabled ? 'Connected' : 'No database') : 'Unknown'}
                    ok={!!s?.persistence_enabled}
                />
            </div>

            <Panel title="Core API → intelligence service" description="Calls made by this API instance since it started">
                {p.client ? (
                    <dl className="grid grid-cols-2 gap-4 lg:grid-cols-6">
                        <div className="min-w-0">
                            <dt className="text-xs text-fg-subtle">Target</dt>
                            <dd className="mt-0.5 break-all font-mono text-sm text-fg">{p.client.target}</dd>
                        </div>
                        <Field label="Channel">
                            <span className={cn('inline-flex items-center gap-1', p.client.mutual_tls ? 'text-success' : 'text-warning')}>
                                <Lock className="h-3.5 w-3.5" /> {p.client.mutual_tls ? 'Mutual TLS' : 'Unencrypted'}
                            </span>
                        </Field>
                        <Field label="Calls">
                            <span className="font-mono">{formatNumber(p.client.calls)}</span>
                        </Field>
                        <Field label="Failures">
                            <span className={cn('font-mono', p.client.failures > 0 && 'text-danger')}>{formatNumber(p.client.failures)}</span>
                        </Field>
                        <Field label="Average latency">
                            <span className="font-mono">{p.client.calls > p.client.failures ? formatMs(p.client.avg_latency_ms) : '—'}</span>
                        </Field>
                        <Field label="Last success">{p.client.last_success_at ? timeAgo(p.client.last_success_at) : 'None yet'}</Field>
                        {p.client.last_error && (
                            <div className="col-span-full">
                                <Notice tone="danger" title={`Last error ${p.client.last_error_at ? timeAgo(p.client.last_error_at) : ''}`}>
                                    <span className="font-mono text-xs">{p.client.last_error}</span>
                                </Notice>
                            </div>
                        )}
                    </dl>
                ) : (
                    <p className="text-sm text-fg-subtle">{p.client_error ?? 'Unavailable'}</p>
                )}
            </Panel>
            {s && (
                <p className="text-xs text-fg-subtle">
                    Intelligence service up for {formatDuration(s.uptime_sec)} · {s.in_flight} analysis in progress. Counters reset when the service restarts.
                </p>
            )}
        </div>
    );
}

function TierCard({ tier, title, state, ok, detail }: { tier?: TierSnapshot; title: string; state: string; ok: boolean; detail?: string }) {
    const toTime = (s: number | null) => (s ? timeAgo(s * 1000) : '—');
    return (
        <div className="rounded-md border border-line bg-surface p-4">
            <div className="flex items-start justify-between gap-2">
                <div>
                    <div className="text-sm font-semibold text-fg">{title}</div>
                    {detail && <div className="mt-0.5 text-xs text-fg-subtle">{detail}</div>}
                </div>
                <Badge tone={ok ? 'success' : 'neutral'}>{state}</Badge>
            </div>
            {tier ? (
                <>
                    <dl className="mt-4 grid grid-cols-3 gap-2 border-t border-line pt-3">
                        <Field label="Completed">
                            <span className="font-mono">{formatNumber(tier.completed)}</span>
                        </Field>
                        <Field label="Failed">
                            <span className={cn('font-mono', tier.failed > 0 && 'text-danger')}>{formatNumber(tier.failed)}</span>
                        </Field>
                        <Field label="Skipped">
                            <span className="font-mono">{formatNumber(tier.skipped)}</span>
                        </Field>
                        <Field label="Latency p50">
                            <span className="font-mono">{formatMs(tier.latency_ms.p50)}</span>
                        </Field>
                        <Field label="Latency p95">
                            <span className="font-mono">{formatMs(tier.latency_ms.p95)}</span>
                        </Field>
                        <Field label="Last success">{toTime(tier.last_success_at)}</Field>
                    </dl>
                    {tier.last_error && (
                        <p className="mt-3 truncate font-mono text-xs text-danger" title={tier.last_error}>
                            {toTime(tier.last_error_at)}: {tier.last_error}
                        </p>
                    )}
                </>
            ) : (
                <p className="mt-4 text-sm text-fg-subtle">No data from the intelligence service.</p>
            )}
        </div>
    );
}

// ---------------- Scans ----------------

function ScanRow({ scan }: { scan: SecurityScan }) {
    const [open, setOpen] = useState(false);
    const findings = Array.isArray(scan.findings) ? scan.findings : [];
    const failed = statusTone(scan.status) === 'danger';
    return (
        <li className="border-b border-line last:border-0">
            <button className="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-raised" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
                {open ? <ChevronDown className="h-4 w-4 text-fg-subtle" /> : <ChevronRight className="h-4 w-4 text-fg-subtle" />}
                {failed ? <ShieldX className="h-4 w-4 text-danger" /> : <ShieldCheck className="h-4 w-4 text-success" />}
                <span className="min-w-0 flex-1 truncate text-sm font-medium text-fg">{scan.target_service}</span>
                <span className="text-xs text-fg-subtle">
                    {findings.length} finding{findings.length === 1 ? '' : 's'}
                </span>
                <StatusBadge status={scan.status} />
                <span className="w-[150px] text-right text-xs text-fg-subtle" title={formatDateTime(scan.scan_time, { seconds: true })}>
                    {formatDateTime(scan.scan_time)}
                </span>
            </button>
            {open && (
                <div className="bg-canvas px-11 py-3">
                    {findings.length === 0 ? (
                        <p className="text-sm text-fg-subtle">No findings in this scan.</p>
                    ) : (
                        <ul className="space-y-2">
                            {findings.map((f: any, i: number) => {
                                const sev = String(f?.severity || 'INFO').toUpperCase();
                                return (
                                    <li key={i} className="flex items-start gap-2 text-sm">
                                        <Badge tone={sev === 'CRITICAL' || sev === 'HIGH' ? 'critical' : sev === 'MEDIUM' ? 'warning' : 'neutral'}>{humanize(sev)}</Badge>
                                        <div className="min-w-0">
                                            <div className="text-fg">{f?.title || f?.name || f?.message || (typeof f === 'string' ? f : JSON.stringify(f))}</div>
                                            {f?.detail && <div className="font-mono text-xs text-fg-subtle">{String(f.detail)}</div>}
                                        </div>
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                </div>
            )}
        </li>
    );
}

function ScansTab({ q }: { q: ReturnType<typeof useSecurityScans> }) {
    return (
        <Panel title="Security scans" description="Most recent first. Expand a scan to see its findings." padded={false}>
            {q.isError ? (
                <ErrorState description={q.error.message} />
            ) : q.isLoading ? (
                <div className="space-y-2 p-4">
                    {[0, 1, 2].map((i) => (
                        <div key={i} className="skeleton h-10" />
                    ))}
                </div>
            ) : (q.data ?? []).length === 0 ? (
                <EmptyState title="No scans recorded" description="The security sentinel records a scan here each time it runs." />
            ) : (
                <ul>
                    {[...(q.data ?? [])]
                        .sort((a, b) => +new Date(b.scan_time) - +new Date(a.scan_time))
                        .map((s) => (
                            <ScanRow key={s.id} scan={s} />
                        ))}
                </ul>
            )}
        </Panel>
    );
}

export default function SystemPage() {
    return (
        <Suspense>
            <SystemView />
        </Suspense>
    );
}

