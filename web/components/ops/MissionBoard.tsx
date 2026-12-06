'use client';

import React, { useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { ChevronRight, Clock, Truck, X } from 'lucide-react';
import { Alert, Asset, Mission } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { qk, request } from '@/lib/queries';
import { MISSION_FLOW, humanize, priorityKey, timeAgo } from '@/lib/format';
import { Badge, PriorityBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/ui/feedback';

const STEP_LABEL: Record<string, string> = { ASSIGNED: 'Assigned', EN_ROUTE: 'En route', ON_SITE: 'On site', COMPLETED: 'Completed' };
const NEXT_ACTION: Record<string, string> = { ASSIGNED: 'Mark en route', EN_ROUTE: 'Mark on site', ON_SITE: 'Complete' };

const norm = (s: string) => String(s || '').toUpperCase().replace(/[\s-]+/g, '_');

/** Active missions with a status stepper; advancing a step updates the API. */
export function MissionBoard({
    missions,
    alerts,
    assets,
    onSelectAlert,
}: {
    missions: Mission[];
    alerts: Alert[];
    assets: Asset[];
    onSelectAlert?: (id: string) => void;
}) {
    const { permissions } = useAuth();
    const qc = useQueryClient();
    // Agency officers may move their own missions forward; only command may abort.
    const canUpdate = can(permissions, 'updateMission');
    const canAbort = can(permissions, 'abortMission');
    const canCreate = can(permissions, 'createMission');
    const [confirmAbort, setConfirmAbort] = useState<string | null>(null);

    const advance = useMutation({
        mutationFn: async ({ id, status }: { id: string; status: string }) => {
            await request(`/api/v1/missions/${id}/status`, { method: 'PATCH', body: JSON.stringify({ status }) });
            return status;
        },
        onSuccess: (status) => {
            toast.success(status === 'ABORTED' ? 'Mission aborted; asset returned to service' : `Mission ${STEP_LABEL[status]?.toLowerCase() ?? humanize(status).toLowerCase()}`);
            qc.invalidateQueries({ queryKey: qk.missions });
            qc.invalidateQueries({ queryKey: qk.assets });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const alertById = useMemo(() => new Map(alerts.map((a) => [a.id, a])), [alerts]);
    const assetById = useMemo(() => new Map(assets.map((a) => [a.id, a])), [assets]);

    const sorted = useMemo(
        () =>
            [...missions].sort((a, b) => {
                const pa = priorityKey(a.priority);
                const pb = priorityKey(b.priority);
                return (pa === pb ? 0 : pa === 'CRITICAL' ? -1 : pb === 'CRITICAL' ? 1 : 0) || +new Date(b.dispatch_time) - +new Date(a.dispatch_time);
            }),
        [missions]
    );

    if (sorted.length === 0) {
        return (
            <EmptyState
                icon={<Truck className="h-5 w-5" />}
                title="No active missions"
                description={canCreate ? 'Assign an asset from an incident to start a mission.' : 'Missions assigned to your agency’s assets appear here.'}
            />
        );
    }

    return (
        <ul className="divide-y divide-line">
            {sorted.map((m) => {
                const status = norm(m.status);
                const step = MISSION_FLOW.indexOf(status as (typeof MISSION_FLOW)[number]);
                const alert = alertById.get(m.alert_id);
                const asset = assetById.get(m.asset_id);
                const next = step >= 0 && step < MISSION_FLOW.length - 1 ? MISSION_FLOW[step + 1] : null;
                const busy = advance.isPending && advance.variables?.id === m.id;
                return (
                    <li key={m.id} className="px-4 py-3">
                        <div className="flex items-center gap-2">
                            <PriorityBadge priority={m.priority} />
                            <span className="truncate text-sm font-medium text-fg">{asset?.call_sign || asset?.name || 'Asset'}</span>
                            <ChevronRight className="h-3.5 w-3.5 flex-none text-fg-subtle" />
                            <button
                                className="min-w-0 truncate text-sm text-fg-muted hover:text-fg hover:underline disabled:no-underline"
                                onClick={alert && onSelectAlert ? () => onSelectAlert(alert.id) : undefined}
                                disabled={!alert || !onSelectAlert}
                            >
                                {alert ? `${humanize(alert.alert_type)}${alert.lga_name ? `, ${alert.lga_name}` : ''}` : 'Incident outside current view'}
                            </button>
                        </div>

                        <ol className="mt-2.5 grid grid-cols-4 gap-1" aria-label="Mission progress">
                            {MISSION_FLOW.map((s, i) => (
                                <li key={s} className="min-w-0">
                                    <div className={cn('h-1 rounded-full', i <= step ? (i === step ? 'bg-accent' : 'bg-accent/50') : 'bg-raised')} />
                                    <div className={cn('mt-1 truncate text-xs', i === step ? 'font-medium text-fg' : 'text-fg-subtle')}>{STEP_LABEL[s]}</div>
                                </li>
                            ))}
                        </ol>
                        {status === 'ABORTED' && <Badge tone="danger" className="mt-2">Aborted</Badge>}

                        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-2 text-xs text-fg-subtle">
                            <span className="flex items-center gap-1 whitespace-nowrap">
                                <Clock className="h-3.5 w-3.5" /> Dispatched {timeAgo(m.dispatch_time)}
                            </span>
                            {typeof m.eta_minutes === 'number' && status !== 'ON_SITE' && <span className="whitespace-nowrap font-mono">ETA {m.eta_minutes} min</span>}
                            <span className="ml-auto flex items-center gap-1.5">
                                {canAbort && next && confirmAbort === m.id ? (
                                    <>
                                        <Button size="sm" variant="ghost" onClick={() => setConfirmAbort(null)}>
                                            Keep
                                        </Button>
                                        <Button
                                            size="sm"
                                            variant="danger"
                                            loading={busy}
                                            onClick={() => {
                                                setConfirmAbort(null);
                                                advance.mutate({ id: m.id, status: 'ABORTED' });
                                            }}
                                        >
                                            Confirm abort
                                        </Button>
                                    </>
                                ) : canAbort && next ? (
                                    <Button size="sm" variant="ghost" icon={<X className="h-3.5 w-3.5" />} disabled={busy} onClick={() => setConfirmAbort(m.id)}>
                                        Abort
                                    </Button>
                                ) : null}
                                {canUpdate && next && confirmAbort !== m.id && (
                                    <Button size="sm" variant="secondary" loading={busy} onClick={() => advance.mutate({ id: m.id, status: next })}>
                                        {NEXT_ACTION[status]}
                                    </Button>
                                )}
                            </span>
                        </div>
                    </li>
                );
            })}
        </ul>
    );
}
