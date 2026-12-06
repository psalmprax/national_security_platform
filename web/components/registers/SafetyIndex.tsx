'use client';

import React, { useMemo, useState } from 'react';
import { TrendingDown, TrendingUp } from 'lucide-react';
import { SafetyScore } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useSafetyScores } from '@/lib/queries';
import { formatNumber, formatPercent, Tone } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { EmptyState, ErrorState } from '@/components/ui/feedback';
import { SearchInput } from '@/components/ui/form';
import { Segmented } from '@/components/ui/tabs';
import { Column, DataTable } from '@/components/ui/table';
import { inSentence, useAdminLabels } from '@/lib/deployment';

const RISK: Record<string, { label: string; tone: Tone; bar: string }> = {
    very_safe: { label: 'Very safe', tone: 'success', bar: 'bg-success' },
    safe: { label: 'Safe', tone: 'success', bar: 'bg-success/70' },
    moderate_risk: { label: 'Moderate', tone: 'warning', bar: 'bg-warning' },
    high_risk: { label: 'High', tone: 'urgent', bar: 'bg-urgent' },
    critical_risk: { label: 'Critical', tone: 'critical', bar: 'bg-critical' },
};

const riskKey = (r: string) => String(r || '').toLowerCase().replace(/\s+/g, '_');

type Filter = 'all' | 'elevated';

/** Safety index per second-level area (LGA, district, county…) computed server-side from incident history. */
export function SafetyIndex() {
    const scores = useSafetyScores();
    const labels = useAdminLabels();
    const [q, setQ] = useState('');
    const [filter, setFilter] = useState<Filter>('all');

    const rows = useMemo(() => {
        const term = q.trim().toLowerCase();
        return (scores.data ?? [])
            .filter((s) => filter === 'all' || ['high_risk', 'critical_risk', 'moderate_risk'].includes(riskKey(s.risk_level)))
            .filter((s) => !term || `${s.lga_name} ${s.state_name}`.toLowerCase().includes(term))
            .sort((a, b) => a.safety_score - b.safety_score);
    }, [scores.data, q, filter]);

    const columns: Column<SafetyScore>[] = [
        {
            key: 'lga',
            header: labels.level2,
            cell: (s) => (
                <div>
                    <div className="font-medium text-fg">{s.lga_name}</div>
                    <div className="text-xs text-fg-subtle">{s.state_name}</div>
                </div>
            ),
        },
        {
            key: 'score',
            header: 'Safety score',
            width: '200px',
            cell: (s) => {
                const meta = RISK[riskKey(s.risk_level)] ?? RISK.moderate_risk;
                return (
                    <div className="flex items-center gap-3">
                        <span className="w-8 text-right font-mono text-sm text-fg tabular">{Math.round(s.safety_score)}</span>
                        <div className="h-1.5 w-28 overflow-hidden rounded-full bg-raised">
                            <div className={cn('h-full rounded-full', meta.bar)} style={{ width: `${Math.max(2, Math.min(100, s.safety_score))}%` }} />
                        </div>
                    </div>
                );
            },
        },
        {
            key: 'risk',
            header: 'Risk',
            cell: (s) => {
                const meta = RISK[riskKey(s.risk_level)];
                return <Badge tone={meta?.tone ?? 'neutral'}>{meta?.label ?? s.risk_level}</Badge>;
            },
        },
        { key: 'inc', header: 'Incidents', align: 'right', cell: (s) => <span className="font-mono tabular">{formatNumber(s.incident_count)}</span> },
        { key: 'recent', header: 'Recent', align: 'right', cell: (s) => <span className="font-mono tabular">{formatNumber(s.recent_incidents)}</span> },
        { key: 'res', header: 'Resolved', align: 'right', cell: (s) => <span className="font-mono tabular">{formatPercent(s.resolution_rate_pct)}</span> },
        {
            key: 'trend',
            header: 'Trend',
            align: 'right',
            cell: (s) => {
                const t = s.trend_pct ?? 0;
                if (!t) return <span className="text-fg-subtle">—</span>;
                const worse = t > 0;
                return (
                    <span className={cn('inline-flex items-center gap-1 font-mono text-sm tabular', worse ? 'text-critical' : 'text-success')}>
                        {worse ? <TrendingUp className="h-3.5 w-3.5" /> : <TrendingDown className="h-3.5 w-3.5" />}
                        {Math.abs(t).toFixed(0)}%
                    </span>
                );
            },
        },
    ];

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
                <Segmented
                    value={filter}
                    onChange={setFilter}
                    items={[
                        { id: 'all', label: `All ${labels.level2_plural}` },
                        { id: 'elevated', label: 'Elevated risk' },
                    ]}
                />
                <span className="text-xs text-fg-subtle">Lowest scores first · incident counts include all recorded reports</span>
                <SearchInput value={q} onChange={setQ} placeholder={`Find ${labels.level2} or ${labels.level1.toLowerCase()}`} className="ml-auto w-[240px]" />
            </div>
            {scores.isError ? (
                <ErrorState description={scores.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={rows}
                    getRowId={(s) => `${s.state_code}-${s.lga_code}-${s.lga_name}`}
                    loading={scores.isLoading}
                    className="flex-1"
                    empty={
                        <EmptyState
                            title="No safety scores yet"
                            description={`Scores are computed per ${labels.level2} once this country's ${inSentence(labels.level2_plural)} are loaded and incidents are recorded.`}
                        />
                    }
                />
            )}
        </div>
    );
}
