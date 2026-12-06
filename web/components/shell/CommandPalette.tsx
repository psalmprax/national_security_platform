'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useRouter } from 'next/navigation';
import { useQuery } from '@tanstack/react-query';
import { CornerDownLeft, MapPin, Search } from 'lucide-react';
import { cn } from '@/lib/cn';
import { useAuth } from '@/lib/AuthContext';
import { canAccess, sectionsFor } from '@/lib/roles';
import { request, useAlerts } from '@/lib/queries';
import { PRIORITY_META, humanize, priorityKey, shortId, timeAgo } from '@/lib/format';
import { Kbd, Spinner } from '@/components/ui/feedback';
import { NAV } from './nav';
import { useAdminLabels } from '@/lib/deployment';

interface Item {
    id: string;
    group: 'Go to' | 'Alerts';
    title: string;
    subtitle?: string;
    icon?: React.ReactNode;
    run: () => void;
}

/** ⌘K palette: jump to any section, or find an alert by type, place or ID. */
export function CommandPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
    const router = useRouter();
    const { permissions } = useAuth();
    const [q, setQ] = useState('');
    const labels = useAdminLabels();
    const [active, setActive] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const listRef = useRef<HTMLDivElement>(null);

    const canSeeAlerts = sectionsFor(permissions).some((s) => ['intelligence', 'tactical', 'strategic'].includes(s));
    const alerts = useAlerts({ enabled: open && canSeeAlerts });
    const term = q.trim().toLowerCase();

    // Full-text search on the server for longer queries.
    const server = useQuery({
        queryKey: ['search', term],
        queryFn: async () => {
            const data = await request<any>(`/api/v1/search/alerts?q=${encodeURIComponent(term)}`);
            return (data?.results ?? []) as any[];
        },
        enabled: open && canSeeAlerts && term.length >= 3,
        staleTime: 30_000,
    });

    const alertTarget = (id: string) => {
        if (canAccess(permissions, 'intelligence')) return `/intelligence?alert=${id}`;
        if (canAccess(permissions, 'tactical')) return `/tactical?alert=${id}`;
        return `/strategic?alert=${id}`;
    };

    const items: Item[] = useMemo(() => {
        const nav: Item[] = NAV.filter((n) => canAccess(permissions, n.id))
            .filter((n) => !term || n.label.toLowerCase().includes(term) || n.description.toLowerCase().includes(term))
            .map((n) => ({
                id: `nav-${n.id}`,
                group: 'Go to',
                title: n.label,
                subtitle: n.description,
                icon: <n.icon className="h-4 w-4" />,
                run: () => router.push(n.href),
            }));

        if (!term) return nav;

        const seen = new Set<string>();
        const local = (alerts.data ?? []).filter((a) =>
            [a.alert_type, a.lga_name, a.state_name, a.id, shortId(a.id), a.status].some((f) => String(f || '').toLowerCase().includes(term))
        );
        const fromServer = (server.data ?? []).map((r) => ({ ...r, alert_type: r.alert_type, created_at: r.created_at }));
        const merged = [...local, ...fromServer].filter((a) => {
            if (!a.id || seen.has(a.id)) return false;
            seen.add(a.id);
            return true;
        });

        const alertItems: Item[] = merged.slice(0, 8).map((a) => {
            const pk = priorityKey(a.priority_class);
            return {
                id: `alert-${a.id}`,
                group: 'Alerts',
                title: `${humanize(a.alert_type)} · ${shortId(a.id)}`,
                subtitle: [[a.lga_name, a.state_name].filter(Boolean).join(', '), timeAgo(a.created_at)].filter(Boolean).join(' · '),
                icon: <span className={cn('h-2 w-2 rounded-full', PRIORITY_META[pk].dot)} />,
                run: () => router.push(alertTarget(a.id)),
            };
        });
        return [...nav, ...alertItems];
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [term, alerts.data, server.data, permissions, router]);

    useEffect(() => {
        if (open) {
            setQ('');
            setActive(0);
            window.setTimeout(() => inputRef.current?.focus(), 0);
        }
    }, [open]);

    useEffect(() => setActive(0), [term]);

    useEffect(() => {
        listRef.current?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: 'nearest' });
    }, [active]);

    if (!open || typeof document === 'undefined') return null;

    const onKey = (e: React.KeyboardEvent) => {
        if (e.key === 'ArrowDown') {
            e.preventDefault();
            setActive((a) => Math.min(items.length - 1, a + 1));
        } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            setActive((a) => Math.max(0, a - 1));
        } else if (e.key === 'Enter') {
            e.preventDefault();
            const it = items[active];
            if (it) {
                it.run();
                onClose();
            }
        } else if (e.key === 'Escape') {
            onClose();
        }
    };

    let index = -1;
    const groups = ['Go to', 'Alerts'] as const;

    return createPortal(
        <div className="fixed inset-0 z-50 flex items-start justify-center px-4 pt-[12vh]">
            <div className="absolute inset-0 animate-fade-in bg-black/60 backdrop-blur-[2px]" onClick={onClose} aria-hidden />
            <div role="dialog" aria-modal="true" aria-label="Search" className="relative w-full max-w-xl animate-scale-in overflow-hidden rounded-lg border border-line-strong bg-overlay shadow-pop">
                <div className="flex items-center gap-2.5 border-b border-line px-4">
                    <Search className="h-4 w-4 text-fg-subtle" aria-hidden />
                    <input
                        ref={inputRef}
                        autoFocus
                        value={q}
                        onChange={(e) => setQ(e.target.value)}
                        onKeyDown={onKey}
                        placeholder={`Search alerts by type, ${labels.level2}, ${labels.level1.toLowerCase()} or ID — or jump to a section`}
                        className="h-12 flex-1 bg-transparent text-md text-fg placeholder:text-fg-subtle focus:outline-none"
                        aria-label="Search"
                    />
                    {server.isFetching && <Spinner />}
                </div>
                <div ref={listRef} className="max-h-[50vh] overflow-y-auto p-1.5">
                    {items.length === 0 && (
                        <div className="flex flex-col items-center py-10 text-sm text-fg-subtle">
                            <MapPin className="mb-2 h-5 w-5" />
                            No matches for “{q}”
                        </div>
                    )}
                    {groups.map((g) => {
                        const gi = items.filter((i) => i.group === g);
                        if (gi.length === 0) return null;
                        return (
                            <div key={g} className="mb-1">
                                <div className="eyebrow px-2.5 pb-1 pt-2">{g}</div>
                                {gi.map((it) => {
                                    index += 1;
                                    const i = index;
                                    return (
                                        <button
                                            key={it.id}
                                            data-index={i}
                                            onMouseEnter={() => setActive(i)}
                                            onClick={() => {
                                                it.run();
                                                onClose();
                                            }}
                                            className={cn(
                                                'flex w-full items-center gap-3 rounded px-2.5 py-2 text-left',
                                                active === i ? 'bg-raised text-fg' : 'text-fg-muted'
                                            )}
                                        >
                                            <span className="flex h-7 w-7 flex-none items-center justify-center rounded border border-line bg-surface text-fg-muted">
                                                {it.icon}
                                            </span>
                                            <span className="min-w-0 flex-1">
                                                <span className="block truncate text-sm font-medium text-fg">{it.title}</span>
                                                {it.subtitle && <span className="block truncate text-xs text-fg-subtle">{it.subtitle}</span>}
                                            </span>
                                            {active === i && <CornerDownLeft className="h-4 w-4 flex-none text-fg-subtle" />}
                                        </button>
                                    );
                                })}
                            </div>
                        );
                    })}
                </div>
                <div className="flex items-center gap-4 border-t border-line px-4 py-2 text-xs text-fg-subtle">
                    <span className="flex items-center gap-1.5">
                        <Kbd>↑</Kbd>
                        <Kbd>↓</Kbd> navigate
                    </span>
                    <span className="flex items-center gap-1.5">
                        <Kbd>↵</Kbd> open
                    </span>
                    <span className="flex items-center gap-1.5">
                        <Kbd>esc</Kbd> close
                    </span>
                </div>
            </div>
        </div>,
        document.body
    );
}
