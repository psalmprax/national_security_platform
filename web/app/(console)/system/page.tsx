'use client';

import React, { useMemo, useState } from 'react';
import { ChevronDown, ChevronRight, Cpu, Database, RefreshCw, ShieldCheck, ShieldX, Siren, Users } from 'lucide-react';
import { SecurityScan } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useSecurityScans, useServiceHealth, useSystemStatus } from '@/lib/queries';
import { formatDateTime, formatNumber, humanize, statusTone, timeAgo } from '@/lib/format';
import { Workspace } from '@/components/shell/Workspace';
import { PageHeader, Panel } from '@/components/ui/panel';
import { Badge, StatusBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Stat } from '@/components/ui/stat';
import { EmptyState, ErrorState, LiveDot } from '@/components/ui/feedback';

const SERVICES = [
    { id: 'core', name: 'Core API', description: 'Alerts, identity, missions', icon: Database },
    { id: 'intelligence', name: 'Intelligence service', description: 'Threat analysis and severity scoring', icon: Cpu },
    { id: 'sentinel', name: 'Security sentinel', description: 'Continuous security scanning', icon: ShieldCheck },
] as const;

function ServiceCard({ id, name, description, icon: Icon }: (typeof SERVICES)[number]) {
    const h = useServiceHealth(id);
    const status = h.data?.status ?? (h.isLoading ? 'CHECKING' : 'OFFLINE');
    const tone = statusTone(status);
    const deps = h.data?.dependencies && typeof h.data.dependencies === 'object' ? Object.entries(h.data.dependencies) : [];
    return (
        <div className="rounded-md border border-line bg-surface p-4">
            <div className="flex items-start justify-between gap-3">
                <div className="flex items-center gap-3">
                    <span className="flex h-9 w-9 items-center justify-center rounded border border-line bg-raised text-fg-muted">
                        <Icon className="h-4 w-4" />
                    </span>
                    <div>
                        <div className="text-sm font-semibold text-fg">{name}</div>
                        <div className="text-xs text-fg-subtle">{description}</div>
                    </div>
                </div>
                <span className="flex items-center gap-2 text-sm font-medium">
                    <LiveDot tone={tone === 'success' ? 'success' : tone === 'warning' ? 'warning' : status === 'CHECKING' ? 'neutral' : 'danger'} pulse={tone === 'success'} />
                    <span className={cn(tone === 'success' ? 'text-success' : tone === 'warning' ? 'text-warning' : status === 'CHECKING' ? 'text-fg-muted' : 'text-danger')}>
                        {status === 'CHECKING' ? 'Checking' : humanize(status)}
                    </span>
                </span>
            </div>
            <div className="mt-4 flex items-center gap-4 border-t border-line pt-3 text-xs text-fg-subtle">
                <span>
                    Response <span className="font-mono text-fg-muted">{h.data?.latency_ms !== undefined ? `${h.data.latency_ms} ms` : '—'}</span>
                </span>
                <span>Checked {h.dataUpdatedAt ? timeAgo(h.dataUpdatedAt) : '—'}</span>
                {deps.length > 0 && (
                    <span className="ml-auto flex flex-wrap gap-1">
                        {deps.map(([k, v]) => (
                            <Badge key={k} tone={/ok|up|healthy|connected|operational/i.test(String(v)) ? 'success' : 'warning'}>
                                {k}
                            </Badge>
                        ))}
                    </span>
                )}
            </div>
        </div>
    );
}

function ScanRow({ scan }: { scan: SecurityScan }) {
    const [open, setOpen] = useState(false);
    const findings = Array.isArray(scan.findings) ? scan.findings : [];
    const failed = statusTone(scan.status) === 'danger';
    return (
        <li className="border-b border-line last:border-0">
            <button className="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-raised" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
                {open ? <ChevronDown className="h-4 w-4 text-fg-subtle" /> : <ChevronRight className="h-4 w-4 text-fg-subtle" />}
                {failed ? <ShieldX className="h-4 w-4 text-danger" /> : <ShieldCheck className="h-4 w-4 text-success" />}
                <span className="min-w-0 flex-1 truncate text-sm font-medium text-fg">{scan.target_service}</span>
                <span className="text-xs text-fg-subtle">{findings.length} finding{findings.length === 1 ? '' : 's'}</span>
                <StatusBadge status={scan.status} />
                <span className="w-[150px] text-right text-xs text-fg-subtle" title={formatDateTime(scan.scan_time, { seconds: true })}>
                    {formatDateTime(scan.scan_time)}
                </span>
            </button>
            {open && (
                <div className="bg-canvas px-11 py-3">
                    {findings.length === 0 ? (
                        <p className="text-sm text-fg-subtle">No findings in this scan.</p>
                    ) : (
                        <ul className="space-y-2">
                            {findings.map((f: any, i: number) => {
                                const sev = String(f?.severity || 'INFO').toUpperCase();
                                return (
                                    <li key={i} className="flex items-start gap-2 text-sm">
                                        <Badge tone={sev === 'CRITICAL' || sev === 'HIGH' ? 'critical' : sev === 'MEDIUM' ? 'warning' : 'neutral'}>{humanize(sev)}</Badge>
                                        <div className="min-w-0">
                                            <div className="text-fg">{f?.title || f?.name || f?.message || (typeof f === 'string' ? f : JSON.stringify(f))}</div>
                                            {f?.detail && <div className="font-mono text-xs text-fg-subtle">{String(f.detail)}</div>}
                                        </div>
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                </div>
            )}
        </li>
    );
}

export default function SystemPage() {
    const status = useSystemStatus();
    const scans = useSecurityScans();
    const latestByService = useMemo(() => {
        const m = new Map<string, SecurityScan>();
        [...(scans.data ?? [])].sort((a, b) => +new Date(b.scan_time) - +new Date(a.scan_time)).forEach((s) => !m.has(s.target_service) && m.set(s.target_service, s));
        return [...m.values()];
    }, [scans.data]);
    const failing = latestByService.filter((s) => statusTone(s.status) === 'danger').length;

    return (
        <Workspace
            header={
                <PageHeader
                    eyebrow="Administration"
                    title="System"
                    description="Live service health and the results of automated security scans."
                    actions={
                        <Button variant="outline" icon={<RefreshCw className={cn('h-4 w-4', scans.isFetching && 'animate-spin')} />} onClick={() => scans.refetch()}>
                            Refresh
                        </Button>
                    }
                />
            }
        >
            <div className="space-y-4 px-6 py-5">
                <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
                    {SERVICES.map((s) => (
                        <ServiceCard key={s.id} {...s} />
                    ))}
                </div>

                <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                    <Stat label="Registered users" value={formatNumber(status.data?.total_users)} loading={status.isLoading} icon={<Users className="h-4 w-4" />} />
                    <Stat label="Alerts · 24 h" value={formatNumber(status.data?.active_alerts)} loading={status.isLoading} sub="All priorities, from the database" />
                    <Stat
                        label="Critical · 24 h"
                        value={formatNumber(status.data?.critical_alerts)}
                        tone={(status.data?.critical_alerts ?? 0) > 0 ? 'critical' : 'default'}
                        loading={status.isLoading}
                        icon={<Siren className="h-4 w-4" />}
                    />
                    <Stat
                        label="Services failing latest scan"
                        value={scans.isLoading ? '—' : `${failing}/${latestByService.length}`}
                        tone={failing > 0 ? 'critical' : 'success'}
                        loading={scans.isLoading}
                    />
                </div>

                <Panel title="Security scans" description="Most recent first. Expand a scan to see its findings." padded={false}>
                    {scans.isError ? (
                        <ErrorState description={scans.error.message} />
                    ) : scans.isLoading ? (
                        <div className="space-y-2 p-4">
                            {[0, 1, 2].map((i) => (
                                <div key={i} className="skeleton h-10" />
                            ))}
                        </div>
                    ) : (scans.data ?? []).length === 0 ? (
                        <EmptyState title="No scans recorded" description="The security sentinel records a scan here each time it runs." />
                    ) : (
                        <ul>
                            {[...(scans.data ?? [])]
                                .sort((a, b) => +new Date(b.scan_time) - +new Date(a.scan_time))
                                .map((s) => (
                                    <ScanRow key={s.id} scan={s} />
                                ))}
                        </ul>
                    )}
                </Panel>
            </div>
        </Workspace>
    );
}
