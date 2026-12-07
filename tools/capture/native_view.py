"""Synchronize native web edits without introducing a second master."""
import hashlib
import json
import os
from mitmproxy import ctx, io

class NativeView:
    def __init__(self, bridge):
        self.bridge = bridge
        self.view = getattr(ctx.master, "view", None)
        self.deleted = set()
        self.revision = 0
        self.baseline = self.option_digest()
        ctx.options.changed.connect(self.options_changed)
        if self.view is not None:
            self.view.sig_view_add.connect(self.add)
            self.view.sig_view_update.connect(self.update)
            self.view.sig_store_remove.connect(self.remove)
            self.view.sig_store_refresh.connect(self.refresh)

    def add(self, flow):
        # Real requests enter View at requestheaders, before their body exists.
        # Native import/duplicate flows are not live and need explicit syncing.
        if not flow.live:
            self.deleted.discard(flow.id)
            self.bridge.debug.flows[flow.id] = flow
            self.bridge.snapshot(flow)

    @staticmethod
    def option_digest():
        values = {key: getattr(ctx.options, key) for key in ctx.options.keys()
                  if key not in ("web_password", "confdir", "web_host", "web_port", "web_open_browser")}
        return hashlib.sha256(json.dumps(values, sort_keys=True, default=str).encode()).hexdigest()

    def options_changed(self, updated):
        self.revision += 1

    def configuration(self):
        digest = self.option_digest()
        return {"revision": self.revision, "sha256": digest, "changed": digest != self.baseline}

    def update(self, flow):
        if flow.id not in self.bridge.seen or self.bridge.stopping:
            return
        if flow.type == "http":
            cache = flow.metadata.setdefault("testcenter_body_refs", {})
            for side in ("request", "response"):
                message = getattr(flow, side, None)
                if message and message.raw_content is not None:
                    previous = cache.get(side, {})
                    if previous.get("sha256") != hashlib.sha256(message.raw_content).hexdigest():
                        cache.pop(side, None)
        self.bridge.debug.flows[flow.id] = flow
        self.bridge.snapshot(flow)

    def remove(self, flow):
        if flow.id in self.bridge.debug.flows:
            self.deleted.add(flow.id)
            self.bridge.debug.flows.pop(flow.id, None)
            self.bridge.emit("flow.remove", {"id": flow.id}, flow.id)

    def refresh(self):
        for flow_id, flow in list(self.bridge.debug.flows.items()):
            if self.view.get_by_id(flow_id) is None:
                self.remove(flow)

    def reconcile(self):
        if self.view is None or self.bridge.stopping:
            return
        budget = max(0, min(8, 48 - self.bridge.pending.qsize()))
        for flow in list(self.view._store.values()):
            if budget == 0:
                break
            if not flow.live and flow.id not in self.bridge.seen:
                self.add(flow)
                budget -= 1

    def refresh_one(self, flow_id):
        if self.view is None:
            raise ValueError("unsupported_flow")
        flow = self.view.get_by_id(flow_id)
        if flow is not None:
            self.update(flow)

    def write_snapshot(self):
        if self.view is None:
            return
        target = self.bridge.root / "native-edited.mitm"
        if target.is_symlink():
            raise OSError("unsafe edited archive")
        # Separate archive: never replace the original wire capture with edited data.
        with target.open("wb") as output:
            os.chmod(target, 0o600)
            writer = io.FlowWriter(output)
            for flow in self.view._store.values():
                writer.add(flow)
                if output.tell() > 512 * 1024 * 1024:
                    raise OSError("edited archive quota")
