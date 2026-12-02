'use client';

import React, { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { BadgeCheck, Copy, ExternalLink, Lock, Paperclip, Route, Share2, ShieldCheck, Truck } from 'lucide-react';
import { Alert, createMission, dispatchAsset, getMediaAccessURL, updateAlertClassification, verifyAlert } from '@/lib/api';
import { useAuth } from '@/lib/AuthContext';
import { can } from '@/lib/roles';
import { qk, useRelatedAlerts, useTriangulation } from '@/lib/queries';
import { cn } from '@/lib/cn';
import {
    CLASSIFICATION_LEVELS,
    CLASSIFICATION_META,
    classificationKey,
    formatCoord,
    formatDateTime,
    formatDistance,
    humanize,
    priorityKey,
    shortId,
    timeAgo,
} from '@/lib/format';
import { Badge, ClassificationBadge, PriorityBadge, StatusBadge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/panel';
import { Notice, Spinner } from '@/components/ui/feedback';
import { Select } from '@/components/ui/form';
import { useAdminLabels, useDeployment } from '@/lib/deployment';
import { ShareDialog } from './ShareDialog';

const REDACTED = '[REDACTED';

function Section({ title, children, aside }: { title: string; children: React.ReactNode; aside?: React.ReactNode }) {
    return (
        <section className="border-b border-line px-5 py-4 last:border-b-0">
            <div className="mb-3 flex items-center justify-between">
                <h3 className="eyebrow">{title}</h3>
                {aside}
            </div>
            {children}
        </section>
    );
}

export function AlertTitle({ alert }: { alert: Alert }) {
    return (
        <span className="flex items-center gap-2">
            {humanize(alert.alert_type)}
            <span className="font-mono text-sm font-normal text-fg-subtle">{shortId(alert.id)}</span>
        </span>
    );
}

export function AlertSubtitle({ alert }: { alert: Alert }) {
    return (
        <span className="flex flex-wrap items-center gap-1.5">
            <PriorityBadge priority={alert.priority_class} />
            <ClassificationBadge level={alert.classification_level} />
            <StatusBadge status={alert.status} />
            {alert.verification_count > 0 && (
                <Badge tone="success">
                    <BadgeCheck className="h-3 w-3" /> {alert.verification_count} verification{alert.verification_count === 1 ? '' : 's'}
                </Badge>
            )}
        </span>
    );
}

/** Body of the incident drawer / panel. */
export function AlertDetail({ alert, compact }: { alert: Alert; compact?: boolean }) {
    const { permissions: role } = useAuth();
    const qc = useQueryClient();
    const triangulation = useTriangulation(alert.id);
    const related = useRelatedAlerts(compact ? null : alert.id);
    const [showCipher, setShowCipher] = useState(false);
    const pKey = priorityKey(alert.priority_class);
    const labels = useAdminLabels();
    const homeCountry = useDeployment().data?.country.name;
    const noFix = hasNoPosition(alert.location_source);

    const invalidate = () => {
        qc.invalidateQueries({ queryKey: qk.alerts });
        qc.invalidateQueries({ queryKey: qk.missions });
        qc.invalidateQueries({ queryKey: qk.assets });
        qc.invalidateQueries({ queryKey: qk.triangulation(alert.id) });
    };

    const assign = useMutation({
        mutationFn: async (assetId: string) => {
            const priority = pKey === 'CRITICAL' ? 'IMMEDIATE' : pKey === 'URGENT' ? 'HIGH' : 'MEDIUM';
            if (can(role, 'createMission')) {
                const m = await createMission(alert.id, assetId, priority);
                if (!m) throw new Error('Mission could not be created');
                return 'mission';
            }
            const ok = await dispatchAsset(assetId);
            if (!ok) throw new Error('Asset could not be dispatched');
            return 'dispatch';
        },
        onSuccess: (kind) => {
            toast.success(kind === 'mission' ? 'Mission created and asset assigned' : 'Asset dispatched');
            invalidate();
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const content = alert.content_text || '';
    const isRedacted = content.startsWith(REDACTED);
    const isEncrypted = !isRedacted && !!alert.isEncrypted;
    const keywords = (alert.risk_keywords || []).filter(Boolean);
    const score = typeof alert.severity_score === 'number' ? alert.severity_score : null;
    const assetsAllowed = can(role, 'createMission') || can(role, 'dispatchAsset');

    return (
        <div>
            <Section title="Report">
                {isRedacted ? (
                    <Notice tone="neutral" icon={<Lock className="h-4 w-4" />} title="Above your clearance">
                        This report is classified {CLASSIFICATION_META[classificationKey(alert.classification_level)].label.toLowerCase()}. The
                        content and reporter identity are withheld.
                    </Notice>
                ) : isEncrypted ? (
                    <div className="space-y-2">
                        <Notice tone="warning" icon={<Lock className="h-4 w-4" />} title="Could not be decrypted">
                            The server could not decrypt this report with its current key. It may have been stored under an earlier key; ask a system
                            administrator to check key rotation.
                        </Notice>
                        <button onClick={() => setShowCipher((s) => !s)} className="text-xs text-fg-subtle hover:text-fg-muted">
                            {showCipher ? 'Hide ciphertext' : 'Show ciphertext'}
                        </button>
                        {showCipher && <p className="break-all rounded bg-canvas p-2 font-mono text-xs text-fg-subtle">{content}</p>}
                    </div>
                ) : content ? (
                    <p className="whitespace-pre-wrap text-md leading-relaxed text-fg">{content}</p>
                ) : (
                    <p className="text-sm text-fg-subtle">No written description was submitted with this alert.</p>
                )}
                {alert.content_media_url && !isRedacted && <EvidenceLink mediaKey={alert.content_media_url} />}
            </Section>

            {(score !== null || keywords.length > 0) && (
                <Section title="Automated assessment">
                    {score !== null && (
                        <div className="mb-3">
                            <div className="mb-1 flex items-baseline justify-between text-sm">
                                <span className="text-fg-muted">Severity score</span>
                                <span className="font-mono text-fg tabular">{Math.round(score * 100)} / 100</span>
                            </div>
                            <div className="h-1.5 overflow-hidden rounded-full bg-raised">
                                <div
                                    className={cn('h-full rounded-full', score >= 0.8 ? 'bg-critical' : score >= 0.5 ? 'bg-urgent' : 'bg-routine')}
                                    style={{ width: `${Math.min(100, Math.max(2, score * 100))}%` }}
                                />
                            </div>
                        </div>
                    )}
                    {keywords.length > 0 && (
                        <div className="flex flex-wrap gap-1.5">
                            {keywords.map((k) => (
                                <Badge key={k}>{k}</Badge>
                            ))}
                        </div>
                    )}
                    <p className="mt-3 text-xs text-fg-subtle">Generated by keyword and entity extraction. Confirm with the source before acting.</p>
                </Section>
            )}

            <Section
                title="Location"
                aside={
                    <button
                        className="flex items-center gap-1 text-xs text-fg-subtle hover:text-fg"
                        onClick={() => {
                            navigator.clipboard?.writeText(`${alert.latitude}, ${alert.longitude}`);
                            toast.success('Coordinates copied');
                        }}
                    >
                        <Copy className="h-3.5 w-3.5" /> Copy
                    </button>
                }
            >
                <dl className="grid grid-cols-2 gap-x-4 gap-y-3">
                    {alert.country_name ? (
                        <Field label="Country" className="col-span-2">
                            {alert.country_name} <span className="text-fg-subtle">· across the border</span>
                        </Field>
                    ) : (
                        <>
                            <Field label={labels.level2}>{alert.lga_name || 'Unresolved'}</Field>
                            <Field label={labels.level1}>{alert.state_name || 'Unresolved'}</Field>
                        </>
                    )}
                    <Field label="Coordinates" mono className="col-span-2">
                        {noFix ? 'Not available' : formatCoord(alert.latitude, alert.longitude)}
                    </Field>
                    <Field label="Location source">
                        {locationSourceLabel(alert.location_source)}
                    </Field>
                    <Field label="Impact radius">{formatDistance(alert.impact_radius_meters)}</Field>
                </dl>
                {alert.country_name && (
                    <p className="mt-3 text-xs text-fg-subtle">
                        Reported across the border, in {alert.country_name}. {labels.level1_plural}, {labels.level2_plural.toLowerCase()} and safety scores
                        here cover {homeCountry ?? 'this country'} only.
                    </p>
                )}
                {noFix && (
                    <p className="mt-3 text-xs text-fg-subtle">
                        The device had no position fix when this was sent. Contact the reporter to establish where they are.
                    </p>
                )}
                {isSensor(alert.location_source) && (
                    <p className="mt-3 text-xs text-fg-subtle">
                        Opened automatically by field sensors, not reported by a person. Confirm it before acting on it alone.
                    </p>
                )}
                {String(alert.location_source || '').toUpperCase().startsWith('GOVERNANCE') && (
                    <p className="mt-3 text-xs text-fg-subtle">
                        Community report: location set to the reporting ruler’s village centre, not the device position.
                    </p>
                )}
            </Section>

            <Section title="Timeline">
                <dl className="grid grid-cols-2 gap-x-4 gap-y-3">
                    <Field label="Reported">
                        {formatDateTime(alert.created_at)} <span className="text-fg-subtle">· {timeAgo(alert.created_at)}</span>
                    </Field>
                    <Field label="Last update">{formatDateTime(alert.updated_at)}</Field>
                    <Field label="Alert ID" mono className="col-span-2">
                        {alert.id}
                    </Field>
                </dl>
            </Section>

            <Section title="Nearest assets" aside={triangulation.isFetching ? <Spinner /> : undefined}>
                {triangulation.isError ? (
                    <p className="text-sm text-fg-subtle">Asset positions are unavailable right now.</p>
                ) : (triangulation.data ?? []).length === 0 && !triangulation.isLoading ? (
                    <p className="text-sm text-fg-subtle">No registered assets near this incident.</p>
                ) : (
                    <ul className="space-y-1.5">
                        {(triangulation.data ?? []).slice(0, 5).map((t) => (
                            <li key={t.asset.id} className="flex items-center gap-3 rounded border border-line bg-raised/40 px-3 py-2">
                                <Truck className="h-4 w-4 flex-none text-fg-subtle" />
                                <div className="min-w-0 flex-1">
                                    <div className="truncate text-sm font-medium text-fg">
                                        {t.asset.call_sign || t.asset.name}
                                        <span className="ml-2 text-xs font-normal text-fg-subtle">{humanize(t.asset.type)}</span>
                                    </div>
                                    <div className="text-xs text-fg-subtle">
                                        <span className="font-mono">{formatDistance(t.distance_meters)}</span> · {humanize(t.asset.status)}
                                        {typeof t.suitability_score === 'number' && <> · fit {Math.round(t.suitability_score * 100)}%</>}
                                    </div>
                                </div>
                                {assetsAllowed && (
                                    <Button
                                        size="sm"
                                        variant="secondary"
                                        icon={<Route className="h-3.5 w-3.5" />}
                                        loading={assign.isPending && assign.variables === t.asset.id}
                                        disabled={assign.isPending}
                                        onClick={() => assign.mutate(t.asset.id)}
                                    >
                                        Assign
                                    </Button>
                                )}
                            </li>
                        ))}
                        {triangulation.isLoading && <li className="skeleton h-12" />}
                    </ul>
                )}
            </Section>

            {!compact && (
                <Section title="Related reports · 5 km, 24 h">
                    {related.isLoading ? (
                        <div className="skeleton h-10" />
                    ) : (related.data ?? []).length === 0 ? (
                        <p className="text-sm text-fg-subtle">No other reports nearby in the last 24 hours.</p>
                    ) : (
                        <ul className="divide-y divide-line rounded border border-line">
                            {(related.data ?? []).slice(0, 6).map((r: any) => (
                                <li key={r.id} className="flex items-center gap-3 px-3 py-2 text-sm">
                                    <PriorityBadge priority={r.priority_class} />
                                    <span className="min-w-0 flex-1 truncate text-fg">{humanize(r.alert_type)}</span>
                                    {typeof r.distance_meters === 'number' && (
                                        <span className="font-mono text-xs text-fg-subtle">{formatDistance(r.distance_meters)}</span>
                                    )}
                                    <span className="text-xs text-fg-subtle">{timeAgo(r.created_at)}</span>
                                </li>
                            ))}
                        </ul>
                    )}
                </Section>
            )}
        </div>
    );
}

function EvidenceLink({ mediaKey }: { mediaKey: string }) {
    const [loading, setLoading] = useState(false);
    return (
        <Button
            size="sm"
            variant="outline"
            className="mt-3"
            icon={<Paperclip className="h-3.5 w-3.5" />}
            loading={loading}
            onClick={async () => {
                setLoading(true);
                const url = await getMediaAccessURL(mediaKey);
                setLoading(false);
                if (url) window.open(url, '_blank', 'noopener,noreferrer');
                else toast.error('Evidence is unavailable or outside your access');
            }}
        >
            Open attached evidence <ExternalLink className="h-3.5 w-3.5" />
        </Button>
    );
}

/** Footer actions for the incident drawer: verify and (re)classify. */
export function AlertActions({ alert }: { alert: Alert }) {
    const { permissions: role } = useAuth();
    const qc = useQueryClient();
    const [level, setLevel] = useState(classificationKey(alert.classification_level));

    const verify = useMutation({
        mutationFn: async () => {
            if (!(await verifyAlert(alert.id))) throw new Error('Verification was not recorded');
        },
        onSuccess: () => {
            toast.success('Verification recorded');
            qc.invalidateQueries({ queryKey: qk.alerts });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    const classify = useMutation({
        mutationFn: async (l: string) => {
            if (!(await updateAlertClassification(alert.id, l))) throw new Error('Classification was not changed');
        },
        onSuccess: () => {
            toast.success('Classification updated');
            qc.invalidateQueries({ queryKey: qk.alerts });
        },
        onError: (e: Error) => {
            toast.error(e.message);
            setLevel(classificationKey(alert.classification_level));
        },
    });

    const [sharing, setSharing] = useState(false);
    const canVerify = can(role, 'verifyAlert');
    const canClassify = can(role, 'classifyAlert');
    const canShare = can(role, 'shareWithPartners');
    if (!canVerify && !canClassify && !canShare) {
        return <p className="mr-auto text-xs text-fg-subtle">Read-only for your role.</p>;
    }

    return (
        <>
            {canClassify && (
                <div className="mr-auto flex items-center gap-2">
                    <ShieldCheck className="h-4 w-4 text-fg-subtle" />
                    <Select
                        aria-label="Classification"
                        value={level}
                        onChange={(e) => {
                            const l = e.target.value as typeof level;
                            setLevel(l);
                            classify.mutate(l);
                        }}
                        className="w-[160px]"
                        disabled={classify.isPending}
                    >
                        {CLASSIFICATION_LEVELS.map((l) => (
                            <option key={l} value={l}>
                                {CLASSIFICATION_META[l].label}
                            </option>
                        ))}
                    </Select>
                </div>
            )}
            {canShare && (
                <>
                    <Button variant="outline" icon={<Share2 className="h-4 w-4" />} onClick={() => setSharing(true)}>
                        Share with partner
                    </Button>
                    <ShareDialog open={sharing} onClose={() => setSharing(false)} alert={alert} />
                </>
            )}
            {canVerify && (
                <Button variant="primary" icon={<BadgeCheck className="h-4 w-4" />} loading={verify.isPending} onClick={() => verify.mutate()}>
                    Verify report
                </Button>
            )}
        </>
    );
}

function isSensor(source: string | null | undefined): boolean {
    return String(source || '').toUpperCase() === 'SENSOR';
}

export function locationSourceLabel(source: string | null | undefined): string {
    const s = String(source || '').replace(/[_ ]/g, '').toUpperCase();
    if (s.startsWith('GOVERNANCE')) return 'Ruler’s domain';
    if (s === 'SENSOR') return 'Field sensor';
    if (s === 'UNKNOWN') return 'No position fix';
    if (s === 'LASTKNOWN') return 'Last known position';
    if (s === 'AREA') return 'Area named in an SMS or USSD report (approximate)';
    return 'Device GPS';
}

/** The reporter's device had no position at all (stored without a location). */
export function hasNoPosition(source: string | null | undefined): boolean {
    return String(source || '').toUpperCase() === 'UNKNOWN';
}
