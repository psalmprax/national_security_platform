'use client';

import React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Megaphone, Rss } from 'lucide-react';
import { ApiError, request } from '@/lib/queries';
import { formatDateTime, formatNumber, timeAgo } from '@/lib/format';
import { PublicWarning, warningActive } from '@/lib/warnings';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';

export function useWarnings() {
    return useQuery<PublicWarning[], ApiError>({
        queryKey: ['warnings'],
        queryFn: async () => {
            const d = await request<any>('/api/v1/warnings');
            return Array.isArray(d?.warnings) ? d.warnings : [];
        },
        refetchInterval: 30_000,
    });
}

const SEVERITY_TONE: Record<string, 'critical' | 'urgent' | 'warning' | 'neutral'> = {
    Extreme: 'critical',
    Severe: 'urgent',
    Moderate: 'warning',
};

/** Recent public warnings: this deployment's own and those received in CAP. */
export function WarningsPanel({ canIssue, onNew }: { canIssue: boolean; onNew: () => void }) {
    const qc = useQueryClient();
    const list = useWarnings();
    const cancel = useMutation({
        mutationFn: (id: string) => request(`/api/v1/warnings/${id}/cancel`, { method: 'POST' }),
        onSuccess: () => {
            toast.success('Warning withdrawn', { description: 'Phones remove it, and the CAP feed carries the cancellation.' });
            qc.invalidateQueries({ queryKey: ['warnings'] });
        },
        onError: (e: Error) => toast.error(e.message),
    });
    const now = Date.now();
    return (
        <div className="flex h-full flex-col">
            <div className="flex flex-none items-center justify-between gap-2 px-4 py-3">
                <a href="/api/v1/cap/alerts" target="_blank" rel="noreferrer" className="flex items-center gap-1 text-xs text-fg-subtle hover:text-fg hover:underline">
                    <Rss className="h-3.5 w-3.5" /> CAP feed
                </a>
                {canIssue && (
                    <Button size="sm" variant="primary" icon={<Megaphone className="h-3.5 w-3.5" />} onClick={onNew}>
                        New warning
                    </Button>
                )}
            </div>
            {list.isError ? (
                <ErrorState description={list.error.message} />
            ) : (list.data ?? []).length === 0 ? (
                <EmptyState title={list.isLoading ? 'Loading…' : 'No public warnings'} description="Warnings sent from here, and those received from other agencies' CAP feeds, appear here." />
            ) : (
                <ul className="divide-y divide-line">
                    {(list.data ?? []).map((w) => {
                        const active = warningActive(w, now);
                        return (
                            <li key={w.id} className="space-y-1 px-4 py-3 text-sm">
                                <div className="flex items-center gap-2">
                                    <Badge tone={active ? SEVERITY_TONE[w.severity] ?? 'neutral' : 'neutral'}>{w.severity}</Badge>
                                    {w.status !== 'Actual' && <Badge tone="info">{w.status}</Badge>}
                                    {w.source === 'CAP' && <Badge>From {w.sender_name || w.sender}</Badge>}
                                    <span className="ml-auto text-xs text-fg-subtle">{timeAgo(w.sent)}</span>
                                </div>
                                <div className="font-medium text-fg">{w.headline || w.event}</div>
                                <div className="text-xs text-fg-subtle">
                                    {w.area_desc} ·{' '}
                                    {w.cancelled_at
                                        ? `withdrawn ${formatDateTime(w.cancelled_at)}`
                                        : active
                                          ? `in force until ${formatDateTime(w.expires)}`
                                          : `expired ${formatDateTime(w.expires)}`}
                                    {w.source === 'LOCAL' && w.delivered_count > 0 && ` · ${formatNumber(w.delivered_count)} phones notified`}
                                </div>
                                {canIssue && active && w.source === 'LOCAL' && (
                                    <Button size="sm" variant="ghost" loading={cancel.isPending && cancel.variables === w.id} onClick={() => cancel.mutate(w.id)}>
                                        Withdraw
                                    </Button>
                                )}
                            </li>
                        );
                    })}
                </ul>
            )}
        </div>
    );
}
