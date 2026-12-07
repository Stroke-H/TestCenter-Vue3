"""Native view/store events must not confuse filtering with deletion."""
import queue
from types import SimpleNamespace
import unittest
from unittest.mock import patch
from mitmproxy import options
from mitmproxy.utils import signals
from native_view import NativeView
from test_debugging import fixture

class ViewFixture:
    def __init__(self):
        self._store = {}
        self.sig_view_add = signals.SyncSignal(lambda flow: None)
        self.sig_view_update = signals.SyncSignal(lambda flow: None)
        self.sig_view_remove = signals.SyncSignal(lambda flow, index: None)
        self.sig_store_remove = signals.SyncSignal(lambda flow: None)
        self.sig_store_refresh = signals.SyncSignal(lambda: None)
    def get_by_id(self, flow_id):
        return self._store.get(flow_id)

class NativeViewTests(unittest.TestCase):
    def setUp(self):
        self.view = ViewFixture()
        self.bridge = SimpleNamespace(seen=set(), stopping=False, pending=queue.Queue(),
            debug=SimpleNamespace(flows={}), snapshots=[], events=[])
        def snapshot(flow):
            self.bridge.seen.add(flow.id)
            self.bridge.debug.flows[flow.id] = flow
            self.bridge.snapshots.append(flow.id)
        self.bridge.snapshot = snapshot
        self.bridge.emit = lambda *args: self.bridge.events.append(args)
        self.opts = options.Options()
        self.master = SimpleNamespace(view=self.view)
        with patch("mitmproxy.ctx.master", self.master, create=True), patch("mitmproxy.ctx.options", self.opts, create=True):
            self.native = NativeView(self.bridge)

    def test_filter_removal_is_not_store_removal(self):
        flow = fixture()
        self.bridge.snapshot(flow)
        self.view._store[flow.id] = flow
        self.view.sig_view_remove.send(flow=flow, index=0)
        self.assertEqual(self.bridge.events, [])
        self.assertIn(flow.id, self.bridge.debug.flows)
        self.view._store.pop(flow.id)
        self.view.sig_store_remove.send(flow=flow)
        self.assertEqual(self.bridge.events[0][0], "flow.remove")
        self.assertIn(flow.id, self.native.deleted)

    def test_hidden_imports_are_reconciled_in_bounded_batches(self):
        for _ in range(10):
            flow = fixture().copy()
            self.view._store[flow.id] = flow
        self.native.reconcile()
        self.assertEqual(len(self.bridge.snapshots), 8)
        self.native.reconcile()
        self.assertEqual(len(self.bridge.snapshots), 10)
        for index in range(48):
            self.bridge.pending.put(index)
        flow = fixture().copy()
        self.view._store[flow.id] = flow
        self.native.reconcile()
        self.assertEqual(len(self.bridge.snapshots), 10)

    def test_native_edit_invalidates_old_body_reference_and_tracks_options(self):
        flow = fixture()
        self.bridge.snapshot(flow)
        flow.metadata["testcenter_body_refs"] = {"response": {"sha256": "old"}}
        flow.response.text = "edited"
        self.native.update(flow)
        self.assertNotIn("response", flow.metadata["testcenter_body_refs"])
        with patch("mitmproxy.ctx.options", self.opts, create=True):
            self.assertFalse(self.native.configuration()["changed"])
            self.opts.ssl_insecure = True
            self.assertTrue(self.native.configuration()["changed"])
            self.assertGreater(self.native.configuration()["revision"], 0)
