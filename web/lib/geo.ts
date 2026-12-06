/**
 * Geography for any country. The deployment tells the dashboard which
 * country it serves (GET /api/v1/deployment): its outline, map view and the
 * names of its areas. Everything here works from that, so a deployment in
 * Ghana, Kenya or Brazil draws its own map with no code change.
 */

export type LonLat = [number, number];
/** west, south, east, north. east > 180 for a country across the antimeridian. */
export type Bounds = [number, number, number, number];

export type Geometry =
    | { type: 'Polygon'; coordinates: number[][][] }
    | { type: 'MultiPolygon'; coordinates: number[][][][] };

/** Every ring of a polygon or multipolygon (outer rings and holes). */
export function ringsOf(geom: Geometry | null | undefined): number[][][] {
    if (!geom) return [];
    if (geom.type === 'Polygon') return geom.coordinates;
    if (geom.type === 'MultiPolygon') return geom.coordinates.flat();
    return [];
}

/**
 * Moves a longitude by whole turns to the copy nearest the map view, so a
 * view across the antimeridian (Fiji, Russia) and outlines kept past ±180°
 * (the United States, Russia) line up.
 */
export function wrapLon(lon: number, bounds: Bounds): number {
    const centre = (bounds[0] + bounds[2]) / 2;
    return lon + Math.round((centre - lon) / 360) * 360;
}

/** Even-odd test over every ring, so holes and islands are both handled. */
export function pointInGeometry(lon: number, lat: number, geom: Geometry | null | undefined, bounds?: Bounds): boolean {
    let inside = false;
    for (const ring of ringsOf(geom)) {
        for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
            const xi = bounds ? wrapLon(ring[i][0], bounds) : ring[i][0];
            const xj = bounds ? wrapLon(ring[j][0], bounds) : ring[j][0];
            const yi = ring[i][1];
            const yj = ring[j][1];
            if (yi > lat !== yj > lat && lon < ((xj - xi) * (lat - yi)) / (yj - yi) + xi) inside = !inside;
        }
    }
    return inside;
}

/**
 * Equirectangular projection into an SVG box `width` wide, with longitudes
 * shortened by the cosine of the middle latitude so countries far from the
 * equator keep their shape.
 */
export function makeProjection(bounds: Bounds, width: number) {
    const [w, s, e, n] = bounds;
    const shrink = Math.max(0.2, Math.cos((((s + n) / 2) * Math.PI) / 180));
    const k = width / Math.max(1e-6, (e - w) * shrink);
    const height = (n - s) * k;
    const project = (lon: number, lat: number): [number, number] => [(wrapLon(lon, bounds) - w) * k * shrink, (n - lat) * k];
    const unproject = (x: number, y: number): LonLat => [w + x / (k * shrink), n - y / k];
    return { k, width, height, project, unproject };
}

/**
 * The viewBox that fills a container of the given shape with the country
 * centred, so the space either side shows its neighbours rather than
 * nothing; and the area that is then visible, in degrees.
 */
export function fillView(proj: ReturnType<typeof makeProjection>, containerW: number, containerH: number) {
    let x = 0;
    let y = 0;
    let w = proj.width;
    let h = proj.height;
    if (containerW > 0 && containerH > 0) {
        const aspect = containerH / containerW;
        if (aspect > h / w) {
            h = w * aspect;
            y = -(h - proj.height) / 2;
        } else {
            w = h / aspect;
            x = -(w - proj.width) / 2;
        }
    }
    const [west, north] = proj.unproject(x, y);
    const [east, south] = proj.unproject(x + w, y + h);
    return { viewBox: [x, y, w, h] as const, visible: [west, Math.max(south, -90), east, Math.min(north, 90)] as Bounds };
}

/** Widens a country's bounds a little so its outline does not touch the edge. */
export function padBounds([w, s, e, n]: Bounds, fraction = 0.04): Bounds {
    const pad = Math.max(e - w, n - s) * fraction;
    return [w - pad, Math.max(s - pad, -90), e + pad, Math.min(n + pad, 90)];
}

/**
 * A point inside the part of a shape that is in view, for its label: the
 * one closest to the middle of that part, or null when none is in view.
 */
export function labelPoint(geom: Geometry | null | undefined, view: Bounds): LonLat | null {
    let [w, s, e, n] = [Infinity, Infinity, -Infinity, -Infinity];
    for (const ring of ringsOf(geom)) {
        for (const [lon, lat] of ring) {
            const x = wrapLon(lon, view);
            w = Math.min(w, x);
            e = Math.max(e, x);
            s = Math.min(s, lat);
            n = Math.max(n, lat);
        }
    }
    [w, s, e, n] = [Math.max(w, view[0]), Math.max(s, view[1]), Math.min(e, view[2]), Math.min(n, view[3])];
    if (!(w < e && s < n)) return null;
    const cx = (w + e) / 2;
    const cy = (s + n) / 2;
    let best: LonLat | null = null;
    let bestD = Infinity;
    const steps = 12;
    for (let i = 1; i < steps; i++) {
        for (let j = 1; j < steps; j++) {
            const lon = w + ((e - w) * i) / steps;
            const lat = s + ((n - s) * j) / steps;
            if (!pointInGeometry(lon, lat, geom, view)) continue;
            const d = (lon - cx) ** 2 + (lat - cy) ** 2;
            if (d < bestD) {
                bestD = d;
                best = [lon, lat];
            }
        }
    }
    return best;
}

/** SVG path for a polygon or multipolygon. */
export function geometryPath(geom: Geometry | null | undefined, project: (lon: number, lat: number) => [number, number]): string {
    return ringsOf(geom)
        .filter((r) => r.length > 2)
        .map(
            (ring) =>
                ring
                    .map(([lon, lat], i) => {
                        const [x, y] = project(lon, lat);
                        return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
                    })
                    .join('') + 'Z',
        )
        .join(' ');
}

/** A regular dot grid inside the outline, about `across` dots across the widest side. */
export function dotGrid(geom: Geometry | null | undefined, bounds: Bounds, across = 60): LonLat[] {
    const [w, s, e, n] = bounds;
    const step = Math.max(e - w, n - s) / across;
    const dots: LonLat[] = [];
    if (!(step > 0)) return dots;
    for (let lat = s + step / 2; lat <= n; lat += step) {
        for (let lon = w + step / 2; lon <= e; lon += step) {
            if (pointInGeometry(lon, lat, geom, bounds)) dots.push([lon, lat]);
        }
    }
    return dots;
}

/** Whether a point is a real position inside (or near) the map view. */
export function inView(lon: number, lat: number, bounds: Bounds, margin = 1): boolean {
    if (!Number.isFinite(lat) || !Number.isFinite(lon) || (lat === 0 && lon === 0)) return false;
    const x = wrapLon(lon, bounds);
    return x >= bounds[0] - margin && x <= bounds[2] + margin && lat >= bounds[1] - margin && lat <= bounds[3] + margin;
}

/** The south-west and north-east corners Mapbox takes for a view. */
export function fitBoundsFor(bounds: Bounds): [[number, number], [number, number]] {
    return [
        [bounds[0], bounds[1]],
        [bounds[2], bounds[3]],
    ];
}

export interface LabelCandidate {
    x: number;
    y: number;
    text: string;
    /** Higher goes first when labels would overlap (e.g. the area's size). */
    weight: number;
}

/**
 * Keeps the labels that fit without overlapping, heaviest first, so a map of
 * 16 regions shows all of them and a map of 700 districts stays readable.
 */
export function placeLabels<T extends LabelCandidate>(candidates: T[], fontSize: number, max = 40): T[] {
    const boxes: [number, number, number, number][] = [];
    const kept: T[] = [];
    const pad = fontSize * 0.3;
    for (const c of [...candidates].sort((a, b) => b.weight - a.weight)) {
        if (kept.length >= max) break;
        const w = c.text.length * fontSize * 0.56;
        const box: [number, number, number, number] = [c.x - w / 2 - pad, c.y - fontSize / 2 - pad, c.x + w / 2 + pad, c.y + fontSize / 2 + pad];
        if (boxes.some((b) => box[0] < b[2] && box[2] > b[0] && box[1] < b[3] && box[3] > b[1])) continue;
        boxes.push(box);
        kept.push(c);
    }
    return kept;
}

/** Rough size of an area in square degrees (for choosing which to label). */
export function roughSize(geom: Geometry | null | undefined): number {
    if (!geom) return 0;
    const ringArea = (ring: number[][]) => {
        let a = 0;
        for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) a += (ring[j][0] + ring[i][0]) * (ring[j][1] - ring[i][1]);
        return Math.abs(a / 2);
    };
    const polygons = geom.type === 'Polygon' ? [geom.coordinates] : geom.type === 'MultiPolygon' ? geom.coordinates : [];
    // The first ring of each polygon is its outline; the others are holes.
    return polygons.reduce((sum, rings) => sum + rings.reduce((s, r, i) => s + (i === 0 ? 1 : -1) * ringArea(r), 0), 0);
}

/** "Western North Region" → "Western North" when the level is called Region. */
export function shortAreaName(name: string, levelLabel: string): string {
    const suffix = ` ${levelLabel}`;
    return name.toLowerCase().endsWith(suffix.toLowerCase()) && name.length > suffix.length + 2 ? name.slice(0, -suffix.length) : name;
}
