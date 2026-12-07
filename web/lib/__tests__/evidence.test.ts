import { chainRows } from '../evidence';

const legacy = (id: string, content: string, prev: string, at: string) => ({
    id, entity_type: 'alert', entity_id: id, content_hash: content, previous_hash: prev, created_at: at,
});

describe('chainRows', () => {
    it('links signed records by the previous record hash and legacy records by content hash', () => {
        const { rows, breaks } = chainRows([
            { ...legacy('c', 'h3', 'r2', '2026-12-07T10:02:00Z'), sequence: 3, record_hash: 'r3', integrity_version: 1 },
            legacy('a', 'h1', 'GENESIS', '2026-12-07T10:00:00Z'),
            { ...legacy('b', 'h2', 'h1', '2026-12-07T10:01:00Z'), sequence: 2, record_hash: 'r2', integrity_version: 1 },
        ]);
        expect(breaks).toBe(0);
        expect(rows.map((r) => r.id)).toEqual(['a', 'b', 'c']);
        expect(rows.map((r) => r.signed)).toEqual([false, true, true]);
    });

    it('reports a break when a record does not point at the one before', () => {
        const { rows, breaks } = chainRows([
            { ...legacy('a', 'h1', 'GENESIS', '2026-12-07T10:00:00Z'), sequence: 1, record_hash: 'r1', integrity_version: 1 },
            { ...legacy('b', 'h2', 'h1', '2026-12-07T10:01:00Z'), sequence: 2, record_hash: 'r2', integrity_version: 1 },
        ]);
        expect(breaks).toBe(1);
        expect(rows[1].linked).toBe(false);
    });
});
