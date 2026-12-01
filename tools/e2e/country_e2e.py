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
  ACROSS          "lat,lon" just across the border (6.90,0.63: Kpalimé, Togo)
  ACROSS_COUNTRY  the country that point is in (TG)
  NEIGHBOURS      countries expected around the map (TG,BF,CI)
"""
import os
import sys
import time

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
around = {n["iso2"] for n in d.get("neighbours", [])}
check(set(os.environ.get("NEIGHBOURS", "TG,BF,CI").split(",")) <= around and country not in around,
      f"the countries around it come with the map ({sorted(around)})")

status, l1 = call("GET", "/api/v1/geo/areas?level=1&geometry=1")
check(status == 200 and len(l1["areas"]) == d["areas"]["level1"], f"first-level areas are listed (HTTP {status})")
check(all(a.get("geometry") and a.get("center") for a in l1["areas"]), "each comes with its outline and a label point")
check(any(capital.lower() in a["name"].lower() for a in l1["areas"]), f"{capital} is among them ({[a['name'] for a in l1['areas']][:20]})")
status, l2 = call("GET", "/api/v1/geo/areas?level=2")
check(status == 200 and all(a.get("parent_name") for a in l2["areas"]), "every second-level area sits in a first-level one")
check(all(not a.get("geometry") for a in l2["areas"]), "outlines are only sent when asked for")
status, ng = call("GET", "/api/v1/geo/areas?level=1")
check(not any(a["name"] in ("Lagos", "Kano", "Borno") for a in ng["areas"]), "no Nigerian states leak into another country")

# Registration, before signing in: this country's areas, names only, and
# the rules for this country (its own national ID, no traditional rulers).
ident = d.get("identity") or {}
check(ident.get("code") == os.environ.get("ID_CODE", "Ghana Card PIN") and d.get("traditional_rulers") is False,
      f"the country's own national ID and no traditional-ruler role outside Nigeria ({ident}, {d.get('traditional_rulers')})")
status, reg1 = call("GET", "/api/v1/deployment/areas?level=1", auth=False)
check(status == 200 and len(reg1["areas"]) == d["areas"]["level1"] and all(set(a) <= {"id", "name", "parent_id"} for a in reg1["areas"]),
      "the registration form can list the regions without signing in, names only")
status, reg2 = call("GET", "/api/v1/deployment/areas?level=2", auth=False)
region = next(a for a in reg1["areas"] if any(x.get("parent_id") == a["id"] for x in reg2["areas"]))
district = next(a for a in reg2["areas"] if a.get("parent_id") == region["id"])
other = next(a for a in reg1["areas"] if a["id"] != region["id"])
stamp = int(time.time()) % 10**6


def apply(n, state, lga, role="TACTICAL_COMMAND", nin=""):
    body = {"phone_number": f"+2332{n}{stamp:06d}", "full_name": "E2E Applicant", "email": "", "password": "Str0ng!pass-e2e",
            "role": role, "nin": nin, "state_id": state, "lga_id": lga}
    return call("POST", "/api/v1/auth/request-access", body, auth=False)[0]


card = f"GHA {stamp:06d}123 1"  # written loosely; stored as GHA-<9 digits>-1
check(apply(1, region["id"], district["id"], nin=card) == 201, "an applicant registers with this country's areas and its national ID")
check(apply(2, region["id"], district["id"]) == 201, "a second applicant without a national ID registers too")
check(apply(5, region["id"], district["id"], nin="12345678901") == 400, "a number in another country's format is refused")
check(apply(3, other["id"], district["id"]) == 400, "a district under the wrong region is refused")
check(apply(4, region["id"], district["id"], "TRADITIONAL_RULER") == 400, "no traditional-ruler applications where that hierarchy is not used")

# Sign-in: a seeded demo account with the public default password is
# refused; a real administrator made with nsp-admin signs in.
status, r = call("POST", "/api/v1/auth/login", {"phone_number": "+2348000000105", "password": "password"}, auth=False)
check(status == 403, f"a seeded account with the public default password cannot sign in (HTTP {status})")
if os.environ.get("ADMIN_PHONE"):
    status, r = call("POST", "/api/v1/auth/login", {"phone_number": os.environ["ADMIN_PHONE"], "password": os.environ["ADMIN_PASSWORD"]}, auth=False)
    check(status == 200 and isinstance(r, dict) and r.get("token"), f"the administrator made with nsp-admin signs in (HTTP {status})")

# Confirming a national ID with the register (outside production CI uses
# the simulator: a number ending in 0 is not found).
status, r = call("POST", "/api/v1/auth/verify-id", {"nin": f"GHA-{stamp:06d}456-1"})
check(status == 200, f"a Ghana Card PIN is confirmed with the register (HTTP {status}: {str(r)[:200]})")
status, r = call("POST", "/api/v1/auth/verify-id", {"nin": f"GHA-{stamp:06d}456-0"})
check(status == 422, f"a number the register does not hold is not confirmed (HTTP {status})")
status, r = call("POST", "/api/v1/auth/verify-id", {"nin": "12345678901"})
check(status == 400, f"a number in the wrong format is refused before asking the register (HTTP {status})")

uid = os.environ["E2E_USER_ID"]
status, r = call("POST", "/api/v1/alerts", {"user_id": uid, "alert_type": "THEFT", "latitude": lat, "longitude": lon, "content": "Country e2e"})
check(status == 201, f"a report is accepted (HTTP {status}: {str(r)[:200]})")
placed_id = r["tracking_id"]
status, r = call("POST", "/api/v1/alerts", {"user_id": uid, "alert_type": "THEFT", "latitude": 0, "longitude": 0, "location_source": "UNKNOWN", "content": "No fix"})
check(status == 201, f"a report without a position fix is accepted (HTTP {status})")
unknown_id = r["tracking_id"]
across_lat, across_lon = (float(v) for v in os.environ.get("ACROSS", "6.90,0.63").split(","))
status, r = call("POST", "/api/v1/alerts", {"user_id": uid, "alert_type": "THEFT", "latitude": across_lat, "longitude": across_lon, "content": "Across the border"})
check(status == 201, f"a report from across the border is accepted (HTTP {status})")
across_id = r["tracking_id"]
status, r = call("POST", "/api/v1/sos", {})
check(status == 201, f"an SOS without a position fix is accepted (HTTP {status}: {str(r)[:200]})")

status, alerts = call("GET", "/api/v1/alerts")
by_id = {a["id"]: a for a in alerts}
placed = by_id.get(placed_id, {})
check(capital.lower() in (placed.get("state_name") or "").lower() and placed.get("lga_name") not in (None, "", "Unknown"),
      f"the report is placed in {placed.get('lga_name')}, {placed.get('state_name')}")
nofix = by_id.get(unknown_id, {})
check(nofix.get("location_source") == "UNKNOWN" and nofix.get("state_name") == "Unknown", f"the report without a fix is not given a made-up place ({nofix.get('location_source')}, {nofix.get('state_name')})")
across = by_id.get(across_id, {})
check(across.get("country_code") == os.environ.get("ACROSS_COUNTRY", "TG") and across.get("state_name") == "Unknown" and across.get("lga_name") == "Unknown",
      f"a report 10 km across the border is named after that country, not a home district ({across.get('country_name')}, {across.get('lga_name')}, {across.get('state_name')})")
check(not placed.get("country_code"), "a report at home is not marked as across the border")
print("country end to end: all checks passed")
