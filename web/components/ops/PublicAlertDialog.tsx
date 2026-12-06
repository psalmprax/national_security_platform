'use client';

import React, { useEffect, useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Megaphone, TriangleAlert } from 'lucide-react';
import { Alert } from '@/lib/api';
import { request } from '@/lib/queries';
import { humanize } from '@/lib/format';
import { inSentence, useAdminLabels, useAreas } from '@/lib/deployment';
import { CATEGORIES, CERTAINTIES, EMPTY_WARNING, PublicWarning, RESPONSES, SEVERITIES, URGENCIES, WarningForm, warningRequest } from '@/lib/warnings';
import { Button } from '@/components/ui/button';
import { FormField, Input, Select, Textarea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Notice } from '@/components/ui/feedback';
import { Segmented } from '@/components/ui/tabs';

/**
 * Compose a public warning (CAP 1.2). Sending tells every phone with the app
 * open, rings the phones of people in the area, and publishes the warning
 * in the deployment's CAP feed, so it asks for a second confirmation.
 */
export function PublicAlertDialog({ open, onClose, alert }: { open: boolean; onClose: () => void; alert?: Alert | null }) {
    const qc = useQueryClient();
    const labels = useAdminLabels();
    const level1 = useAreas(1, { enabled: open });
    const level2 = useAreas(2, { enabled: open });
    const [form, setForm] = useState<WarningForm>(EMPTY_WARNING);
    const [error, setError] = useState<string | null>(null);
    const [confirming, setConfirming] = useState(false);
    const [sending, setSending] = useState(false);
    const set = <K extends keyof WarningForm>(k: K, v: WarningForm[K]) => setForm((f) => ({ ...f, [k]: v }));

    useEffect(() => {
        if (!open) return;
        setConfirming(false);
        setError(null);
        if (alert) {
            const place = alert.lga_name || alert.state_name || '';
            // The incident's own district, if it is one of the country's areas.
            const district = (level2.data ?? []).find((a) => a.name === alert.lga_name);
            setForm({
                ...EMPTY_WARNING,
                event: humanize(alert.alert_type),
                headline: `${humanize(alert.alert_type)} reported${place ? ` in ${place}` : ''}`,
                severity: String(alert.priority_class).toUpperCase() === 'CRITICAL' ? 'Extreme' : 'Severe',
                where: district ? 'areas' : 'circle',
                areas: district ? [district.id] : [],
                lat: String(alert.latitude),
                lon: String(alert.longitude),
                relatedAlertId: alert.id,
            });
        } else {
            setForm(EMPTY_WARNING);
        }
    }, [open, alert, level2.data]);

    const areaOptions = useMemo(
        () => {
            const byName = (x: { label: string }, y: { label: string }) => x.label.localeCompare(y.label);
            return [
                ...(level1.data ?? []).map((a) => ({ id: a.id, label: `${a.name} (${labels.level1})` })).sort(byName),
                ...(level2.data ?? []).map((a) => ({ id: a.id, label: a.parent_name ? `${a.name}, ${a.parent_name}` : a.name })).sort(byName),
            ];
        },
        [level1.data, level2.data, labels.level1]
    );
    const chosen = areaOptions.filter((o) => form.areas.includes(o.id));

    const review = () => {
        const r = warningRequest(form);
        setError(r.error ?? null);
        if (r.body) setConfirming(true);
    };

    const send = async () => {
        const { body } = warningRequest(form);
        if (!body) return;
        setSending(true);
        try {
            await request<PublicWarning>('/api/v1/warnings', { method: 'POST', body: JSON.stringify(body) });
            toast.success(form.exercise ? 'Exercise warning sent to test phones' : 'Public warning sent', {
                description: 'Phones with the app open have it now; phones in the area are being notified.',
            });
            qc.invalidateQueries({ queryKey: ['warnings'] });
            onClose();
        } catch (e) {
            toast.error((e as Error).message || 'Warning not sent');
        } finally {
            setSending(false);
        }
    };

    const whereText =
        form.where === 'country' ? 'the whole country' : form.where === 'areas' ? chosen.map((c) => c.label).join('; ') : `${form.radiusKm} km around ${form.lat}, ${form.lon}`;

    return (
        <Dialog
            open={open}
            onClose={onClose}
            size="lg"
            title={
                <span className="flex items-center gap-2">
                    <Megaphone className="h-4 w-4 text-accent" /> Warn the public
                </span>
            }
            description="Sent to phones in the area and published in the deployment's CAP 1.2 feed for other agencies."
            footer={
                confirming ? (
                    <>
                        <Button variant="ghost" onClick={() => setConfirming(false)} disabled={sending}>
                            Back
                        </Button>
                        <Button variant="primary" onClick={send} loading={sending}>
                            {form.exercise ? 'Send exercise' : 'Send to the public'}
                        </Button>
                    </>
                ) : (
                    <>
                        <Button variant="ghost" onClick={onClose}>
                            Cancel
                        </Button>
                        <Button variant="primary" onClick={review}>
                            Review warning
                        </Button>
                    </>
                )
            }
        >
            {confirming ? (
                <div className="space-y-4">
                    <Notice tone="warning" icon={<TriangleAlert className="h-4 w-4" />} title={form.exercise ? 'Exercise only' : 'Phones will ring'}>
                        {form.exercise
                            ? 'Only test phones receive exercises; the public does not.'
                            : `People in ${whereText} are notified at once. The warning stays in force for ${form.hours} hours unless you withdraw it.`}
                    </Notice>
                    <div className="rounded-md border border-line bg-raised p-4">
                        <div className="eyebrow mb-1">
                            {form.severity} · {form.urgency} · {form.event}
                        </div>
                        <div className="text-md font-semibold text-fg">{form.headline}</div>
                        {form.instruction && <p className="mt-1 text-sm font-medium text-fg">{form.instruction}</p>}
                        {form.description && <p className="mt-1 whitespace-pre-wrap text-sm text-fg-muted">{form.description}</p>}
                        <p className="mt-2 text-xs text-fg-subtle">Where: {whereText}</p>
                    </div>
                </div>
            ) : (
                <div className="grid grid-cols-2 gap-4">
                    <FormField label="What" htmlFor="w-event" required hint="The hazard, e.g. Flooding, Armed attack">
                        <Input id="w-event" maxLength={100} value={form.event} onChange={(e) => set('event', e.target.value)} />
                    </FormField>
                    <FormField label="Kind" htmlFor="w-cat">
                        <Select id="w-cat" value={form.category} onChange={(e) => set('category', e.target.value)}>
                            {Object.entries(CATEGORIES).map(([k, v]) => (
                                <option key={k} value={k}>
                                    {v}
                                </option>
                            ))}
                        </Select>
                    </FormField>
                    <FormField label="Headline" htmlFor="w-head" required className="col-span-2" hint="What phones show first. Plain words.">
                        <Input id="w-head" maxLength={160} value={form.headline} onChange={(e) => set('headline', e.target.value)} />
                    </FormField>
                    <FormField label="What people should do" htmlFor="w-instr" className="col-span-2">
                        <Input id="w-instr" maxLength={2000} value={form.instruction} onChange={(e) => set('instruction', e.target.value)} placeholder="Stay indoors. Avoid the river road." />
                    </FormField>
                    <FormField label="Details" htmlFor="w-desc" className="col-span-2">
                        <Textarea id="w-desc" value={form.description} onChange={(e) => set('description', e.target.value)} />
                    </FormField>
                    <div className="col-span-2 grid grid-cols-4 gap-3">
                        <FormField label="Severity" htmlFor="w-sev">
                            <Select id="w-sev" value={form.severity} onChange={(e) => set('severity', e.target.value)}>
                                {SEVERITIES.map((v) => (
                                    <option key={v}>{v}</option>
                                ))}
                            </Select>
                        </FormField>
                        <FormField label="Urgency" htmlFor="w-urg">
                            <Select id="w-urg" value={form.urgency} onChange={(e) => set('urgency', e.target.value)}>
                                {URGENCIES.map((v) => (
                                    <option key={v}>{v}</option>
                                ))}
                            </Select>
                        </FormField>
                        <FormField label="Certainty" htmlFor="w-cert">
                            <Select id="w-cert" value={form.certainty} onChange={(e) => set('certainty', e.target.value)}>
                                {CERTAINTIES.map((v) => (
                                    <option key={v}>{v}</option>
                                ))}
                            </Select>
                        </FormField>
                        <FormField label="Action" htmlFor="w-resp">
                            <Select id="w-resp" value={form.response} onChange={(e) => set('response', e.target.value)}>
                                {Object.entries(RESPONSES).map(([k, v]) => (
                                    <option key={k} value={k}>
                                        {v}
                                    </option>
                                ))}
                            </Select>
                        </FormField>
                    </div>
                    <div className="col-span-2">
                        <Segmented<WarningForm['where']>
                            size="sm"
                            value={form.where}
                            onChange={(v) => set('where', v)}
                            items={[
                                { id: 'areas', label: `${labels.level1_plural} and ${inSentence(labels.level2_plural)}` },
                                { id: 'circle', label: 'Around a point' },
                                { id: 'country', label: 'Whole country' },
                            ]}
                        />
                    </div>
                    {form.where === 'areas' && (
                        <FormField label="Areas" htmlFor="w-areas" className="col-span-2" hint="Hold Ctrl or ⌘ to choose several">
                            <Select
                                id="w-areas"
                                multiple
                                size={6}
                                value={form.areas}
                                onChange={(e) => set('areas', Array.from(e.target.selectedOptions).map((o) => o.value))}
                            >
                                {areaOptions.map((o) => (
                                    <option key={o.id} value={o.id}>
                                        {o.label}
                                    </option>
                                ))}
                            </Select>
                        </FormField>
                    )}
                    {form.where === 'circle' && (
                        <div className="col-span-2 grid grid-cols-3 gap-3">
                            <FormField label="Latitude" htmlFor="w-lat">
                                <Input id="w-lat" className="font-mono" value={form.lat} onChange={(e) => set('lat', e.target.value)} />
                            </FormField>
                            <FormField label="Longitude" htmlFor="w-lon">
                                <Input id="w-lon" className="font-mono" value={form.lon} onChange={(e) => set('lon', e.target.value)} />
                            </FormField>
                            <FormField label="Radius (km)" htmlFor="w-rad">
                                <Input id="w-rad" inputMode="decimal" value={form.radiusKm} onChange={(e) => set('radiusKm', e.target.value)} />
                            </FormField>
                        </div>
                    )}
                    <FormField label="In force for (hours)" htmlFor="w-h">
                        <Input id="w-h" type="number" min={1} max={168} value={form.hours} onChange={(e) => set('hours', e.target.value)} />
                    </FormField>
                    <label className="mt-6 flex items-center gap-2 text-sm text-fg-muted">
                        <input type="checkbox" checked={form.exercise} onChange={(e) => set('exercise', e.target.checked)} />
                        Exercise (test phones only)
                    </label>
                    {error && <p className="col-span-2 text-sm text-critical">{error}</p>}
                </div>
            )}
        </Dialog>
    );
}
