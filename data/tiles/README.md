# Street-map tiles (offline maps)

`tools/tiles/make-tiles.sh <country>` fills this folder with one country's
street map: `country.pmtiles`, `fonts/`, `sprites/` and `style.json`. The
gateway serves it at `/tiles/`; set `NSP_MAP_STYLE_URL=/tiles/style.json` and
the dashboard draws streets with MapLibre, with no Mapbox account and no
internet. Only this README is kept in git.
