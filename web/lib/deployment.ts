'use client';

/**
 * The country this deployment serves, from GET /api/v1/deployment (public,
 * so the sign-in page can show it too): its name, map, outline, the names of
 * its administrative levels, its time zone and dialling code.
 */

import { useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { Bounds, Geometry, LonLat } from './geo';
import { setDisplayTimeZone } from './format';
import { ApiError, request } from './queries';

export interface AdminLabels {
    level1: string;
    level1_plural: string;
    level2: string;
    level2_plural: string;
}

export interface Deployment {
    country: { iso2: string; iso3: string; name: string };
    map: { center: LonLat; bounds: Bounds; style_url?: string; worldview?: string };
    /** Countries around the map, clipped to it, drawn faintly on the offline map. */
    neighbours: { iso2: string; name: string; outline: Geometry }[];
    outline: Geometry;
    outline_source: string;
    labels: AdminLabels;
    areas: { level1: number; level2: number; sources: string[] };
    language: string;
    tenant: string;
    timezone: string;
    calling_code?: number;
    /** Whether the traditional-ruler role and its hierarchy are used here. */
    traditional_rulers: boolean;
    /** The national ID check offered at registration, if any (e.g. Nigeria's NIN). */
    identity?: {
        code: string;
        label: string;
        length: number;
        authority?: string;
        example?: string;
        pattern?: string;
        numeric?: boolean;
        max_length?: number;
        verifiable?: boolean;
    };
    privacy: { law?: string; authority?: string; contact?: string };
}

export interface Area {
    id: string;
    name: string;
    code?: string;
    level: 1 | 2;
    parent_id?: string;
    parent_name?: string;
    /** "seed" areas are placeholders (small squares around capitals), not borders. */
    source?: string;
    center?: LonLat;
    geometry?: Geometry;
}

/** Used until the deployment has loaded, and if it cannot be read. */
export const GENERIC_LABELS: AdminLabels = { level1: 'Region', level1_plural: 'Regions', level2: 'District', level2_plural: 'Districts' };

export function normalizeDeployment(d: any): Deployment | null {
    if (!d || !d.country?.name || !Array.isArray(d.map?.bounds) || d.map.bounds.length !== 4) return null;
    return {
        country: d.country,
        map: { center: d.map.center, bounds: d.map.bounds, style_url: d.map.style_url || undefined, worldview: d.map.worldview || undefined },
        neighbours: Array.isArray(d.neighbours) ? d.neighbours.filter((n: any) => n?.outline && n?.name) : [],
        outline: d.outline,
        outline_source: d.outline_source || '',
        labels: { ...GENERIC_LABELS, ...(d.labels || {}) },
        areas: { level1: d.areas?.level1 ?? 0, level2: d.areas?.level2 ?? 0, sources: d.areas?.sources ?? [] },
        language: d.language || 'en',
        tenant: d.tenant || '',
        timezone: d.timezone || '',
        calling_code: d.calling_code || undefined,
        traditional_rulers: d.traditional_rulers === true,
        identity: d.identity?.code ? d.identity : undefined,
        privacy: d.privacy && typeof d.privacy === 'object' ? d.privacy : {},
    };
}

export function useDeployment() {
    return useQuery<Deployment | null, ApiError>({
        queryKey: ['deployment'],
        queryFn: async () => normalizeDeployment(await request('/api/v1/deployment')),
        staleTime: 10 * 60_000,
        refetchOnWindowFocus: false,
    });
}

export function useAdminLabels(): AdminLabels {
    return useDeployment().data?.labels ?? GENERIC_LABELS;
}

/** The deployment's administrative areas (signed-in users only). */
export function useAreas(level: 1 | 2, opts: { geometry?: boolean; enabled?: boolean } = {}) {
    return useQuery<Area[], ApiError>({
        queryKey: ['geo-areas', level, !!opts.geometry],
        queryFn: async () => {
            const d = await request<any>(`/api/v1/geo/areas?level=${level}${opts.geometry ? '&geometry=1' : ''}`);
            return Array.isArray(d?.areas) ? d.areas : [];
        },
        staleTime: 10 * 60_000,
        refetchOnWindowFocus: false,
        enabled: opts.enabled ?? true,
    });
}

/** International phone placeholder for the deployment's country, e.g. "+233 …". */
export function phonePlaceholder(d: Deployment | null | undefined): string {
    return d?.calling_code ? `+${d.calling_code} …` : '+…';
}

/** Shows every time in the deployment's time zone once it is known. */
export function DeploymentEffects() {
    const { data } = useDeployment();
    useEffect(() => {
        if (data) setDisplayTimeZone(data.timezone || undefined);
    }, [data]);
    return null;
}

/**
 * A level name as it reads inside a sentence: "Districts" becomes
 * "districts", but acronyms stay as they are ("LGAs", "CDs").
 */
export function inSentence(name: string): string {
    const first = name.split(/\s+/)[0] ?? '';
    if (/^[A-Z]{2,}s?$/.test(first)) return name;
    return name.charAt(0).toLowerCase() + name.slice(1);
}
