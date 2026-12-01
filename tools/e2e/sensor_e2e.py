#!/usr/bin/env python3
"""End-to-end check of the running platform: a sensor registered through the
API reports over MQTT (TLS, its own broker login) and the incident appears
in the API, with its signed message, metrics and agency messages.

Runs against a core-api started with the real database and NATS (CI does
this). Environment:
  API             http://localhost:8080
  JWT_SECRET      the secret core-api signs sessions with
  E2E_USER_ID     an ACTIVE SYSTEM_ADMIN user with TOP_SECRET clearance
  MQTT_HOST, MQTT_PORT, MQTT_CA   the broker's TLS listener
"""
import base64
import hashlib
import hmac
import json
import os
import subprocess
import sys
import time
import urllib.request

API = os.environ.get("API", "http://localhost:8080")
HERE = os.path.dirname(os.path.abspath(__file__))
SIM = os.path.join(HERE, "..", "sensor-sim", "sensorsim.py")


def session_token(user_id: str) -> str:
    def b64(obj) -> str:
        return base64.urlsafe_b64encode(json.dumps(obj, separators=(",", ":")).encode()).rstrip(b"=").decode()

    head = b64({"alg": "HS256", "typ": "JWT"})
    body = b64({"user_id": user_id, "role": "SYSTEM_ADMIN", "clearance_level": "TOP_SECRET", "exp": int(time.time()) + 3600})
    sig = hmac.new(os.environ["JWT_SECRET"].encode(), f"{head}.{body}".encode(), hashlib.sha256).digest()
    return f"{head}.{body}." + base64.urlsafe_b64encode(sig).rstrip(b"=").decode()


TOKEN = session_token(os.environ["E2E_USER_ID"])


def call(method: str, path: str, body=None, auth=True):
    req = urllib.request.Request(API + path, method=method, data=json.dumps(body).encode() if body is not None else None)
    req.add_header("Content-Type", "application/json")
    if auth:
        req.add_header("Authorization", "Bearer " + TOKEN)
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            text = r.read().decode()
            return r.status, (json.loads(text) if text and text[0] in "[{" else text)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()


def check(ok: bool, what: str):
    print(("PASS " if ok else "FAIL ") + what, flush=True)
    if not ok:
        sys.exit(1)


def wait_for(fn, what: str, timeout=20):
    deadline = time.time() + timeout
    while time.time() < deadline:
        got = fn()
        if got:
            return got
        time.sleep(0.5)
    check(False, what)


status, t = call("GET", "/api/v1/time", auth=False)
check(status == 200 and abs(t["unix"] - time.time()) < 60, "server time is available without signing in")

sensor_id = f"e2e-pb-{int(time.time()) % 100000}"
status, reg = call("POST", "/api/v1/sensors", {"id": sensor_id, "device_class": "panic_button", "name": "E2E panic button", "latitude": 6.6018, "longitude": 3.3515})
check(status == 201 and isinstance(reg, dict) and len(reg.get("secret", "")) == 64 and reg["sensor"]["tenant"] == "ng",
      f"sensor {sensor_id} registered with a one-time secret (HTTP {status}: {str(reg)[:300]})")
status, _ = call("POST", "/api/v1/sensors", {"id": sensor_id + "x", "tenant": "gh", "device_class": "panic_button", "name": "Wrong tenant"})
check(status == 400, "a sensor for another tenant is refused")

sim = [sys.executable, SIM, "--host", os.environ["MQTT_HOST"], "--port", os.environ["MQTT_PORT"], "--tls", "--ca", os.environ["MQTT_CA"],
       "--sensor", sensor_id, "--secret", reg["secret"]]
out = subprocess.run(sim + ["press"], capture_output=True, text=True, timeout=60)
check(out.returncode == 0, "the simulator signed in over TLS with its own login and pressed the button\n" + out.stdout + out.stderr)

def incident():
    s, alerts = call("GET", "/api/v1/alerts")
    if s != 200:
        return None
    return next((a for a in alerts if a.get("location_source") == "SENSOR" and a.get("alert_type") == "PANIC"), None)

alert = wait_for(incident, "a PANIC incident from the sensor appears in the alert list")
check(alert["priority_class"] == "CRITICAL" and alert["user_id"] == "00000000-0000-0000-0000-000000000000", "the incident is critical and has no reporting person")

status, events = call("GET", f"/api/v1/sensors/{sensor_id}/events")
check(status == 200 and len(events) == 1 and events[0]["alert_id"] == alert["id"], "the detection is stored and linked to the incident")
status, proof = call("GET", f"/api/v1/sensors/{sensor_id}/events/{events[0]['event_id']}/proof")
check(status == 200 and proof["verified"] is True, "the stored signed message still verifies: " + str(proof))

def offline():
    s, reg_list = call("GET", "/api/v1/sensors")
    me = next((x for x in reg_list["sensors"] if x["id"] == sensor_id), None)
    return me if me and me["connection"] == "OFFLINE" else None

wait_for(offline, "the sensor shows offline after it disconnected")

status, inbox = call("GET", "/api/v1/inbox")
check(status == 200 and any(m["kind"] == "incident" and m.get("alert_id") == alert["id"] for m in inbox),
      "the police agency member was told about the critical incident")

status, live = call("GET", "/api/v1/inbox/live")
check(status == 200 and live["enabled"] and live["username"].startswith("user:"), "the app is told where its live link is")

def counted():
    s, reg_list = call("GET", "/api/v1/sensors")
    sm = reg_list.get("summary") or {}
    return sm if sm.get("incidents_opened", 0) >= 1 and sm.get("accepted", 0) >= 1 else None

wait_for(counted, "the shared 24-hour counts include the incident", timeout=45)

status, metrics = call("GET", "/metrics", auth=False)
check(status == 200 and 'nsp_sensor_incidents_total{type="PANIC"}' in metrics and "nsp_broker_logins_total" in metrics, "metrics are exported")

status, _ = call("PATCH", f"/api/v1/sensors/{sensor_id}", {"status": "DISABLED"})
check(status == 200, "the sensor can be disabled")
out = subprocess.run(sim + ["press"], capture_output=True, text=True, timeout=60)
check(out.returncode != 0 and "refused" in (out.stdout + out.stderr), "a disabled sensor can no longer sign in to the broker")
print("all end-to-end checks passed")
