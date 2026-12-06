'use client';

import { useCallback } from 'react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';

/** Keeps the active tab in the URL (?tab=…) so views can be linked and restored. */
export function useTabParam<T extends string>(allowed: readonly T[], fallback: T): [T, (t: T) => void] {
    const search = useSearchParams()?.toString() ?? '';
    const router = useRouter();
    const pathname = usePathname() ?? '';
    const raw = new URLSearchParams(search).get('tab') as T | null;
    const tab = raw && allowed.includes(raw) ? raw : fallback;

    const setTab = useCallback(
        (t: T) => {
            const next = new URLSearchParams(search);
            if (t === fallback) next.delete('tab');
            else next.set('tab', t);
            next.delete('alert');
            const qs = next.toString();
            router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
        },
        [search, pathname, router, fallback]
    );

    return [tab, setTab];
}
