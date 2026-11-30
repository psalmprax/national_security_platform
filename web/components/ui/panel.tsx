import React from 'react';
import { cn } from '@/lib/cn';

/** The basic container. Flat surface, hairline border, optional header. */
export function Panel({
    title,
    description,
    actions,
    children,
    className,
    bodyClassName,
    padded = true,
    as: Tag = 'section',
}: {
    title?: React.ReactNode;
    description?: React.ReactNode;
    actions?: React.ReactNode;
    children?: React.ReactNode;
    className?: string;
    bodyClassName?: string;
    padded?: boolean;
    as?: 'section' | 'div' | 'aside';
}) {
    return (
        <Tag className={cn('flex min-h-0 flex-col rounded-md border border-line bg-surface', className)}>
            {(title || actions) && (
                <header className="flex min-h-[44px] flex-none items-center justify-between gap-3 border-b border-line px-4 py-2">
                    <div className="min-w-0">
                        {title && <h2 className="truncate text-sm font-semibold text-fg">{title}</h2>}
                        {description && <p className="truncate text-xs text-fg-subtle">{description}</p>}
                    </div>
                    {actions && <div className="flex flex-none items-center gap-1.5">{actions}</div>}
                </header>
            )}
            <div className={cn('min-h-0 flex-1', padded && 'p-4', bodyClassName)}>{children}</div>
        </Tag>
    );
}

/** Page heading used at the top of every section. */
export function PageHeader({
    title,
    description,
    actions,
    eyebrow,
}: {
    title: React.ReactNode;
    description?: React.ReactNode;
    actions?: React.ReactNode;
    eyebrow?: React.ReactNode;
}) {
    return (
        <div className="flex flex-wrap items-end justify-between gap-4">
            <div className="min-w-0">
                {eyebrow && <div className="eyebrow mb-1">{eyebrow}</div>}
                <h1 className="text-xl font-semibold tracking-tight text-fg">{title}</h1>
                {description && <p className="mt-0.5 max-w-3xl text-sm text-fg-muted">{description}</p>}
            </div>
            {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
        </div>
    );
}

/** Label/value pair for detail views. */
export function Field({ label, children, mono, className }: { label: string; children: React.ReactNode; mono?: boolean; className?: string }) {
    return (
        <div className={cn('min-w-0', className)}>
            <dt className="text-xs text-fg-subtle">{label}</dt>
            <dd className={cn('mt-0.5 truncate text-sm text-fg', mono && 'font-mono')}>{children}</dd>
        </div>
    );
}

export function Divider({ className }: { className?: string }) {
    return <hr className={cn('border-line', className)} />;
}
