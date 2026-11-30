import React from 'react';
import { AlertTriangle, Inbox, Loader2 } from 'lucide-react';
import { cn } from '@/lib/cn';

export function EmptyState({
    icon,
    title,
    description,
    action,
    className,
}: {
    icon?: React.ReactNode;
    title: string;
    description?: React.ReactNode;
    action?: React.ReactNode;
    className?: string;
}) {
    return (
        <div className={cn('flex flex-col items-center justify-center px-6 py-10 text-center', className)}>
            <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-md border border-line bg-raised text-fg-subtle">
                {icon ?? <Inbox className="h-5 w-5" />}
            </div>
            <p className="text-sm font-medium text-fg">{title}</p>
            {description && <p className="mt-1 max-w-sm text-sm text-fg-subtle">{description}</p>}
            {action && <div className="mt-4">{action}</div>}
        </div>
    );
}

export function ErrorState({ title = 'Could not load data', description, action }: { title?: string; description?: React.ReactNode; action?: React.ReactNode }) {
    return (
        <EmptyState icon={<AlertTriangle className="h-5 w-5 text-warning" />} title={title} description={description} action={action} />
    );
}

export function Spinner({ className }: { className?: string }) {
    return <Loader2 className={cn('h-4 w-4 animate-spin text-fg-subtle', className)} aria-label="Loading" />;
}

/** Steady dot with an optional pulse ring to indicate a live feed. */
export function LiveDot({ tone = 'success', pulse = true, className }: { tone?: 'success' | 'warning' | 'danger' | 'neutral'; pulse?: boolean; className?: string }) {
    const color = tone === 'success' ? 'bg-success' : tone === 'warning' ? 'bg-warning' : tone === 'danger' ? 'bg-danger' : 'bg-fg-subtle';
    return (
        <span className={cn('relative inline-flex h-2 w-2 flex-none', className)} aria-hidden>
            {pulse && <span className={cn('absolute inset-0 rounded-full animate-pulse-ring', color)} />}
            <span className={cn('relative inline-flex h-2 w-2 rounded-full', color)} />
        </span>
    );
}

export function Kbd({ children }: { children: React.ReactNode }) {
    return (
        <kbd className="inline-flex h-5 min-w-[20px] items-center justify-center rounded-sm border border-line-strong bg-raised px-1 font-mono text-xs text-fg-muted">
            {children}
        </kbd>
    );
}

/** Inline notice for honest caveats (e.g. "decryption service not connected"). */
export function Notice({
    tone = 'info',
    icon,
    title,
    children,
    className,
}: {
    tone?: 'info' | 'warning' | 'danger' | 'neutral';
    icon?: React.ReactNode;
    title?: React.ReactNode;
    children?: React.ReactNode;
    className?: string;
}) {
    const tones = {
        info: 'border-info/30 bg-info/8 text-info',
        warning: 'border-warning/30 bg-warning/8 text-warning',
        danger: 'border-danger/30 bg-danger/8 text-danger',
        neutral: 'border-line-strong bg-raised text-fg-muted',
    } as const;
    return (
        <div className={cn('flex gap-2.5 rounded border px-3 py-2.5 text-sm', tones[tone], className)}>
            {icon && <span className="mt-0.5 flex-none">{icon}</span>}
            <div className="min-w-0">
                {title && <div className="font-medium">{title}</div>}
                {children && <div className={cn(title ? 'mt-0.5' : '', 'text-fg-muted')}>{children}</div>}
            </div>
        </div>
    );
}
