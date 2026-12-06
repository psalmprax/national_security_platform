'use client';

import React, { useMemo, useState } from 'react';
import { toast } from 'sonner';
import { CheckCircle2, Link2, Link2Off, SearchCheck, ShieldAlert } from 'lucide-react';
import { EvidenceLedgerEntry, apiFetch } from '@/lib/api';
import { useEvidenceLedger } from '@/lib/queries';
import { formatDateTime, humanize, shortId, timeAgo } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState, ErrorState, Notice } from '@/components/ui/feedback';
import { Input } from '@/components/ui/form';
import { Column, DataTable } from '@/components/ui/table';

type Row = EvidenceLedgerEntry & { linked: boolean; position: number };

/**
 * Hash-chained evidence ledger. The dashboard re-checks the chain itself:
 * every entry must reference the hash of the entry before it.
 */
export function EvidenceLedger() {
    const ledger = useEvidenceLedger();
    const [hash, setHash] = useState('');
    const [checking, setChecking] = useState(false);
    const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

    const { rows, breaks } = useMemo(() => {
        const asc = [...(ledger.data ?? [])].sort((a, b) => +new Date(a.created_at) - +new Date(b.created_at));
        let breaks = 0;
        const rows: Row[] = asc.map((e, i) => {
            const linked = i === 0 ? true : e.previous_hash === asc[i - 1].content_hash;
            if (!linked) breaks += 1;
            return { ...e, linked, position: i + 1 };
        });
        return { rows: rows.reverse(), breaks };
    }, [ledger.data]);

    const verify = async () => {
        const h = hash.trim().toLowerCase();
        if (!h) return;
        setChecking(true);
        try {
            const res = await apiFetch(`/api/v1/evidence/verify/${encodeURIComponent(h)}`);
            const body = await res.json().catch(() => ({}));
            if (res.ok && body.verified) {
                setResult({
                    ok: true,
                    text:
                        body.chain_valid === false
                            ? 'Hash found, but its link to the previous entry does not match. Escalate before relying on it.'
                            : 'Hash found in the ledger — this evidence is unchanged since it was recorded.',
                });
            } else if (res.status === 404) {
                setResult({ ok: false, text: 'No ledger entry matches this hash. Treat the material as unverified.' });
            } else {
                throw new Error();
            }
        } catch {
            toast.error('Verification service unavailable');
            setResult(null);
        } finally {
            setChecking(false);
        }
    };

    const columns: Column<Row>[] = [
        { key: 'pos', header: '#', width: '56px', cell: (r) => <span className="font-mono text-fg-subtle tabular">{r.position}</span> },
        {
            key: 'when',
            header: 'Recorded',
            cell: (r) => (
                <span title={formatDateTime(r.created_at, { seconds: true })}>
                    {formatDateTime(r.created_at)} <span className="text-fg-subtle">· {timeAgo(r.created_at)}</span>
                </span>
            ),
        },
        { key: 'type', header: 'Entity', cell: (r) => <Badge>{humanize(r.entity_type)}</Badge> },
        { key: 'id', header: 'Entity ID', cell: (r) => <span className="font-mono text-fg-muted">{shortId(r.entity_id)}</span> },
        {
            key: 'hash',
            header: 'Content hash (SHA-256)',
            cell: (r) => (
                <span className="font-mono text-xs text-fg-muted" title={r.content_hash}>
                    {r.content_hash.slice(0, 16)}…{r.content_hash.slice(-6)}
                </span>
            ),
        },
        {
            key: 'link',
            header: 'Chain link',
            cell: (r) =>
                r.linked ? (
                    <span className="flex items-center gap-1.5 text-sm text-success">
                        <Link2 className="h-3.5 w-3.5" /> Linked
                    </span>
                ) : (
                    <span className="flex items-center gap-1.5 text-sm text-critical">
                        <Link2Off className="h-3.5 w-3.5" /> Break
                    </span>
                ),
        },
    ];

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="grid flex-none gap-3 border-b border-line p-4 lg:grid-cols-2">
                {ledger.isLoading ? (
                    <div className="skeleton h-16" />
                ) : rows.length === 0 ? (
                    <Notice tone="neutral" title="No entries yet">
                        Evidence is recorded here as alerts and media are submitted.
                    </Notice>
                ) : breaks === 0 ? (
                    <Notice tone="info" icon={<CheckCircle2 className="h-4 w-4 text-success" />} title={<span className="text-success">Chain intact</span>}>
                        All {rows.length} entries in view link to their predecessor. Checked in this browser just now.
                    </Notice>
                ) : (
                    <Notice tone="danger" icon={<ShieldAlert className="h-4 w-4" />} title={`${breaks} break${breaks === 1 ? '' : 's'} in the chain`}>
                        At least one entry does not reference the previous hash. Escalate to the security officer.
                    </Notice>
                )}
                <div>
                    <label htmlFor="hash" className="mb-1.5 block text-sm font-medium text-fg">
                        Verify a file hash
                    </label>
                    <div className="flex gap-2">
                        <Input
                            id="hash"
                            placeholder="Paste a SHA-256 hash"
                            className="font-mono"
                            value={hash}
                            onChange={(e) => {
                                setHash(e.target.value);
                                setResult(null);
                            }}
                            onKeyDown={(e) => e.key === 'Enter' && verify()}
                        />
                        <Button icon={<SearchCheck className="h-4 w-4" />} loading={checking} onClick={verify} disabled={!hash.trim()}>
                            Verify
                        </Button>
                    </div>
                    {result && <p className={`mt-1.5 text-xs ${result.ok ? 'text-success' : 'text-warning'}`}>{result.text}</p>}
                </div>
            </div>
            {ledger.isError ? (
                <ErrorState description={ledger.error.message} />
            ) : (
                <DataTable
                    columns={columns}
                    rows={rows}
                    getRowId={(r) => r.id}
                    loading={ledger.isLoading}
                    className="flex-1"
                    rowClassName={(r) => (r.linked ? undefined : 'bg-critical/5')}
                    empty={<EmptyState title="Ledger is empty" />}
                />
            )}
        </div>
    );
}
