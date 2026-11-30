'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { cn } from '@/lib/cn';
import { BOUNDS, NIGERIA_OUTLINE, STATE_CAPITALS, dotGrid, makeProjection } from '@/lib/geo';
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
const proj = makeProjection(W);
const DOTS = dotGrid(0.2);
const OUTLINE_PATH =
    NIGERIA_OUTLINE.map(([lon, lat], i) => {
        const [x, y] = proj.project(lon, lat);
        return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
    }).join(' ') + ' Z';

const LABELLED = new Set(['Abuja', 'Ikeja', 'Kano', 'Port Harcourt', 'Maiduguri', 'Sokoto', 'Ibadan', 'Enugu', 'Jos', 'Yola', 'Kaduna', 'Calabar']);

function inBounds(p: MapPoint) {
    return (
        Number.isFinite(p.lat) &&
        Number.isFinite(p.lon) &&
        !(p.lat === 0 && p.lon === 0) &&
        p.lon >= BOUNDS.minLon - 1 &&
        p.lon <= BOUNDS.maxLon + 1 &&
        p.lat >= BOUNDS.minLat - 1 &&
        p.lat <= BOUNDS.maxLat + 1
    );
}

/**
 * National overview map drawn entirely in SVG: works offline, prints cleanly
 * and needs no map token. Incidents are plotted at their reported coordinates.
 */
export function NationalMap({
    points,
    selectedId,
    onSelect,
    showCapitals = true,
    className,
    legend = true,
    labelPx = 12,
}: {
    points: MapPoint[];
    selectedId?: string | null;
    onSelect?: (id: string) => void;
    showCapitals?: boolean;
    className?: string;
    legend?: boolean;
    /** On-screen label size in pixels, kept constant however large the map renders. */
    labelPx?: number;
}) {
    const svgRef = useRef<SVGSVGElement>(null);
    const [unitsPerPx, setUnitsPerPx] = useState(1.6);
    useEffect(() => {
        const el = svgRef.current;
        if (!el || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(([entry]) => {
            const { width, height } = entry.contentRect;
            // viewBox is scaled with "meet": the limiting dimension decides the scale.
            const rendered = Math.min(width, (height * W) / proj.height);
            if (rendered > 0) setUnitsPerPx(W / rendered);
        });
        ro.observe(el);
        return () => ro.disconnect();
    }, []);
    const labelSize = labelPx * unitsPerPx;

    const { plotted, missing } = useMemo(() => {
        const plotted = points.filter(inBounds);
        // Draw lower priorities first so critical incidents sit on top.
        plotted.sort((a, b) => rank(b) - rank(a));
        return { plotted, missing: points.length - plotted.length };
    }, [points]);

    return (
        <div className={cn('relative', className)}>
            <svg ref={svgRef} viewBox={`0 0 ${W} ${proj.height.toFixed(0)}`} className="h-full w-full" role="img" aria-label="Map of Nigeria with reported incidents">
                <g aria-hidden>
                    {DOTS.map(([lon, lat], i) => {
                        const [x, y] = proj.project(lon, lat);
                        return <circle key={i} cx={x} cy={y} r={3} fill="rgb(var(--map-land-strong))" opacity={0.7} />;
                    })}
                    <path d={OUTLINE_PATH} fill="rgb(var(--map-land) / 0.25)" stroke="rgb(var(--map-land-strong))" strokeWidth={2} strokeLinejoin="round" />
                </g>

                {showCapitals && (
                    <g aria-hidden>
                        {STATE_CAPITALS.map((c) => {
                            const [x, y] = proj.project(c.lon, c.lat);
                            const isAbuja = c.capital === 'Abuja';
                            return (
                                <g key={c.code}>
                                    {isAbuja ? (
                                        <rect x={x - 6} y={y - 6} width={12} height={12} transform={`rotate(45 ${x} ${y})`} fill="rgb(var(--fg-muted))" />
                                    ) : (
                                        <rect x={x - 3} y={y - 3} width={6} height={6} fill="rgb(var(--fg-subtle))" />
                                    )}
                                    {LABELLED.has(c.capital) && (
                                        <text
                                            x={x + labelSize * 0.55}
                                            y={y + labelSize * 0.35}
                                            fontSize={isAbuja ? labelSize * 1.1 : labelSize}
                                            fontWeight={isAbuja ? 600 : 500}
                                            fill={isAbuja ? 'rgb(var(--fg-muted))' : 'rgb(var(--fg-subtle))'}
                                            style={{ fontFamily: 'var(--font-sans, Inter), sans-serif' }}
                                        >
                                            {c.capital === 'Ikeja' ? 'Lagos' : c.capital}
                                        </text>
                                    )}
                                </g>
                            );
                        })}
                    </g>
                )}

                <g>
                    {plotted.map((p) => {
                        const [x, y] = proj.project(p.lon, p.lat);
                        const selected = p.id === selectedId;
                        if (p.kind === 'asset') {
                            return (
                                <g key={`a-${p.id}`} onClick={onSelect ? () => onSelect(p.id) : undefined} className={onSelect ? 'cursor-pointer' : undefined}>
                                    <title>{p.label}</title>
                                    <rect x={x - 7} y={y - 7} width={14} height={14} transform={`rotate(45 ${x} ${y})`} fill="rgb(var(--accent))" stroke="rgb(var(--canvas))" strokeWidth={2} />
                                </g>
                            );
                        }
                        const key = priorityKey(p.priority);
                        const color = PRIORITY_META[key].hex;
                        const r = key === 'CRITICAL' ? 10 : key === 'URGENT' ? 8.5 : 7;
                        return (
                            <g key={p.id} onClick={onSelect ? () => onSelect(p.id) : undefined} className={onSelect ? 'cursor-pointer' : undefined}>
                                <title>{p.label}</title>
                                {key === 'CRITICAL' && (
                                    <circle cx={x} cy={y} r={r} fill={color} opacity={0.5}>
                                        <animate attributeName="r" from={r} to={r * 3.2} dur="2s" repeatCount="indefinite" />
                                        <animate attributeName="opacity" from="0.45" to="0" dur="2s" repeatCount="indefinite" />
                                    </circle>
                                )}
                                {selected && <circle cx={x} cy={y} r={r + 9} fill="none" stroke="rgb(var(--fg))" strokeWidth={2.5} />}
                                <circle cx={x} cy={y} r={r} fill={color} stroke="rgb(var(--canvas))" strokeWidth={2.5} />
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
                    {missing > 0 && <span className="text-fg-subtle">· {missing} without coordinates</span>}
                </div>
            )}
        </div>
    );
}

function rank(p: MapPoint) {
    if (p.kind === 'asset') return -1;
    return { CRITICAL: 0, URGENT: 1, ROUTINE: 2, UNKNOWN: 3 }[priorityKey(p.priority)];
}
