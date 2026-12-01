"""Shared helpers for the end-to-end checks: a signed session for the test
administrator and small HTTP and assertion helpers."""
import base64
import hashlib
import hmac
import json
import os
import sys
import time
import urllib.request

API = os.environ.get("API", "http://localhost:8080")


def session_token(user_id: str) -> str:
    def b64(obj) -> str:
        return base64.urlsafe_b64encode(json.dumps(obj, separators=(",", ":")).encode()).rstrip(b"=").decode()

    head = b64({"alg": "HS256", "typ": "JWT"})
    body = b64({"user_id": user_id, "role": "SYSTEM_ADMIN", "clearance_level": "TOP_SECRET", "exp": int(time.time()) + 3600})
    sig = hmac.new(os.environ["JWT_SECRET"].encode(), f"{head}.{body}".encode(), hashlib.sha256).digest()
    return f"{head}.{body}." + base64.urlsafe_b64encode(sig).rstrip(b"=").decode()


TOKEN = session_token(os.environ["E2E_USER_ID"])


def raw(method: str, path: str, data: bytes | None = None, content_type: str = "", auth=True):
    """A request whose body and answer are not JSON (XML, forms)."""
    req = urllib.request.Request(API + path, method=method, data=data)
    if content_type:
        req.add_header("Content-Type", content_type)
    if auth:
        req.add_header("Authorization", "Bearer " + TOKEN)
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()


def call(method: str, path: str, body=None, auth=True):
    # The API limits each address to 5 requests a second (burst 10); a check
    # that goes faster waits and tries again rather than failing.
    for attempt in range(20):
        req = urllib.request.Request(API + path, method=method, data=json.dumps(body).encode() if body is not None else None)
        req.add_header("Content-Type", "application/json")
        if auth:
            req.add_header("Authorization", "Bearer " + TOKEN)
        try:
            with urllib.request.urlopen(req, timeout=10) as r:
                text = r.read().decode()
                return r.status, (json.loads(text) if text and text[0] in "[{" else text)
        except urllib.error.HTTPError as e:
            if e.code == 429 and attempt < 19:
                time.sleep(0.5)
                continue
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


