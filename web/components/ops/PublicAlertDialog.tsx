'use client';

import React, { useEffect, useState } from 'react';
import { toast } from 'sonner';
import { Megaphone, TriangleAlert } from 'lucide-react';
import { Alert, apiFetch } from '@/lib/api';
import { formatCoord, humanize } from '@/lib/format';
import { Button } from '@/components/ui/button';
import { FormField, Input, Select, Textarea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Notice } from '@/components/ui/feedback';

/**
 * Compose a public safety broadcast. Sending notifies members of the public in
 * the radius, so it requires an explicit second confirmation.
 */
export function PublicAlertDialog({ open, onClose, alert }: { open: boolean; onClose: () => void; alert?: Alert | null }) {
    const [title, setTitle] = useState('');
    const [message, setMessage] = useState('');
    const [level, setLevel] = useState('warning');
    const [radiusKm, setRadiusKm] = useState('5');
    const [hours, setHours] = useState('6');
    const [lat, setLat] = useState('');
    const [lon, setLon] = useState('');
    const [confirming, setConfirming] = useState(false);
    const [sending, setSending] = useState(false);

    useEffect(() => {
        if (!open) return;
        setConfirming(false);
        if (alert) {
            setTitle(`${humanize(alert.alert_type)} reported near ${alert.lga_name || alert.state_name || 'your area'}`);
            setLat(String(alert.latitude));
            setLon(String(alert.longitude));
            setLevel(String(alert.priority_class).toUpperCase() === 'CRITICAL' ? 'critical' : 'warning');
        }
    }, [open, alert]);

    const latN = parseFloat(lat);
    const lonN = parseFloat(lon);
    const radius = Math.round(parseFloat(radiusKm) * 1000);
    const valid =
        title.trim().length > 0 &&
        message.trim().length > 0 &&
        Number.isFinite(latN) &&
        Number.isFinite(lonN) &&
        radius >= 100 &&
        radius <= 50_000 &&
        +hours >= 1 &&
        +hours <= 72;

    const send = async () => {
        setSending(true);
        try {
            const res = await apiFetch('/api/v1/public-alerts', {
                method: 'POST',
                body: JSON.stringify({
                    title: title.trim(),
                    message: message.trim(),
                    alert_level: level,
                    alert_type: alert?.alert_type,
                    latitude: latN,
                    longitude: lonN,
                    radius_meters: radius,
                    related_alert_id: alert?.id ?? null,
                    expires_in_hours: Math.round(+hours),
                }),
            });
            const body = await res.json().catch(() => ({}));
            if (!res.ok) throw new Error(body?.message || (await res.text().catch(() => '')) || 'Broadcast failed');
            toast.success('Public alert sent', {
                description: typeof body.affected_count === 'number' ? `${body.affected_count} app users in range notified` : undefined,
            });
            onClose();
        } catch (e) {
            toast.error((e as Error).message || 'Broadcast failed');
        } finally {
            setSending(false);
        }
    };

    return (
        <Dialog
            open={open}
            onClose={onClose}
            size="lg"
            title={
                <span className="flex items-center gap-2">
                    <Megaphone className="h-4 w-4 text-accent" /> Broadcast public safety alert
                </span>
            }
            description="Sent as a push notification to app users inside the radius."
            footer={
                confirming ? (
                    <>
                        <Button variant="ghost" onClick={() => setConfirming(false)} disabled={sending}>
                            Back
                        </Button>
                        <Button variant="primary" onClick={send} loading={sending}>
                            Send to the public
                        </Button>
                    </>
                ) : (
                    <>
                        <Button variant="ghost" onClick={onClose}>
                            Cancel
                        </Button>
                        <Button variant="primary" disabled={!valid} onClick={() => setConfirming(true)}>
                            Review broadcast
                        </Button>
                    </>
                )
            }
        >
            {confirming ? (
                <div className="space-y-4">
                    <Notice tone="warning" icon={<TriangleAlert className="h-4 w-4" />} title="This cannot be recalled">
                        Members of the public within {radiusKm} km of {formatCoord(latN, lonN)} will be notified immediately. The alert stays active for{' '}
                        {hours} hours.
                    </Notice>
                    <div className="rounded-md border border-line bg-raised p-4">
                        <div className="eyebrow mb-1">{level}</div>
                        <div className="text-md font-semibold text-fg">{title}</div>
                        <p className="mt-1 whitespace-pre-wrap text-sm text-fg-muted">{message}</p>
                    </div>
                </div>
            ) : (
                <div className="grid grid-cols-2 gap-4">
                    <FormField label="Headline" htmlFor="pa-title" required className="col-span-2">
                        <Input id="pa-title" maxLength={200} value={title} onChange={(e) => setTitle(e.target.value)} />
                    </FormField>
                    <FormField label="Message" htmlFor="pa-msg" required className="col-span-2" hint="Plain language. Say what to do, not only what happened.">
                        <Textarea id="pa-msg" value={message} onChange={(e) => setMessage(e.target.value)} placeholder="Avoid the area around … Stay indoors and follow instructions from security personnel." />
                    </FormField>
                    <FormField label="Level" htmlFor="pa-level">
                        <Select id="pa-level" value={level} onChange={(e) => setLevel(e.target.value)}>
                            <option value="info">Information</option>
                            <option value="warning">Warning</option>
                            <option value="critical">Critical</option>
                            <option value="emergency">Emergency</option>
                        </Select>
                    </FormField>
                    <div className="grid grid-cols-2 gap-3">
                        <FormField label="Radius (km)" htmlFor="pa-r" error={radius < 100 || radius > 50000 ? '0.1–50 km' : undefined}>
                            <Input id="pa-r" type="number" min={0.1} max={50} step={0.5} value={radiusKm} onChange={(e) => setRadiusKm(e.target.value)} />
                        </FormField>
                        <FormField label="Active (hours)" htmlFor="pa-h" error={+hours < 1 || +hours > 72 ? '1–72 h' : undefined}>
                            <Input id="pa-h" type="number" min={1} max={72} value={hours} onChange={(e) => setHours(e.target.value)} />
                        </FormField>
                    </div>
                    <FormField label="Latitude" htmlFor="pa-lat" required>
                        <Input id="pa-lat" className="font-mono" value={lat} onChange={(e) => setLat(e.target.value)} />
                    </FormField>
                    <FormField label="Longitude" htmlFor="pa-lon" required>
                        <Input id="pa-lon" className="font-mono" value={lon} onChange={(e) => setLon(e.target.value)} />
                    </FormField>
                </div>
            )}
        </Dialog>
    );
}
