'use client';

import React, { useCallback } from 'react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { Alert } from '@/lib/api';
import { Drawer } from '@/components/ui/overlay';
import { EmptyState } from '@/components/ui/feedback';
import { AlertActions, AlertDetail, AlertSubtitle, AlertTitle } from './AlertDetail';

/** Selected alert lives in the URL (?alert=ID) so views are linkable and back-button friendly. */
export function useSelectedAlert() {
    const search = useSearchParams()?.toString() ?? '';
    const router = useRouter();
    const pathname = usePathname() ?? '';
    const selectedId = new URLSearchParams(search).get('alert');

    const select = useCallback(
        (id: string | null) => {
            const next = new URLSearchParams(search);
            if (id) next.set('alert', id);
            else next.delete('alert');
            const qs = next.toString();
            router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
        },
        [search, pathname, router]
    );

    return { selectedId, select };
}

export function AlertDrawer({ alerts, selectedId, onClose }: { alerts: Alert[]; selectedId: string | null; onClose: () => void }) {
    const alert = selectedId ? alerts.find((a) => a.id === selectedId) : undefined;
    if (!selectedId) return null;
    if (!alert) {
        return (
            <Drawer open onClose={onClose} title="Alert not in the current window">
                <EmptyState
                    title="This alert is not among the latest reports"
                    description="The dashboard loads the most recent reports from the API. Older alerts can be found through search."
                />
            </Drawer>
        );
    }
    return (
        <Drawer
            open
            onClose={onClose}
            title={<AlertTitle alert={alert} />}
            subtitle={<AlertSubtitle alert={alert} />}
            footer={<AlertActions alert={alert} />}
            width="w-[520px]"
        >
            <AlertDetail alert={alert} />
        </Drawer>
    );
}
