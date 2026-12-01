'use client';

import React, { useEffect, useRef, useState } from 'react';
import type mapboxgl from 'mapbox-gl';
import 'mapbox-gl/dist/mapbox-gl.css';
import { Layers, WifiOff } from 'lucide-react';
import { cn } from '@/lib/cn';
import { Bounds, fitBoundsFor } from '@/lib/geo';
import { useDeployment } from '@/lib/deployment';
import { usesWorldview, withWorldview } from '@/lib/mapStyle';
import { priorityKey } from '@/lib/format';
import { useTheme } from '@/components/shell/ThemeProvider';
import { MapPoint, NationalMap } from './NationalMap';

const TOKEN = process.env.NEXT_PUBLIC_MAPBOX_TOKEN || '';

const STYLES = {
    dark: 'mapbox://styles/mapbox/dark-v11',
    light: 'mapbox://styles/mapbox/light-v11',
    satellite: 'mapbox://styles/mapbox/satellite-streets-v12',
} as const;

// Mapbox needs literal colours; these mirror the --critical/--urgent/--routine tokens.
const COLORS = { CRITICAL: '#F04438', URGENT: '#F79009', ROUTINE: '#6392F0', UNKNOWN: '#707C8C', ASSET: '#3DDC97' };

function toGeoJSON(points: MapPoint[]): GeoJSON.FeatureCollection {
    return {
        type: 'FeatureCollection',
        features: points
            .filter((p) => Number.isFinite(p.lat) && Number.isFinite(p.lon) && !(p.lat === 0 && p.lon === 0))
            .map((p) => ({
                type: 'Feature',
                geometry: { type: 'Point', coordinates: [p.lon, p.lat] },
                properties: {
                    id: p.id,
                    kind: p.kind || 'alert',
                    priority: p.kind === 'asset' ? 'ASSET' : priorityKey(p.priority),
                    label: p.label || '',
                },
            })),
    };
}

/**
 * Street-level operational map (Mapbox). Falls back to the offline national
 * map when no token is configured or the map service cannot be reached.
 */
export function MapView({
    points,
    selectedId,
    onSelect,
    className,
}: {
    points: MapPoint[];
    selectedId?: string | null;
    onSelect?: (id: string) => void;
    className?: string;
}) {
    const { theme } = useTheme();
    const { data: deployment } = useDeployment();
    const deploymentRef = useRef(deployment);
    deploymentRef.current = deployment;
    const haveDeployment = !!deployment;
    const container = useRef<HTMLDivElement>(null);
    const map = useRef<mapboxgl.Map | null>(null);
    const [ready, setReady] = useState(false);
    const [failed, setFailed] = useState(!TOKEN);
    const [satellite, setSatellite] = useState(false);
    const onSelectRef = useRef(onSelect);
    onSelectRef.current = onSelect;
    const pointsRef = useRef(points);
    pointsRef.current = points;

    // A deployment may name its own style (local-language labels, its own tiles).
    const style = satellite ? STYLES.satellite : deployment?.map.style_url || (theme === 'light' ? STYLES.light : STYLES.dark);

    // Create the map once the deployment's country is known, opening on it.
    // Mapbox (≈450 KB) is only downloaded when a token is configured.
    useEffect(() => {
        const dep = deploymentRef.current;
        if (!TOKEN || !container.current || map.current || !dep) return;
        let cancelled = false;
        let loaded = false;
        let m: mapboxgl.Map | null = null;
        const timeout = window.setTimeout(() => {
            if (!loaded) setFailed(true);
        }, 12_000);

        import('mapbox-gl')
            .then(({ default: mapbox }) => {
                if (cancelled || !container.current) return;
                mapbox.accessToken = TOKEN;
                m = new mapbox.Map({
                    container: container.current,
                    style,
                    center: dep.map.center,
                    bounds: fitBoundsFor(dep.map.bounds as Bounds),
                    fitBoundsOptions: { padding: 24 },
                    // How disputed borders are drawn (newer styles read this;
                    // classic ones are adjusted on style.load below).
                    ...(dep.map.worldview ? { worldview: dep.map.worldview } : {}),
                    attributionControl: true,
                });
                map.current = m;
                m.addControl(new mapbox.NavigationControl({ showCompass: false }), 'top-right');
                wire(m);
            })
            .catch(() => setFailed(true));

        const wire = (m: mapboxgl.Map) => {
            m.on('error', () => {
                if (!loaded) setFailed(true);
            });
            m.on('style.load', () => {
                loaded = true;
                applyWorldview(m, deploymentRef.current?.map.worldview);
                addLayers(m, pointsRef.current);
                setReady(true);
            });
            m.on('click', 'nsp-points', (e) => {
                const id = e.features?.[0]?.properties?.id;
                if (id && onSelectRef.current) onSelectRef.current(String(id));
            });
            m.on('mouseenter', 'nsp-points', () => (m.getCanvas().style.cursor = 'pointer'));
            m.on('mouseleave', 'nsp-points', () => (m.getCanvas().style.cursor = ''));
        };

        return () => {
            cancelled = true;
            window.clearTimeout(timeout);
            m?.remove();
            map.current = null;
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [haveDeployment]);

    // Switch style on theme / satellite change (layers are re-added on style.load).
    useEffect(() => {
        if (map.current && ready) {
            setReady(false);
            map.current.setStyle(style);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [style]);

    // Push data updates.
    useEffect(() => {
        const src = map.current?.getSource('nsp-points') as mapboxgl.GeoJSONSource | undefined;
        if (ready && src) src.setData(toGeoJSON(points));
    }, [points, ready]);

    // Highlight and fly to the selection.
    useEffect(() => {
        const m = map.current;
        if (!m || !ready) return;
        m.setFilter('nsp-selected', ['==', ['get', 'id'], selectedId || '']);
        const p = selectedId ? points.find((x) => x.id === selectedId) : null;
        if (p && Number.isFinite(p.lat) && !(p.lat === 0 && p.lon === 0)) {
            m.flyTo({ center: [p.lon, p.lat], zoom: Math.max(m.getZoom(), 9), speed: 1.4 });
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [selectedId, ready]);

    if (failed) {
        return (
            <div className={cn('overflow-hidden', className)}>
                <div className="relative flex h-full w-full items-center justify-center bg-grid p-6">
                    <NationalMap points={points} selectedId={selectedId} onSelect={onSelect} className="h-full w-full" />
                    <div className="absolute right-3 top-3 flex items-center gap-1.5 rounded border border-line bg-surface/90 px-2 py-1 text-xs text-fg-muted">
                        <WifiOff className="h-3.5 w-3.5" aria-hidden />
                        {TOKEN ? 'Map service unreachable — offline map' : 'Offline map (no Mapbox token)'}
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className={cn('overflow-hidden', className)}>
          <div className="relative h-full w-full">
            <div ref={container} className="absolute inset-0" />
            {!ready && <div className="absolute inset-0 bg-grid" aria-hidden />}
            <button
                onClick={() => setSatellite((s) => !s)}
                className="absolute left-3 top-3 flex h-8 items-center gap-1.5 rounded border border-line-strong bg-surface/95 px-2.5 text-sm text-fg-muted hover:text-fg"
                aria-pressed={satellite}
            >
                <Layers className="h-4 w-4" aria-hidden />
                {satellite ? 'Satellite' : 'Streets'}
            </button>
          </div>
        </div>
    );
}

/** Draws disputed borders from the deployment's point of view in classic styles. */
function applyWorldview(m: mapboxgl.Map, worldview: string | undefined) {
    if (!worldview) return;
    for (const layer of m.getStyle()?.layers ?? []) {
        const filter = (layer as { filter?: unknown }).filter;
        if (usesWorldview(filter)) {
            try {
                m.setFilter(layer.id, withWorldview(filter, worldview) as mapboxgl.FilterSpecification);
            } catch {
                /* a layer this style does not let us filter: leave it */
            }
        }
    }
}

function addLayers(m: mapboxgl.Map, points: MapPoint[]) {
    if (m.getSource('nsp-points')) return;
    m.addSource('nsp-points', { type: 'geojson', data: toGeoJSON(points) });
    const color: mapboxgl.Expression = [
        'match',
        ['get', 'priority'],
        'CRITICAL', COLORS.CRITICAL,
        'URGENT', COLORS.URGENT,
        'ROUTINE', COLORS.ROUTINE,
        'ASSET', COLORS.ASSET,
        COLORS.UNKNOWN,
    ];
    m.addLayer({
        id: 'nsp-halo',
        type: 'circle',
        source: 'nsp-points',
        filter: ['==', ['get', 'priority'], 'CRITICAL'],
        paint: { 'circle-radius': 16, 'circle-color': COLORS.CRITICAL, 'circle-opacity': 0.18 },
    });
    m.addLayer({
        id: 'nsp-points',
        type: 'circle',
        source: 'nsp-points',
        paint: {
            'circle-radius': ['match', ['get', 'priority'], 'CRITICAL', 7, 'URGENT', 6, 'ASSET', 5, 5],
            'circle-color': color,
            'circle-stroke-width': 1.5,
            'circle-stroke-color': '#0A0D12',
        },
    });
    m.addLayer({
        id: 'nsp-selected',
        type: 'circle',
        source: 'nsp-points',
        filter: ['==', ['get', 'id'], ''],
        paint: { 'circle-radius': 13, 'circle-color': 'rgba(0,0,0,0)', 'circle-stroke-width': 2, 'circle-stroke-color': '#FFFFFF' },
    });
}
