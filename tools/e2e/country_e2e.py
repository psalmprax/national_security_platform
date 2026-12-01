#!/usr/bin/env python3
"""End-to-end check that a country other than Nigeria gets its own map.

Runs against a core-api started with NSP_COUNTRY set (CI uses Ghana, after
`geo-import -country GH -all` has loaded its outline, regions and districts
from geoBoundaries). Environment:
  API             http://localhost:8081
  JWT_SECRET      the secret core-api signs sessions with
  E2E_USER_ID     an ACTIVE SYSTEM_ADMIN user with TOP_SECRET clearance
  COUNTRY         GH
  INSIDE          "lat,lon" of a point in the country's capital region (5.56,-0.20)
  CAPITAL_REGION  a word in that region's name (Accra)
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
os.environ.setdefault("API", "http://localhost:8081")

from sensor_e2e_lib import call, check  # noqa: E402

country = os.environ.get("COUNTRY", "GH")
lat, lon = (float(v) for v in os.environ.get("INSIDE", "5.56,-0.20").split(","))
capital = os.environ.get("CAPITAL_REGION", "Accra")

status, d = call("GET", "/api/v1/deployment", auth=False)
check(status == 200 and d["country"]["iso2"] == country, f"the deployment says it serves {country} without signing in ({str(d)[:200]})")
w, s, e, n = d["map"]["bounds"]
check(w <= lon <= e and s <= lat <= n and (e - w) < 20 and (n - s) < 20, f"the map opens on {d['country']['name']} ({d['map']['bounds']})")
check(d["outline"]["type"] in ("Polygon", "MultiPolygon") and d["outline_source"] == "geoboundaries", f"its own outline is used ({d['outline_source']})")
check(d["areas"]["level1"] >= 10 and d["areas"]["level2"] >= 50, f"its areas are loaded ({d['areas']})")
check(d["labels"]["level1"] != "State" and d["labels"]["level2"] != "LGA", f"areas carry the country's own names ({d['labels']})")

status, l1 = call("GET", "/api/v1/geo/areas?level=1&geometry=1")
check(status == 200 and len(l1["areas"]) == d["areas"]["level1"], f"first-level areas are listed (HTTP {status})")
check(all(a.get("geometry") and a.get("center") for a in l1["areas"]), "each comes with its outline and a label point")
check(any(capital.lower() in a["name"].lower() for a in l1["areas"]), f"{capital} is among them ({[a['name'] for a in l1['areas']][:20]})")
status, l2 = call("GET", "/api/v1/geo/areas?level=2")
check(status == 200 and all(a.get("parent_name") for a in l2["areas"]), "every second-level area sits in a first-level one")
check(all(not a.get("geometry") for a in l2["areas"]), "outlines are only sent when asked for")
status, ng = call("GET", "/api/v1/geo/areas?level=1")
check(not any(a["name"] in ("Lagos", "Kano", "Borno") for a in ng["areas"]), "no Nigerian states leak into another country")

uid = os.environ["E2E_USER_ID"]
status, r = call("POST", "/api/v1/alerts", {"user_id": uid, "alert_type": "THEFT", "latitude": lat, "longitude": lon, "content": "Country e2e"})
check(status == 201, f"a report is accepted (HTTP {status}: {str(r)[:200]})")
placed_id = r["tracking_id"]
status, r = call("POST", "/api/v1/alerts", {"user_id": uid, "alert_type": "THEFT", "latitude": 0, "longitude": 0, "location_source": "UNKNOWN", "content": "No fix"})
check(status == 201, f"a report without a position fix is accepted (HTTP {status})")
unknown_id = r["tracking_id"]
status, r = call("POST", "/api/v1/sos", {})
check(status == 201, f"an SOS without a position fix is accepted (HTTP {status}: {str(r)[:200]})")

status, alerts = call("GET", "/api/v1/alerts")
by_id = {a["id"]: a for a in alerts}
placed = by_id.get(placed_id, {})
check(capital.lower() in (placed.get("state_name") or "").lower() and placed.get("lga_name") not in (None, "", "Unknown"),
      f"the report is placed in {placed.get('lga_name')}, {placed.get('state_name')}")
nofix = by_id.get(unknown_id, {})
check(nofix.get("location_source") == "UNKNOWN" and nofix.get("state_name") == "Unknown", f"the report without a fix is not given a made-up place ({nofix.get('location_source')}, {nofix.get('state_name')})")
print("country end to end: all checks passed")
