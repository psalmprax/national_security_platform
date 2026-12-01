/**
 * Mapbox's own styles draw disputed borders from one point of view (US by
 * default), written into each boundary layer's filter as
 * ["match", ["get", "worldview"], ["all", "US"], true, false]. This swaps
 * that point of view for the deployment's, so for example a deployment in
 * India shows India's borders. Newer styles read the map's worldview option
 * instead; this covers the classic ones.
 */
export function withWorldview(filter: unknown, worldview: string): unknown {
    if (!Array.isArray(filter)) return filter;
    if (
        filter[0] === 'match' &&
        Array.isArray(filter[1]) &&
        filter[1][0] === 'get' &&
        filter[1][1] === 'worldview' &&
        Array.isArray(filter[2])
    ) {
        return ['match', filter[1], ['all', worldview], ...filter.slice(3)];
    }
    return filter.map((part) => withWorldview(part, worldview));
}

/** Whether a filter mentions the worldview at all (so only those layers are touched). */
export function usesWorldview(filter: unknown): boolean {
    return JSON.stringify(filter ?? null).includes('"worldview"');
}
