"""Read-only projection tests use no sockets or real credentials."""
import json
from types import SimpleNamespace
import unittest
from unittest.mock import patch
from mitmproxy import options
from debugging import DebugController
from expert import inspect, inventory
from test_debugging import Bridge, fixture

class ExpertTests(unittest.TestCase):
    def setUp(self):
        bridge = Bridge()
        bridge.rules_sha256 = "a" * 64
        self.controller = DebugController(bridge, {"revision": 3, "rules": [], "variables": {"secret": "never-return-this-value"}})
        opts = options.Options()
        opts.add_option("web_password", str, "not-a-real-secret", "test")
        self.master = SimpleNamespace(options=opts, commands=SimpleNamespace(commands={"replay.client": None, "script.run": None}))

    def test_same_flow_connections_and_inventory_without_mutation(self):
        flow = fixture()
        self.controller.flows[flow.id] = flow
        before = flow.get_state()
        with patch("mitmproxy.ctx.master", self.master, create=True):
            result = inspect(self.controller, {"flow_id": flow.id})
        self.assertEqual(before, flow.get_state())
        self.assertEqual(result["flow"]["id"], flow.id)
        self.assertEqual(result["revision"], 3)
        self.assertEqual(result["commands"]["items"], ["replay.client", "script.run"])
        self.assertIn("json", result["contentviews"]["items"])
        self.assertNotIn("web_password", result["options"])
        raw = json.dumps(result)
        for secret in ("never-return-this-value", "not-a-real-secret", "original", "before"):
            self.assertNotIn(secret, raw)
        self.assertNotIn("request", result["flow"])

    def test_no_arbitrary_option_or_command_arguments(self):
        with patch("mitmproxy.ctx.master", self.master, create=True):
            for value in ({"command": "script.run"}, {"flow_id": 1}, {"flow_id": "x" * 129}):
                with self.assertRaisesRegex(ValueError, "invalid_inspection"):
                    inspect(self.controller, value)
            with self.assertRaisesRegex(ValueError, "inspection_flow_unavailable"):
                inspect(self.controller, {"flow_id": "missing"})
        with self.assertRaisesRegex(ValueError, "unsupported_command"):
            self.controller.dispatch({"kind": "commands.execute", "payload": {}})

    def test_inventory_is_bounded_and_explicit(self):
        result = inventory(["option%03d" % index for index in range(300)])
        self.assertEqual(len(result["items"]), 200)
        self.assertEqual(result["total"], 300)
        self.assertTrue(result["limited"])
        long_names = inventory(["x" * 100 + "one", "x" * 100 + "two"])
        self.assertEqual(long_names["total"], 2)
        self.assertTrue(long_names["limited"])

    def test_mode_connection_details_are_not_returned(self):
        self.master.options.mode = ["upstream:https://fixture-user:fixture-secret@proxy.example.test:443"]
        with patch("mitmproxy.ctx.master", self.master, create=True):
            result = inspect(self.controller, {})
        self.assertEqual(result["options"]["mode"], ["upstream"])
        self.assertNotIn("fixture-secret", json.dumps(result))

    def test_runtime_managed_rule_changes_do_not_claim_original_config(self):
        self.controller.document["variables"]["new"] = "changed"
        with patch("mitmproxy.ctx.master", self.master, create=True):
            result = inspect(self.controller, {})
        self.assertTrue(result["managed_rules_changed"])
