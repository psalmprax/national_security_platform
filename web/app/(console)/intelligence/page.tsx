'use client';

import React, { Suspense, useMemo, useState } from 'react';
import { BadgeCheck, Lock, RefreshCw } from 'lucide-react';
import { Alert } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useAlerts, useIntelligenceCapabilities } from '@/lib/queries';
import { isOpen, placeOf, stateOf } from '@/lib/stats';
import { PRIORITY_ORDER, PriorityKey, formatDateTime, humanize, priorityKey, shortId, timeAgo } from '@/lib/format';
import { useTabParam } from '@/lib/useTabParam';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader } from '@/components/ui/panel';
import { Tabs, Segmented } from '@/components/ui/tabs';
import { Button } from '@/components/ui/button';
import { ClassificationBadge, PriorityBadge } from '@/components/ui/badge';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { SearchInput, Select } from '@/components/ui/form';
import { Column, DataTable } from '@/components/ui/table';
import { MapView } from '@/components/maps/MapView';
import { AlertList } from '@/components/incidents/AlertList';
import { AlertDrawer, useSelectedAlert } from '@/components/incidents/AlertDrawer';
import { TipsBoard } from '@/components/registers/TipsBoard';
import { EvidenceLedger } from '@/components/registers/EvidenceLedger';
import { CapabilitiesBoard } from '@/components/registers/CapabilitiesBoard';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { useAdminLabels } from '@/lib/deployment';

const TABS = ['triage', 'map', 'tips', 'ledger', 'capabilities'] as const;
type Tab = (typeof TABS)[number];
type PFilter = 'all' | PriorityKey;
type SFilter = 'open' | 'all' | 'PENDING' | 'VERIFIED' | 'RESOLVED';

function useFilteredAlerts(alerts: Alert[]) {
    const [q, setQ] = useState('');
    const [priority, setPriority] = useState<PFilter>('all');
    const [status, setStatus] = useState<SFilter>('open');
    const [type, setType] = useState('all');

    const types = useMemo(() => [...new Set(alerts.map((a) => a.alert_type).filter(Boolean))].sort(), [alerts]);

    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return alerts
            .filter((a) => priority === 'all' || priorityKey(a.priority_class) === priority)
            .filter((a) => {
                const s = String(a.status).toUpperCase();
                if (status === 'all') return true;
                if (status === 'open') return isOpen(a);
                return s === status;
            })
            .filter((a) => type === 'all' || a.alert_type === type)
            .filter((a) => !term || [a.alert_type, a.lga_name, a.state_name, a.country_name, a.id, shortId(a.id)].some((f) => String(f || '').toLowerCase().includes(term)))
            .sort(
                (a, b) =>
                    PRIORITY_ORDER[priorityKey(a.priority_class)] - PRIORITY_ORDER[priorityKey(b.priority_class)] ||
                    +new Date(b.created_at) - +new Date(a.created_at)
            );
    }, [alerts, q, priority, status, type]);

    const counts = useMemo(() => {
        const c: Record<PFilter, number> = { all: 0, CRITICAL: 0, URGENT: 0, ROUTINE: 0, UNKNOWN: 0 };
        alerts.forEach((a) => {
            c.all += 1;
            c[priorityKey(a.priority_class)] += 1;
        });
        return c;
    }, [alerts]);

    return { rows, q, setQ, priority, setPriority, status, setStatus, type, setType, types, counts };
}

function IntelligenceView() {
    const [tab, setTab] = useTabParam<Tab>(TABS, 'triage');
    const { permissions } = useAuth();
    const canReadCapabilities = can(permissions, 'readCapabilities');
    const alerts = useAlerts();
    const onCapabilities = tab === 'capabilities';
    const capabilities = useIntelligenceCapabilities({ enabled: onCapabilities && canReadCapabilities });
    const refreshing = onCapabilities ? capabilities.isFetching : alerts.isFetching;
    const { selectedId, select } = useSelectedAlert();
    const f = useFilteredAlerts(alerts.data ?? []);

    return (
        <Workspace
            fill
            header={
                <PageHeader
                    eyebrow="Intelligence"
                    title={onCapabilities ? 'Intelligence capabilities' : 'Alert triage'}
                    description={
                        onCapabilities
                            ? 'What each of the eight capabilities is for, how much of it exists, and what it finds in the records you may see.'
                            : 'Review incoming reports, corroborate them and route them to responders.'
                    }
                    actions={
                        <Button
                            variant="outline"
                            icon={<RefreshCw className={cn('h-4 w-4', refreshing && 'animate-spin')} />}
                            onClick={() => (onCapabilities ? capabilities.refetch() : alerts.refetch())}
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
                        { id: 'triage', label: 'Triage', count: alerts.data ? f.counts.all : undefined },
                        { id: 'map', label: 'Map' },
                        { id: 'tips', label: 'Public tips' },
                        { id: 'ledger', label: 'Evidence ledger' },
                        ...(canReadCapabilities ? [{ id: 'capabilities' as const, label: 'Capabilities' }] : []),
                    ]}
                />
            }
        >
            {(tab === 'triage' || tab === 'map') && (
                <FilterBar f={f} />
            )}
            {tab === 'triage' && <TriageTable alerts={alerts} rows={f.rows} selectedId={selectedId} onSelect={select} />}
            {tab === 'map' && (
                <div className="flex min-h-0 flex-1">
                    <div className="w-[360px] flex-none overflow-y-auto border-r border-line bg-surface">
                        {f.rows.length === 0 ? (
                            <EmptyState title="No alerts match the filters" />
                        ) : (
                            <AlertList alerts={f.rows} selectedId={selectedId} onSelect={select} />
                        )}
                    </div>
                    <MapView
                        className="min-w-0 flex-1"
                        points={f.rows.map((a) => ({ id: a.id, lat: a.latitude, lon: a.longitude, priority: a.priority_class, label: `${humanize(a.alert_type)} · ${placeOf(a)}` }))}
                        selectedId={selectedId}
                        onSelect={select}
                    />
                </div>
            )}
            {tab === 'tips' && <TipsBoard />}
            {tab === 'ledger' && <EvidenceLedger />}
            {tab === 'capabilities' && (canReadCapabilities ? <CapabilitiesBoard /> : <EmptyState title="Not available to your role" description="Ask an administrator for the intelligence.read permission." />)}
            <AlertDrawer alerts={alerts.data ?? []} selectedId={selectedId} onClose={() => select(null)} />
        </Workspace>
    );
}

function FilterBar({ f }: { f: ReturnType<typeof useFilteredAlerts> }) {
    const labels = useAdminLabels();
    return (
        <div className="flex flex-none flex-wrap items-center gap-2 border-b border-line bg-canvas px-6 py-2.5">
            <Segmented<PFilter>
                value={f.priority}
                onChange={f.setPriority}
                items={[
                    { id: 'all', label: `All ${f.counts.all}` },
                    { id: 'CRITICAL', label: <span className="text-critical">Critical {f.counts.CRITICAL}</span> },
                    { id: 'URGENT', label: <span className="text-urgent">Urgent {f.counts.URGENT}</span> },
                    { id: 'ROUTINE', label: `Routine ${f.counts.ROUTINE}` },
                ]}
            />
            <Select value={f.status} onChange={(e) => f.setStatus(e.target.value as SFilter)} className="w-[150px]" aria-label="Status">
                <option value="open">Open</option>
                <option value="PENDING">Pending</option>
                <option value="VERIFIED">Verified</option>
                <option value="RESOLVED">Resolved</option>
                <option value="all">All statuses</option>
            </Select>
            <Select value={f.type} onChange={(e) => f.setType(e.target.value)} className="w-[190px]" aria-label="Incident type">
                <option value="all">All incident types</option>
                {f.types.map((t) => (
                    <option key={t} value={t}>
                        {humanize(t)}
                    </option>
                ))}
            </Select>
            <SearchInput value={f.q} onChange={f.setQ} placeholder={`Search ${labels.level2}, ${labels.level1.toLowerCase()}, type or ID`} className="ml-auto w-[280px]" />
        </div>
    );
}

function TriageTable({
    alerts,
    rows,
    selectedId,
    onSelect,
}: {
    alerts: ReturnType<typeof useAlerts>;
    rows: Alert[];
    selectedId: string | null;
    onSelect: (id: string) => void;
}) {
    const columns: Column<Alert>[] = [
        { key: 'p', header: 'Priority', width: '110px', cell: (a) => <PriorityBadge priority={a.priority_class} /> },
        {
            key: 'type',
            header: 'Incident',
            cell: (a) => (
                <div className="flex items-center gap-2">
                    <span className="font-medium text-fg">{humanize(a.alert_type)}</span>
                    <span className="font-mono text-xs text-fg-subtle">{shortId(a.id)}</span>
                    {String(a.content_text || '').startsWith('[REDACTED') && <Lock className="h-3.5 w-3.5 text-fg-subtle" aria-label="Redacted" />}
                </div>
            ),
        },
        {
            key: 'where',
            header: 'Location',
            cell: (a) => (
                <div className="max-w-[260px] truncate">
                    <span className="text-fg">{a.lga_name && a.lga_name !== 'Unknown' ? a.lga_name : '—'}</span>
                    <span className="text-fg-subtle">, {stateOf(a)}</span>
                </div>
            ),
        },
        { key: 'cls', header: 'Class.', width: '80px', cell: (a) => <ClassificationBadge level={a.classification_level} compact /> },
        {
            key: 'score',
            header: 'Severity',
            width: '120px',
            cell: (a) =>
                typeof a.severity_score === 'number' ? (
                    <div className="flex items-center gap-2">
                        <div className="h-1.5 w-14 overflow-hidden rounded-full bg-raised">
                            <div
                                className={cn('h-full', a.severity_score >= 0.8 ? 'bg-critical' : a.severity_score >= 0.5 ? 'bg-urgent' : 'bg-routine')}
                                style={{ width: `${a.severity_score * 100}%` }}
                            />
                        </div>
                        <span className="font-mono text-xs text-fg-muted tabular">{Math.round(a.severity_score * 100)}</span>
                    </div>
                ) : (
                    <span className="text-xs text-fg-subtle">Pending</span>
                ),
        },
        {
            key: 'ver',
            header: 'Verified',
            width: '90px',
            cell: (a) =>
                a.verification_count > 0 ? (
                    <span className="flex items-center gap-1 text-sm text-success">
                        <BadgeCheck className="h-4 w-4" /> {a.verification_count}
                    </span>
                ) : (
                    <span className="text-sm text-fg-subtle">—</span>
                ),
        },
        {
            key: 'when',
            header: 'Reported',
            width: '120px',
            align: 'right',
            cell: (a) => (
                <span className="text-fg-muted" title={formatDateTime(a.created_at)}>
                    {timeAgo(a.created_at)}
                </span>
            ),
        },
    ];

    if (alerts.isError) {
        return <ErrorState description={alerts.error.message} action={<Button onClick={() => alerts.refetch()}>Retry</Button>} />;
    }
    return (
        <DataTable
            columns={columns}
            rows={rows}
            getRowId={(a) => a.id}
            onRowClick={(a) => onSelect(a.id)}
            selectedId={selectedId}
            loading={alerts.isLoading}
            className="flex-1 px-3"
            empty={<EmptyState title="No alerts match the filters" description="Adjust the priority, status or type filters." />}
        />
    );
}

export default function IntelligencePage() {
    return (
        <Suspense>
            <IntelligenceView />
        </Suspense>
    );
}
