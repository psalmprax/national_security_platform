import type { EvidenceLedgerEntry } from './api';

export type ChainRow = EvidenceLedgerEntry & { linked: boolean; signed: boolean; position: number };

/**
 * Orders ledger entries oldest first and checks each link. A signed record
 * points at the record hash of the one before it; a legacy (unsigned) record
 * pointed at the content hash. The oldest entry in view has nothing to check
 * against and counts as linked.
 */
export function chainRows(entries: readonly EvidenceLedgerEntry[]): { rows: ChainRow[]; breaks: number } {
    const asc = [...entries].sort((a, b) => {
        if (typeof a.sequence === 'number' && typeof b.sequence === 'number') return a.sequence - b.sequence;
        return +new Date(a.created_at) - +new Date(b.created_at);
    });
    let breaks = 0;
    const rows = asc.map((e, i) => {
        const prev = asc[i - 1];
        const linked = !prev || e.previous_hash === (prev.record_hash || prev.content_hash);
        if (!linked) breaks += 1;
        return { ...e, linked, signed: (e.integrity_version ?? 0) >= 1, position: typeof e.sequence === 'number' ? e.sequence : i + 1 };
    });
    return { rows, breaks };
}
