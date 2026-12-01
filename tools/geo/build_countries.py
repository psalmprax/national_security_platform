#!/usr/bin/env python3
"""Builds backend/core-api/internal/geo/countries.json.gz: every country's
name, codes, map view and simplified outline, so any country's deployment
opens on its own map with nothing to download.

Sources: Natural Earth 1:50m Admin 0 – Countries (public domain),
https://www.naturalearthdata.com, for names, outlines and map views; the IANA
time zone database (via pytz) for each country's time zones; libphonenumber
(via phonenumbers) for its international dialling code. Boundaries follow
Natural Earth's de facto depiction; a deployment can load its own official
outline with cmd/geo-import (level 0), which then takes precedence.

Disputed borders: Natural Earth also publishes "point of view" editions
(1:10m) that draw borders as about 30 governments officially see them. With
--views DIR (holding ne_10m_admin_0_countries.shp and its _ind, _chn, _pak,
... editions) the catalogue gets, for each such government, the outlines
that differ from the default depiction; a deployment in that country then
uses them, so for instance India's map shows India's claimed borders.

  pip install shapely pytz phonenumbers pyshp
  python3 tools/geo/build_countries.py ne_50m_admin_0_countries.geojson [--views DIR]
"""
import gzip
import json
import os
import sys

import phonenumbers
import pytz
from shapely.geometry import MultiPolygon, Polygon, mapping, shape
from shapely.ops import unary_union

OUT = os.path.join(os.path.dirname(__file__), "..", "..", "backend", "core-api", "internal", "geo", "countries.json.gz")


def polygons(geom):
    return list(geom.geoms) if isinstance(geom, MultiPolygon) else [geom]


def grow(box, margin):
    minx, miny, maxx, maxy = box
    return (minx - margin, miny - margin, maxx + margin, maxy + margin)


def overlaps(a, b):
    return not (a[2] < b[0] or b[2] < a[0] or a[3] < b[1] or b[3] < a[1])


def unwrap(geom):
    """Shift western parts east of the antimeridian when a country crosses it
    (Fiji, Russia's Chukotka), so its parts sit together."""
    minx, _, maxx, _ = geom.bounds
    if maxx - minx < 180:
        return geom
    parts = []
    for p in polygons(geom):
        if p.bounds[2] < 0:
            p = Polygon([(x + 360, y) for x, y in p.exterior.coords], [[(x + 360, y) for x, y in r.coords] for r in p.interiors])
        parts.append(p)
    shifted = MultiPolygon(parts)
    # Antarctica circles the pole: shifting does not bring it together.
    if shifted.bounds[2] - shifted.bounds[0] >= maxx - minx:
        return geom
    return shifted


def main_cluster(geom):
    """The mainland and the islands near it, leaving out far territories
    (French Guiana for France, Hawaii for the United States)."""
    parts = sorted(polygons(geom), key=lambda p: p.area, reverse=True)
    cluster = [parts[0]]
    box = parts[0].bounds
    changed = True
    while changed:
        changed = False
        size = max(box[2] - box[0], box[3] - box[1])
        reach = grow(box, max(2.0, 0.2 * size))
        for p in parts:
            if p in cluster:
                continue
            if overlaps(reach, p.bounds):
                cluster.append(p)
                b = p.bounds
                box = (min(box[0], b[0]), min(box[1], b[1]), max(box[2], b[2]), max(box[3], b[3]))
                changed = True
    return MultiPolygon(cluster), box


def rounded(coords, nd=4):
    if isinstance(coords[0], (float, int)):
        return [round(coords[0], nd), round(coords[1], nd)]
    return [rounded(c, nd) for c in coords]


# Natural Earth's point-of-view editions and the country each speaks for.
POV = {"arg": "AR", "bdg": "BD", "bra": "BR", "chn": "CN", "deu": "DE", "egy": "EG", "esp": "ES", "fra": "FR",
       "gbr": "GB", "grc": "GR", "idn": "ID", "ind": "IN", "isr": "IL", "ita": "IT", "jpn": "JP", "kor": "KR",
       "mar": "MA", "nep": "NP", "nld": "NL", "pak": "PK", "pol": "PL", "prt": "PT", "pse": "PS", "rus": "RU",
       "sau": "SA", "swe": "SE", "tur": "TR", "twn": "TW", "ukr": "UA", "usa": "US", "vnm": "VN"}


def read_shapes(path):
    """Country geometries from a Natural Earth shapefile, by ISO alpha-2."""
    import shapefile  # pyshp

    out = {}
    r = shapefile.Reader(path)
    fields = [f[0] for f in r.fields[1:]]
    for rec in r.iterShapeRecords():
        props = dict(zip(fields, rec.record))
        iso2 = props.get("ISO_A2_EH") or props.get("ISO_A2")
        if not iso2 or iso2 == "-99" or rec.shape.shapeType == 0:
            continue
        g = shape(rec.shape.__geo_interface__)
        if not g.is_valid:
            g = g.buffer(0)
        out.setdefault(iso2, []).append(g)
    return {k: unary_union(v) for k, v in out.items()}


def entry_for(geom, label=None):
    """Outline, fine shape, bounds and centre for one country geometry."""
    geom = unwrap(geom)
    cluster, box = main_cluster(geom)
    size = max(box[2] - box[0], box[3] - box[1])
    simple = geom.simplify(max(size / 700.0, 0.002), preserve_topology=True) or geom
    fine = geom.simplify(0.01, preserve_topology=True) or geom
    lx, ly = label if label else (None, None)
    if lx is None or not (box[0] - 1 <= lx <= box[2] + 1 and box[1] - 1 <= ly <= box[3] + 1):
        c = cluster.representative_point()
        lx, ly = c.x, c.y
    multi = lambda g: g if isinstance(g, MultiPolygon) else MultiPolygon([g])
    return {
        "center": [round(lx, 4), round(ly, 4)],
        "bounds": [round(v, 4) for v in box],
        "outline": {"type": "MultiPolygon", "coordinates": rounded(mapping(multi(simple))["coordinates"])},
        "shape": {"type": "MultiPolygon", "coordinates": rounded(mapping(multi(fine))["coordinates"], 3)},
    }


def build_views(folder, labels):
    """For each government's point of view, the countries it draws differently."""
    base = read_shapes(os.path.join(folder, "ne_10m_admin_0_countries.shp"))
    views = {}
    for code, iso2 in sorted(POV.items()):
        path = os.path.join(folder, f"ne_10m_admin_0_countries_{code}.shp")
        if not os.path.exists(path):
            continue
        changed = {}
        for country, g in read_shapes(path).items():
            b = base.get(country)
            if b is None:
                continue
            diff = g.symmetric_difference(b).area
            if diff > max(0.002 * b.area, 0.01):
                changed[country] = entry_for(g, labels.get(country))
        if changed:
            views[iso2] = changed
            print(f"  {iso2} view: {', '.join(sorted(changed))}")
    return views


def main(path, views_dir=None):
    features = json.load(open(path))["features"]
    by_iso = {}
    for f in features:
        p = f["properties"]
        iso2 = p.get("ISO_A2_EH") or p.get("ISO_A2")
        if not iso2 or iso2 == "-99":
            continue
        entry = by_iso.setdefault(iso2, {"props": p, "geoms": []})
        entry["geoms"].append(shape(f["geometry"]))

    out = {}
    for iso2, e in sorted(by_iso.items()):
        p = e["props"]
        geom = unwrap(unary_union(e["geoms"]))
        # The map view is the mainland and nearby islands; the outline keeps
        # every part (overseas territories too), so a place there is still
        # recognised as this country's.
        cluster, box = main_cluster(geom)
        size = max(box[2] - box[0], box[3] - box[1])
        simple = geom.simplify(max(size / 700.0, 0.002), preserve_topology=True)
        if simple.is_empty:
            simple = geom
        # A finer copy (about 1 km) for telling which side of a border a
        # point is on; the outline above is only for drawing.
        fine = geom.simplify(0.01, preserve_topology=True)
        if fine.is_empty:
            fine = geom
        lx, ly = p.get("LABEL_X"), p.get("LABEL_Y")
        if lx is None or not (box[0] - 1 <= lx <= box[2] + 1 or box[0] - 1 <= lx + 360 <= box[2] + 1):
            c = cluster.representative_point()
            lx, ly = c.x, c.y
        if box[2] > 180 and lx < 0:
            lx += 360
        out[iso2] = {
            "iso2": iso2,
            "iso3": p.get("ISO_A3_EH") or p.get("ISO_A3"),
            "name": p.get("NAME_LONG") or p.get("NAME"),
            "center": [round(lx, 4), round(ly, 4)],
            "bounds": [round(v, 4) for v in box],
            "timezones": list(pytz.country_timezones.get(iso2, [])),
            "calling_code": phonenumbers.country_code_for_region(iso2) or None,
            "outline": {"type": "MultiPolygon", "coordinates": rounded(mapping(simple if isinstance(simple, MultiPolygon) else MultiPolygon([simple]))["coordinates"])},
            "shape": {"type": "MultiPolygon", "coordinates": rounded(mapping(fine if isinstance(fine, MultiPolygon) else MultiPolygon([fine]))["coordinates"], 3)},
        }
    doc = {"source": "Natural Earth 1:50m Admin 0 (public domain)", "tz": pytz.__version__, "countries": out}
    if views_dir:
        labels = {k: tuple(v["center"]) for k, v in out.items()}
        doc["views"] = build_views(views_dir, labels)
        doc["views_source"] = "Natural Earth 1:10m Admin 0 points of view (public domain)"
    data = json.dumps(doc, separators=(",", ":"), ensure_ascii=False).encode()
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with gzip.GzipFile(OUT, "wb", mtime=0) as g:
        g.write(data)
    print(f"{len(out)} countries, {len(data)//1024} KB raw, {os.path.getsize(OUT)//1024} KB gzipped -> {os.path.relpath(OUT)}")


if __name__ == "__main__":
    args = sys.argv[1:]
    views = None
    if "--views" in args:
        i = args.index("--views")
        views = args[i + 1]
        del args[i : i + 2]
    main(args[0], views)
