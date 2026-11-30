'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Clock } from 'lucide-react';
import { cn } from '@/lib/cn';
import { CLASSIFICATION_META, classificationKey, formatDate } from '@/lib/format';
import { useAuth } from '@/lib/AuthContext';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/overlay';
import { useTheme } from './ThemeProvider';

/**
 * Classification banner. Data on screen is released up to the viewer's
 * clearance, so the banner marks the session at that level.
 */
export function ClassificationBanner() {
    const { user } = useAuth();
    const key = classificationKey(user?.clearance_level);
    const meta = CLASSIFICATION_META[key];
    return (
        <div className={cn('flex h-6 flex-none items-center justify-center gap-2 text-xs font-semibold uppercase tracking-[0.12em] text-white', meta.solid)} role="note">
            <span>{meta.label}</span>
            <span className="font-normal normal-case tracking-normal opacity-85">· Content released up to this level · Authorised personnel only · Activity is logged</span>
        </div>
    );
}

/** Faint tiled identity watermark over the workspace (deters photographed screens). */
export function Watermark() {
    const { user } = useAuth();
    const { watermark } = useTheme();
    const text = useMemo(() => {
        if (!user) return '';
        const who = user.full_name || 'User';
        const phone = user.phone_number ? `•••${user.phone_number.slice(-4)}` : '';
        return `${who} ${phone} · ${formatDate(new Date())}`;
    }, [user]);
    if (!watermark || !user) return null;

    const svg = `<svg xmlns='http://www.w3.org/2000/svg' width='420' height='220'><text x='0' y='120' transform='rotate(-22 210 110)' font-family='Inter, sans-serif' font-size='13' fill='rgb(127,140,160)'>${escapeXml(text)}</text></svg>`;
    return (
        <div
            aria-hidden
            className="pointer-events-none absolute inset-0 z-30 opacity-[0.05]"
            style={{ backgroundImage: `url("data:image/svg+xml;utf8,${encodeURIComponent(svg)}")` }}
        />
    );
}

function escapeXml(s: string) {
    return s.replace(/[<>&'"]/g, (c) => ({ '<': '&lt;', '>': '&gt;', '&': '&amp;', "'": '&apos;', '"': '&quot;' })[c] as string);
}

const IDLE_WARN_MS = 25 * 60 * 1000;
const IDLE_LOGOUT_MS = 30 * 60 * 1000;

/** Signs the user out after 30 minutes of inactivity, with a 5-minute warning. */
export function IdleTimeout() {
    const { logout } = useAuth();
    const last = useRef(Date.now());
    const [remaining, setRemaining] = useState<number | null>(null);

    useEffect(() => {
        const bump = () => {
            last.current = Date.now();
        };
        const events = ['mousedown', 'keydown', 'scroll', 'touchstart', 'pointermove'] as const;
        events.forEach((e) => window.addEventListener(e, bump, { passive: true }));
        const t = window.setInterval(() => {
            const idle = Date.now() - last.current;
            if (idle >= IDLE_LOGOUT_MS) {
                window.clearInterval(t);
                logout();
            } else if (idle >= IDLE_WARN_MS) {
                setRemaining(Math.ceil((IDLE_LOGOUT_MS - idle) / 1000));
            } else {
                setRemaining(null);
            }
        }, 1000);
        return () => {
            events.forEach((e) => window.removeEventListener(e, bump));
            window.clearInterval(t);
        };
    }, [logout]);

    if (remaining === null) return null;
    const mm = Math.floor(remaining / 60);
    const ss = String(remaining % 60).padStart(2, '0');
    return (
        <Dialog
            open
            onClose={() => {
                last.current = Date.now();
                setRemaining(null);
            }}
            size="sm"
            title={
                <span className="flex items-center gap-2">
                    <Clock className="h-4 w-4 text-warning" /> Session about to expire
                </span>
            }
            footer={
                <>
                    <Button variant="ghost" onClick={() => logout()}>
                        Sign out now
                    </Button>
                    <Button
                        variant="primary"
                        onClick={() => {
                            last.current = Date.now();
                            setRemaining(null);
                        }}
                    >
                        Stay signed in
                    </Button>
                </>
            }
        >
            <p className="text-sm text-fg-muted">
                For security, idle sessions are closed automatically. You will be signed out in{' '}
                <span className="font-mono font-semibold text-fg tabular">
                    {mm}:{ss}
                </span>
                .
            </p>
        </Dialog>
    );
}
