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
import http.server
import json
import os
import queue
import re
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
os.environ.setdefault("API", "http://localhost:8081")

from sensor_e2e_lib import call, check, raw, session_token  # noqa: E402
import xml.etree.ElementTree as ET  # noqa: E402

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

# Reports by SMS and USSD, through the gateway's webhooks.
token = os.environ.get("NSP_INBOUND_TOKEN", "")


def post_form(path, fields):
    req = urllib.request.Request(os.environ["API"] + path, method="POST", data=urllib.parse.urlencode(fields).encode(),
                                 headers={"Content-Type": "application/x-www-form-urlencoded"})
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()


sms_id = None
if token:
    status, r = call("POST", f"/api/v1/inbound/sms/generic/{token}",
                     {"from": f"+23324{stamp:07d}", "text": f"FIRE smoke from the market in {district['name']}"}, auth=False)
    check(status == 200 and "ref " in r.get("reply", "") and district["name"] in r["reply"] and "112" in r["reply"],
          f"an SMS report is accepted and the reply names the place ({r})")
    sms_id = re.search(r"ref ([0-9A-F]{8})", r["reply"]).group(1).lower()
    status, _ = call("POST", "/api/v1/inbound/sms/generic/wrong-token", {"from": "+233240000000", "text": "FIRE"}, auth=False)
    check(status == 404, f"a gateway without the token is refused (HTTP {status})")

    # USSD: medical emergency, in the same region and district, chosen from
    # the menus as a person would (paging with 0 until the name shows).
    phone = f"+23325{stamp:07d}"

    def ussd(text):
        return post_form(f"/api/v1/inbound/ussd/africastalking/{token}", {"sessionId": f"s{stamp}", "serviceCode": "*384#", "phoneNumber": phone, "text": text})

    def pick(path, name):
        for _ in range(12):
            status, screen = ussd(path)
            check(status == 200 and screen.startswith("CON "), f"USSD screen for {path!r} ({screen[:80]!r})")
            for line in screen.splitlines()[1:]:
                n, _, label = line.partition(" ")
                if name.startswith(label.rstrip("…")):
                    return path + "*" + n
            path += "*0"
        check(False, f"{name} not offered on the USSD menu")

    status, screen = ussd("")
    check(status == 200 and screen.startswith("CON ") and "2 Medical emergency" in screen, f"the USSD menu opens ({screen[:60]!r})")
    path = pick("2", region["name"])
    path = pick(path, district["name"])
    status, screen = ussd(path)
    check(screen.startswith("CON Send this report?") and district["name"][:20] in screen, f"USSD asks to confirm ({screen!r})")
    status, screen = ussd(path + "*1")
    check(status == 200 and screen.startswith("END Report received"), f"the USSD report is sent ({screen!r})")
    ussd_id = re.search(r"ref ([0-9A-F]{8})", screen).group(1).lower()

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
if sms_id:
    by_prefix = {a["id"][:8]: a for a in alerts}
    sms = by_prefix.get(sms_id, {})
    check(sms.get("alert_type") == "FIRE" and sms.get("location_source") == "AREA" and sms.get("lga_name") == district["name"],
          f"the SMS report is placed in the district it names ({sms.get('alert_type')}, {sms.get('location_source')}, {sms.get('lga_name')})")
    us = by_prefix.get(ussd_id, {})
    check(us.get("alert_type") == "MEDICAL" and us.get("lga_name") == district["name"],
          f"the USSD report is placed in the chosen district ({us.get('alert_type')}, {us.get('lga_name')})")
# Public warnings: issued for one district, shown as "here" to phones in
# it, published as CAP 1.2, and CAP from another agency received.
CAP = "{urn:oasis:names:tc:emergency:cap:1.2}"
ATOM = "{http://www.w3.org/2005/Atom}"
centre = next(a for a in l2["areas"] if a["id"] == district["id"]).get("center")

# Push without Firebase: a UnifiedPush server on the deployment's own
# network (here a local stand-in, allowed by NSP_UNIFIEDPUSH_HOSTS) receives
# the warning for a phone in the district, encrypted for that phone.
pushes: "queue.Queue[tuple[str, dict, bytes]]" = queue.Queue()


class PushServer(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        pushes.put((self.path, dict(self.headers), body))
        self.send_response(201)
        self.end_headers()

    def log_message(self, *args):
        pass


push_srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), PushServer)
threading.Thread(target=push_srv.serve_forever, daemon=True).start()
endpoint = f"http://127.0.0.1:{push_srv.server_address[1]}/up/{stamp}"
# A phone's Web Push keys (the example keys of RFC 8291).
keys = {"p256dh": "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "auth": "BTBZMqHH6r4Tts7J_aSIgg"}
status, pc = call("GET", "/api/v1/push/config")
check(status == 200 and pc.get("unifiedpush") is True and pc.get("firebase") is False,
      f"the deployment sends push through UnifiedPush, without Firebase ({pc})")
status, _ = call("POST", "/api/v1/auth/device-token", {"token": "https://push.elsewhere.example/up/1", "platform": "android", "keys": keys})
check(status == 400, f"a push server the deployment does not list is refused (HTTP {status})")
status, _ = call("POST", "/api/v1/auth/device-token", {"token": endpoint, "platform": "android", "keys": {"p256dh": keys["p256dh"], "auth": "c2hvcnQ"}})
check(status == 400, f"malformed push keys are refused (HTTP {status})")
status, _ = call("POST", "/api/v1/auth/device-token", {"token": endpoint, "platform": "android", "keys": keys})
check(status == 200, f"a phone registers its UnifiedPush endpoint (HTTP {status})")
status, _ = call("POST", "/api/v1/auth/location", {"latitude": centre[1], "longitude": centre[0]})
check(status == 200, f"the phone is in the district (HTTP {status})")

status, wn = call("POST", "/api/v1/warnings", {"event": "Flooding", "category": "Met", "severity": "Severe", "urgency": "Immediate",
                                               "certainty": "Observed", "response_type": "Avoid", "headline": "Flooding: keep away from the river",
                                               "instruction": "Do not cross flooded roads.", "areas": [district["id"]], "expires_in_hours": 6})
check(status == 201 and wn.get("area_desc") == district["name"], f"a warning is issued for a district ({status}: {str(wn)[:200]})")
try:
    path, headers, body = pushes.get(timeout=15)
    hdr = {k.lower(): v for k, v in headers.items()}
    # aes128gcm: 16-byte salt, record size, key id length 65, sender's key, ciphertext.
    check(path == f"/up/{stamp}" and hdr.get("content-encoding") == "aes128gcm" and hdr.get("urgency") == "high"
          and len(body) > 86 and body[20] == 65 and body[21] == 4 and b"Flooding" not in body,
          f"the warning reaches the phone's push server, encrypted ({path}, {hdr.get('content-encoding')}, {len(body)} bytes)")
except queue.Empty:
    check(False, "the warning reaches the phone's push server")
status, _ = call("DELETE", "/api/v1/auth/device-token", {"token": endpoint})
check(status == 200, f"the phone leaves push (HTTP {status})")
push_srv.shutdown()

status, act = call("GET", f"/api/v1/warnings/active?lat={centre[1]}&lon={centre[0]}", auth=False)
mine = next((x for x in act.get("warnings", []) if x["id"] == wn["id"]), None)
check(mine is not None and mine.get("here") is True and act.get("topic") == "nsp/v1/gh/warnings",
      f"a phone in the district sees the warning as its own, without signing in ({mine and mine.get('here')}, {act.get('topic')})")
status, act = call("GET", f"/api/v1/warnings/active?lat={across_lat}&lon={across_lon}", auth=False)
check(any(x["id"] == wn["id"] and x.get("here") is False for x in act["warnings"]), "a phone elsewhere sees it as somewhere else")
status, feed = raw("GET", "/api/v1/cap/alerts", auth=False)
links = [l.get("href") for l in ET.fromstring(feed).iter(ATOM + "link")]
check(status == 200 and any(h and h.endswith("/" + wn["id"]) for h in links), "the warning is in the deployment's CAP feed")
status, doc = raw("GET", f"/api/v1/cap/alerts/{wn['id']}", auth=False)
root = ET.fromstring(doc)
check(status == 200 and root.tag == CAP + "alert" and root.findtext(CAP + "msgType") == "Alert"
      and root.find(f"{CAP}info/{CAP}area/{CAP}polygon") is not None and root.findtext(f"{CAP}info/{CAP}responseType") == "Avoid",
      "the warning is valid CAP 1.2 with its area as polygons")

lat0, lon0 = centre[1], centre[0]
ring = f"{lat0-0.05},{lon0-0.05} {lat0-0.05},{lon0+0.05} {lat0+0.05},{lon0+0.05} {lat0+0.05},{lon0-0.05} {lat0-0.05},{lon0-0.05}"
sent = time.strftime("%Y-%m-%dT%H:%M:%S-00:00", time.gmtime())


def met(identifier, polygon):
    return f"""<?xml version="1.0" encoding="UTF-8"?>
<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2"><identifier>{identifier}</identifier><sender>met-{stamp}@example.gov</sender>
<sent>{sent}</sent><status>Actual</status><msgType>Alert</msgType><scope>Public</scope>
<info><category>Met</category><event>Thunderstorm</event><urgency>Expected</urgency><severity>Moderate</severity><certainty>Likely</certainty>
<headline>Thunderstorms this afternoon</headline><area><areaDesc>Around the capital</areaDesc><polygon>{polygon}</polygon></area></info></alert>""".encode()


status, r = raw("POST", "/api/v1/cap/ingest", met(f"MET-{stamp}-1", ring), "application/common-alerting-protocol+xml")
check(status == 201, f"a CAP warning from another agency for this country is received ({status}: {r[:200]})")
status, r = raw("POST", "/api/v1/cap/ingest", met(f"MET-{stamp}-1", ring), "application/common-alerting-protocol+xml")
check(status == 200, f"the same CAP message twice is kept once ({status})")
status, r = raw("POST", "/api/v1/cap/ingest", met(f"MET-{stamp}-2", "48.1,11.5 48.1,11.6 48.2,11.6 48.2,11.5 48.1,11.5"), "application/xml")
check(status == 422, f"a CAP warning for another country is not kept ({status})")
status, r = raw("POST", "/api/v1/cap/ingest", b"<alert>not cap</alert>", "application/xml")
check(status == 400, f"a document that is not CAP 1.2 is refused ({status})")

status, r = call("POST", f"/api/v1/warnings/{wn['id']}/cancel")
check(status == 200, f"the warning is withdrawn ({status})")
status, act = call("GET", "/api/v1/warnings/active", auth=False)
check(all(x["id"] != wn["id"] for x in act["warnings"]), "a withdrawn warning is no longer in force")
status, doc = raw("GET", f"/api/v1/cap/alerts/{wn['id']}/cancel", auth=False)
check(status == 200 and ET.fromstring(doc).findtext(CAP + "msgType") == "Cancel", "the withdrawal is published as a CAP Cancel")
# Sharing incidents with a partner deployment: Nigeria's, running beside
# this one with its own database and key. Each adds the other by hand.
partner_api = os.environ.get("PARTNER_API")
if partner_api:
    partner_token = session_token(os.environ["PARTNER_USER_ID"])

    def partner(method, path, body=None, token=partner_token):
        req = urllib.request.Request(partner_api + path, method=method, data=json.dumps(body).encode() if body is not None else None,
                                     headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + token} if token else {})})
        try:
            with urllib.request.urlopen(req, timeout=10) as r:
                return r.status, json.loads(r.read().decode() or "null")
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode()

    status, me = call("GET", "/api/v1/exchange/identity", auth=False)
    check(status == 200 and me.get("code") == "gh" and me.get("public_key"), f"this deployment publishes its partner identity ({status})")
    status, them = partner("GET", "/api/v1/exchange/identity", token=None)
    check(status == 200 and them.get("code") == "ng", f"the partner publishes its identity ({status})")
    status, r = call("POST", "/api/v1/exchange/peers", {"code": "ng", "country": "NG", "name": "Nigeria", "url": partner_api,
                                                       "public_key": them["public_key"]})
    check(status == 201, f"Nigeria is added as a partner here ({status}: {str(r)[:160]})")
    status, r = partner("POST", "/api/v1/exchange/peers", {"code": "gh", "country": "GH", "name": "Ghana", "url": os.environ["API"],
                                                          "public_key": me["public_key"]})
    check(status == 201, f"Ghana is added as a partner there ({status}: {str(r)[:160]})")

    shared_at = time.time()
    status, sh = call("POST", f"/api/v1/alerts/{placed_id}/share", {"peer": "ng", "note": "Robbery suspects heading east", "precision": "area"})
    check(status == 202 and sh.get("status") == "PENDING", f"an incident is shared with the partner ({status}: {str(sh)[:160]})")
    ref = placed_id[:8].upper()
    got = None
    for _ in range(60):
        status, rec = partner("GET", "/api/v1/exchange/received")
        got = next((x for x in (rec or {}).get("received", []) if x["ref"] == ref), None) if status == 200 else None
        if got:
            break
        time.sleep(0.25)
    took = time.time() - shared_at
    check(got is not None, "the partner receives the shared incident")
    print(f"partner deployment received the incident in {took:.2f} s (budget 5 s)")
    check(took < 5, f"shared within the 5-second budget ({took:.2f} s)")
    check(got["peer"] == "gh" and got["note"] == "Robbery suspects heading east" and got["precision_m"] == 1000 and got["alert_type"] == "THEFT",
          f"what arrives is the minimum: type, place to about 1 km and the operator's note ({got})")
    check("content" not in json.dumps(got).lower() and "e2e" not in json.dumps(got).lower(), "the reporter's own words do not leave the country")
    status, r = partner("POST", f"/api/v1/exchange/received/{got['id']}/ack", {"status": "ACKNOWLEDGED", "note": "Border patrol informed"})
    check(status == 200, f"the partner acknowledges ({status})")
    acked = None
    for _ in range(60):
        status, shares = call("GET", f"/api/v1/alerts/{placed_id}/shares")
        acked = next((x for x in shares.get("shares", []) if x["id"] == sh["id"] and x.get("ack_status") == "ACKNOWLEDGED"), None)
        if acked:
            break
        time.sleep(0.25)
    check(acked is not None and acked["ack_note"] == "Border patrol informed", "this deployment hears the partner's answer")
    forged = urllib.request.Request(partner_api + "/api/v1/exchange/incidents", method="POST", data=b"{}",
                                    headers={"Content-Type": "application/json", "X-NSP-Peer": "gh", "X-NSP-Date": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                                             "X-NSP-Signature": "AAAA"})
    try:
        urllib.request.urlopen(forged, timeout=10)
        code = 200
    except urllib.error.HTTPError as e:
        code = e.code
    check(code == 401, f"a message without a valid signature is refused ({code})")

print("country end to end: all checks passed")
