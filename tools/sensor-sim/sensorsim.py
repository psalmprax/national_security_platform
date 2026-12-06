#!/usr/bin/env python3
"""Field-sensor simulator for the platform's MQTT contract (version 1).

It signs messages exactly as a real device must (see
docs/use-cases-and-realtime.md) and publishes them over MQTT, so the ingest
path can be exercised end to end without hardware.

Examples:

  # Register sensors first (POST /api/v1/sensors) and note each secret.

  # One panic-button press
  python3 sensorsim.py --sensor lagos-pb-001 --secret <hex> press

  # Gunfire heard by two acoustic sensors 300 m apart (opens one incident)
  python3 sensorsim.py gunfire --sensor lagos-ac-001 --secret <hex> \\
      --sensor2 lagos-ac-002 --secret2 <hex> --lat 6.6018 --lon 3.3515

  # A river gauge rising through its threshold
  python3 sensorsim.py --sensor kogi-wl-001 --secret <hex> level --values 2.1 2.8 3.2 3.6

Only the signing helpers are needed to write device firmware; they use the
standard library. Publishing needs paho-mqtt (pip install paho-mqtt).
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import hmac
import json
import sys
import threading
import time
import uuid
from datetime import datetime, timedelta, timezone

TOPIC_ROOT = "nsp/v1"


def topic(tenant: str, sensor_id: str, channel: str) -> str:
    return f"{TOPIC_ROOT}/{tenant}/sensors/{sensor_id}/{channel}"


def now_iso(offset: timedelta = timedelta(0)) -> str:
    t = datetime.now(timezone.utc) + offset
    return t.strftime("%Y-%m-%dT%H:%M:%S.") + f"{t.microsecond // 1000:03d}Z"


def payload(sensor_id: str, tenant: str, kind: str, ts: str | None = None, **fields) -> bytes:
    """Build the payload bytes. These exact bytes are what gets signed."""
    p = {"v": 1, "eid": str(uuid.uuid4()), "sid": sensor_id, "ten": tenant, "ts": ts or now_iso(), "kind": kind}
    p.update({k: v for k, v in fields.items() if v is not None})
    return json.dumps(p, separators=(",", ":")).encode()


def connect_password(secret_hex: str, tenant: str, sensor_id: str, at: float | None = None) -> str:
    """The MQTT password: a timestamp and its HMAC under the secret. The
    secret itself is never sent; compute a fresh password for each connect."""
    ts = str(int(at if at is not None else time.time()))
    mac = hmac.new(bytes.fromhex(secret_hex), f"mqtt-connect:{tenant}:{sensor_id}:{ts}".encode(), hashlib.sha256).hexdigest()
    return f"v1:{ts}:{mac}"


def sign(payload_bytes: bytes, secret_hex: str) -> bytes:
    """Wrap payload bytes in the signed envelope {"p": base64, "s": hex HMAC-SHA256}."""
    key = bytes.fromhex(secret_hex)
    sig = hmac.new(key, payload_bytes, hashlib.sha256).hexdigest()
    return json.dumps({"p": base64.b64encode(payload_bytes).decode(), "s": sig}, separators=(",", ":")).encode()


class Device:
    """One simulated sensor connected over MQTT."""

    def __init__(self, args, sensor_id: str, secret: str):
        import paho.mqtt.client as mqtt  # imported here so signing works without paho

        self.sensor_id, self.secret, self.tenant = sensor_id, secret, args.tenant
        connected_at = now_iso()
        self.client = mqtt.Client(
            mqtt.CallbackAPIVersion.VERSION2, client_id=f"sim-{sensor_id}", clean_session=False
        )
        # Each sensor has its own broker login: its ID and a fresh password.
        self.client.username_pw_set(sensor_id, connect_password(secret, self.tenant, sensor_id))
        if args.tls:
            self.client.tls_set(ca_certs=args.ca)
        # Last will: signed now with a timestamp just after "online", so the
        # platform orders it correctly when the broker publishes it later.
        will_ts = (datetime.now(timezone.utc) + timedelta(milliseconds=1)).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
        will = sign(payload(sensor_id, self.tenant, "status.offline", ts=will_ts), secret)
        self.client.will_set(topic(self.tenant, sensor_id, "status"), will, qos=1, retain=True)
        connected = threading.Event()
        self.refused = None

        def on_connect(client, userdata, flags, reason_code, properties):
            if reason_code.is_failure:
                self.refused = reason_code
            connected.set()

        self.client.on_connect = on_connect
        self.client.connect(args.host, args.port, keepalive=30)
        self.client.loop_start()
        if not connected.wait(10) or self.refused is not None:
            self.client.loop_stop()
            raise SystemExit(f"broker refused sensor {sensor_id}: {self.refused or 'no answer'}")
        self.publish("status", "status.online", ts=connected_at, retain=True)

    def publish(self, channel: str, kind: str, retain: bool = False, **fields):
        body = payload(self.sensor_id, self.tenant, kind, **fields)
        qos = 0 if channel == "telemetry" else 1
        info = self.client.publish(topic(self.tenant, self.sensor_id, channel), sign(body, self.secret), qos=qos, retain=retain)
        info.wait_for_publish(timeout=10)
        print(f"→ {channel:9} {body.decode()}")
        return info

    def close(self):
        self.publish("status", "status.offline")
        self.client.loop_stop()
        self.client.disconnect()


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--host", default="localhost")
    ap.add_argument("--port", type=int, default=1883)
    ap.add_argument("--tls", action="store_true", help="connect with TLS (production port 8883)")
    ap.add_argument("--ca", help="CA certificate to trust for --tls (default: the system's)")
    ap.add_argument("--tenant", default="ng")
    ap.add_argument("--sensor", required=True)
    ap.add_argument("--secret", required=True, help="the sensor's secret (hex), shown once at registration")
    ap.add_argument("--lat", type=float)
    ap.add_argument("--lon", type=float)
    sub = ap.add_subparsers(dest="cmd", required=True)

    sub.add_parser("press", help="panic-button press")
    g = sub.add_parser("gunfire", help="gunshot heard by two acoustic sensors")
    g.add_argument("--sensor2", required=True)
    g.add_argument("--secret2", required=True)
    g.add_argument("--conf", type=float, default=0.9)
    lv = sub.add_parser("level", help="water-level readings in metres")
    lv.add_argument("--values", type=float, nargs="+", required=True)
    lv.add_argument("--interval", type=float, default=1.0)
    hb = sub.add_parser("health", help="one telemetry message")
    hb.add_argument("--battery", type=int, default=87)
    hb.add_argument("--signal", type=int, default=-95)
    args = ap.parse_args(argv)

    pos = {"lat": args.lat, "lon": args.lon} if args.lat is not None and args.lon is not None else {}
    dev = Device(args, args.sensor, args.secret)
    try:
        if args.cmd == "press":
            dev.publish("events", "panic.button", **pos)
        elif args.cmd == "gunfire":
            dev2 = Device(args, args.sensor2, args.secret2)
            dev.publish("events", "acoustic.gunshot", conf=args.conf, **pos)
            pos2 = {"lat": args.lat + 0.0027, "lon": args.lon} if pos else {}
            dev2.publish("events", "acoustic.gunshot", conf=args.conf, **pos2)
            dev2.close()
        elif args.cmd == "level":
            for v in args.values:
                dev.publish("events", "water.level", val=v, unit="m", **pos)
                time.sleep(args.interval)
        elif args.cmd == "health":
            dev.publish("telemetry", "device.health", data={"battery_pct": args.battery, "signal_dbm": args.signal})
    finally:
        dev.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
