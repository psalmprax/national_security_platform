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

/**
 * Which street-map engine to use:
 *  - "maplibre" when the deployment names a style of its own that is not a
 *    Mapbox one (self-hosted tiles, e.g. /tiles/style.json reading a
 *    country PMTiles file): no token and no internet needed;
 *  - "mapbox" when a Mapbox token is configured;
 *  - "none": the offline national map only.
 */
export function mapEngine(styleUrl: string | null | undefined, mapboxToken: string | null | undefined): 'maplibre' | 'mapbox' | 'none' {
    const s = (styleUrl ?? '').trim();
    if (s && !s.startsWith('mapbox://')) return 'maplibre';
    if (mapboxToken) return 'mapbox';
    return 'none';
}
