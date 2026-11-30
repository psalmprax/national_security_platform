'use client';

import React, { useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Check, MessageSquareWarning, Paperclip, X } from 'lucide-react';
import { AnonymousTip, verifyTip } from '@/lib/api';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { qk, useTips } from '@/lib/queries';
import { formatDateTime, humanize, timeAgo } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { SearchInput } from '@/components/ui/form';
import { Segmented } from '@/components/ui/tabs';

type Filter = 'pending' | 'verified' | 'rejected' | 'all';

/** Public tip line review queue. Tips are anonymous; review before acting. */
export function TipsBoard() {
    const { currentUserRole } = useAuth();
    const tips = useTips();
    const qc = useQueryClient();
    const [filter, setFilter] = useState<Filter>('pending');
    const [q, setQ] = useState('');
    const canReview = can(currentUserRole, 'reviewTips');

    const review = useMutation({
        mutationFn: async ({ id, status }: { id: string; status: 'verified' | 'rejected' }) => {
            if (!(await verifyTip(id, status))) throw new Error('Review was not saved');
            return status;
        },
        onSuccess: (status) => {
            toast.success(status === 'verified' ? 'Tip marked credible' : 'Tip dismissed');
            qc.invalidateQueries({ queryKey: qk.tips });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const counts = useMemo(() => {
        const c = { pending: 0, verified: 0, rejected: 0, all: 0 } as Record<Filter, number>;
        (tips.data ?? []).forEach((t) => {
            c.all += 1;
            const s = t.verification_status as Filter;
            if (s in c) c[s] += 1;
        });
        return c;
    }, [tips.data]);

    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (tips.data ?? [])
            .filter((t) => filter === 'all' || t.verification_status === filter)
            .filter((t) => !term || [t.tip_content, t.threat_type, t.location_description].some((f) => String(f || '').toLowerCase().includes(term)))
            .sort((a, b) => +new Date(b.created_at) - +new Date(a.created_at));
    }, [tips.data, filter, q]);

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
                <Segmented
                    value={filter}
                    onChange={setFilter}
                    items={[
                        { id: 'pending', label: `Awaiting review · ${counts.pending}` },
                        { id: 'verified', label: `Credible · ${counts.verified}` },
                        { id: 'rejected', label: `Dismissed · ${counts.rejected}` },
                        { id: 'all', label: 'All' },
                    ]}
                />
                <SearchInput value={q} onChange={setQ} placeholder="Search tips" className="ml-auto w-[240px]" />
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">
                {tips.isError ? (
                    <ErrorState description={tips.error.message} />
                ) : tips.isLoading ? (
                    <div className="space-y-2 p-4">
                        {[0, 1, 2].map((i) => (
                            <div key={i} className="skeleton h-24" />
                        ))}
                    </div>
                ) : rows.length === 0 ? (
                    <EmptyState
                        icon={<MessageSquareWarning className="h-5 w-5" />}
                        title={filter === 'pending' ? 'No tips awaiting review' : 'No tips match'}
                        description="Anonymous tips submitted by the public appear here for review."
                    />
                ) : (
                    <ul className="divide-y divide-line">
                        {rows.map((t) => (
                            <TipRow key={t.id} tip={t} canReview={canReview} busy={review.isPending && review.variables?.id === t.id} onReview={(status) => review.mutate({ id: t.id, status })} />
                        ))}
                    </ul>
                )}
            </div>
        </div>
    );
}

function TipRow({ tip, canReview, busy, onReview }: { tip: AnonymousTip; canReview: boolean; busy: boolean; onReview: (s: 'verified' | 'rejected') => void }) {
    const status = tip.verification_status;
    return (
        <li className="px-4 py-3.5">
            <div className="flex flex-wrap items-center gap-2">
                <Badge tone="info">{humanize(tip.threat_type) || 'Unspecified'}</Badge>
                {status === 'verified' && <Badge tone="success">Credible</Badge>}
                {status === 'rejected' && <Badge>Dismissed</Badge>}
                {(tip.media_urls?.length ?? 0) > 0 && (
                    <Badge>
                        <Paperclip className="h-3 w-3" /> {tip.media_urls!.length}
                    </Badge>
                )}
                <span className="ml-auto text-xs text-fg-subtle" title={formatDateTime(tip.created_at)}>
                    {timeAgo(tip.created_at)}
                </span>
            </div>
            <p className="mt-2 text-sm leading-relaxed text-fg">{tip.tip_content}</p>
            {tip.location_description && <p className="mt-1 text-xs text-fg-subtle">Location given: {tip.location_description}</p>}
            {canReview && status === 'pending' && (
                <div className="mt-3 flex gap-2">
                    <Button size="sm" variant="secondary" icon={<Check className="h-3.5 w-3.5" />} loading={busy} onClick={() => onReview('verified')}>
                        Mark credible
                    </Button>
                    <Button size="sm" variant="ghost" icon={<X className="h-3.5 w-3.5" />} disabled={busy} onClick={() => onReview('rejected')}>
                        Dismiss
                    </Button>
                </div>
            )}
        </li>
    );
}
