import { Bounds, Geometry, dotGrid, fillView, geometryPath, inView, labelPoint, makeProjection, padBounds, placeLabels, pointInGeometry, ringsOf, roughSize, shortAreaName, wrapLon } from '../geo';

// A square country with a lake (hole) and an island.
const country: Geometry = {
    type: 'MultiPolygon',
    coordinates: [
        [
            [[0, 0], [10, 0], [10, 10], [0, 10], [0, 0]],
            [[4, 4], [6, 4], [6, 6], [4, 6], [4, 4]],
        ],
        [[[12, 2], [13, 2], [13, 3], [12, 3], [12, 2]]],
    ],
};
const bounds: Bounds = [0, 0, 13, 10];

// Fiji: islands either side of 180°, outline in plain longitudes.
const fiji: Geometry = {
    type: 'MultiPolygon',
    coordinates: [
        [[[177, -18.5], [179.9, -18.5], [179.9, -16], [177, -16], [177, -18.5]]],
        [[[-180, -17.2], [-179.7, -17.2], [-179.7, -16.8], [-180, -16.8], [-180, -17.2]]],
    ],
};
const fijiBounds: Bounds = [177, -18.5, 180.3, -16];

describe('point in a country', () => {
    it('handles holes and islands', () => {
        expect(pointInGeometry(2, 2, country)).toBe(true);
        expect(pointInGeometry(5, 5, country)).toBe(false); // in the lake
        expect(pointInGeometry(12.5, 2.5, country)).toBe(true); // on the island
        expect(pointInGeometry(11, 5, country)).toBe(false);
        expect(pointInGeometry(1, 1, null)).toBe(false);
        expect(ringsOf({ type: 'Polygon', coordinates: [[[0, 0], [1, 0], [0, 1], [0, 0]]] })).toHaveLength(1);
    });
    it('handles a country across the antimeridian', () => {
        expect(wrapLon(-179.8, fijiBounds)).toBeCloseTo(180.2);
        expect(wrapLon(178, fijiBounds)).toBe(178);
        expect(pointInGeometry(180.15, -17, fiji, fijiBounds)).toBe(true);
        expect(inView(-179.8, -17, fijiBounds)).toBe(true);
        expect(inView(0, 0, fijiBounds)).toBe(false);
    });
});

describe('drawing', () => {
    it('projects north up and keeps shapes away from the equator', () => {
        const { project, height } = makeProjection(bounds, 1000);
        expect(project(5, 9)[1]).toBeLessThan(project(5, 1)[1]);
        expect(project(0, 10)).toEqual([0, 0]);
        expect(height).toBeGreaterThan(700);
        // Norway-like latitudes: a degree of longitude is about half a degree of latitude.
        const north = makeProjection([5, 58, 15, 71], 1000);
        expect(north.height).toBeGreaterThan(2000);
    });
    it('draws every ring and a dot grid only inside the country', () => {
        const { project } = makeProjection(bounds, 1000);
        expect(geometryPath(country, project).match(/Z/g)).toHaveLength(3);
        const dots = dotGrid(country, bounds, 30);
        expect(dots.length).toBeGreaterThan(300);
        expect(dots.every(([lon, lat]) => pointInGeometry(lon, lat, country))).toBe(true);
        expect(dotGrid(country, [0, 0, 0, 0])).toEqual([]);
    });
    it('rejects positions that are missing or far outside', () => {
        expect(inView(5, 5, bounds)).toBe(true);
        expect(inView(13.5, 10.5, bounds)).toBe(true);
        expect(inView(40, 5, bounds)).toBe(false);
        expect(inView(NaN, 5, bounds)).toBe(false);
    });
});

describe('labels', () => {
    it('keeps the heaviest labels that do not overlap', () => {
        const kept = placeLabels(
            [
                { x: 100, y: 100, text: 'Small', weight: 1 },
                { x: 105, y: 102, text: 'Big region', weight: 10 },
                { x: 400, y: 100, text: 'Far', weight: 0.5 },
            ],
            12,
        );
        expect(kept.map((k) => k.text)).toEqual(['Big region', 'Far']);
        expect(placeLabels([{ x: 0, y: 0, text: 'a', weight: 1 }, { x: 500, y: 0, text: 'b', weight: 1 }], 12, 1)).toHaveLength(1);
    });
    it('sizes areas and shortens names', () => {
        expect(roughSize(country)).toBeCloseTo(100 - 4 + 1);
        expect(roughSize(undefined)).toBe(0);
        expect(shortAreaName('Western North Region', 'Region')).toBe('Western North');
        expect(shortAreaName('Lagos', 'State')).toBe('Lagos');
        expect(shortAreaName('Region', 'Region')).toBe('Region');
    });
});

describe('filling the panel and neighbours', () => {
    it('widens the view to the panel, keeping the country centred', () => {
        const proj = makeProjection(bounds, 1000);
        const wide = fillView(proj, 2000, 1000);
        expect(wide.viewBox[2] / wide.viewBox[3]).toBeCloseTo(2);
        expect(wide.viewBox[0]).toBeLessThan(0);
        expect(wide.visible[0]).toBeLessThan(bounds[0]);
        expect(wide.visible[2]).toBeGreaterThan(bounds[2]);
        const tall = fillView(proj, 500, 2000);
        expect(tall.visible[1]).toBeLessThan(bounds[1]);
        expect(fillView(proj, 0, 0).viewBox).toEqual([0, 0, proj.width, proj.height]);
        const [lon, lat] = proj.unproject(...proj.project(5, 5));
        expect(lon).toBeCloseTo(5);
        expect(lat).toBeCloseTo(5);
        expect(padBounds([0, 0, 10, 10], 0.1)).toEqual([-1, -1, 11, 11]);
    });
    it('puts a neighbour label inside the part that is in view', () => {
        const neighbour: Geometry = { type: 'Polygon', coordinates: [[[10, 0], [20, 0], [20, 10], [10, 10], [10, 0]]] };
        const at = labelPoint(neighbour, [0, 0, 14, 10])!;
        expect(at[0]).toBeGreaterThan(10);
        expect(at[0]).toBeLessThan(14);
        expect(labelPoint(neighbour, [0, 0, 9, 10])).toBeNull();
        // Outlines kept past 180° (the United States) line up with a view on the other side.
        expect(wrapLon(260, [-141, 41, -52, 84])).toBe(-100);
    });
});
