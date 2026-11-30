'use client';

import React, { Suspense, useMemo, useState } from 'react';
import { Building2, Info } from 'lucide-react';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { useAlerts, useAssets, useMissions, useSectorReport } from '@/lib/queries';
import { PRIORITY_ORDER, formatNumber, humanize, priorityKey } from '@/lib/format';
import { isOpen } from '@/lib/stats';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader } from '@/components/ui/panel';
import { Badge } from '@/components/ui/badge';
import { Stat } from '@/components/ui/stat';
import { Tabs } from '@/components/ui/tabs';
import { EmptyState, ErrorState, Notice } from '@/components/ui/feedback';
import { MapView } from '@/components/maps/MapView';
import { AlertList } from '@/components/incidents/AlertList';
import { AlertDrawer, useSelectedAlert } from '@/components/incidents/AlertDrawer';
import { MissionBoard } from '@/components/ops/MissionBoard';
import { FleetList, fleetSummary } from '@/components/ops/FleetList';

type Side = 'incidents' | 'fleet' | 'missions';

const THREAT_TONE: Record<string, 'critical' | 'urgent' | 'warning' | 'success'> = {
    CRITICAL: 'critical',
    HIGH: 'urgent',
    MEDIUM: 'warning',
    LOW: 'success',
};

function AgencyPortalView() {
    const { currentUserRole } = useAuth();
    const sector = useSectorReport();
    const assets = useAssets();
    const alerts = useAlerts();
    const canMissions = can(currentUserRole, 'viewMissions');
    const missions = useMissions({ enabled: canMissions });
    const { selectedId, select } = useSelectedAlert();
    const [side, setSide] = useState<Side>('incidents');

    const fleet = fleetSummary(assets.data ?? []);
    const queue = useMemo(
        () =>
            (alerts.data ?? [])
                .filter((a) => isOpen(a) && ['CRITICAL', 'URGENT'].includes(priorityKey(a.priority_class)))
                .sort(
                    (a, b) =>
                        PRIORITY_ORDER[priorityKey(a.priority_class)] - PRIORITY_ORDER[priorityKey(b.priority_class)] ||
                        +new Date(b.created_at) - +new Date(a.created_at)
                ),
        [alerts.data]
    );
    const points = useMemo(
        () => [
            ...queue.map((a) => ({ id: a.id, lat: a.latitude, lon: a.longitude, priority: a.priority_class, label: humanize(a.alert_type) })),
            ...(assets.data ?? []).map((a) => ({ id: `asset:${a.id}`, lat: a.latitude, lon: a.longitude, kind: 'asset' as const, label: a.call_sign || a.name })),
        ],
        [queue, assets.data]
    );

    const agencyName = sector.data?.sector_id && sector.data.sector_id !== 'GLOBAL' ? sector.data.sector_id : null;
    const threat = String(sector.data?.threat_level || '').toUpperCase();
    const noAgency = assets.error?.status === 403;

    return (
        <Workspace
            fill
            header={
                <PageHeader
                    eyebrow="Agency portal"
                    title={
                        <span className="flex items-center gap-3">
                            {agencyName ?? (sector.isLoading ? 'Loading agency…' : 'Your agency')}
                            {threat && <Badge tone={THREAT_TONE[threat] ?? 'neutral'}>Threat level {humanize(threat)}</Badge>}
                        </span>
                    }
                    description="Incidents in your area of responsibility and the status of your fleet."
                />
            }
        >
            <div className="flex-none px-6 pb-4 pt-4">
                {noAgency ? (
                    <Notice tone="warning" icon={<Building2 className="h-4 w-4" />} title="Your account is not linked to an agency">
                        Ask a security officer to add you to your agency so your fleet and sector report appear here.
                    </Notice>
                ) : (
                    <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
                        <Stat label="Fleet" value={formatNumber(fleet.total)} loading={assets.isLoading} sub="Registered assets" />
                        <Stat label="Available" value={formatNumber(fleet.available)} tone={fleet.available > 0 ? 'success' : 'default'} loading={assets.isLoading} sub="Ready to deploy" />
                        <Stat label="Deployed" value={formatNumber(fleet.deployed)} loading={assets.isLoading} sub="En route or on task" />
                        <Stat
                            label="Incidents in sector"
                            value={formatNumber(sector.data?.total_alerts)}
                            loading={sector.isLoading}
                            sub={sector.data?.last_incident_type ? `Latest: ${humanize(sector.data.last_incident_type)}` : 'Recent reports'}
                        />
                        <Stat
                            label="Critical in sector"
                            value={formatNumber(sector.data?.critical_threats)}
                            tone={(sector.data?.critical_threats ?? 0) > 0 ? 'critical' : 'default'}
                            loading={sector.isLoading}
                            sub="Highest priority"
                        />
                    </div>
                )}
            </div>

            <div className="flex min-h-0 flex-1 border-t border-line">
                <div className="relative min-w-0 flex-1">
                    <MapView className="absolute inset-0" points={points} selectedId={selectedId} onSelect={(id) => !id.startsWith('asset:') && select(id)} />
                </div>
                <aside className="flex w-[420px] flex-none flex-col border-l border-line bg-surface">
                    <div className="flex-none px-4 pt-3">
                        <Tabs<Side>
                            value={side}
                            onChange={setSide}
                            items={[
                                { id: 'incidents', label: 'Incidents', count: alerts.data ? queue.length : undefined },
                                { id: 'fleet', label: 'Fleet', count: assets.data?.length },
                                ...(canMissions ? [{ id: 'missions' as const, label: 'Missions', count: missions.data?.length }] : []),
                            ]}
                        />
                    </div>
                    <div className="min-h-0 flex-1 overflow-y-auto">
                        {side === 'incidents' &&
                            (alerts.isError ? (
                                <ErrorState description={alerts.error.message} />
                            ) : queue.length === 0 && !alerts.isLoading ? (
                                <EmptyState title="No critical or urgent incidents" />
                            ) : (
                                <AlertList alerts={queue} selectedId={selectedId} onSelect={select} />
                            ))}
                        {side === 'fleet' && (assets.isError && !noAgency ? <ErrorState description={assets.error?.message} /> : <FleetList assets={assets.data ?? []} />)}
                        {side === 'missions' && canMissions && <MissionBoard missions={missions.data ?? []} alerts={alerts.data ?? []} assets={assets.data ?? []} onSelectAlert={select} />}
                    </div>
                    {!canMissions && (
                        <div className="flex-none border-t border-line p-3">
                            <p className="flex items-start gap-2 text-xs text-fg-subtle">
                                <Info className="mt-0.5 h-3.5 w-3.5 flex-none" />
                                Mission assignments are coordinated by tactical command. Your fleet’s status updates here as missions progress.
                            </p>
                        </div>
                    )}
                </aside>
            </div>
            <AlertDrawer alerts={alerts.data ?? []} selectedId={selectedId} onClose={() => select(null)} />
        </Workspace>
    );
}

export default function AgencyPortalPage() {
    return (
        <Suspense>
            <AgencyPortalView />
        </Suspense>
    );
}
