'use client';

import React from 'react';
import { cn } from '@/lib/cn';

export interface TabItem<T extends string> {
    id: T;
    label: string;
    count?: number;
    icon?: React.ReactNode;
}

/** Underline tabs for switching views inside a section. */
export function Tabs<T extends string>({
    items,
    value,
    onChange,
    className,
}: {
    items: TabItem<T>[];
    value: T;
    onChange: (id: T) => void;
    className?: string;
}) {
    return (
        <div role="tablist" className={cn('flex items-center gap-1 overflow-x-auto border-b border-line', className)}>
            {items.map((t) => {
                const active = t.id === value;
                return (
                    <button
                        key={t.id}
                        role="tab"
                        aria-selected={active}
                        onClick={() => onChange(t.id)}
                        className={cn(
                            '-mb-px flex h-9 items-center gap-2 whitespace-nowrap border-b-2 px-3 text-sm font-medium transition-colors',
                            active ? 'border-accent text-fg' : 'border-transparent text-fg-muted hover:text-fg'
                        )}
                    >
                        {t.icon}
                        {t.label}
                        {t.count !== undefined && (
                            <span
                                className={cn(
                                    'rounded-sm px-1.5 font-mono text-xs tabular',
                                    active ? 'bg-accent/12 text-accent' : 'bg-raised text-fg-subtle'
                                )}
                            >
                                {t.count}
                            </span>
                        )}
                    </button>
                );
            })}
        </div>
    );
}

/** Compact pill switch for filters (e.g. All / Critical / Urgent). */
export function Segmented<T extends string>({
    items,
    value,
    onChange,
    className,
    size = 'md',
}: {
    items: { id: T; label: React.ReactNode }[];
    value: T;
    onChange: (id: T) => void;
    className?: string;
    size?: 'sm' | 'md';
}) {
    return (
        <div className={cn('inline-flex rounded border border-line bg-canvas p-0.5', className)} role="radiogroup">
            {items.map((i) => (
                <button
                    key={i.id}
                    role="radio"
                    aria-checked={i.id === value}
                    onClick={() => onChange(i.id)}
                    className={cn(
                        'rounded-sm px-2.5 font-medium transition-colors',
                        size === 'sm' ? 'h-6 text-xs' : 'h-7 text-sm',
                        i.id === value ? 'bg-raised text-fg shadow-panel' : 'text-fg-muted hover:text-fg'
                    )}
                >
                    {i.label}
                </button>
            ))}
        </div>
    );
}
