"""MQTT → NATS bridge and broker permissions, against a running NATS server
started with infra/nats/nats.conf. Skipped unless NSP_TEST_MQTT_HOST is set.

  NSP_TEST_MQTT_HOST=localhost NSP_TEST_NATS_URL=nats://core:<pw>@localhost:4222 \\
  NSP_TEST_DEVICE_PASSWORD=<pw> pytest tools/sensor-sim
"""
import asyncio
import os
import sys
import threading
import time

import pytest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import sensorsim  # noqa: E402

HOST = os.environ.get("NSP_TEST_MQTT_HOST")
pytestmark = pytest.mark.skipif(not HOST, reason="NSP_TEST_MQTT_HOST not set")

SECRET = "11" * 32


def mqtt_client(name, password=None):
    import paho.mqtt.client as mqtt

    c = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=name, clean_session=True)
    c.username_pw_set("devices", password or os.environ["NSP_TEST_DEVICE_PASSWORD"])
    result = {}
    connected = threading.Event()

    def on_connect(client, userdata, flags, reason_code, properties):
        result["rc"] = reason_code
        connected.set()

    c.on_connect = on_connect
    c.connect(HOST, int(os.environ.get("NSP_TEST_MQTT_PORT", "1883")), keepalive=10)
    c.loop_start()
    connected.wait(10)
    return c, result.get("rc")


async def nats_collect(subject, publish, wait=3.0):
    """Subscribe on NATS as the core user, run publish(), return messages."""
    import nats

    nc = await nats.connect(os.environ["NSP_TEST_NATS_URL"])
    got = []

    async def on_msg(m):
        got.append((m.subject, m.data))

    sub = await nc.subscribe(subject, cb=on_msg)
    await nc.flush()
    await asyncio.get_running_loop().run_in_executor(None, publish)
    deadline = time.time() + wait
    while time.time() < deadline and not got:
        await asyncio.sleep(0.05)
    await asyncio.sleep(0.3)
    await sub.unsubscribe()
    await nc.close()
    return got


def test_device_publish_reaches_nats_subject():
    c, rc = mqtt_client("it-dev-1")
    assert rc is not None and not rc.is_failure, f"device could not connect: {rc}"
    env = sensorsim.sign(sensorsim.payload("it-pb-001", "ng", "panic.button", lat=6.6, lon=3.35), SECRET)

    def pub():
        c.publish(sensorsim.topic("ng", "it-pb-001", "events"), env, qos=1).wait_for_publish(5)

    got = asyncio.run(nats_collect("nsp.v1.ng.sensors.it-pb-001.events", pub))
    c.loop_stop()
    c.disconnect()
    assert got == [("nsp.v1.ng.sensors.it-pb-001.events", env)]


def test_device_cannot_publish_outside_sensor_topics():
    c, rc = mqtt_client("it-dev-2")
    assert rc is not None and not rc.is_failure

    def pub():
        # The live alert feed and another channel shape are both off limits.
        c.publish("alerts/new", b'{"alert_type":"FAKE"}', qos=1)
        c.publish("nsp/v1/ng/sensors/it-pb-001/config", b"{}", qos=1)
        time.sleep(1)

    got = asyncio.run(nats_collect(">", pub, wait=2.0))
    c.loop_stop()
    c.disconnect()
    leaked = [s for s, _ in got if s in ("alerts.new", "nsp.v1.ng.sensors.it-pb-001.config")]
    assert leaked == [], f"device published to {leaked}"


def test_wrong_password_is_refused():
    c, rc = mqtt_client("it-dev-3", password="wrong-password")
    c.loop_stop()
    assert rc is None or rc.is_failure, "broker accepted a wrong device password"


def test_device_receives_config():
    import nats

    c, rc = mqtt_client("it-dev-4")
    assert rc is not None and not rc.is_failure
    received = []
    subscribed = threading.Event()
    c.on_message = lambda client, userdata, msg: received.append((msg.topic, msg.payload))
    c.on_subscribe = lambda *a: subscribed.set()
    c.subscribe("nsp/v1/ng/sensors/it-pb-001/config", qos=1)
    assert subscribed.wait(5), "subscription to own config topic was not acknowledged"
    time.sleep(0.5)

    async def send():
        nc = await nats.connect(os.environ["NSP_TEST_NATS_URL"])
        await nc.publish("nsp.v1.ng.sensors.it-pb-001.config", b'{"p":"e30=","s":"00"}')
        await nc.flush()
        await nc.close()

    asyncio.run(send())
    deadline = time.time() + 5
    while time.time() < deadline and not received:
        time.sleep(0.05)
    c.loop_stop()
    c.disconnect()
    assert received == [("nsp/v1/ng/sensors/it-pb-001/config", b'{"p":"e30=","s":"00"}')]
