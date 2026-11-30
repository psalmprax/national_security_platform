/**
 * Lightweight geography for Nigeria, used by the offline national map.
 * The outline is a simplified national boundary (~60 vertices) — accurate
 * enough for a situational overview, not for measurement. State capitals come
 * from platform/schema/014_national_coverage.sql.
 */

export type LonLat = [number, number];

export const NIGERIA_OUTLINE: LonLat[] = [
    // Benin border, south to north
    [2.69, 6.37], [2.73, 6.8], [2.72, 7.6], [2.77, 8.4], [2.95, 8.9], [3.15, 9.3], [3.4, 9.85],
    [3.65, 10.25], [3.85, 10.45], [3.75, 10.9], [3.65, 11.4], [3.6, 11.7],
    // Niger border, west to east
    [3.62, 12.55], [4.1, 13.45], [4.5, 13.68], [5.3, 13.75], [5.95, 13.68], [6.3, 13.65], [6.75, 13.3],
    [7.2, 13.12], [7.8, 13.35], [8.3, 13.05], [9.0, 12.82], [9.6, 12.8], [10.1, 13.25], [10.7, 13.38],
    [11.4, 13.37], [12.1, 13.1], [12.5, 13.1], [13.15, 13.55], [13.63, 13.71],
    // Lake Chad, then Cameroon border north to south
    [14.08, 13.08], [14.2, 12.75], [14.65, 12.2], [14.6, 11.6], [14.0, 11.25], [13.75, 10.95], [13.45, 10.5],
    [13.25, 10.1], [13.15, 9.6], [12.9, 9.35], [12.8, 8.75], [12.25, 8.45], [12.0, 7.7], [11.8, 7.05],
    [11.3, 6.5], [11.05, 6.45], [10.6, 6.95], [10.2, 7.0], [9.8, 6.8], [9.45, 6.4], [8.9, 5.95], [8.85, 5.4],
    [8.6, 4.85], [8.55, 4.55],
    // Atlantic coast, east to west
    [8.25, 4.6], [7.6, 4.45], [7.15, 4.4], [6.7, 4.32], [6.1, 4.27], [5.8, 4.45], [5.45, 4.95], [5.2, 5.55],
    [4.9, 6.05], [4.55, 6.3], [4.0, 6.38], [3.4, 6.42],
];

export interface Capital {
    state: string;
    code: string;
    capital: string;
    lon: number;
    lat: number;
}

export const STATE_CAPITALS: Capital[] = [
    { state: 'Abia', code: 'NG-AB', capital: 'Umuahia', lon: 7.5, lat: 5.5 },
    { state: 'Adamawa', code: 'NG-AD', capital: 'Yola', lon: 12.5, lat: 9.2 },
    { state: 'Akwa Ibom', code: 'NG-AK', capital: 'Uyo', lon: 7.9, lat: 5.0 },
    { state: 'Anambra', code: 'NG-AN', capital: 'Awka', lon: 7.1, lat: 6.2 },
    { state: 'Bauchi', code: 'NG-BA', capital: 'Bauchi', lon: 9.8, lat: 10.3 },
    { state: 'Bayelsa', code: 'NG-BY', capital: 'Yenagoa', lon: 6.3, lat: 4.9 },
    { state: 'Benue', code: 'NG-BE', capital: 'Makurdi', lon: 8.6, lat: 7.7 },
    { state: 'Borno', code: 'NG-BO', capital: 'Maiduguri', lon: 13.2, lat: 11.9 },
    { state: 'Cross River', code: 'NG-CR', capital: 'Calabar', lon: 8.4, lat: 5.0 },
    { state: 'Delta', code: 'NG-DE', capital: 'Asaba', lon: 6.7, lat: 6.2 },
    { state: 'Ebonyi', code: 'NG-EB', capital: 'Abakaliki', lon: 8.1, lat: 6.3 },
    { state: 'Edo', code: 'NG-ED', capital: 'Benin City', lon: 5.6, lat: 6.3 },
    { state: 'Ekiti', code: 'NG-EK', capital: 'Ado Ekiti', lon: 5.3, lat: 7.6 },
    { state: 'Enugu', code: 'NG-EN', capital: 'Enugu', lon: 7.5, lat: 6.4 },
    { state: 'Federal Capital Territory', code: 'NG-FC', capital: 'Abuja', lon: 7.45, lat: 9.05 },
    { state: 'Gombe', code: 'NG-GO', capital: 'Gombe', lon: 11.2, lat: 10.3 },
    { state: 'Imo', code: 'NG-IM', capital: 'Owerri', lon: 7.0, lat: 5.5 },
    { state: 'Jigawa', code: 'NG-JI', capital: 'Dutse', lon: 9.3, lat: 11.7 },
    { state: 'Kaduna', code: 'NG-KD', capital: 'Kaduna', lon: 7.4, lat: 10.5 },
    { state: 'Kano', code: 'NG-KN', capital: 'Kano', lon: 8.5, lat: 12.0 },
    { state: 'Katsina', code: 'NG-KT', capital: 'Katsina', lon: 7.6, lat: 13.0 },
    { state: 'Kebbi', code: 'NG-KE', capital: 'Birnin Kebbi', lon: 4.2, lat: 12.4 },
    { state: 'Kogi', code: 'NG-KO', capital: 'Lokoja', lon: 6.7, lat: 7.8 },
    { state: 'Kwara', code: 'NG-KW', capital: 'Ilorin', lon: 4.5, lat: 8.5 },
    { state: 'Lagos', code: 'NG-LA', capital: 'Ikeja', lon: 3.4, lat: 6.5 },
    { state: 'Nasarawa', code: 'NG-NA', capital: 'Lafia', lon: 8.5, lat: 8.5 },
    { state: 'Niger', code: 'NG-NI', capital: 'Minna', lon: 6.5, lat: 9.6 },
    { state: 'Ogun', code: 'NG-OG', capital: 'Abeokuta', lon: 3.3, lat: 7.1 },
    { state: 'Ondo', code: 'NG-ON', capital: 'Akure', lon: 5.2, lat: 7.2 },
    { state: 'Osun', code: 'NG-OS', capital: 'Osogbo', lon: 4.5, lat: 7.8 },
    { state: 'Oyo', code: 'NG-OY', capital: 'Ibadan', lon: 3.9, lat: 7.4 },
    { state: 'Plateau', code: 'NG-PL', capital: 'Jos', lon: 8.9, lat: 9.9 },
    { state: 'Rivers', code: 'NG-RI', capital: 'Port Harcourt', lon: 7.0, lat: 4.8 },
    { state: 'Sokoto', code: 'NG-SO', capital: 'Sokoto', lon: 5.2, lat: 13.0 },
    { state: 'Taraba', code: 'NG-TA', capital: 'Jalingo', lon: 11.4, lat: 8.9 },
    { state: 'Yobe', code: 'NG-YO', capital: 'Damaturu', lon: 12.0, lat: 11.8 },
    { state: 'Zamfara', code: 'NG-ZA', capital: 'Gusau', lon: 6.7, lat: 12.2 },
];

/** Bounding box used by the national map projection. */
export const BOUNDS = { minLon: 2.45, maxLon: 14.9, minLat: 4.0, maxLat: 14.05 };
export const NIGERIA_CENTER: LonLat = [8.6753, 9.082];

export function pointInPolygon([x, y]: LonLat, poly: LonLat[]): boolean {
    let inside = false;
    for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
        const [xi, yi] = poly[i];
        const [xj, yj] = poly[j];
        if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
    }
    return inside;
}

export function isInNigeria(lon: number, lat: number): boolean {
    return pointInPolygon([lon, lat], NIGERIA_OUTLINE);
}

/** Equirectangular projection into an SVG box `width` wide. */
export function makeProjection(width: number) {
    const k = width / (BOUNDS.maxLon - BOUNDS.minLon);
    const height = (BOUNDS.maxLat - BOUNDS.minLat) * k;
    const project = (lon: number, lat: number): [number, number] => [(lon - BOUNDS.minLon) * k, (BOUNDS.maxLat - lat) * k];
    return { k, width, height, project };
}

/** Regular dot grid clipped to the national outline. */
export function dotGrid(step = 0.22): LonLat[] {
    const dots: LonLat[] = [];
    for (let lat = BOUNDS.minLat; lat <= BOUNDS.maxLat; lat += step) {
        for (let lon = BOUNDS.minLon; lon <= BOUNDS.maxLon; lon += step) {
            if (isInNigeria(lon, lat)) dots.push([lon, lat]);
        }
    }
    return dots;
}

/** Nearest state capital to a point — used to label incidents with no resolved state. */
export function nearestCapital(lon: number, lat: number): Capital | null {
    let best: Capital | null = null;
    let bestD = Infinity;
    for (const c of STATE_CAPITALS) {
        const d = (c.lon - lon) ** 2 + (c.lat - lat) ** 2;
        if (d < bestD) {
            bestD = d;
            best = c;
        }
    }
    return best;
}
