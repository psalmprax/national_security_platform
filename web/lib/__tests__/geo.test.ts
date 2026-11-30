import { STATE_CAPITALS, dotGrid, isInNigeria, makeProjection, nearestCapital } from '../geo';

describe('national outline', () => {
    it('contains every state capital', () => {
        const outside = STATE_CAPITALS.filter((c) => !isInNigeria(c.lon, c.lat)).map((c) => c.capital);
        expect(outside).toEqual([]);
    });
    it('excludes neighbouring capitals', () => {
        expect(isInNigeria(2.42, 6.37)).toBe(false); // Cotonou
        expect(isInNigeria(2.11, 13.51)).toBe(false); // Niamey
        expect(isInNigeria(11.52, 3.87)).toBe(false); // Yaoundé
    });
    it('produces a dot grid only inside the outline', () => {
        const dots = dotGrid(0.5);
        expect(dots.length).toBeGreaterThan(100);
        expect(dots.every(([lon, lat]) => isInNigeria(lon, lat))).toBe(true);
    });
});

describe('projection and lookup', () => {
    it('projects north to the top of the map', () => {
        const { project } = makeProjection(1000);
        expect(project(8, 13)[1]).toBeLessThan(project(8, 5)[1]);
    });
    it('finds the nearest capital', () => {
        expect(nearestCapital(7.5, 9.1)?.capital).toBe('Abuja');
    });
});
