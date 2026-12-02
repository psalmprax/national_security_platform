'use client';

import React, { useMemo, useState } from 'react';
import { UserRound } from 'lucide-react';
import { MissingPerson } from '@/lib/api';
import { useMissingPersons } from '@/lib/queries';
import { formatDate, humanize, timeAgo } from '@/lib/format';
import { StatusBadge } from '@/components/ui/badge';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { SearchInput } from '@/components/ui/form';
import { Segmented } from '@/components/ui/tabs';

type Filter = 'MISSING' | 'FOUND' | 'all';

export function MissingPersonsRegister() {
    const persons = useMissingPersons();
    const [q, setQ] = useState('');
    const [filter, setFilter] = useState<Filter>('MISSING');

    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (persons.data ?? [])
            .filter((p) => filter === 'all' || String(p.status).toUpperCase() === filter)
            .filter((p) => !term || `${p.full_name} ${p.description}`.toLowerCase().includes(term))
            .sort((a, b) => +new Date(b.last_seen || b.created_at) - +new Date(a.last_seen || a.created_at));
    }, [persons.data, q, filter]);

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
                <Segmented
                    value={filter}
                    onChange={setFilter}
                    items={[
                        { id: 'MISSING', label: 'Missing' },
                        { id: 'FOUND', label: 'Found' },
                        { id: 'all', label: 'All' },
                    ]}
                />
                <SearchInput value={q} onChange={setQ} placeholder="Search name or description" className="ml-auto w-[260px]" />
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-4">
                {persons.isError ? (
                    <ErrorState description={persons.error.message} />
                ) : persons.isLoading ? (
                    <div className="grid grid-cols-1 gap-3 md:grid-cols-2 2xl:grid-cols-3">
                        {[0, 1, 2].map((i) => (
                            <div key={i} className="skeleton h-28" />
                        ))}
                    </div>
                ) : rows.length === 0 ? (
                    <EmptyState icon={<UserRound className="h-5 w-5" />} title="No records" description="Reports filed through the platform appear here." />
                ) : (
                    <div className="grid grid-cols-1 gap-3 md:grid-cols-2 2xl:grid-cols-3">
                        {rows.map((p) => (
                            <PersonCard key={p.id} person={p} />
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}

function PersonCard({ person: p }: { person: MissingPerson }) {
    return (
        <article className="flex gap-3 rounded-md border border-line bg-raised/40 p-3">
            <div className="flex h-20 w-16 flex-none items-center justify-center overflow-hidden rounded bg-raised">
                {p.photo_url ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img src={p.photo_url} alt={p.full_name} className="h-full w-full object-cover" />
                ) : (
                    <UserRound className="h-6 w-6 text-fg-subtle" aria-hidden />
                )}
            </div>
            <div className="min-w-0 flex-1">
                <div className="flex items-start justify-between gap-2">
                    <h3 className="truncate text-sm font-semibold text-fg">{p.full_name}</h3>
                    <StatusBadge status={p.status} />
                </div>
                <div className="mt-0.5 text-xs text-fg-subtle">
                    {[p.age ? `${p.age} yrs` : null, p.gender ? humanize(p.gender) : null].filter(Boolean).join(' · ')}
                </div>
                <p className="mt-1.5 line-clamp-2 text-sm text-fg-muted">{p.description || 'No description provided.'}</p>
                <div className="mt-1.5 text-xs text-fg-subtle">
                    Last seen {formatDate(p.last_seen)} · reported {timeAgo(p.created_at)}
                </div>
            </div>
        </article>
    );
}
