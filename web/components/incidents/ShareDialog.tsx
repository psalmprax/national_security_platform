'use client';

import React, { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Share2 } from 'lucide-react';
import { Alert } from '@/lib/api';
import { request } from '@/lib/queries';
import { formatDateTime, humanize } from '@/lib/format';
import { shareState, suggestedPartner, useIncidentShares, usePartners } from '@/lib/exchange';
import { Button } from '@/components/ui/button';
import { FormField, Select, Textarea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Notice } from '@/components/ui/feedback';

/**
 * Share an incident with a partner deployment (a neighbouring country's).
 * Only the kind of incident, its priority, where and when, and the note
 * written here are sent: never the reporter or their words.
 */
export function ShareDialog({ open, onClose, alert }: { open: boolean; onClose: () => void; alert: Alert }) {
    const qc = useQueryClient();
    const partners = usePartners(open);
    const shares = useIncidentShares(alert.id, open);
    const [peer, setPeer] = useState('');
    const [precision, setPrecision] = useState('exact');
    const [note, setNote] = useState('');
    const [sending, setSending] = useState(false);

    useEffect(() => {
        if (!open) return;
        const peers = partners.data?.peers ?? [];
        setPeer(suggestedPartner(peers, alert.country_code)?.code ?? peers[0]?.code ?? '');
        setNote('');
    }, [open, partners.data, alert.country_code]);

    const send = async () => {
        setSending(true);
        try {
            await request(`/api/v1/alerts/${alert.id}/share`, { method: 'POST', body: JSON.stringify({ peer, note, precision }) });
            toast.success('Shared', { description: 'The partner is being sent the incident; its answer appears here.' });
            qc.invalidateQueries({ queryKey: ['exchange', 'shares', alert.id] });
        } catch (e) {
            toast.error((e as Error).message);
        } finally {
            setSending(false);
        }
    };

    const peers = partners.data?.peers ?? [];
    return (
        <Dialog
            open={open}
            onClose={onClose}
            title={
                <span className="flex items-center gap-2">
                    <Share2 className="h-4 w-4 text-accent" /> Share with a partner
                </span>
            }
            description={`${humanize(alert.alert_type)} · ${alert.country_name ? `${alert.country_name} (across the border)` : alert.lga_name || alert.state_name || ''}`}
            footer={
                <>
                    <Button variant="ghost" onClick={onClose}>
                        Close
                    </Button>
                    <Button variant="primary" disabled={!peer} loading={sending} onClick={send}>
                        Share
                    </Button>
                </>
            }
        >
            <div className="space-y-4">
                {partners.isError ? (
                    <Notice tone="warning" title="Sharing is not available">
                        {partners.error.message}
                    </Notice>
                ) : peers.length === 0 ? (
                    <Notice tone="info" title="No partners yet">
                        An administrator adds partner deployments under Access control → Partners.
                    </Notice>
                ) : (
                    <>
                        <Notice tone="info" title="What is sent">
                            The kind of incident, its priority and classification, when and where it happened, and your note. Not the reporter, not their words.
                        </Notice>
                        <div className="grid grid-cols-2 gap-3">
                            <FormField label="Partner" htmlFor="sh-peer">
                                <Select id="sh-peer" value={peer} onChange={(e) => setPeer(e.target.value)}>
                                    {peers.map((p) => (
                                        <option key={p.code} value={p.code}>
                                            {p.name} ({p.country})
                                        </option>
                                    ))}
                                </Select>
                            </FormField>
                            <FormField label="Position" htmlFor="sh-prec">
                                <Select id="sh-prec" value={precision} onChange={(e) => setPrecision(e.target.value)}>
                                    <option value="exact">Exact</option>
                                    <option value="area">To about 1 km</option>
                                </Select>
                            </FormField>
                        </div>
                        <FormField label="Note for the partner" htmlFor="sh-note" hint="What they need to know or do. Up to 1000 characters.">
                            <Textarea id="sh-note" maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
                        </FormField>
                    </>
                )}
                {(shares.data ?? []).length > 0 && (
                    <div>
                        <h3 className="mb-1 text-sm font-semibold text-fg">Shared so far</h3>
                        <ul className="divide-y divide-line rounded border border-line text-sm">
                            {(shares.data ?? []).map((s) => (
                                <li key={s.id} className="px-3 py-2">
                                    <div className="flex justify-between gap-2">
                                        <span className="text-fg">{s.peer_name}</span>
                                        <span className="text-xs text-fg-subtle">{formatDateTime(s.created_at)}</span>
                                    </div>
                                    <div className="text-xs text-fg-muted">
                                        {shareState(s)}
                                        {s.ack_note ? ` — “${s.ack_note}”` : ''}
                                        {s.status === 'FAILED' && s.last_error ? ` (${s.last_error})` : ''}
                                    </div>
                                </li>
                            ))}
                        </ul>
                    </div>
                )}
            </div>
        </Dialog>
    );
}
