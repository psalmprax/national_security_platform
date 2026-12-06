'use client';

import React, { useEffect, useRef, useState } from 'react';
import { usePathname } from 'next/navigation';
import { LogOut, Moon, Search, Sun } from 'lucide-react';
import { cn } from '@/lib/cn';
import { useAuth } from '@/lib/AuthContext';
import { roleLabel } from '@/lib/roles';
import { formatClock, getDisplayTimeZone, timeAgo, zoneLabel } from '@/lib/format';
import { useDeployment } from '@/lib/deployment';
import { ClassificationBadge } from '@/components/ui/badge';
import { Kbd, LiveDot } from '@/components/ui/feedback';
import { Segmented } from '@/components/ui/tabs';
import { NAV } from './nav';
import { useLiveFeed } from './LiveFeed';
import { useTheme } from './ThemeProvider';

export function TopBar({ onOpenSearch }: { onOpenSearch: () => void }) {
    const pathname = usePathname() ?? '';
    const section = NAV.find((n) => pathname === n.href || pathname.startsWith(n.href + '/'));

    return (
        <header className="no-print flex h-14 flex-none items-center gap-4 border-b border-line bg-surface px-4">
            <div className="min-w-0 flex-1">
                <div className="truncate text-md font-semibold text-fg">{section?.label ?? 'Situation room'}</div>
            </div>

            <button
                onClick={onOpenSearch}
                className="hidden h-8 w-[300px] items-center gap-2 rounded border border-line-strong bg-canvas px-2.5 text-sm text-fg-subtle transition-colors hover:border-fg-subtle/60 hover:text-fg-muted md:flex"
            >
                <Search className="h-4 w-4" aria-hidden />
                <span className="flex-1 text-left">Search alerts, places, IDs</span>
                <Kbd>⌘K</Kbd>
            </button>

            <FeedStatus />
            <Clocks />
            <ThemeToggle />
            <UserMenu />
        </header>
    );
}

function FeedStatus() {
    const { state, lastEventAt } = useLiveFeed();
    const [, tick] = useState(0);
    useEffect(() => {
        const t = window.setInterval(() => tick((x) => x + 1), 15_000);
        return () => window.clearInterval(t);
    }, []);
    const label = state === 'live' ? 'Live' : state === 'connecting' ? 'Connecting' : 'Reconnecting';
    return (
        <div
            className="hidden items-center gap-2 rounded border border-line px-2.5 py-1 text-xs text-fg-muted lg:flex"
            title={lastEventAt ? `Last event ${timeAgo(lastEventAt)}` : 'No events received yet this session'}
        >
            <LiveDot tone={state === 'live' ? 'success' : state === 'connecting' ? 'neutral' : 'warning'} pulse={state === 'live'} />
            <span className="font-medium text-fg">{label}</span>
            {lastEventAt && <span className="text-fg-subtle">· {timeAgo(lastEventAt)}</span>}
        </div>
    );
}

function Clocks() {
    const [now, setNow] = useState<Date | null>(null);
    const deployment = useDeployment().data;
    useEffect(() => {
        setNow(new Date());
        const t = window.setInterval(() => setNow(new Date()), 1000);
        return () => window.clearInterval(t);
    }, []);
    if (!now) return <div className="hidden w-[188px] xl:block" />;
    return (
        <div className="hidden items-center gap-3 font-mono text-sm tabular xl:flex" aria-label="Clocks">
            <span title={deployment?.timezone ? `${deployment.country.name} (${deployment.timezone})` : 'Local time'}>
                <span className="mr-1 text-xs text-fg-subtle">{zoneLabel(getDisplayTimeZone(), now)}</span>
                <span className="text-fg">{formatClock(now)}</span>
            </span>
            <span title="Coordinated Universal Time">
                <span className="mr-1 text-xs text-fg-subtle">UTC</span>
                <span className="text-fg-muted">{formatClock(now, 'UTC')}</span>
            </span>
        </div>
    );
}

function ThemeToggle() {
    const { theme, setTheme } = useTheme();
    return (
        <button
            onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
            className="flex h-8 w-8 items-center justify-center rounded text-fg-muted hover:bg-raised hover:text-fg"
            aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
            title={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
        >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </button>
    );
}

export function initials(name?: string | null, fallback = '?') {
    const parts = (name || '').trim().split(/\s+/).filter(Boolean);
    if (parts.length === 0) return fallback;
    return (parts[0][0] + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase();
}

function UserMenu() {
    const { user, logout } = useAuth();
    const { theme, setTheme, watermark, setWatermark } = useTheme();
    const [open, setOpen] = useState(false);
    const ref = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) return;
        const onDown = (e: MouseEvent) => {
            if (!ref.current?.contains(e.target as Node)) setOpen(false);
        };
        const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
        document.addEventListener('mousedown', onDown);
        document.addEventListener('keydown', onKey);
        return () => {
            document.removeEventListener('mousedown', onDown);
            document.removeEventListener('keydown', onKey);
        };
    }, [open]);

    if (!user) return null;
    return (
        <div className="relative" ref={ref}>
            <button
                onClick={() => setOpen((o) => !o)}
                className="flex h-9 items-center gap-2 rounded pl-1 pr-2 hover:bg-raised"
                aria-haspopup="menu"
                aria-expanded={open}
            >
                <span className="flex h-7 w-7 items-center justify-center rounded-full bg-accent/15 text-xs font-semibold text-accent">
                    {initials(user.full_name, user.phone_number?.slice(-2))}
                </span>
                <span className="hidden text-left leading-tight lg:block">
                    <span className="block max-w-[140px] truncate text-sm font-medium text-fg">{user.full_name || user.phone_number}</span>
                    <span className="block text-xs text-fg-subtle">{roleLabel(user.role)}</span>
                </span>
            </button>

            {open && (
                <div role="menu" className="absolute right-0 top-11 z-40 w-[300px] animate-scale-in rounded-md border border-line-strong bg-overlay shadow-pop">
                    <div className="border-b border-line p-4">
                        <div className="text-sm font-semibold text-fg">{user.full_name || 'Unnamed user'}</div>
                        <div className="mt-0.5 font-mono text-xs text-fg-subtle">{user.phone_number}</div>
                        <div className="mt-3 flex items-center gap-2">
                            <span className="text-xs text-fg-muted">{roleLabel(user.role)}</span>
                            <ClassificationBadge level={user.clearance_level} />
                        </div>
                    </div>
                    <div className="space-y-3 border-b border-line p-4">
                        <div className="flex items-center justify-between">
                            <span className="text-sm text-fg-muted">Theme</span>
                            <Segmented
                                size="sm"
                                value={theme}
                                onChange={setTheme}
                                items={[
                                    { id: 'dark', label: 'Dark' },
                                    { id: 'light', label: 'Light' },
                                ]}
                            />
                        </div>
                        <label className="flex cursor-pointer items-center justify-between gap-3">
                            <span>
                                <span className="block text-sm text-fg-muted">Identity watermark</span>
                                <span className="block text-xs text-fg-subtle">Deters screenshots leaving the room</span>
                            </span>
                            <Switch checked={watermark} onChange={setWatermark} />
                        </label>
                    </div>
                    <div className="p-1.5">
                        <button
                            role="menuitem"
                            onClick={() => logout()}
                            className="flex h-9 w-full items-center gap-2 rounded px-2.5 text-sm text-fg-muted hover:bg-raised hover:text-fg"
                        >
                            <LogOut className="h-4 w-4" /> Sign out
                        </button>
                    </div>
                </div>
            )}
        </div>
    );
}

export function Switch({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label?: string }) {
    return (
        <button
            role="switch"
            aria-checked={checked}
            aria-label={label}
            onClick={() => onChange(!checked)}
            className={cn('relative h-5 w-9 flex-none rounded-full transition-colors', checked ? 'bg-accent' : 'bg-line-strong')}
        >
            <span className={cn('absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-[left]', checked ? 'left-[18px]' : 'left-0.5')} />
        </button>
    );
}
