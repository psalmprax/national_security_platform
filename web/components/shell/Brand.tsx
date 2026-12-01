'use client';

import React from 'react';
import { cn } from '@/lib/cn';
import { useDeployment } from '@/lib/deployment';

/**
 * Product mark: a shield carrying three bars. Deliberately not the coat of arms — the platform is not an
 * official government mark.
 */
export function BrandMark({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 32 32" className={cn('h-7 w-7', className)} aria-hidden>
            <path d="M16 2.5 4.5 6.5v8.6c0 7.2 4.9 12.7 11.5 14.4 6.6-1.7 11.5-7.2 11.5-14.4V6.5L16 2.5Z" fill="rgb(var(--accent))" opacity="0.14" />
            <path
                d="M16 2.5 4.5 6.5v8.6c0 7.2 4.9 12.7 11.5 14.4 6.6-1.7 11.5-7.2 11.5-14.4V6.5L16 2.5Z"
                fill="none"
                stroke="rgb(var(--accent))"
                strokeWidth="1.6"
                strokeLinejoin="round"
            />
            <rect x="10" y="10" width="3.4" height="11" rx="0.6" fill="rgb(var(--accent))" />
            <rect x="14.3" y="10" width="3.4" height="11" rx="0.6" fill="rgb(var(--fg))" opacity="0.9" />
            <rect x="18.6" y="10" width="3.4" height="11" rx="0.6" fill="rgb(var(--accent))" />
        </svg>
    );
}

export function BrandLockup({ compact, className }: { compact?: boolean; className?: string }) {
    const country = useDeployment().data?.country.name;
    return (
        <div className={cn('flex items-center gap-2.5', className)}>
            <BrandMark />
            {!compact && (
                <div className="leading-tight">
                    <div className="text-sm font-semibold tracking-tight text-fg">National Security Platform</div>
                    <div className="text-xs text-fg-subtle">Situation room{country ? ` · ${country}` : ''}</div>
                </div>
            )}
        </div>
    );
}
