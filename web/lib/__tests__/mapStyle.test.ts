import { usesWorldview, withWorldview } from '../mapStyle';

describe('map border point of view', () => {
    const classic = ['all', ['==', ['get', 'disputed'], 'false'], ['match', ['get', 'worldview'], ['all', 'US'], true, false]];
    it('swaps the point of view in a boundary filter, wherever it is nested', () => {
        expect(withWorldview(classic, 'IN')).toEqual(['all', ['==', ['get', 'disputed'], 'false'], ['match', ['get', 'worldview'], ['all', 'IN'], true, false]]);
        expect(usesWorldview(classic)).toBe(true);
    });
    it('leaves other filters alone', () => {
        const roads = ['==', ['get', 'class'], 'motorway'];
        expect(withWorldview(roads, 'IN')).toEqual(roads);
        expect(usesWorldview(roads)).toBe(false);
        expect(withWorldview(undefined, 'IN')).toBeUndefined();
    });
});
