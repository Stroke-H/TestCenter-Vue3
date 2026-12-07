"""Read-only flow bridge for the pinned mitmproxy runtime. No platform credentials."""
import hashlib
import ipaddress
import json
import os
import queue
import threading
import time
import urllib.request
import uuid
from debugging import DebugController
from pathlib import Path
from mitmproxy import ctx

MAX_BODY = 1024 * 1024
MAX_DISK = 256 * 1024 * 1024
MAX_FLOW = 5000
MAX_EVENTS = 29000


class CaptureBridge:
    def __init__(self):
        self.root = Path(os.environ["CAP_ROOT"])
        self.session = os.environ["CAP_SESSION"]
        self.target = os.environ["CAP_BRIDGE"]
        self.token = os.environ["CAP_TOKEN"]
        self.client_ip = os.environ["CAP_CLIENT_IP"]
        self.pending = queue.Queue(maxsize=128)
        self.controls = queue.Queue(maxsize=16)
        rules_path = self.root / "rules.json"
        rules_bytes = rules_path.read_bytes() if rules_path.exists() else b'{"revision":0,"rules":[],"variables":{}}'
        self.rules_sha256 = hashlib.sha256(rules_bytes).hexdigest()
        document = json.loads(rules_bytes)
        self.debug = DebugController(self, document)
        self.sequence = max(0, int(os.environ.get("CAP_START_SEQUENCE", "0") or "0"))
        self.seen = set()
        self.disk_bytes = 0
        self.message_bytes = 0
        self.warning = ""
        self.stopping = False
        self.complete = False
        self.thread = None
        self.health_lock = threading.Lock()
        self.last_ack = time.monotonic()
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        self.native_view = None
        self._tls_failures = {}

    def configure(self, updated):
        # Internal container secret, never exposed in argv or platform JSON.
        if os.environ.get("CAP_WEB_TOKEN") and not getattr(ctx.options, "web_password", ""):
            auth = ctx.master.addons.get("webauth")
            if auth:
                # Pinned WebAuth adapter: preserve native authentication while
                # keeping its password out of options JSON and WS broadcasts.
                auth._password = os.environ["CAP_WEB_TOKEN"]

    def health(self, warning):
        with self.health_lock:
            self.warning = warning
            # Small health metadata only; SQL remains the primary flow store.
            temp = self.root / "health.tmp"
            try:
                temp.write_text(json.dumps({"warning": warning, "complete": self.complete}), encoding="utf-8")
                os.chmod(temp, 0o600)
                os.replace(temp, self.root / "health.json")
                return True
            except OSError:
                # A full/unwritable disk must not prevent shutdown.
                return False

    def fail(self, warning):
        self.health(warning)
        if not self.stopping:
            self.stopping = True
            ctx.master.shutdown()

    def emit(self, kind, payload, flow_id=""):
        if self.stopping:
            return
        self.sequence += 1
        raw = json.dumps({"version": 1, "session_id": self.session,
                          "sequence": self.sequence, "kind": kind,
                          "flow_id": flow_id, "payload": payload}, ensure_ascii=True).encode()
        if len(raw) > 256 * 1024 or self.sequence >= MAX_EVENTS:
            self.fail("metadata_limit")
            return
        try:
            self.pending.put_nowait(raw)
        except queue.Full:
            self.fail("delivery_queue_full")

    def deliver(self):
        while True:
            raw = self.pending.get()
            if raw is None:
                return
            expected = json.loads(raw)["sequence"]
            while True:
                try:
                    req = urllib.request.Request(self.target, data=raw, headers={
                        "Authorization": "Bearer " + self.token, "Content-Type": "application/json"})
                    with self.opener.open(req, timeout=8) as response:
                        ack = json.loads(response.read(131072))
                    if ack.get("ack") != expected:
                        raise ValueError("invalid ack")
                    for command in ack.get("commands", []):
                        try:
                            self.controls.put_nowait(command)
                        except queue.Full:
                            pass
                    self.last_ack = time.monotonic()
                    break
                except Exception:
                    if time.monotonic() - self.last_ack > 60:
                        self.health("delivery_timeout")
                        # Hook watchdog calls shutdown on the asyncio thread.
                        return
                    time.sleep(1)
            self.pending.task_done()

    async def watchdog(self):
        import asyncio
        last_tick = time.monotonic()
        last_wall = time.time()
        while not self.stopping:
            await asyncio.sleep(1)
            now = time.monotonic()
            wall = time.time()
            # macOS monotonic clocks may exclude host sleep. Do not silently treat wake-up as continuous capture.
            if now - last_tick > 10 or wall - last_wall > 10 or wall < last_wall - 5:
                self.fail("suspend_or_watchdog_delay")
                return
            last_tick = now
            last_wall = wall
            if time.monotonic() - self.last_ack > 60:
                self.fail("bridge_unavailable")
                return
            try:
                disk_bytes = sum(p.stat().st_size for p in self.root.rglob("*") if p.is_file())
            except OSError:
                self.fail("storage_unavailable")
                return
            if disk_bytes > 512 * 1024 * 1024:
                self.fail("session_disk_quota")
                return
            self.emit("worker.state", {"state": "heartbeat"})

    def running(self):
        import asyncio
        if os.environ.get("CAP_WEB_TOKEN"):
            from native_view import NativeView
            self.native_view = NativeView(self)
        if not self.health(""):
            self.fail("health_storage_unavailable")
            return
        self.thread = threading.Thread(target=self.deliver, daemon=True)
        self.thread.start()
        self.emit("worker.state", {"state": "ready"})
        self.watch = asyncio.create_task(self.watchdog())
        self.command_pump = asyncio.create_task(self.debug.pump())

    def done(self):
        if self.native_view:
            try:
                self.native_view.write_snapshot()
            except (OSError, ValueError):
                self.health("edited_archive_incomplete")
        self.stopping = True
        try:
            self.pending.put(None, timeout=1)
            if self.thread:
                self.thread.join(timeout=8)
            if self.thread and self.thread.is_alive():
                self.health("shutdown_delivery_incomplete")
            else:
                self.complete = self.pending.unfinished_tasks <= 1
                self.health(self.warning)
        except queue.Full:
            self.health("shutdown_queue_full")

    def client_connected(self, client):
        peer = client.peername[0] if client.peername else ""
        try:
            loopback = ipaddress.ip_address(peer).is_loopback
        except ValueError:
            loopback = False
        if not loopback and peer != self.client_ip:
            client.error = "Device is not allowed in this capture session"

    @staticmethod
    def headers(message):
        return [{"name": k.decode("latin-1"), "value": v.decode("latin-1")}
                for k, v in message.headers.fields]

    def body(self, message):
        raw = message.raw_content
        if raw is None:
            return {"state": "streamed" if message.stream else "unavailable", "raw_bytes": -1, "recorded_bytes": 0, "preview_truncated": False}
        return self.raw_body(raw)

    def raw_body(self, raw):
        if len(raw) > MAX_BODY or self.disk_bytes + len(raw) > MAX_DISK:
            if self.disk_bytes + len(raw) > MAX_DISK:
                self.fail("body_quota")
            return {"state": "not_recorded", "raw_bytes": len(raw), "recorded_bytes": 0, "preview_truncated": False}
        artifact = uuid.uuid4().hex
        path = self.root / (artifact + ".body")
        try:
            with path.open("xb") as output:
                os.chmod(path, 0o600)
                output.write(raw)
        except OSError:
            try:
                path.unlink(missing_ok=True)
            except OSError:
                pass
            self.fail("body_storage_unavailable")
            return {"state": "not_recorded", "raw_bytes": len(raw), "recorded_bytes": 0}
        self.disk_bytes += len(raw)
        return {"artifact_id": artifact, "state": "complete", "raw_bytes": len(raw),
                "recorded_bytes": len(raw), "preview_truncated": len(raw) > 65536,
                "sha256": hashlib.sha256(raw).hexdigest()}

    def messages(self, flow, messages):
        refs = flow.metadata.setdefault("testcenter_message_refs", [])
        for message in messages[len(refs):]:
            raw = message.content
            self.message_bytes += len(raw)
            if len(raw) > MAX_BODY or self.message_bytes > 64 * 1024 * 1024:
                self.fail("message_bytes_quota")
                return refs
            refs.append({"from_client": message.from_client, "timestamp": message.timestamp, **self.raw_body(raw)})
        return list(refs)

    def snapshot(self, flow):
        if self.native_view and flow.id in self.native_view.deleted:
            return
        if flow.id not in self.seen:
            if len(self.seen) >= MAX_FLOW:
                self.fail("flow_quota")
                return
            self.seen.add(flow.id)
        self.debug.flows[flow.id] = flow
        # Metadata updates do not duplicate already recorded request/response bodies.
        cache = flow.metadata.setdefault("testcenter_body_refs", {})
        result = {"id": flow.id, "kind": flow.type, "native_type": flow.type,
                  "method": "", "url": "", "has_websocket": False,
                  "error": str(flow.error)[:1000] if flow.error else "",
                  "client": str(flow.client_conn.peername), "started_at": flow.timestamp_start}
        result["rule_revision"] = self.debug.document.get("revision", 0)
        result["native_marked"] = str(flow.marked)[:100]
        result["native_comment"] = flow.comment[:2000]
        result["native_comment_truncated"] = len(flow.comment) > 2000
        if self.native_view:
            result["native_configuration_revision"] = self.native_view.revision
        result["rule_trace"] = flow.metadata.get("testcenter_rule_trace", [])
        result["breakpoint"] = flow.metadata.get("testcenter_breakpoint")
        result["replay_of"] = flow.metadata.get("testcenter_replay_of")
        if flow.type == "http":
            result.update({"method": flow.request.method, "url": flow.request.pretty_url,
                           "request_headers": self.headers(flow.request)})
            if "request" not in cache:
                cache["request"] = self.body(flow.request)
            result["request_body"] = cache["request"]
            if flow.response:
                result["response_status"] = flow.response.status_code
                result["response_headers"] = self.headers(flow.response)
                if "response" not in cache:
                    cache["response"] = self.body(flow.response)
                result["response_body"] = cache["response"]
            if flow.websocket:
                result["has_websocket"] = True
                result["message_count"] = len(flow.websocket.messages)
                result["extensions"] = {"messages_in_native_archive": True}
                result["messages"] = self.messages(flow, flow.websocket.messages)
        elif flow.type in ("tcp", "udp"):
            result["url"] = str(flow.server_conn.address)
            result["message_count"] = len(flow.messages)
            result["messages"] = self.messages(flow, flow.messages)
            result["extensions"] = {"messages_in_native_archive": True}
            if len(flow.messages) > 200:
                self.fail("message_quota")
                return
        elif flow.type == "dns":
            result["url"] = str(flow.request.questions)[:2000]
            result["extensions"] = {"request": str(flow.request)[:8000],
                                    "response": str(flow.response)[:8000]}
        else:
            result["kind"] = "unknown"
        self.emit("flow.upsert", result, flow.id)

    async def request(self, flow):
        await self.process_rules(flow, "request")
        self.snapshot(flow)

    async def response(self, flow):
        await self.process_rules(flow, "response")
        self.snapshot(flow)

    async def process_rules(self, flow, phase):
        try:
            await self.debug.process(flow, phase)
        except Exception:
            # Fail only this flow; never forward a partially rewritten request silently.
            flow.metadata.setdefault("testcenter_rule_trace", []).append({"phase": phase, "state": "rule_error_aborted"})
            if flow.intercepted:
                flow.resume()
            if flow.killable:
                flow.kill()

    def server_connect(self, data):
        self.debug.server_connect(data)

    def error(self, flow):
        self.snapshot(flow)

    def websocket_message(self, flow):
        if len(flow.websocket.messages) > 200:
            self.fail("message_quota")
        else:
            self.snapshot(flow)

    def tcp_message(self, flow):
        self.snapshot(flow)

    def udp_message(self, flow):
        self.snapshot(flow)

    def dns_response(self, flow):
        self.snapshot(flow)

    def dns_error(self, flow):
        self.snapshot(flow)

    def tls_failed_client(self, data):
        context = getattr(data, "context", None)
        client = getattr(data, "conn", None) or getattr(context, "client", None)
        if not client or getattr(client, "error", None) == "Device is not allowed in this capture session":
            return
        server = getattr(context, "server", None)
        addr = getattr(server, "address", None) or ()
        sni = getattr(client, "sni", None) or getattr(server, "sni", None) or (addr[0] if len(addr) >= 1 else "")
        if not sni:
            return
        port = addr[1] if len(addr) >= 2 and addr[1] else 443
        peer = getattr(client, "peername", None)
        peer_ip = peer[0] if peer else ""
        now = time.monotonic()
        key = (peer_ip, sni, port)
        if now - self._tls_failures.get(key, -10.0) < 3.0:
            return
        self._tls_failures[key] = now
        if len(self._tls_failures) > 512:
            self._tls_failures.clear()
        flow_id = "tls-" + uuid.uuid4().hex
        if len(self.seen) >= MAX_FLOW:
            return
        self.seen.add(flow_id)
        reason = str(getattr(client, "error", None) or "client disconnected during TLS handshake (untrusted proxy CA or SSL pinning)")
        payload = {
            "id": flow_id,
            "kind": "unknown",
            "native_type": "tls",
            "method": "CONNECT",
            "url": f"https://{sni}" if port == 443 else f"https://{sni}:{port}",
            "has_websocket": False,
            "error": f"Client TLS handshake failed ({sni}): {reason}"[:1000],
            "client": str(peer),
            "started_at": time.time(),
            "extensions": {"tls_stage": "client_handshake", "sni": sni, "port": port},
        }
        self.emit("flow.upsert", payload, flow_id)


addons = [CaptureBridge()]
