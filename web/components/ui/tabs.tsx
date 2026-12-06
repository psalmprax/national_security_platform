'use client';

import React from 'react';
import { cn } from '@/lib/cn';

export interface TabItem<T extends string> {
    id: T;
    label: string;
    count?: number;
    icon?: React.ReactNode;
}

function handleRovingKeyDown<T extends string>(
    event: React.KeyboardEvent<HTMLButtonElement>,
    items: { id: T }[],
    index: number,
    onChange: (id: T) => void,
    role: 'tab' | 'radio',
) {
    if (!items.length) return;
    let nextIndex: number | undefined;
    if (event.key === 'Home') nextIndex = 0;
    else if (event.key === 'End') nextIndex = items.length - 1;
    else if (event.key === 'ArrowRight' || (role === 'radio' && event.key === 'ArrowDown')) {
        nextIndex = (index + 1) % items.length;
    } else if (event.key === 'ArrowLeft' || (role === 'radio' && event.key === 'ArrowUp')) {
        nextIndex = (index - 1 + items.length) % items.length;
    }
    if (nextIndex === undefined) return;
    event.preventDefault();
    onChange(items[nextIndex].id);
    event.currentTarget.parentElement
        ?.querySelectorAll<HTMLButtonElement>(`[role="${role}"]`)[nextIndex]
        ?.focus();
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
            {items.map((t, index) => {
                const active = t.id === value;
                return (
                    <button
                        key={t.id}
                        role="tab"
                        aria-selected={active}
                        tabIndex={active || (index === 0 && !items.some((item) => item.id === value)) ? 0 : -1}
                        onClick={() => onChange(t.id)}
                        onKeyDown={(event) => handleRovingKeyDown(event, items, index, onChange, 'tab')}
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
            {items.map((i, index) => (
                <button
                    key={i.id}
                    role="radio"
                    aria-checked={i.id === value}
                    tabIndex={i.id === value || (index === 0 && !items.some((item) => item.id === value)) ? 0 : -1}
                    onClick={() => onChange(i.id)}
                    onKeyDown={(event) => handleRovingKeyDown(event, items, index, onChange, 'radio')}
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
