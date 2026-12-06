import React from 'react';
import { Lock } from 'lucide-react';
import { cn } from '@/lib/cn';
import {
    CLASSIFICATION_META,
    PRIORITY_META,
    Tone,
    classificationKey,
    humanize,
    priorityKey,
    statusTone,
} from '@/lib/format';

const TONES: Record<Tone, string> = {
    neutral: 'bg-fg-subtle/10 text-fg-muted border-line-strong',
    accent: 'bg-accent/12 text-accent border-accent/30',
    success: 'bg-success/12 text-success border-success/30',
    warning: 'bg-warning/12 text-warning border-warning/30',
    danger: 'bg-danger/12 text-danger border-danger/30',
    info: 'bg-info/12 text-info border-info/30',
    critical: 'bg-critical/12 text-critical border-critical/35',
    urgent: 'bg-urgent/12 text-urgent border-urgent/35',
    routine: 'bg-routine/12 text-routine border-routine/30',
};

export function Badge({
    tone = 'neutral',
    className,
    children,
    dot,
}: {
    tone?: Tone;
    className?: string;
    children: React.ReactNode;
    dot?: boolean;
}) {
    return (
        <span
            className={cn(
                'inline-flex h-5 items-center gap-1.5 whitespace-nowrap rounded-sm border px-1.5 text-xs font-medium',
                TONES[tone],
                className
            )}
        >
            {dot && <span className="h-1.5 w-1.5 rounded-full bg-current" aria-hidden />}
            {children}
        </span>
    );
}

export function PriorityBadge({ priority, className }: { priority: string | null | undefined; className?: string }) {
    const key = priorityKey(priority);
    const tone: Tone = key === 'CRITICAL' ? 'critical' : key === 'URGENT' ? 'urgent' : key === 'ROUTINE' ? 'routine' : 'neutral';
    return (
        <Badge tone={tone} dot className={className}>
            {PRIORITY_META[key].label}
        </Badge>
    );
}

export function StatusBadge({ status, className }: { status: string | null | undefined; className?: string }) {
    return (
        <Badge tone={statusTone(status)} className={className}>
            {humanize(status)}
        </Badge>
    );
}

/** Classification marking: a solid letter block plus the level name. */
export function ClassificationBadge({ level, compact, className }: { level: string | null | undefined; compact?: boolean; className?: string }) {
    const key = classificationKey(level);
    const meta = CLASSIFICATION_META[key];
    return (
        <span
            className={cn('inline-flex h-5 items-center overflow-hidden rounded-sm border border-line-strong text-xs font-semibold', meta.text, className)}
            title={`Classification: ${meta.label}`}
        >
            <span className={cn('flex h-full min-w-[20px] items-center justify-center px-1 font-mono text-xs text-white', meta.solid)}>{meta.short}</span>
            {!compact && <span className={cn('flex h-full items-center px-1.5', meta.bg)}>{meta.label}</span>}
        </span>
    );
}

export function EncryptedBadge() {
    return (
        <Badge tone="neutral">
            <Lock className="h-3 w-3" aria-hidden />
            Encrypted
        </Badge>
    );
}
