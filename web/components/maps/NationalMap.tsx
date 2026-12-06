'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { cn } from '@/lib/cn';
import { Bounds, Geometry, dotGrid, fillView, geometryPath, inView, labelPoint, makeProjection, padBounds, placeLabels, roughSize, shortAreaName } from '@/lib/geo';
import { Area, Deployment, useAreas, useDeployment } from '@/lib/deployment';
import { PRIORITY_META, priorityKey } from '@/lib/format';

export interface MapPoint {
    id: string;
    lat: number;
    lon: number;
    priority?: string;
    label?: string;
    kind?: 'alert' | 'asset';
}

const W = 1000;

/**
 * National overview map drawn entirely in SVG: works offline, prints cleanly
 * and needs no map token. It draws whichever country this deployment serves
 * (its outline and, for signed-in users, its first-level areas), and plots
 * incidents at their reported coordinates.
 */
export function NationalMap({
    points,
    selectedId,
    onSelect,
    showAreas = true,
    className,
    legend = true,
    labelPx = 12,
}: {
    points: MapPoint[];
    selectedId?: string | null;
    onSelect?: (id: string) => void;
    /** Draw the country's first-level areas (needs a signed-in user). */
    showAreas?: boolean;
    className?: string;
    legend?: boolean;
    /** On-screen label size in pixels, kept constant however large the map renders. */
    labelPx?: number;
}) {
    const { data: deployment, isError, isLoading } = useDeployment();
    const { data: areas } = useAreas(1, { geometry: true, enabled: showAreas && !!deployment });

    if (!deployment) {
        return (
            <div className={cn('relative flex items-center justify-center bg-grid', className)} role="img" aria-label="Map">
                <span className="text-xs text-fg-subtle">{isLoading ? 'Loading map…' : isError ? 'Map unavailable: the server could not be reached' : 'Map unavailable'}</span>
            </div>
        );
    }
    return (
        <CountryMap
            deployment={deployment}
            areas={showAreas ? areas ?? [] : []}
            points={points}
            selectedId={selectedId}
            onSelect={onSelect}
            className={className}
            legend={legend}
            labelPx={labelPx}
        />
    );
}

function CountryMap({
    deployment,
    areas,
    points,
    selectedId,
    onSelect,
    className,
    legend,
    labelPx,
}: {
    deployment: Deployment;
    areas: Area[];
    points: MapPoint[];
    selectedId?: string | null;
    onSelect?: (id: string) => void;
    className?: string;
    legend: boolean;
    labelPx: number;
}) {
    const bounds = deployment.map.bounds as Bounds;
    const proj = useMemo(() => makeProjection(padBounds(bounds), W), [bounds]);
    const outline = deployment.outline as Geometry;
    const outlinePath = useMemo(() => geometryPath(outline, proj.project), [outline, proj]);
    const dots = useMemo(() => dotGrid(outline, bounds, 60), [outline, bounds]);
    const dotR = useMemo(() => Math.max(1.5, (W / 60) * 0.18), []);

    // The view fills the panel: the country in the middle, its neighbours
    // in the space around it.
    const svgRef = useRef<SVGSVGElement>(null);
    const [box, setBox] = useState<{ w: number; h: number }>({ w: 0, h: 0 });
    useEffect(() => {
        const el = svgRef.current;
        if (!el || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(([entry]) => {
            const { width, height } = entry.contentRect;
            if (width > 0 && height > 0) setBox({ w: width, h: height });
        });
        ro.observe(el);
        return () => ro.disconnect();
    }, []);
    const { viewBox, visible } = useMemo(() => fillView(proj, box.w, box.h), [proj, box]);
    const unitsPerPx = box.w > 0 ? viewBox[2] / box.w : 1.6;
    const labelSize = labelPx * unitsPerPx;
    // Lines and markers keep their on-screen size however much is in view.
    const px = unitsPerPx / 1.6;

    const neighbours = useMemo(
        () =>
            deployment.neighbours.map((n) => {
                const at = labelPoint(n.outline, visible);
                return { ...n, path: geometryPath(n.outline, proj.project), at: at ? proj.project(at[0], at[1]) : null };
            }),
        [deployment.neighbours, proj, visible],
    );

    // Areas with real borders are outlined; seeded placeholders get a marker.
    const drawn = useMemo(
        () =>
            areas.map((a) => {
                const bordered = !!a.geometry && a.source !== 'seed';
                const center = a.center ? proj.project(a.center[0], a.center[1]) : null;
                return { area: a, bordered, path: bordered ? geometryPath(a.geometry, proj.project) : '', center, weight: bordered ? roughSize(a.geometry) : 1 };
            }),
        [areas, proj],
    );
    const labels = useMemo(
        () =>
            placeLabels(
                [
                    ...drawn
                        .filter((d) => d.center)
                        .map((d) => ({ x: d.center![0], y: d.center![1], text: shortAreaName(d.area.name, deployment.labels.level1), weight: 1e6 + d.weight, id: d.area.id, neighbour: false })),
                    // Neighbours' names go wherever they fit after the country's own.
                    ...neighbours.filter((n) => n.at).map((n) => ({ x: n.at![0], y: n.at![1], text: n.name, weight: 0, id: `n-${n.iso2}`, neighbour: true })),
                ],
                labelSize,
                60,
            ),
        [drawn, neighbours, labelSize, deployment.labels.level1],
    );

    const { plotted, missing } = useMemo(() => {
        const plotted = points.filter((p) => inView(p.lon, p.lat, visible, 0));
        // Draw lower priorities first so critical incidents sit on top.
        plotted.sort((a, b) => rank(b) - rank(a));
        return { plotted, missing: points.length - plotted.length };
    }, [points, visible]);

    return (
        <div className={cn('relative', className)}>
            <svg
                ref={svgRef}
                viewBox={viewBox.map((v) => v.toFixed(1)).join(' ')}
                className="h-full w-full"
                role="img"
                aria-label={`Map of ${deployment.country.name} with reported incidents`}
            >
                <g aria-hidden>
                    {neighbours.map((n) => (
                        <path
                            key={n.iso2}
                            d={n.path}
                            fill="rgb(var(--map-land) / 0.07)"
                            fillRule="evenodd"
                            stroke="rgb(var(--map-land-strong))"
                            strokeOpacity={0.45}
                            strokeWidth={1 * px}
                            strokeLinejoin="round"
                            data-neighbour={n.iso2}
                        />
                    ))}
                    {dots.map(([lon, lat], i) => {
                        const [x, y] = proj.project(lon, lat);
                        return <circle key={i} cx={x} cy={y} r={dotR} fill="rgb(var(--map-land-strong))" opacity={0.7} />;
                    })}
                    <path d={outlinePath} fill="rgb(var(--map-land) / 0.25)" fillRule="evenodd" stroke="rgb(var(--map-land-strong))" strokeWidth={2 * px} strokeLinejoin="round" />
                </g>

                <g aria-hidden>
                    {drawn.map((d) =>
                        d.bordered ? (
                            <path key={d.area.id} d={d.path} fill="none" stroke="rgb(var(--map-land-strong))" strokeOpacity={0.9} strokeWidth={1.4 * px} strokeLinejoin="round" />
                        ) : d.center ? (
                            <rect key={d.area.id} x={d.center[0] - 3} y={d.center[1] - 3} width={6} height={6} fill="rgb(var(--fg-subtle))" />
                        ) : null,
                    )}
                    {labels.map((l) => (
                        <text
                            key={l.id}
                            x={l.x}
                            y={l.y + labelSize * 0.35}
                            textAnchor="middle"
                            fontSize={l.neighbour ? labelSize * 0.92 : labelSize}
                            fontWeight={l.neighbour ? 400 : 500}
                            fill="rgb(var(--fg-subtle))"
                            opacity={l.neighbour ? 0.75 : 1}
                            fontStyle={l.neighbour ? 'italic' : undefined}
                            style={{ fontFamily: 'var(--font-sans, Inter), sans-serif', paintOrder: 'stroke' }}
                            stroke="rgb(var(--canvas) / 0.7)"
                            strokeWidth={labelSize * 0.25}
                        >
                            {l.text}
                        </text>
                    ))}
                </g>

                <g>
                    {plotted.map((p) => {
                        const [x, y] = proj.project(p.lon, p.lat);
                        const selected = p.id === selectedId;
                        const s = px;
                        if (p.kind === 'asset') {
                            return (
                                <g key={`a-${p.id}`} onClick={onSelect ? () => onSelect(p.id) : undefined} className={onSelect ? 'cursor-pointer' : undefined}>
                                    <title>{p.label}</title>
                                    <rect x={x - 7 * s} y={y - 7 * s} width={14 * s} height={14 * s} transform={`rotate(45 ${x} ${y})`} fill="rgb(var(--accent))" stroke="rgb(var(--canvas))" strokeWidth={2 * s} />
                                </g>
                            );
                        }
                        const key = priorityKey(p.priority);
                        const color = PRIORITY_META[key].hex;
                        const r = (key === 'CRITICAL' ? 10 : key === 'URGENT' ? 8.5 : 7) * s;
                        return (
                            <g key={p.id} onClick={onSelect ? () => onSelect(p.id) : undefined} className={onSelect ? 'cursor-pointer' : undefined}>
                                <title>{p.label}</title>
                                {key === 'CRITICAL' && (
                                    <circle cx={x} cy={y} r={r} fill={color} opacity={0.5}>
                                        <animate attributeName="r" from={r} to={r * 3.2} dur="2s" repeatCount="indefinite" />
                                        <animate attributeName="opacity" from="0.45" to="0" dur="2s" repeatCount="indefinite" />
                                    </circle>
                                )}
                                {selected && <circle cx={x} cy={y} r={r + 9 * s} fill="none" stroke="rgb(var(--fg))" strokeWidth={2.5 * s} />}
                                <circle cx={x} cy={y} r={r} fill={color} stroke="rgb(var(--canvas))" strokeWidth={2.5 * s} />
                            </g>
                        );
                    })}
                </g>
            </svg>

            {legend && (
                <div className="pointer-events-none absolute bottom-2 left-2 flex flex-wrap items-center gap-x-3 gap-y-1 rounded border border-line bg-surface/90 px-2.5 py-1.5 text-xs text-fg-muted backdrop-blur-sm">
                    {(['CRITICAL', 'URGENT', 'ROUTINE'] as const).map((k) => (
                        <span key={k} className="flex items-center gap-1.5">
                            <span className={cn('h-2 w-2 rounded-full', PRIORITY_META[k].dot)} />
                            {PRIORITY_META[k].label}
                        </span>
                    ))}
                    {points.some((p) => p.kind === 'asset') && (
                        <span className="flex items-center gap-1.5">
                            <span className="h-2 w-2 rotate-45 bg-accent" />
                            Asset
                        </span>
                    )}
                    {missing > 0 && <span className="text-fg-subtle">· {missing} with no position or beyond this view</span>}
                </div>
            )}
        </div>
    );
}

function rank(p: MapPoint) {
    if (p.kind === 'asset') return -1;
    return { CRITICAL: 0, URGENT: 1, ROUTINE: 2, UNKNOWN: 3 }[priorityKey(p.priority)];
}
