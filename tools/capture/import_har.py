"""Bounded HAR -> derived native archive. Never issues a network request."""
import base64
import datetime
import hashlib
import json
from pathlib import Path
import re
import sys
import uuid
from urllib.parse import urlsplit
from mitmproxy import connection, http, io
MAX_FILE = 8 * 1024 * 1024
MAX_BODY = 1024 * 1024
def header_pairs(values):
    if not isinstance(values, list) or len(values) > 256:
        raise ValueError("headers_limit")
    result = []
    total = 0
    for item in values:
        name, value = item["name"], item["value"]
        if not isinstance(name, str) or not re.fullmatch(r"[!#$%&'*+.^_`|~0-9A-Za-z-]+", name) or not isinstance(value, str) or any(c in value for c in "\r\n\x00"):
            raise ValueError("invalid_header")
        total += len(name.encode()) + len(value.encode())
        if total > 65536:
            raise ValueError("headers_limit")
        result.append((name.encode("ascii"), value.encode("latin-1")))
    return result
def body_data(message, content):
    if not isinstance(content, dict) or content.get("_notRecorded"):
        return None
    if "_rawBodyBase64" in content:
        data = base64.b64decode(content["_rawBodyBase64"], validate=True)
    elif "text" in content:
        if not isinstance(content["text"], str):
            raise ValueError("invalid_body")
        if content.get("encoding") == "base64":
            data = base64.b64decode(content["text"], validate=True)
        elif content.get("encoding") in (None, ""):
            data = content["text"].encode("utf-8")
        else:
            raise ValueError("unsupported_encoding")
    elif message.get("bodySize") == 0:
        data = b""
    else:
        return None
    if len(data) > MAX_BODY:
        raise ValueError("body_limit")
    return data
def save_body(root, raw):
    if raw is None:
        return {"state": "unavailable", "raw_bytes": -1, "recorded_bytes": 0}
    digest = hashlib.sha256(raw).hexdigest()
    artifact = digest[:32]
    path = root / (artifact + ".body")
    if not path.exists():
        with path.open("xb") as output:
            path.chmod(0o600)
            output.write(raw)
    return {"state": "complete", "raw_bytes": len(raw), "recorded_bytes": len(raw), "artifact_id": artifact, "sha256": digest, "preview_truncated": len(raw) > 65536}
def convert(source, root):
    source, root = Path(source), Path(root)
    if source.stat().st_size > MAX_FILE:
        raise ValueError("file_limit")
    document = json.loads(source.read_text("utf-8"))
    log = document["log"]
    entries = log["entries"]
    if log["version"] != "1.2" or not isinstance(entries, list) or not 1 <= len(entries) <= 5000:
        raise ValueError("unsupported_har")
    manifest = []
    with (root / "native.mitm").open("xb") as output:
        (root / "native.mitm").chmod(0o600)
        writer = io.FlowWriter(output)
        for index, item in enumerate(entries):
            request, response = item["request"], item["response"]
            url, method = request["url"], request["method"]
            parsed = urlsplit(url)
            if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username is not None or parsed.fragment or len(url.encode()) > 32768 or not re.fullmatch("[A-Z]{1,20}", method):
                raise ValueError("invalid_url_method")
            req_headers, res_headers = header_pairs(request.get("headers", [])), header_pairs(response.get("headers", []))
            request_body = body_data(request, request.get("postData", {}))
            response_body = body_data(response, response.get("content", {}))
            flow = http.HTTPFlow(connection.Client(peername=("0.0.0.0", 0), sockname=("0.0.0.0", 0)), connection.Server(address=(parsed.hostname, parsed.port or (443 if parsed.scheme == "https" else 80))))
            flow.id = str(uuid.uuid4())
            flow.request = http.Request.make(method, url, b"", req_headers)
            flow.request.raw_content = request_body
            if request_body is not None:
                flow.request.headers["Content-Length"] = str(len(request_body))
                if "_rawBodyBase64" not in request.get("postData", {}):
                    flow.request.headers.pop("Content-Encoding", None)
            status = response.get("status", 0)
            if type(status) is not int or not 0 <= status <= 599 or (status != 0 and status < 100):
                raise ValueError("invalid_status")
            if status:
                flow.response = http.Response.make(status, b"", res_headers)
                flow.response.raw_content = response_body
                if response_body is not None:
                    flow.response.headers["Content-Length"] = str(len(response_body))
                    if "_rawBodyBase64" not in response.get("content", {}):
                        flow.response.headers.pop("Content-Encoding", None)
            try:
                started = datetime.datetime.fromisoformat(item.get("startedDateTime", "").replace("Z", "+00:00"))
                if started.tzinfo is None:
                    raise ValueError("timezone_required")
                timestamp = started.timestamp()
            except (ValueError, TypeError, OverflowError):
                timestamp = 0
            flow.request.timestamp_start = timestamp
            flow.request.timestamp_end = timestamp
            if flow.response:
                flow.response.timestamp_start = timestamp
                flow.response.timestamp_end = timestamp
            flow.metadata["testcenter_har_import"] = {"entry": index + 1, "derived_archive": True}
            writer.add(flow)
            detail = {"id": flow.id, "kind": "http", "native_type": "http", "method": method, "url": url,
                      "has_websocket": False, "started_at": timestamp,
                      "request_headers": [{"name": k.decode("ascii"), "value": v.decode("latin-1")} for k, v in req_headers],
                      "response_headers": [{"name": k.decode("ascii"), "value": v.decode("latin-1")} for k, v in res_headers],
                      "request_body": save_body(root, request_body), "response_body": save_body(root, response_body),
                      "extensions": {"har_entry": index + 1, "imported": True, "derived_archive": True, "original_har_preserved": True, "wire_bytes_not_guaranteed": True}}
            if status:
                detail["response_status"] = status
            if len(json.dumps(detail).encode()) > 256 * 1024:
                raise ValueError("detail_limit")
            manifest.append(detail)
    with (root / "har-manifest.json").open("x", encoding="utf-8") as output:
        (root / "har-manifest.json").chmod(0o600)
        json.dump(manifest, output, separators=(",", ":"))
if __name__ == "__main__":
    try:
        convert(sys.argv[1], sys.argv[2])
    except Exception:
        # Input may contain credentials; no exception text, URL or body in stderr.
        sys.exit(1)
