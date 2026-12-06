#!/usr/bin/env bash
# Builds the street-map tiles for one country, for deployments that run
# without the internet (or without a Mapbox account): one PMTiles file cut
# from the Protomaps planet build (OpenStreetMap data, ODbL), the fonts and
# icons it needs, and a MapLibre style that reads them from /tiles.
#
# Run once on a machine with internet access, then copy the output folder to
# the deployment's tiles volume (docker-compose: ./data/tiles; Kubernetes:
# the map-tiles volume) and set NSP_MAP_STYLE_URL=/tiles/style.json.
#
#   tools/tiles/make-tiles.sh GH            # bounds from the built-in catalogue
#   tools/tiles/make-tiles.sh GH out/ 14    # output folder, highest zoom
#
# Needs: go (for the country's bounds), node and npm (for the style), curl,
# unzip, and the pmtiles command (https://github.com/protomaps/go-pmtiles/releases).
set -euo pipefail

COUNTRY=${1:?usage: make-tiles.sh <ISO2 country> [out dir] [max zoom]}
OUT=${2:-tiles-$COUNTRY}
MAXZOOM=${3:-14}
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
FLAVOR=${FLAVOR:-dark}
LANG_CODE=${LANG_CODE:-en}
BUILD=${PROTOMAPS_BUILD:-}

command -v pmtiles >/dev/null || { echo "install the pmtiles command first: https://github.com/protomaps/go-pmtiles/releases" >&2; exit 1; }
mkdir -p "$OUT"

# The country with a margin, so neighbours near the border have streets too.
BBOX=$(cd "$ROOT/backend/core-api" && go run ./cmd/nsp-admin country-bounds -country "$COUNTRY" -margin 0.5)
echo "country $COUNTRY, bounds $BBOX"

# The newest daily planet build, unless one is named.
if [ -z "$BUILD" ]; then
  BUILD=$(curl -fsS https://build-metadata.protomaps.dev/builds.json | node -e '
    let s = ""; process.stdin.on("data", d => s += d).on("end", () => {
      const b = JSON.parse(s).map(x => x.key).filter(k => k.endsWith(".pmtiles")).sort();
      console.log(b[b.length - 1]); });')
fi
echo "planet build $BUILD"
pmtiles extract "https://build.protomaps.com/$BUILD" "$OUT/country.pmtiles" --bbox="$BBOX" --maxzoom="$MAXZOOM"

# Fonts and icons, served next to the tiles.
TMP=$(mktemp -d)
curl -fsSL -o "$TMP/assets.zip" https://github.com/protomaps/basemaps-assets/archive/refs/heads/main.zip
unzip -q "$TMP/assets.zip" -d "$TMP"
rm -rf "$OUT/fonts" "$OUT/sprites"
cp -r "$TMP"/basemaps-assets-main/fonts "$OUT/fonts"
cp -r "$TMP"/basemaps-assets-main/sprites "$OUT/sprites"

# The style.
cp "$HERE/style.mjs" "$TMP/style.mjs"
(cd "$TMP" && npm init -y >/dev/null && npm install --silent @protomaps/basemaps@5 >/dev/null \
  && FLAVOR="$FLAVOR" LANG_CODE="$LANG_CODE" node style.mjs) > "$OUT/style.json"
rm -rf "$TMP"
echo "done: $OUT (copy it to the tiles volume; NSP_MAP_STYLE_URL=/tiles/style.json)"
