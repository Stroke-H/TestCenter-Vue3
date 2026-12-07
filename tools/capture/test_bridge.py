"""Synthetic tests only; run with the isolated runtime's python -B."""
import importlib.util
import os
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch
from unittest.mock import Mock, AsyncMock
import json
from mitmproxy import http

with tempfile.TemporaryDirectory() as bootstrap:
    with patch.dict(os.environ, {"CAP_ROOT": bootstrap, "CAP_SESSION": "synthetic",
                                "CAP_BRIDGE": "http://127.0.0.1:1/event",
                                "CAP_TOKEN": "synthetic-only", "CAP_CLIENT_IP": "127.0.0.1"}):
        spec = importlib.util.spec_from_file_location("capture_bridge", Path(__file__).with_name("bridge.py"))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)


class BridgeTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        with patch.dict(os.environ, {"CAP_ROOT": self.temp.name, "CAP_SESSION": "synthetic",
                                    "CAP_BRIDGE": "http://127.0.0.1:1/event",
                                    "CAP_TOKEN": "synthetic-only", "CAP_CLIENT_IP": "192.168.1.20"}):
            self.bridge = module.CaptureBridge()

    def test_device_allowlist_and_local_connections(self):
        for ip, allowed in [("127.0.0.1", True), ("::1", True), ("192.168.1.20", True),
                            ("192.168.1.21", False), ("198.51.100.1", False)]:
            client = SimpleNamespace(peername=(ip, 40000), error=None)
            self.bridge.client_connected(client)
            self.assertEqual(client.error is None, allowed)

    def test_repeated_headers_are_not_collapsed(self):
        request = http.Request.make("GET", "https://example.test/synthetic")
        request.headers.add("X-Fixture", "one")
        request.headers.add("X-Fixture", "two")
        values = [h["value"] for h in self.bridge.headers(request) if h["name"].lower() == "x-fixture"]
        self.assertEqual(values, ["one", "two"])

    def test_body_is_private_and_preview_does_not_truncate_storage(self):
        request = http.Request.make("POST", "https://example.test/synthetic", b"x" * 70000)
        ref = self.bridge.body(request)
        data = Path(self.temp.name, ref["artifact_id"] + ".body")
        self.assertEqual(len(data.read_bytes()), 70000)
        self.assertTrue(ref["preview_truncated"])
        self.assertEqual(data.stat().st_mode & 0o777, 0o600)

    def test_streaming_and_oversize_are_not_reported_as_complete(self):
        request = http.Request.make("POST", "https://example.test/synthetic", b"x" * (module.MAX_BODY + 1))
        self.assertEqual(self.bridge.body(request)["state"], "not_recorded")
        request.raw_content = None
        request.stream = True
        ref = self.bridge.body(request)
        self.assertEqual(ref["state"], "streamed")
        self.assertEqual(ref["raw_bytes"], -1)

    def test_full_queue_stops_with_integrity_warning(self):
        master = SimpleNamespace(shutdown=Mock())
        with patch.object(module.ctx, "master", master, create=True):
            for _ in range(129):
                self.bridge.emit("worker.state", {"state": "heartbeat"})
        self.assertTrue(self.bridge.stopping)
        self.assertEqual(self.bridge.warning, "delivery_queue_full")
        master.shutdown.assert_called_once()

    def test_full_or_unwritable_disk_cannot_prevent_shutdown(self):
        master = SimpleNamespace(shutdown=Mock())
        with patch.object(module.ctx, "master", master, create=True), patch.object(Path,"open",side_effect=OSError("synthetic disk full")):
            ref = self.bridge.raw_body(b"fixture")
        self.assertEqual(ref["state"], "not_recorded")
        self.assertTrue(self.bridge.stopping)
        master.shutdown.assert_called_once()

    def test_delivery_retries_identical_event_until_correct_ack(self):
        self.bridge.emit("worker.state", {"state": "heartbeat"})
        self.bridge.pending.put(None)
        attempts=[]
        class Response:
            def __init__(self, ack): self.ack=ack
            def __enter__(self): return self
            def __exit__(self,*args): pass
            def read(self,*args): return json.dumps({"ack": self.ack}).encode()
        def send(request,**kwargs):
            attempts.append(request.data)
            if len(attempts)==1: raise OSError("synthetic lost connection")
            return Response(999 if len(attempts)==2 else 1)
        self.bridge.opener=SimpleNamespace(open=send)
        with patch.object(module.time,"sleep",return_value=None):
            self.bridge.deliver()
        self.assertEqual(len(attempts),3)
        self.assertEqual(len(set(attempts)),1)

    def test_graceful_done_records_completion_not_just_process_exit(self):
        self.bridge.done()
        health=json.loads(Path(self.temp.name,"health.json").read_text())
        self.assertTrue(health["complete"])

    def test_tls_failed_client_emits_bounded_diagnostic_flow(self):
        client = SimpleNamespace(peername=("192.168.1.20", 51000), sni="api.example.test", error="certificate unknown")
        server = SimpleNamespace(address=("api.example.test", 443), sni="api.example.test")
        data = SimpleNamespace(conn=client, context=SimpleNamespace(client=client, server=server))
        self.bridge.tls_failed_client(data)
        self.bridge.tls_failed_client(data)
        self.assertEqual(self.bridge.pending.qsize(), 1)
        event = json.loads(self.bridge.pending.get_nowait())
        self.assertEqual(event["kind"], "flow.upsert")
        self.assertEqual(event["payload"]["kind"], "unknown")
        self.assertEqual(event["payload"]["url"], "https://api.example.test")
        self.assertIn("certificate unknown", event["payload"]["error"])


class BridgeClockTests(unittest.IsolatedAsyncioTestCase):
    async def test_wallclock_wake_gap_is_detected_even_if_monotonic_excludes_sleep(self):
        with tempfile.TemporaryDirectory() as folder:
            with patch.dict(os.environ, {"CAP_ROOT": folder, "CAP_SESSION": "synthetic", "CAP_BRIDGE": "http://127.0.0.1:1/event", "CAP_TOKEN": "synthetic", "CAP_CLIENT_IP": "127.0.0.1"}):
                bridge = module.CaptureBridge()
            master = SimpleNamespace(shutdown=Mock())
            clock = SimpleNamespace(monotonic=Mock(side_effect=[10, 11]), time=Mock(side_effect=[1000, 2000]))
            with patch.object(module.ctx, "master", master, create=True), patch.object(module, "time", clock), patch("asyncio.sleep", new=AsyncMock()):
                await bridge.watchdog()
            self.assertTrue(bridge.stopping)
            self.assertEqual(bridge.warning, "suspend_or_watchdog_delay")
            master.shutdown.assert_called_once()

    def test_restart_continues_from_cap_start_sequence(self):
        with tempfile.TemporaryDirectory() as folder:
            with patch.dict(os.environ, {"CAP_ROOT": folder, "CAP_SESSION": "synthetic", "CAP_BRIDGE": "http://127.0.0.1:1/event", "CAP_TOKEN": "synthetic", "CAP_CLIENT_IP": "127.0.0.1", "CAP_START_SEQUENCE": "42"}):
                bridge = module.CaptureBridge()
            self.assertEqual(bridge.sequence, 42)
            bridge.emit("worker.state", {"state": "ready"})
            event = json.loads(bridge.pending.get_nowait())
            self.assertEqual(event["sequence"], 43)


if __name__ == "__main__":
    unittest.main()
