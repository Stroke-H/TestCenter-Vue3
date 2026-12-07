"""Synthetic native-flow tests: no sockets, real users or platform credentials."""
import asyncio
import copy
import queue
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock, patch
from mitmproxy import connection, http
from debugging import DebugController, expand, validate
import export_archive

def fixture():
    value = http.HTTPFlow(connection.Client(peername=("127.0.0.1", 1), sockname=("127.0.0.1", 2)),
                          connection.Server(address=("example.test", 80)), live=True)
    value.request = http.Request.make("POST", "http://example.test/fixture", b"before")
    value.response = http.Response.make(200, b"original")
    return value

def rule(kind, phase="request", **values):
    result = {"id": kind, "kind": kind, "enabled": True, "phase": phase,
              "dialect": "mitmproxy", "filter": "~http", "value": ""}
    result.update(values)
    return result

class Bridge:
    def __init__(self):
        self.snapshots = []
        self.controls = queue.Queue()
        self.stopping = False
        self.events = []
    def snapshot(self, flow):
        self.snapshots.append(copy.deepcopy(flow.metadata))
    def emit(self, kind, data):
        self.events.append((kind, data))

class DebugTests(unittest.IsolatedAsyncioTestCase):

    async def test_script_contract_is_atomic_and_noop_preserves_raw_headers(self):
        import os
        controller = DebugController(Bridge(), {"variables": {}, "rules": []})
        flow = fixture()
        before = flow.request.get_state()
        class Reply:
            def __init__(self, value): self.value = value
            def __enter__(self): return self
            def __exit__(self, *args): pass
            def read(self, limit): return json.dumps(self.value).encode()
        import json
        for changed in (DebugController.script_message(flow.request, True), {"bad": True}):
            opener = SimpleNamespace(open=lambda *args, **kwargs: Reply(changed))
            with patch.dict(os.environ, {"CAP_BRIDGE": "http://example.test/event", "CAP_TOKEN": "synthetic"}), patch("debugging.urllib.request.build_opener", return_value=opener):
                if "bad" in changed:
                    with self.assertRaises(ValueError): await controller.run_script(flow, "request", "synthetic")
                else:
                    await controller.run_script(flow, "request", "synthetic")
            self.assertEqual(before, flow.request.get_state())
        flow.request.raw_content = bytes([255])
        with self.assertRaises(UnicodeDecodeError): controller.script_message(flow.request, True)

    async def test_proxypin_first_match_filter_and_script_failure(self):
        controller = DebugController(Bridge(), {"rules": [
            rule("script", filter='(~u "example.test/.*") & !( (~u "example.test/fixture") )', value="synthetic")
        ]})
        flow = fixture()
        await controller.process(flow, "request")
        self.assertFalse(flow.metadata.get("testcenter_rule_trace"))
        controller = DebugController(Bridge(), {"rules": [rule("script", value="synthetic")]})
        with patch.object(controller, "run_script", new=AsyncMock(side_effect=ValueError("synthetic"))):
            await controller.process(flow, "request")
        self.assertEqual(flow.metadata["testcenter_rule_trace"][0]["state"], "script_failed_aborted")
        self.assertIsNotNone(flow.error)
    async def test_http_delay_yields_without_modifying_packets(self):
        controller = DebugController(Bridge(), {"rules": [rule("delay", timeout=1)]})
        flow = fixture()
        request_before = flow.request.get_state()
        response_before = flow.response.get_state()
        with patch("debugging.asyncio.sleep", new=AsyncMock()) as sleep:
            await controller.process(flow, "request")
            sleep.assert_awaited_once_with(1)
        self.assertEqual(request_before, flow.request.get_state())
        self.assertEqual(response_before, flow.response.get_state())
        self.assertEqual(flow.metadata["testcenter_rule_trace"][0]["state"], "delayed_1s")
        for seconds in (0, -1, 11, 1.5, True):
            with self.assertRaisesRegex(ValueError, "delay_limit"):
                DebugController(Bridge(), {"rules": [rule("delay", timeout=seconds)]})
        with self.assertRaisesRegex(ValueError, "delay_limit"):
            DebugController(Bridge(), {"rules": [rule("delay", timeout=10) for _ in range(4)]})

    async def test_header_body_and_variable_rules(self):
        controller = DebugController(Bridge(), {"variables": {"value": "fixture"}, "rules": [
            rule("header", name="X-Fixture", value="{{value}}"),
            rule("body", phase="response", value="replacement")]})
        flow = fixture()
        await controller.process(flow, "request")
        await controller.process(flow, "response")
        self.assertEqual(flow.request.headers["X-Fixture"], "fixture")
        self.assertEqual(flow.response.text, "replacement")
        self.assertTrue(flow.modified())

    async def test_request_breakpoint_edits_and_stale_token(self):
        bridge = Bridge()
        controller = DebugController(bridge, {"rules": [rule("breakpoint", timeout=1, timeout_action="resume")]})
        flow = fixture()
        task = asyncio.create_task(controller.process(flow, "request"))
        await asyncio.sleep(0.01)
        token = next(iter(controller.breakpoints))
        controller.dispatch({"kind": "breakpoint.resume", "payload": {"token": token, "edit": {"body": "edited"}}})
        await asyncio.wait_for(task, 1)
        self.assertEqual(flow.request.text, "edited")
        self.assertIn("host", flow.request.headers)
        with self.assertRaisesRegex(ValueError, "stale_breakpoint"):
            controller.dispatch({"kind": "breakpoint.abort", "payload": {"token": token}})

    async def test_abort_wakes_the_native_resume_event(self):
        controller = DebugController(Bridge(), {"rules": [rule("breakpoint", timeout=1, timeout_action="abort")]})
        flow = fixture()
        task = asyncio.create_task(controller.process(flow, "request"))
        await asyncio.sleep(0.01)
        token = next(iter(controller.breakpoints))
        controller.dispatch({"kind": "breakpoint.abort", "payload": {"token": token}})
        await asyncio.wait_for(task, 1)
        self.assertIsNotNone(flow.error)
        self.assertFalse(flow.intercepted)

    async def test_failed_breakpoint_edit_is_atomic(self):
        controller = DebugController(Bridge(), {"rules": []})
        flow = fixture()
        original = flow.request.get_state()
        flow.intercept()
        with self.assertRaisesRegex(ValueError, "invalid_method"):
            controller.edit(flow, "request", {"headers": [{"name": "X-New", "value": "changed"}],
                                               "body": "changed", "method": "INVALID"})
        self.assertEqual(flow.request.get_state(), original)
        self.assertTrue(flow.intercepted)

    async def test_timeout_policy(self):
        for action in ("resume", "abort"):
            bridge = Bridge()
            controller = DebugController(bridge, {"rules": [rule("breakpoint", timeout=0.01, timeout_action=action)]})
            flow = fixture()
            await controller.process(flow, "request")
            self.assertEqual(flow.metadata["testcenter_breakpoint"]["state"], "timeout_" + action)
            self.assertEqual(flow.error is not None, action == "abort")
            self.assertEqual(bridge.snapshots[-1]["testcenter_breakpoint"]["state"], "timeout_" + action)

    async def test_metadata_ssrf_blocked(self):
        controller = DebugController(Bridge(), {"rules": []})
        with self.assertRaisesRegex(ValueError, "invalid_url"):
            controller.check_url("http://169.254.169.254/latest/meta-data/")
        with self.assertRaisesRegex(ValueError, "invalid_url"):
            controller.check_url("http://metadata.google.internal/computeMetadata/v1/")

    async def test_constructed_request_has_host_and_expands_headers(self):
        controller = DebugController(Bridge(), {"variables": {"region": "fixture"}, "rules": []})
        submitted = []
        master = SimpleNamespace(commands=SimpleNamespace(call=lambda name, flows: submitted.extend(flows)))
        with patch("mitmproxy.ctx.master", master, create=True):
            result = controller.dispatch({"kind": "request.send", "payload": {
                "method": "POST", "url": "http://example.test/{{region}}",
                "headers": [{"name": "X-Fixture", "value": "{{region}}"}], "body": "body"}})
        self.assertEqual(submitted[0].request.headers["Host"], "example.test")
        self.assertEqual(submitted[0].request.headers["X-Fixture"], "fixture")
        self.assertEqual(result["flow_id"], submitted[0].id)

    async def test_har_plain_payload_and_missing_body_are_explicit(self):
        flow = fixture()
        entry = export_archive.entry(flow)
        self.assertEqual(entry["response"]["status"], 200)
        self.assertEqual(entry["request"]["postData"]["text"], "before")
        self.assertEqual(entry["response"]["content"]["text"], "original")
        flow.response.raw_content = None
        self.assertTrue(export_archive.entry(flow)["response"]["content"]["_notRecorded"])

    async def test_har_encoded_body_is_not_mislabeled_as_decoded_text(self):
        flow = fixture()
        flow.response.headers["Content-Encoding"] = "gzip"
        flow.response.raw_content = b"synthetic-wire-bytes"
        content = export_archive.entry(flow)["response"]["content"]
        self.assertNotIn("text", content)
        self.assertEqual(content["_rawContentEncoding"], "gzip")
        self.assertIn("_rawBodyBase64", content)

    async def test_invalid_filter_and_unknown_variable(self):
        with self.assertRaises(ValueError):
            validate({"rules": [rule("header", filter="~invalid-filter")]})
        with self.assertRaisesRegex(ValueError, "missing_variable"):
            expand("{{missing}}", {})

if __name__ == "__main__":
    unittest.main()
