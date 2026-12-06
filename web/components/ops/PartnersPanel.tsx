'use client';

import React from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { request } from '@/lib/queries';
import { formatDateTime, humanize, timeAgo } from '@/lib/format';
import { PartnerIncident, usePartnerIncidents } from '@/lib/exchange';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';

/** Incidents partner deployments shared with this one. */
export function PartnersPanel() {
    const qc = useQueryClient();
    const list = usePartnerIncidents();
    const ack = useMutation({
        mutationFn: ({ id, status }: { id: string; status: string }) =>
            request<PartnerIncident>(`/api/v1/exchange/received/${id}/ack`, { method: 'POST', body: JSON.stringify({ status }) }),
        onSuccess: (_, v) => {
            toast.success(v.status === 'CLOSED' ? 'Closed; the partner is told' : 'Acknowledged; the partner is told');
            qc.invalidateQueries({ queryKey: ['exchange', 'received'] });
        },
        onError: (e: Error) => toast.error(e.message),
    });
    if (list.isError) return <ErrorState description={list.error.message} />;
    const rows = list.data ?? [];
    if (rows.length === 0) {
        return <EmptyState title={list.isLoading ? 'Loading…' : 'Nothing from partners'} description="Incidents neighbouring deployments share with you appear here." />;
    }
    return (
        <ul className="divide-y divide-line">
            {rows.map((r) => (
                <li key={r.id} className="space-y-1 px-4 py-3 text-sm">
                    <div className="flex items-center gap-2">
                        <Badge tone={r.status === 'NEW' ? 'urgent' : 'neutral'}>{humanize(r.status)}</Badge>
                        <span className="text-xs text-fg-subtle">
                            From {r.peer_name} ({r.peer_country}) · ref {r.ref}
                        </span>
                        <span className="ml-auto text-xs text-fg-subtle">{timeAgo(r.received_at)}</span>
                    </div>
                    <div className="font-medium text-fg">
                        {humanize(r.alert_type)} · {humanize(r.priority)}
                    </div>
                    <div className="text-xs text-fg-muted">
                        {r.place || (r.latitude != null ? `${r.latitude.toFixed(3)}, ${r.longitude?.toFixed(3)}` : 'No position')}
                        {r.precision_m > 0 && ` (to about ${r.precision_m / 1000} km)`} · {formatDateTime(r.occurred_at)}
                    </div>
                    {r.note && <p className="text-fg">“{r.note}”</p>}
                    {r.status !== 'CLOSED' && (
                        <div className="flex gap-2 pt-1">
                            {r.status === 'NEW' && (
                                <Button size="sm" variant="secondary" loading={ack.isPending && ack.variables?.id === r.id} onClick={() => ack.mutate({ id: r.id, status: 'ACKNOWLEDGED' })}>
                                    Acknowledge
                                </Button>
                            )}
                            <Button size="sm" variant="ghost" onClick={() => ack.mutate({ id: r.id, status: 'CLOSED' })}>
                                Close
                            </Button>
                        </div>
                    )}
                </li>
            ))}
        </ul>
    );
}
