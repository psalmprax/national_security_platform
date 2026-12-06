'use client';

import React, { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { cn } from '@/lib/cn';
import { Button } from './button';

function useEscape(open: boolean, onClose: () => void) {
    useEffect(() => {
        if (!open) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') onClose();
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [open, onClose]);
}

function useMounted() {
    const [m, setM] = useState(false);
    useEffect(() => setM(true), []);
    return m;
}

/** Centred modal dialog. Closes on Escape or backdrop click. */
export function Dialog({
    open,
    onClose,
    title,
    description,
    children,
    footer,
    size = 'md',
}: {
    open: boolean;
    onClose: () => void;
    title: React.ReactNode;
    description?: React.ReactNode;
    children?: React.ReactNode;
    footer?: React.ReactNode;
    size?: 'sm' | 'md' | 'lg';
}) {
    const mounted = useMounted();
    const panelRef = useRef<HTMLDivElement>(null);
    useEscape(open, onClose);

    useEffect(() => {
        if (open) panelRef.current?.querySelector<HTMLElement>('input, select, textarea, button')?.focus();
    }, [open]);

    if (!mounted || !open) return null;
    return createPortal(
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
            <div className="absolute inset-0 animate-fade-in bg-black/60 backdrop-blur-[2px]" onClick={onClose} aria-hidden />
            <div
                ref={panelRef}
                role="dialog"
                aria-modal="true"
                className={cn(
                    'relative flex max-h-[90vh] w-full animate-scale-in flex-col rounded-lg border border-line-strong bg-surface shadow-pop',
                    size === 'sm' ? 'max-w-sm' : size === 'lg' ? 'max-w-2xl' : 'max-w-lg'
                )}
            >
                <header className="flex items-start justify-between gap-4 border-b border-line px-5 py-4">
                    <div>
                        <h2 className="text-md font-semibold text-fg">{title}</h2>
                        {description && <p className="mt-0.5 text-sm text-fg-muted">{description}</p>}
                    </div>
                    <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close">
                        <X className="h-4 w-4" />
                    </Button>
                </header>
                <div className="min-h-0 overflow-y-auto px-5 py-4">{children}</div>
                {footer && <footer className="flex justify-end gap-2 border-t border-line px-5 py-3">{footer}</footer>}
            </div>
        </div>,
        document.body
    );
}

/** Right-hand detail drawer for inspecting a record without leaving the list. */
export function Drawer({
    open,
    onClose,
    title,
    subtitle,
    actions,
    children,
    footer,
    width = 'w-[480px]',
}: {
    open: boolean;
    onClose: () => void;
    title: React.ReactNode;
    subtitle?: React.ReactNode;
    actions?: React.ReactNode;
    children?: React.ReactNode;
    footer?: React.ReactNode;
    width?: string;
}) {
    const mounted = useMounted();
    useEscape(open, onClose);
    if (!mounted || !open) return null;
    return createPortal(
        <div className="fixed inset-0 z-40 flex justify-end">
            <div className="absolute inset-0 animate-fade-in bg-black/40" onClick={onClose} aria-hidden />
            <aside
                role="dialog"
                aria-modal="true"
                className={cn('relative flex h-full max-w-full animate-slide-in-right flex-col border-l border-line-strong bg-surface shadow-pop', width)}
            >
                <header className="flex items-start justify-between gap-3 border-b border-line px-5 py-4">
                    <div className="min-w-0">
                        <div className="truncate text-md font-semibold text-fg">{title}</div>
                        {subtitle && <div className="mt-1 text-sm text-fg-muted">{subtitle}</div>}
                    </div>
                    <div className="flex flex-none items-center gap-1">
                        {actions}
                        <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close">
                            <X className="h-4 w-4" />
                        </Button>
                    </div>
                </header>
                <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>
                {footer && <footer className="flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3">{footer}</footer>}
            </aside>
        </div>,
        document.body
    );
}
