import React from 'react';
import { cn } from '@/lib/cn';

type Tone = 'default' | 'critical' | 'urgent' | 'success' | 'accent';

const VALUE_TONE: Record<Tone, string> = {
    default: 'text-fg',
    critical: 'text-critical',
    urgent: 'text-urgent',
    success: 'text-success',
    accent: 'text-accent',
};

/** KPI tile. Every value shown here must come from real data. */
export function Stat({
    label,
    value,
    sub,
    tone = 'default',
    icon,
    loading,
    children,
    className,
}: {
    label: string;
    value: React.ReactNode;
    sub?: React.ReactNode;
    tone?: Tone;
    icon?: React.ReactNode;
    loading?: boolean;
    children?: React.ReactNode;
    className?: string;
}) {
    return (
        <div className={cn('flex min-w-0 flex-col rounded-md border border-line bg-surface px-4 py-3', className)}>
            <div className="flex items-center justify-between gap-2">
                <span className="truncate text-xs font-medium text-fg-muted">{label}</span>
                {icon && <span className="flex-none text-fg-subtle">{icon}</span>}
            </div>
            {loading ? (
                <div className="skeleton mt-2 h-7 w-20" />
            ) : (
                <div className={cn('mt-1 font-mono text-2xl font-semibold tracking-tight tabular', VALUE_TONE[tone])}>{value}</div>
            )}
            {sub && <div className="mt-0.5 truncate text-xs text-fg-subtle">{sub}</div>}
            {children}
        </div>
    );
}
