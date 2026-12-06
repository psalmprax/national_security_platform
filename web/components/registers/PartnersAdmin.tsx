'use client';

import React, { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Handshake, Plus, Trash2 } from 'lucide-react';
import { request } from '@/lib/queries';
import { formatDate } from '@/lib/format';
import { Partner, partnerRequest, usePartners } from '@/lib/exchange';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState, Notice } from '@/components/ui/feedback';
import { FormField, Input, Select, Textarea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/overlay';
import { Column, DataTable } from '@/components/ui/table';

const EMPTY = { code: '', country: '', name: '', url: '', public_key: '', max_classification: 'CONFIDENTIAL' };

/**
 * Partner deployments this one shares incidents with. Both sides add each
 * other by hand, exchanging their codes, addresses and public keys.
 */
export function PartnersAdmin() {
    const qc = useQueryClient();
    const dir = usePartners();
    const [adding, setAdding] = useState(false);
    const [form, setForm] = useState(EMPTY);
    const [error, setError] = useState<string | null>(null);
    const set = (k: keyof typeof EMPTY) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setForm({ ...form, [k]: e.target.value });

    const add = useMutation({
        mutationFn: (body: Record<string, string>) => request<Partner>('/api/v1/exchange/peers', { method: 'POST', body: JSON.stringify(body) }),
        onSuccess: () => {
            toast.success('Partner added');
            qc.invalidateQueries({ queryKey: ['exchange', 'peers'] });
            setAdding(false);
            setForm(EMPTY);
        },
        onError: (e: Error) => setError(e.message),
    });
    const remove = useMutation({
        mutationFn: (code: string) => request(`/api/v1/exchange/peers/${code}`, { method: 'DELETE' }),
        onSuccess: () => {
            toast.success('Partner removed; its messages are now refused');
            qc.invalidateQueries({ queryKey: ['exchange', 'peers'] });
        },
        onError: (e: Error) => toast.error(e.message),
    });

    if (dir.isError) {
        return (
            <div className="p-6">
                <ErrorState description={dir.error.message} />
            </div>
        );
    }
    const columns: Column<Partner>[] = [
        { key: 'name', header: 'Partner', cell: (p) => <span className="font-medium text-fg">{p.name}</span> },
        { key: 'code', header: 'Code', cell: (p) => <span className="font-mono text-xs">{p.code}</span> },
        { key: 'country', header: 'Country', cell: (p) => p.country },
        { key: 'url', header: 'Address', cell: (p) => <span className="font-mono text-xs text-fg-muted">{p.url}</span> },
        { key: 'max', header: 'Up to', cell: (p) => <Badge>{p.max_classification}</Badge> },
        { key: 'since', header: 'Since', cell: (p) => formatDate(p.created_at) },
        {
            key: 'remove',
            header: '',
            align: 'right',
            cell: (p) => (
                <Button size="sm" variant="ghost" icon={<Trash2 className="h-3.5 w-3.5" />} aria-label={`Remove ${p.name}`} onClick={() => remove.mutate(p.code)} />
            ),
        },
    ];
    return (
        <div className="flex min-h-0 flex-1 flex-col gap-4 p-6">
            {dir.data && (
                <Notice tone="info" title={`This deployment: ${dir.data.self.name} (code ${dir.data.self.code})`}>
                    Give partners this public key and your API address; they add you the same way.
                    <code className="mt-2 block break-all rounded bg-raised px-2 py-1 font-mono text-xs text-fg">{dir.data.public_key}</code>
                </Notice>
            )}
            <div className="flex justify-end">
                <Button variant="primary" icon={<Plus className="h-4 w-4" />} onClick={() => setAdding(true)}>
                    Add partner
                </Button>
            </div>
            <DataTable
                columns={columns}
                rows={dir.data?.peers ?? []}
                getRowId={(p) => p.id}
                loading={dir.isLoading}
                empty={<EmptyState icon={<Handshake className="h-5 w-5" />} title="No partners" description="Add a neighbouring country's deployment to share incidents across the border." />}
            />
            <Dialog
                open={adding}
                onClose={() => setAdding(false)}
                title="Add a partner deployment"
                footer={
                    <>
                        <Button variant="ghost" onClick={() => setAdding(false)}>
                            Cancel
                        </Button>
                        <Button
                            variant="primary"
                            loading={add.isPending}
                            onClick={() => {
                                const r = partnerRequest(form);
                                setError(r.error ?? null);
                                if (r.body) add.mutate(r.body);
                            }}
                        >
                            Add
                        </Button>
                    </>
                }
            >
                <div className="grid grid-cols-2 gap-4">
                    <FormField label="Name" htmlFor="pn-name">
                        <Input id="pn-name" value={form.name} onChange={set('name')} placeholder="Togo" />
                    </FormField>
                    <FormField label="Code" htmlFor="pn-code" hint="Its tenant code">
                        <Input id="pn-code" value={form.code} onChange={set('code')} placeholder="tg" />
                    </FormField>
                    <FormField label="Country" htmlFor="pn-country">
                        <Input id="pn-country" maxLength={2} value={form.country} onChange={set('country')} placeholder="TG" />
                    </FormField>
                    <FormField label="Share up to" htmlFor="pn-max" hint="Nothing more sensitive is ever sent">
                        <Select id="pn-max" value={form.max_classification} onChange={set('max_classification')}>
                            <option value="UNCLASSIFIED">Unclassified</option>
                            <option value="RESTRICTED">Restricted</option>
                            <option value="CONFIDENTIAL">Confidential</option>
                            <option value="SECRET">Secret</option>
                        </Select>
                    </FormField>
                    <FormField label="API address" htmlFor="pn-url" className="col-span-2">
                        <Input id="pn-url" value={form.url} onChange={set('url')} placeholder="https://api.tg.example.org" />
                    </FormField>
                    <FormField label="Public key" htmlFor="pn-key" className="col-span-2" hint="From the partner's administrator, or GET /api/v1/exchange/identity on its address">
                        <Textarea id="pn-key" rows={2} value={form.public_key} onChange={set('public_key')} className="font-mono text-xs" />
                    </FormField>
                    {error && <p className="col-span-2 text-sm text-critical">{error}</p>}
                </div>
            </Dialog>
        </div>
    );
}
