'use client';

import React, { useMemo } from 'react';
import { Truck } from 'lucide-react';
import { Asset } from '@/lib/api';
import { cn } from '@/lib/cn';
import { formatCoord, humanize, statusTone, timeAgo } from '@/lib/format';
import { StatusBadge } from '@/components/ui/badge';
import { EmptyState } from '@/components/ui/feedback';

export function fleetSummary(assets: Asset[]) {
    const s = { total: assets.length, available: 0, deployed: 0, unavailable: 0 };
    assets.forEach((a) => {
        const t = statusTone(a.status);
        if (t === 'success') s.available += 1;
        else if (t === 'info' || t === 'accent') s.deployed += 1;
        else s.unavailable += 1;
    });
    return s;
}

export function FleetList({ assets, onSelect, selectedId }: { assets: Asset[]; onSelect?: (id: string) => void; selectedId?: string | null }) {
    const sorted = useMemo(
        () => [...assets].sort((a, b) => (statusTone(a.status) === 'success' ? -1 : 1) - (statusTone(b.status) === 'success' ? -1 : 1) || a.name.localeCompare(b.name)),
        [assets]
    );
    if (sorted.length === 0) return <EmptyState icon={<Truck className="h-5 w-5" />} title="No assets registered" />;
    return (
        <ul className="divide-y divide-line">
            {sorted.map((a) => (
                <li key={a.id}>
                    <button
                        onClick={onSelect ? () => onSelect(a.id) : undefined}
                        className={cn('flex w-full items-center gap-3 px-4 py-2.5 text-left', onSelect && 'hover:bg-raised', selectedId === a.id && 'bg-accent/8')}
                    >
                        <span className="flex h-8 w-8 flex-none items-center justify-center rounded border border-line bg-raised text-fg-subtle">
                            <Truck className="h-4 w-4" />
                        </span>
                        <span className="min-w-0 flex-1">
                            <span className="flex items-center gap-2">
                                <span className="truncate text-sm font-medium text-fg">{a.call_sign || a.name}</span>
                                <span className="truncate text-xs text-fg-subtle">{humanize(a.type)}</span>
                            </span>
                            <span className="block truncate font-mono text-xs text-fg-subtle">
                                {formatCoord(a.latitude, a.longitude)} · {timeAgo(a.updated_at)}
                            </span>
                        </span>
                        <StatusBadge status={a.status} />
                    </button>
                </li>
            ))}
        </ul>
    );
}
