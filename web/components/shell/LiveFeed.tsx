'use client';

import React, { createContext, useContext, useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { API_BASE_URL, Alert, normalizeAlert } from '@/lib/api';
import { qk } from '@/lib/queries';
import { priorityKey, humanize } from '@/lib/format';

type FeedState = 'connecting' | 'live' | 'offline';

interface Ctx {
    state: FeedState;
    lastEventAt: number | null;
}

const LiveFeedContext = createContext<Ctx>({ state: 'connecting', lastEventAt: null });

/**
 * Subscribes to the server's alert stream and merges new alerts into the
 * shared alerts cache, so every view updates without polling. Reconnects
 * with backoff if the stream drops.
 */
export function LiveFeedProvider({ enabled, children }: { enabled: boolean; children: React.ReactNode }) {
    const qc = useQueryClient();
    const [state, setState] = useState<FeedState>('connecting');
    const [lastEventAt, setLastEventAt] = useState<number | null>(null);
    const retry = useRef(0);

    useEffect(() => {
        if (!enabled || typeof EventSource === 'undefined') {
            setState('offline');
            return;
        }
        let es: EventSource | null = null;
        let timer: number | undefined;
        let closed = false;

        const connect = () => {
            setState('connecting');
            es = new EventSource(`${API_BASE_URL}/api/v1/events/stream`, { withCredentials: true });
            es.onopen = () => {
                retry.current = 0;
                setState('live');
            };
            es.onmessage = (ev) => {
                let alert: Alert;
                try {
                    alert = normalizeAlert(JSON.parse(ev.data));
                } catch {
                    return;
                }
                if (!alert.id) return;
                setLastEventAt(Date.now());
                qc.setQueryData<Alert[]>(qk.alerts, (prev) => [alert, ...(prev ?? []).filter((a) => a.id !== alert.id)]);
                if (priorityKey(alert.priority_class) === 'CRITICAL') {
                    toast.error(`Critical: ${humanize(alert.alert_type)}`, {
                        description: [alert.lga_name, alert.state_name].filter(Boolean).join(', ') || alert.location,
                    });
                }
            };
            es.onerror = () => {
                es?.close();
                if (closed) return;
                setState('offline');
                const delay = Math.min(30_000, 1_000 * 2 ** retry.current++);
                timer = window.setTimeout(connect, delay);
            };
        };

        connect();
        return () => {
            closed = true;
            es?.close();
            if (timer) window.clearTimeout(timer);
        };
    }, [enabled, qc]);

    return <LiveFeedContext.Provider value={{ state, lastEventAt }}>{children}</LiveFeedContext.Provider>;
}

export const useLiveFeed = () => useContext(LiveFeedContext);
