'use client';

import React from 'react';
import { BadgeCheck, RadioTower } from 'lucide-react';
import { Alert } from '@/lib/api';
import { cn } from '@/lib/cn';
import { PRIORITY_META, humanize, priorityKey, shortId, timeAgo } from '@/lib/format';
import { stateOf } from '@/lib/stats';

/** Compact, scannable incident row used in queues and side panels. */
export function AlertListItem({ alert, selected, onSelect }: { alert: Alert; selected?: boolean; onSelect?: (id: string) => void }) {
    const pk = priorityKey(alert.priority_class);
    const meta = PRIORITY_META[pk];
    const place = [alert.lga_name && alert.lga_name !== 'Unknown' ? alert.lga_name : null, stateOf(alert)].filter(Boolean).join(', ');
    return (
        <button
            onClick={onSelect ? () => onSelect(alert.id) : undefined}
            className={cn(
                'group relative flex w-full items-start gap-3 px-4 py-3 text-left transition-colors',
                selected ? 'bg-accent/8' : 'hover:bg-raised'
            )}
            aria-current={selected ? 'true' : undefined}
        >
            <span className={cn('absolute inset-y-0 left-0 w-[3px]', meta.dot, pk === 'ROUTINE' || pk === 'UNKNOWN' ? 'opacity-40' : '')} aria-hidden />
            <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                    <span className={cn('text-xs font-semibold uppercase tracking-wide', meta.text)}>{meta.label}</span>
                    <span className="truncate text-sm font-medium text-fg">{humanize(alert.alert_type)}</span>
                    {alert.verification_count > 0 && <BadgeCheck className="h-3.5 w-3.5 flex-none text-success" aria-label="Verified" />}
                    {String(alert.location_source || '').toUpperCase() === 'SENSOR' && (
                        <RadioTower className="h-3.5 w-3.5 flex-none text-info" aria-label="Opened by field sensors" />
                    )}
                </div>
                <div className="mt-0.5 flex items-center gap-2 text-xs text-fg-subtle">
                    <span className="truncate">{place || 'Location unresolved'}</span>
                    <span aria-hidden>·</span>
                    <span className="font-mono">{shortId(alert.id)}</span>
                </div>
            </div>
            <span className="flex-none whitespace-nowrap pt-0.5 text-xs text-fg-subtle">{timeAgo(alert.created_at)}</span>
        </button>
    );
}

export function AlertList({
    alerts,
    selectedId,
    onSelect,
    className,
}: {
    alerts: Alert[];
    selectedId?: string | null;
    onSelect?: (id: string) => void;
    className?: string;
}) {
    return (
        <ul className={cn('divide-y divide-line', className)}>
            {alerts.map((a) => (
                <li key={a.id}>
                    <AlertListItem alert={a} selected={a.id === selectedId} onSelect={onSelect} />
                </li>
            ))}
        </ul>
    );
}
