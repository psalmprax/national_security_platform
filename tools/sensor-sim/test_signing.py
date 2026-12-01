"""Signing must match the platform byte for byte.

The vector is shared with backend/core-api/internal/sensors/envelope_test.go.
"""
import base64
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import sensorsim  # noqa: E402

SECRET = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
PAYLOAD = b'{"v":1,"eid":"e1","sid":"lagos-pb-001","ten":"ng","ts":"2026-12-01T09:12:44.120Z","kind":"panic.button"}'
SIG = "6ddbe53b05ed9294516231dfcd07454551d438219948e72c3a3bfb55d7ba37f7"


def test_sign_matches_platform_vector():
    env = json.loads(sensorsim.sign(PAYLOAD, SECRET))
    assert env["s"] == SIG
    assert base64.b64decode(env["p"]) == PAYLOAD


def test_payload_has_contract_fields():
    body = json.loads(sensorsim.payload("lagos-ac-014", "ng", "acoustic.gunshot", conf=0.93, lat=6.6, lon=3.35, val=None))
    assert body["v"] == 1 and body["sid"] == "lagos-ac-014" and body["ten"] == "ng"
    assert body["kind"] == "acoustic.gunshot" and body["conf"] == 0.93
    assert "val" not in body  # unset fields are left out, not sent as null
    assert body["ts"].endswith("Z") and len(body["eid"]) == 36


def test_topic():
    assert sensorsim.topic("ng", "lagos-ac-014", "events") == "nsp/v1/ng/sensors/lagos-ac-014/events"


def test_connect_password_matches_platform_vector():
    # Shared with backend/core-api/internal/brokerauth/authorizer_test.go.
    got = sensorsim.connect_password(SECRET, "ng", "lagos-pb-001", at=1796116364)
    assert got == "v1:1796116364:49b7e9f64d2248b8dcfadd56857be7aa4076f4ce0d2b2c631b8cf0e0322be3bc"
