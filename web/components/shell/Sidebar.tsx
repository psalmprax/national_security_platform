'use client';

import React, { useMemo } from 'react';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { PanelLeftClose, PanelLeftOpen } from 'lucide-react';
import { cn } from '@/lib/cn';
import { sectionsFor } from '@/lib/roles';
import { useAuth } from '@/lib/AuthContext';
import { useAlerts } from '@/lib/queries';
import { priorityKey } from '@/lib/format';
import { isOpen } from '@/lib/stats';
import { BrandLockup, BrandMark } from './Brand';
import { NAV } from './nav';

export function Sidebar({ collapsed, onToggle }: { collapsed: boolean; onToggle: () => void }) {
    const pathname = usePathname() ?? '';
    const { currentUserRole } = useAuth();
    const allowed = sectionsFor(currentUserRole);
    const items = NAV.filter((n) => allowed.includes(n.id));
    const alerts = useAlerts({ enabled: allowed.some((s) => s === 'intelligence' || s === 'tactical') });

    const openCritical = useMemo(
        () =>
            (alerts.data ?? []).filter((a) => priorityKey(a.priority_class) === 'CRITICAL' && isOpen(a)).length,
        [alerts.data]
    );

    const groups = ['Operations', 'Administration'] as const;
    // Show the open-critical count once, on the first operational section this role has.
    const badgeOn = (['intelligence', 'tactical'] as const).find((s) => allowed.includes(s));

    return (
        <nav
            aria-label="Main"
            className={cn(
                'no-print flex h-full flex-none flex-col border-r border-line bg-surface transition-[width] duration-200',
                collapsed ? 'w-[60px]' : 'w-[248px]'
            )}
        >
            <div className={cn('flex h-14 flex-none items-center border-b border-line', collapsed ? 'justify-center' : 'px-4')}>
                <Link href="/" aria-label="Home">
                    {collapsed ? <BrandMark /> : <BrandLockup />}
                </Link>
            </div>

            <div className="flex-1 overflow-y-auto px-2 py-3">
                {groups.map((g) => {
                    const groupItems = items.filter((i) => i.group === g);
                    if (groupItems.length === 0) return null;
                    return (
                        <div key={g} className="mb-4">
                            {!collapsed && <div className="eyebrow mb-1.5 px-2.5">{g}</div>}
                            <ul className="space-y-0.5">
                                {groupItems.map((item) => {
                                    const active = pathname === item.href || pathname.startsWith(item.href + '/');
                                    const badge = item.id === badgeOn ? openCritical : 0;
                                    const Icon = item.icon;
                                    return (
                                        <li key={item.id}>
                                            <Link
                                                href={item.href}
                                                title={collapsed ? item.label : undefined}
                                                aria-current={active ? 'page' : undefined}
                                                className={cn(
                                                    'relative flex h-9 items-center gap-2.5 rounded px-2.5 text-sm font-medium transition-colors',
                                                    active ? 'bg-raised text-fg' : 'text-fg-muted hover:bg-raised/60 hover:text-fg',
                                                    collapsed && 'justify-center px-0'
                                                )}
                                            >
                                                {active && <span className="absolute -left-2 top-1.5 h-6 w-[3px] rounded-r bg-accent" aria-hidden />}
                                                <Icon className={cn('h-[18px] w-[18px] flex-none', active ? 'text-accent' : '')} aria-hidden />
                                                {!collapsed && <span className="truncate">{item.label}</span>}
                                                {badge > 0 &&
                                                    (collapsed ? (
                                                        <span className="absolute right-2 top-1.5 h-2 w-2 rounded-full bg-critical" aria-label={`${badge} critical`} />
                                                    ) : (
                                                        <span
                                                            className="ml-auto rounded-sm bg-critical/15 px-1.5 font-mono text-xs font-semibold text-critical tabular"
                                                            title={`${badge} open critical alerts`}
                                                        >
                                                            {badge}
                                                        </span>
                                                    ))}
                                            </Link>
                                        </li>
                                    );
                                })}
                            </ul>
                        </div>
                    );
                })}
            </div>

            <div className={cn('flex-none border-t border-line p-2', collapsed && 'flex justify-center')}>
                <button
                    onClick={onToggle}
                    className={cn(
                        'flex h-8 items-center gap-2 rounded px-2.5 text-sm text-fg-subtle hover:bg-raised hover:text-fg',
                        collapsed ? 'w-9 justify-center px-0' : 'w-full'
                    )}
                    aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
                >
                    {collapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
                    {!collapsed && 'Collapse'}
                </button>
            </div>
        </nav>
    );
}
