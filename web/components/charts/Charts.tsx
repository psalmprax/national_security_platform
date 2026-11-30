'use client';

import React from 'react';
import { cn } from '@/lib/cn';
import { formatNumber } from '@/lib/format';

export interface StackedBar {
    label: string;
    title?: string;
    segments: { value: number; className: string; name: string }[];
}

/**
 * Vertical stacked column chart (e.g. incidents per hour by priority).
 * Pure SVG-free flexbox so it stays crisp and themeable.
 */
export function ColumnChart({
    bars,
    height = 160,
    tickEvery = 3,
    className,
}: {
    bars: StackedBar[];
    height?: number;
    tickEvery?: number;
    className?: string;
}) {
    const max = Math.max(1, ...bars.map((b) => b.segments.reduce((s, x) => s + x.value, 0)));
    const niceMax = niceCeil(max);
    const gridLines = [niceMax, niceMax / 2, 0];

    return (
        <div className={cn('flex gap-2', className)}>
            <div className="flex flex-none flex-col justify-between pb-5 text-right font-mono text-xs text-fg-subtle tabular" style={{ height }}>
                {gridLines.map((g) => (
                    <span key={g} className="leading-none">
                        {formatNumber(g)}
                    </span>
                ))}
            </div>
            <div className="relative min-w-0 flex-1">
                <div className="absolute inset-x-0 top-0 flex flex-col justify-between" style={{ height: height - 20 }} aria-hidden>
                    {gridLines.map((g) => (
                        <div key={g} className="border-t border-dashed border-line" />
                    ))}
                </div>
                <div className="relative flex items-end gap-[3px]" style={{ height: height - 20 }}>
                    {bars.map((b, i) => {
                        const total = b.segments.reduce((s, x) => s + x.value, 0);
                        return (
                            <div
                                key={i}
                                className="group relative flex h-full min-w-0 flex-1 flex-col justify-end"
                                title={b.title ?? `${b.label}: ${total}`}
                            >
                                <div className="flex w-full flex-col-reverse overflow-hidden rounded-t-sm" style={{ height: `${(total / niceMax) * 100}%` }}>
                                    {b.segments.map((s) =>
                                        s.value > 0 ? (
                                            <div key={s.name} className={cn('w-full', s.className)} style={{ height: `${(s.value / total) * 100}%` }} />
                                        ) : null
                                    )}
                                </div>
                                {total === 0 && <div className="h-px w-full bg-line-strong" />}
                                <div className="pointer-events-none absolute inset-0 rounded-sm bg-fg/0 transition-colors group-hover:bg-fg/5" />
                            </div>
                        );
                    })}
                </div>
                <div className="mt-1.5 flex gap-[3px]">
                    {bars.map((b, i) => (
                        <div key={i} className="min-w-0 flex-1 text-center font-mono text-xs text-fg-subtle">
                            {i % tickEvery === 0 || i === bars.length - 1 ? b.label : ''}
                        </div>
                    ))}
                </div>
            </div>
        </div>
    );
}

/** Ranked horizontal bars with counts (threat mix, states, LGAs). */
export function BreakdownList({
    items,
    max: maxItems = 6,
    barClassName = 'bg-accent/70',
    empty = 'No data',
    onSelect,
}: {
    items: { label: string; value: number; sub?: string; barClassName?: string }[];
    max?: number;
    barClassName?: string;
    empty?: string;
    onSelect?: (label: string) => void;
}) {
    const sorted = [...items].sort((a, b) => b.value - a.value).slice(0, maxItems);
    const top = Math.max(1, ...sorted.map((i) => i.value));
    const total = items.reduce((s, i) => s + i.value, 0) || 1;
    if (sorted.length === 0) return <p className="py-6 text-center text-sm text-fg-subtle">{empty}</p>;
    return (
        <ul className="space-y-2.5">
            {sorted.map((i) => (
                <li key={i.label}>
                    <button
                        type="button"
                        disabled={!onSelect}
                        onClick={() => onSelect?.(i.label)}
                        className="w-full text-left disabled:cursor-default"
                    >
                        <div className="mb-1 flex items-baseline justify-between gap-3 text-sm">
                            <span className="truncate text-fg">{i.label}</span>
                            <span className="flex-none font-mono text-xs text-fg-muted tabular">
                                {formatNumber(i.value)} <span className="text-fg-subtle">· {Math.round((i.value / total) * 100)}%</span>
                            </span>
                        </div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-raised">
                            <div className={cn('h-full rounded-full', i.barClassName ?? barClassName)} style={{ width: `${(i.value / top) * 100}%` }} />
                        </div>
                    </button>
                </li>
            ))}
        </ul>
    );
}

/** Thin proportional bar split by segment (e.g. priority mix). */
export function SplitBar({ segments, className }: { segments: { value: number; className: string; name: string }[]; className?: string }) {
    const total = segments.reduce((s, x) => s + x.value, 0);
    return (
        <div className={cn('flex h-1.5 w-full overflow-hidden rounded-full bg-raised', className)}>
            {total > 0 &&
                segments.map((s) =>
                    s.value > 0 ? <div key={s.name} title={`${s.name}: ${s.value}`} className={s.className} style={{ width: `${(s.value / total) * 100}%` }} /> : null
                )}
        </div>
    );
}

function niceCeil(n: number) {
    if (n <= 4) return 4;
    const pow = Math.pow(10, Math.floor(Math.log10(n)));
    const steps = [1, 2, 2.5, 5, 10];
    for (const s of steps) if (s * pow >= n) return s * pow;
    return 10 * pow;
}

export interface LineSeries {
    name: string;
    values: (number | null)[];
    stroke: string; // CSS colour, e.g. 'rgb(var(--accent))'
}

/**
 * Minimal time-series line chart (SVG). Gaps (null) break the line rather
 * than being drawn as zero, so missing measurements stay visible.
 */
export function LineChart({
    series,
    labels,
    height = 160,
    formatY = (v: number) => String(Math.round(v)),
    className,
}: {
    series: LineSeries[];
    labels?: string[];
    height?: number;
    formatY?: (v: number) => string;
    className?: string;
}) {
    const W = 600;
    const H = height;
    const padL = 0;
    const n = Math.max(0, ...series.map((s) => s.values.length));
    const all = series.flatMap((s) => s.values.filter((v): v is number => typeof v === 'number'));
    const max = all.length ? Math.max(...all) : 1;
    const top = max > 0 ? max * 1.15 : 1;
    const x = (i: number) => padL + (n <= 1 ? W / 2 : (i / (n - 1)) * (W - padL));
    const y = (v: number) => H - (v / top) * (H - 8) - 4;

    const paths = series.map((s) => {
        let d = '';
        let pen = false;
        s.values.forEach((v, i) => {
            if (typeof v !== 'number') {
                pen = false;
                return;
            }
            d += `${pen ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)} `;
            pen = true;
        });
        return { ...s, d };
    });

    return (
        <div className={cn('flex gap-2', className)}>
            <div className="flex flex-none flex-col justify-between py-0.5 text-right font-mono text-xs text-fg-subtle tabular" style={{ height }}>
                <span>{formatY(top)}</span>
                <span>{formatY(top / 2)}</span>
                <span>{formatY(0)}</span>
            </div>
            <div className="min-w-0 flex-1">
                <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="w-full" style={{ height }} role="img" aria-label={series.map((s) => s.name).join(', ')}>
                    {[0, 0.5, 1].map((f) => (
                        <line key={f} x1={0} x2={W} y1={y(top * f)} y2={y(top * f)} stroke="rgb(var(--line))" strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />
                    ))}
                    {all.length === 0 && (
                        <text x={W / 2} y={H / 2} textAnchor="middle" fill="rgb(var(--fg-subtle))" fontSize={13}>
                            Waiting for measurements
                        </text>
                    )}
                    {paths.map((p) => (
                        <path key={p.name} d={p.d} fill="none" stroke={p.stroke} strokeWidth={2} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
                    ))}
                </svg>
                {labels && labels.length > 1 && (
                    <div className="mt-1 flex justify-between font-mono text-xs text-fg-subtle">
                        <span>{labels[0]}</span>
                        <span>{labels[labels.length - 1]}</span>
                    </div>
                )}
            </div>
        </div>
    );
}
