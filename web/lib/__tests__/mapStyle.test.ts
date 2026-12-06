import { usesWorldview, withWorldview } from '../mapStyle';
import { mapEngine } from '../mapStyle';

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


describe('mapEngine', () => {
    it('uses self-hosted tiles without a token, Mapbox with one, else the offline map', () => {
        expect(mapEngine('/tiles/style.json', '')).toBe('maplibre');
        expect(mapEngine('https://tiles.gov.example/style.json', 'pk.x')).toBe('maplibre');
        expect(mapEngine('mapbox://styles/me/custom', 'pk.x')).toBe('mapbox');
        expect(mapEngine('mapbox://styles/me/custom', '')).toBe('none');
        expect(mapEngine(undefined, 'pk.x')).toBe('mapbox');
        expect(mapEngine('', '')).toBe('none');
    });
});
