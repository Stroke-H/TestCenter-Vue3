"""Typed debugging on mitmproxy's existing flow and command APIs."""
import asyncio
from collections import OrderedDict
import ipaddress
import re
import time
import uuid
import hashlib
import json
import os
import urllib.request
from mitmproxy import connection, flowfilter, http
VARIABLE = re.compile(r"\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}")
def expand(value, variables):
    def replace(match):
        if match[1] not in variables:
            raise ValueError("missing_variable")
        return variables[match[1]]
    return VARIABLE.sub(replace, value)
def validate(document):
    result = []
    delay_seconds = 0
    for rule in document.get("rules", []):
        if rule["kind"] == "delay":
            seconds = rule.get("timeout")
            if type(seconds) is not int or not 1 <= seconds <= 10:
                raise ValueError("delay_limit")
            if rule["enabled"]:
                delay_seconds += seconds
            if delay_seconds > 30:
                raise ValueError("delay_limit")
        if rule["kind"] == "host":
            ipaddress.ip_address(expand(rule["value"], document.get("variables", {})))
            parsed = None
        else:
            parsed = flowfilter.parse(rule["filter"])
            if parsed is None:
                raise ValueError("invalid_filter")
        result.append((rule, parsed))
    return result

class DebugController:
    def __init__(self, bridge, document):
        self.bridge = bridge
        self.document = document
        self.document_digest = hashlib.sha256(json.dumps(document, sort_keys=True, ensure_ascii=True).encode()).hexdigest()
        self.rules = validate(document)
        self.flows = {}
        self.breakpoints = {}
        self.results = OrderedDict()
        self.assets = {}
        self.script_slots = asyncio.Semaphore(2)
        for rule, _ in self.rules:
            if rule["kind"] == "mock_file":
                asset = rule["asset"]
                if not re.fullmatch(r"[a-f0-9]{32}", asset["id"]):
                    raise ValueError("invalid_asset")
                path = bridge.root / "resources" / (asset["id"] + ".mock")
                if path.is_symlink() or not path.is_file() or path.stat().st_size > 1024*1024:
                    raise ValueError("invalid_asset")
                with path.open("rb") as source:
                    raw = source.read(1024*1024+1)
                if len(raw) != asset["size"] or hashlib.sha256(raw).hexdigest() != asset["sha256"]:
                    raise ValueError("invalid_asset")
                self.assets[asset["id"]] = raw
    @staticmethod
    def _is_blocked_metadata_host(host):
        clean = (host or "").strip().rstrip(".").lower()
        if not clean or clean in ("metadata.google.internal", "metadata"):
            return True
        try:
            addr = ipaddress.ip_address(clean.strip("[]"))
        except ValueError:
            return False
        return addr.is_link_local or addr.is_unspecified or addr.is_multicast

    def server_connect(self, data):
        if data.server.address:
            host, port = data.server.address
            for rule, _ in self.rules:
                if rule["enabled"] and rule["kind"] == "host" and host.lower().rstrip(".") == rule["filter"].lower().rstrip("."):
                    target = expand(rule["value"], self.document.get("variables", {}))
                    if self._is_blocked_metadata_host(target):
                        return
                    data.server.address = (target, port)
                    return
    @staticmethod
    def headers(items):
        if not isinstance(items, list) or len(items) > 100:
            raise ValueError("invalid_headers")
        result = http.Headers()
        for item in items:
            name, value = item["name"], item["value"]
            if not re.fullmatch(r"[!#$%&'*+.^_" + chr(96) + r"|~A-Za-z0-9-]+", name) or any(x in value for x in ("\r", "\n", "\x00")):
                raise ValueError("invalid_headers")
            result.add(name, value)
        return result
    @staticmethod
    def check_url(value):
        from urllib.parse import urlsplit
        parsed = urlsplit(value)
        if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username or parsed.fragment:
            raise ValueError("invalid_url")
        if DebugController._is_blocked_metadata_host(parsed.hostname):
            raise ValueError("invalid_url")
        return value
    def edit(self, flow, phase, edit):
        original = flow
        flow = original.copy()
        message = flow.request if phase == "request" else flow.response
        if message is None:
            raise ValueError("missing_message")
        if "headers" in edit:
            message.headers = self.headers(edit["headers"])
            if message.raw_content is not None:
                message.headers["Content-Length"] = str(len(message.raw_content))
        if "body" in edit:
            if len(edit["body"].encode()) > 32768 or message.raw_content is None:
                raise ValueError("uneditable_body")
            message.text = edit["body"]
        if phase == "request":
            if "method" in edit:
                if edit["method"] not in ("GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"):
                    raise ValueError("invalid_method")
                flow.request.method = edit["method"]
            if "url" in edit:
                flow.request.url = self.check_url(expand(edit["url"], self.document.get("variables", {})))
            if "host" not in flow.request.headers:
                from urllib.parse import urlsplit
                flow.request.host_header = urlsplit(flow.request.url).netloc
        elif "status" in edit:
            status = int(edit["status"])
            if status < 200 or status > 599:
                raise ValueError("invalid_status")
            flow.response.status_code = status
        # Validate every field on a copy: failed edits must leave the paused packet intact.
        original.backup()
        if phase == "request":
            original.request = flow.request
        else:
            original.response = flow.response
        original.metadata.get("testcenter_body_refs", {}).pop(phase, None)
    async def process(self, flow, phase):
        self.flows[flow.id] = flow
        trace = flow.metadata.setdefault("testcenter_rule_trace", [])
        for rule, parsed in self.rules:
            if rule["enabled"] and rule["kind"] == "host" and phase == "request" and flow.request.host.lower().rstrip(".") == rule["filter"].lower().rstrip("."):
                trace.append({"id": rule["id"], "kind": "host", "phase": phase, "state": "connection_override"})
                continue
            if not rule["enabled"] or rule["kind"] == "host" or rule["phase"] != phase or not parsed(flow):
                continue
            kind = rule["kind"]
            if kind == "breakpoint" and flow.is_replay:
                continue
            if kind not in ("breakpoint", "delay"):
                flow.backup()
            trace.append({"id": rule["id"], "kind": kind, "phase": phase})
            trace[:] = trace[-60:]
            value = rule["value"] if kind == "script" else expand(rule["value"], self.document.get("variables", {}))
            if kind == "script":
                try:
                    if self.script_slots.locked():
                        raise ValueError("script_capacity")
                    async with self.script_slots:
                        await self.run_script(flow, phase, value)
                    trace[-1]["state"] = "script_applied"
                except Exception:
                    # Fail closed for this flow; never forward a half-applied or
                    # unexpectedly unmodified request after a script failure.
                    trace[-1]["state"] = "script_failed_aborted"
                    if flow.killable:
                        flow.kill()
                    break
                if flow.error:
                    break
            elif kind == "delay":
                # HTTP-layer delay only. Yield to the existing master; no host
                # network shaping, blocking sleep, bandwidth or packet-loss claims.
                await asyncio.sleep(rule["timeout"])
                trace[-1]["state"] = "delayed_%ds" % rule["timeout"]
            elif kind == "breakpoint":
                if len(self.breakpoints) >= 16:
                    trace[-1]["state"] = "capacity_aborted"
                    if flow.killable:
                        flow.kill()
                    break
                token = uuid.uuid4().hex
                state = {"token": token, "phase": phase, "deadline": time.time() + rule["timeout"],
                         "state": "paused", "rule_id": rule["id"]}
                flow.metadata["testcenter_breakpoint"] = state
                self.breakpoints[token] = (flow, phase)
                flow.intercept()
                self.bridge.snapshot(flow)
                try:
                    await asyncio.wait_for(flow.wait_for_resume(), timeout=rule["timeout"])
                except asyncio.TimeoutError:
                    flow.resume()
                    if rule["timeout_action"] == "abort" and flow.killable:
                        flow.kill()
                    state["state"] = "timeout_" + rule["timeout_action"]
                    self.bridge.snapshot(flow)
                finally:
                    self.breakpoints.pop(token, None)
                    if state["state"] == "paused":
                        state["state"] = "resumed"
                if flow.error:
                    break
            elif kind == "header":
                message = flow.request if phase == "request" else flow.response
                if message:
                    message.headers[rule["name"]] = value
            elif kind == "body":
                message = flow.request if phase == "request" else flow.response
                if message and message.raw_content is not None:
                    message.text = value
                    flow.metadata.get("testcenter_body_refs", {}).pop(phase, None)
                else:
                    trace[-1]["state"] = "skipped_streamed_body"
            elif kind in ("block", "mock"):
                flow.response = http.Response.make(rule["status"], value.encode(), {"Content-Type": "text/plain; charset=utf-8"})
                break
            elif kind == "mock_file":
                asset = rule["asset"]
                flow.response = http.Response.make(rule["status"], self.assets[asset["id"]], {"Content-Type": asset["mime"]})
                break
            elif kind == "map_remote":
                flow.request.url = self.check_url(value)
    @staticmethod
    def script_message(message, request=False):
        if message is None or message.raw_content is None or len(message.raw_content) > 32768 or message.headers.get("content-encoding", "identity").lower() != "identity":
            raise ValueError("script_requires_small_unencoded_text_body")
        body = message.raw_content.decode("utf-8", errors="strict")
        headers = {}
        for key in message.headers:
            values = message.headers.get_all(key)
            headers[key] = values[0] if len(values) == 1 else values
        result = {"headers": headers, "body": body}
        result.update({"url": message.url, "method": message.method} if request else {"statusCode": message.status_code})
        return result
    async def run_script(self, flow, phase, source):
        request = self.script_message(flow.request, True)
        response = self.script_message(flow.response) if phase == "response" else None
        original = request if phase == "request" else response
        payload = json.dumps({"phase": phase, "script": source, "env": self.document.get("variables", {}), "request": request, "response": response}).encode()
        if len(payload) > 196608:
            raise ValueError("script_input_limit")
        endpoint = os.environ.get("CAP_BRIDGE", "")
        if not endpoint.endswith("/event") or not os.environ.get("CAP_TOKEN"):
            raise ValueError("script_container_required")
        def invoke():
            req = urllib.request.Request(endpoint[:-6] + "/script", data=payload, headers={"Authorization": "Bearer " + os.environ["CAP_TOKEN"], "Content-Type": "application/json"})
            # Internal bridge only; never inherit user's proxy settings.
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=4) as result:
                raw = result.read(131073)
            if len(raw) > 131072:
                raise ValueError("script_output_limit")
            return json.loads(raw)
        changed = await asyncio.to_thread(invoke)
        if changed is None:
            if flow.killable:
                flow.kill()
            return
        if not isinstance(changed, dict) or set(changed) != set(original):
            raise ValueError("unsupported_script_fields")
        if changed == original:
            return
        edit = {}
        for key, value in changed.items():
            if value == original[key]:
                continue
            if key == "headers":
                if not isinstance(value, dict): raise ValueError("invalid_headers")
                headers = []
                for name, values in value.items():
                    if isinstance(values, str): values = [values]
                    if not isinstance(values, list) or not all(isinstance(item, str) for item in values): raise ValueError("invalid_headers")
                    headers.extend({"name": name, "value": item} for item in values)
                edit[key] = headers
            elif key == "statusCode":
                if type(value) is not int: raise ValueError("invalid_status")
                edit["status"] = value
            else:
                if not isinstance(value, str): raise ValueError("invalid_script_field")
                edit[key] = value
        self.edit(flow, phase, edit)
    def dispatch(self, command):
        kind, payload = command["kind"], command["payload"]
        if kind == "native.refresh":
            native = getattr(self.bridge, "native_view", None)
            flow_id = payload.get("flow_id", "")
            if native is None or not isinstance(flow_id, str) or len(flow_id) > 128:
                raise ValueError("unsupported_flow")
            native.refresh_one(flow_id)
            return {"refreshed": True}
        if kind == "expert.inspect":
            from expert import inspect
            return inspect(self, payload)
        if kind == "breakpoint.list":
            return {"items": [{"id": flow.id, "method": flow.request.method, "url": flow.request.pretty_url,
                               **flow.metadata["testcenter_breakpoint"]} for flow, _ in self.breakpoints.values()]}
        if kind.startswith("breakpoint."):
            token = payload.get("token", "")
            paused = self.breakpoints.get(token)
            if paused is None:
                raise ValueError("stale_breakpoint")
            flow, phase = paused
            if not flow.intercepted:
                raise ValueError("stale_breakpoint")
            if kind == "breakpoint.resume" and payload.get("edit"):
                self.edit(flow, phase, payload["edit"])
            flow.metadata["testcenter_breakpoint"]["state"] = "aborted" if kind == "breakpoint.abort" else "resumed"
            # kill() clears intercepted without waking the resume event.
            flow.resume()
            if kind == "breakpoint.abort" and flow.killable:
                flow.kill()
            self.breakpoints.pop(token, None)
            self.bridge.snapshot(flow)
            return {"flow_id": flow.id}
        if kind == "request.replay":
            source = self.flows.get(payload.get("flow_id"))
            if not isinstance(source, http.HTTPFlow) or source.websocket or source.intercepted or source.request.raw_content is None:
                raise ValueError("unsupported_flow")
            flow = source.copy()
            flow.response = None
            flow.error = None
            flow.metadata = {"testcenter_replay_of": source.id}
        elif kind == "request.send":
            method = payload.get("method", "GET")
            if method not in ("GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"):
                raise ValueError("invalid_method")
            target = self.check_url(expand(payload.get("url", ""), self.document.get("variables", {})))
            body = expand(payload.get("body", ""), self.document.get("variables", {})).encode()
            if len(body) > 32768:
                raise ValueError("body_limit")
            items = [{"name": item["name"], "value": expand(item["value"], self.document.get("variables", {}))}
                     for item in payload.get("headers", [])]
            request = http.Request.make(method, target, body, self.headers(items))
            if "host" not in request.headers:
                from urllib.parse import urlsplit
                request.host_header = urlsplit(target).netloc
            client = connection.Client(peername=("127.0.0.1", 0), sockname=("127.0.0.1", 0))
            flow = http.HTTPFlow(client, connection.Server(address=(request.host, request.port)))
            flow.request = request
            flow.metadata = {"testcenter_constructed": True}
        else:
            raise ValueError("unsupported_command")
        from mitmproxy import ctx
        ctx.master.commands.call("replay.client", [flow])
        return {"flow_id": flow.id}
    async def pump(self):
        while not self.bridge.stopping:
            native = getattr(self.bridge, "native_view", None)
            if native is not None:
                native.reconcile()
            for _ in range(4):
                try:
                    command = self.bridge.controls.get_nowait()
                except __import__("queue").Empty:
                    break
                key = command["id"]
                if key in self.results:
                    result = self.results[key]
                else:
                    try:
                        data = self.dispatch(command)
                        result = {"id": key, "ok": True, "data": data}
                    except Exception as error:
                        code = str(error)
                        if code not in ("stale_breakpoint", "unsupported_flow", "invalid_method", "invalid_url",
                                        "body_limit", "invalid_headers", "missing_variable", "uneditable_body",
                                        "inspection_flow_unavailable", "inspection_limit", "invalid_inspection"):
                            code = "invalid_command"
                        result = {"id": key, "ok": False, "error": code}
                    self.results[key] = result
                    while len(self.results) > 128:
                        self.results.popitem(last=False)
                self.bridge.emit("worker.command", result)
            await asyncio.sleep(0.1)
