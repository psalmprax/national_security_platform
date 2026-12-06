// Writes a MapLibre style for the country tiles made by make-tiles.sh
// (run from a folder where @protomaps/basemaps is installed). Everything is
// read from the deployment's own /tiles.
import { layers, namedFlavor } from '@protomaps/basemaps';

const flavor = process.env.FLAVOR || 'dark';
const style = {
    version: 8,
    glyphs: '/tiles/fonts/{fontstack}/{range}.pbf',
    sprite: `/tiles/sprites/v4/${flavor}`,
    sources: {
        protomaps: {
            type: 'vector',
            url: 'pmtiles:///tiles/country.pmtiles',
            attribution: '© OpenStreetMap contributors (ODbL), Protomaps',
        },
    },
    layers: layers('protomaps', namedFlavor(flavor), { lang: process.env.LANG_CODE || 'en' }),
};
process.stdout.write(JSON.stringify(style));
