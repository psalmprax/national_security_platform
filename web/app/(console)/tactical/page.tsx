'use client';

import React, { Suspense, useMemo, useState } from 'react';
import { Megaphone, X } from 'lucide-react';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { useAlerts, useAssets, useMissions } from '@/lib/queries';
import { PRIORITY_ORDER, humanize, priorityKey } from '@/lib/format';
import { isOpen, placeOf } from '@/lib/stats';
import { Workspace } from '@/components/shell/Workspace';
import { Button } from '@/components/ui/button';
import { Tabs, Segmented } from '@/components/ui/tabs';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { MapView } from '@/components/maps/MapView';
import { AlertList } from '@/components/incidents/AlertList';
import { AlertActions, AlertDetail, AlertSubtitle, AlertTitle } from '@/components/incidents/AlertDetail';
import { useSelectedAlert } from '@/components/incidents/AlertDrawer';
import { MissionBoard } from '@/components/ops/MissionBoard';
import { FleetList, fleetSummary } from '@/components/ops/FleetList';
import { PublicAlertDialog } from '@/components/ops/PublicAlertDialog';
import { WarningsPanel } from '@/components/ops/WarningsPanel';
import { PartnersPanel } from '@/components/ops/PartnersPanel';

type QFilter = 'priority' | 'all';
type Side = 'missions' | 'fleet' | 'warnings' | 'partners';

function TacticalView() {
    const { permissions } = useAuth();
    const alerts = useAlerts();
    const missions = useMissions({ enabled: can(permissions, 'viewMissions') });
    const assets = useAssets();
    const { selectedId, select } = useSelectedAlert();
    const [qf, setQf] = useState<QFilter>('priority');
    const [side, setSide] = useState<Side>('missions');
    const [broadcast, setBroadcast] = useState(false);

    const open = useMemo(
        () =>
            (alerts.data ?? [])
                .filter(isOpen)
                .filter((a) => qf === 'all' || ['CRITICAL', 'URGENT'].includes(priorityKey(a.priority_class)))
                .sort(
                    (a, b) =>
                        PRIORITY_ORDER[priorityKey(a.priority_class)] - PRIORITY_ORDER[priorityKey(b.priority_class)] ||
                        +new Date(b.created_at) - +new Date(a.created_at)
                ),
        [alerts.data, qf]
    );

    const selected = selectedId ? (alerts.data ?? []).find((a) => a.id === selectedId) ?? null : null;
    const fleet = fleetSummary(assets.data ?? []);

    const points = useMemo(
        () => [
            ...open.map((a) => ({ id: a.id, lat: a.latitude, lon: a.longitude, priority: a.priority_class, label: `${humanize(a.alert_type)} · ${placeOf(a)}` })),
            ...(assets.data ?? []).map((a) => ({ id: `asset:${a.id}`, lat: a.latitude, lon: a.longitude, kind: 'asset' as const, label: `${a.call_sign || a.name} · ${humanize(a.status)}` })),
        ],
        [open, assets.data]
    );

    return (
        <Workspace fill>
            <div className="flex min-h-0 flex-1">
                {/* Incident queue */}
                <aside className="flex w-[340px] flex-none flex-col border-r border-line bg-surface">
                    <div className="flex flex-none items-center justify-between gap-2 border-b border-line px-4 py-3">
                        <div>
                            <h2 className="text-sm font-semibold text-fg">Open incidents</h2>
                            <p className="text-xs text-fg-subtle">{open.length} in queue</p>
                        </div>
                        <Segmented<QFilter>
                            size="sm"
                            value={qf}
                            onChange={setQf}
                            items={[
                                { id: 'priority', label: 'Priority' },
                                { id: 'all', label: 'All' },
                            ]}
                        />
                    </div>
                    <div className="min-h-0 flex-1 overflow-y-auto">
                        {alerts.isError ? (
                            <ErrorState description={alerts.error.message} />
                        ) : alerts.isLoading ? (
                            <div className="space-y-2 p-4">
                                {[0, 1, 2, 3, 4].map((i) => (
                                    <div key={i} className="skeleton h-12" />
                                ))}
                            </div>
                        ) : open.length === 0 ? (
                            <EmptyState title="Queue clear" description="No open incidents match this filter." />
                        ) : (
                            <AlertList alerts={open} selectedId={selectedId} onSelect={select} />
                        )}
                    </div>
                </aside>

                {/* Map */}
                <div className="relative min-w-0 flex-1">
                    <MapView
                        className="absolute inset-0"
                        points={points}
                        selectedId={selectedId}
                        onSelect={(id) => {
                            if (!id.startsWith('asset:')) select(id);
                        }}
                    />
                    <div className="pointer-events-none absolute bottom-3 right-3 flex gap-2">
                        <MapChip label="Fleet available" value={`${fleet.available}/${fleet.total}`} />
                        <MapChip label="Deployed" value={String(fleet.deployed)} />
                        {missions.data && <MapChip label="Missions" value={String(missions.data.length)} />}
                    </div>
                </div>

                {/* Context panel */}
                <aside className="flex w-[420px] flex-none flex-col border-l border-line bg-surface">
                    {selected ? (
                        <>
                            <div className="flex flex-none items-start justify-between gap-2 border-b border-line px-5 py-4">
                                <div className="min-w-0">
                                    <div className="truncate text-md font-semibold text-fg">
                                        <AlertTitle alert={selected} />
                                    </div>
                                    <div className="mt-1.5">
                                        <AlertSubtitle alert={selected} />
                                    </div>
                                </div>
                                <Button variant="ghost" size="icon-sm" onClick={() => select(null)} aria-label="Close incident">
                                    <X className="h-4 w-4" />
                                </Button>
                            </div>
                            <div className="min-h-0 flex-1 overflow-y-auto">
                                <AlertDetail alert={selected} compact />
                            </div>
                            <div className="flex flex-none flex-wrap items-center justify-end gap-2 border-t border-line px-5 py-3">
                                {can(permissions, 'broadcastPublicAlert') && (
                                    <Button variant="outline" icon={<Megaphone className="h-4 w-4" />} onClick={() => setBroadcast(true)}>
                                        Warn public
                                    </Button>
                                )}
                                <AlertActions alert={selected} />
                            </div>
                        </>
                    ) : (
                        <>
                            <div className="flex-none px-4 pt-3">
                                <Tabs<Side>
                                    value={side}
                                    onChange={setSide}
                                    items={[
                                        { id: 'missions', label: 'Missions', count: missions.data?.length },
                                        { id: 'fleet', label: 'Fleet', count: assets.data?.length },
                                        { id: 'warnings', label: 'Warnings' },
                                        ...(can(permissions, 'shareWithPartners') ? [{ id: 'partners' as const, label: 'Partners' }] : []),
                                    ]}
                                />
                            </div>
                            <div className="min-h-0 flex-1 overflow-y-auto">
                                {side === 'partners' ? (
                                    <PartnersPanel />
                                ) : side === 'warnings' ? (
                                    <WarningsPanel canIssue={can(permissions, 'broadcastPublicAlert')} onNew={() => setBroadcast(true)} />
                                ) : side === 'missions' ? (
                                    !can(permissions, 'viewMissions') ? (
                                        <EmptyState title="Missions are not available to your role" />
                                    ) : missions.isError ? (
                                        <ErrorState description={missions.error.message} />
                                    ) : missions.isLoading ? (
                                        <div className="space-y-2 p-4">
                                            {[0, 1, 2].map((i) => (
                                                <div key={i} className="skeleton h-20" />
                                            ))}
                                        </div>
                                    ) : (
                                        <MissionBoard missions={missions.data ?? []} alerts={alerts.data ?? []} assets={assets.data ?? []} onSelectAlert={select} />
                                    )
                                ) : assets.isError ? (
                                    <ErrorState description={assets.error.message} />
                                ) : (
                                    <FleetList assets={assets.data ?? []} />
                                )}
                            </div>
                            <div className="flex-none border-t border-line px-4 py-3 text-xs text-fg-subtle">Select an incident to see nearby assets and assign a response.</div>
                        </>
                    )}
                </aside>
            </div>
            <PublicAlertDialog open={broadcast} onClose={() => setBroadcast(false)} alert={selected} />
        </Workspace>
    );
}

function MapChip({ label, value }: { label: string; value: string }) {
    return (
        <div className="rounded border border-line bg-surface/95 px-2.5 py-1.5 shadow-panel backdrop-blur">
            <div className="text-xs text-fg-subtle">{label}</div>
            <div className="font-mono text-md font-semibold text-fg tabular">{value}</div>
        </div>
    );
}

export default function TacticalPage() {
    return (
        <Suspense>
            <TacticalView />
        </Suspense>
    );
}
