"""Streaming HTTP HAR export; native archives remain authoritative."""
import base64
import datetime
import json
import os
from pathlib import Path
import sys
import uuid
from urllib.parse import parse_qsl, urlsplit
from mitmproxy import http, io
class LimitedWriter:
    def __init__(self, output):
        self.output = output
        self.count = 0
    def write(self, value):
        self.count += len(value.encode("utf-8"))
        if self.count > 512 * 1024 * 1024:
            raise ValueError("HAR size limit")
        return self.output.write(value)
def headers(message):
    return [{"name": k.decode("latin-1"), "value": v.decode("latin-1")} for k, v in message.headers.fields]
def body_content(message, request=False):
    raw = message.raw_content
    content = {"mimeType": message.headers.get("Content-Type", "application/octet-stream")}
    if not request:
        content["size"] = len(raw) if raw is not None else -1
    if raw is None:
        content["_notRecorded"] = True
        return content
    encoding = message.headers.get("Content-Encoding", "identity").strip().lower()
    if encoding not in ("", "identity"):
        # Preserve wire bytes without unbounded decompression or pretending they are decoded HAR text.
        content["_rawBodyBase64"] = base64.b64encode(raw).decode()
        content["_rawContentEncoding"] = encoding
        content["_textOmitted"] = "encoded body; use native archive for exact replay"
        return content
    try:
        content["text"] = raw.decode("utf-8")
    except UnicodeDecodeError:
        if request:
            content["_rawBodyBase64"] = base64.b64encode(raw).decode()
            content["_textOmitted"] = "binary request body; HAR postData has no standard encoding field"
        else:
            content["text"] = base64.b64encode(raw).decode()
            content["encoding"] = "base64"
    return content
def entry(flow):
    request, response = flow.request, flow.response
    req = {"method": request.method, "url": request.pretty_url, "httpVersion": request.http_version,
           "cookies": [], "headers": headers(request), "queryString": [{"name": k, "value": v} for k, v in parse_qsl(urlsplit(request.pretty_url).query)],
           "headersSize": -1, "bodySize": len(request.raw_content) if request.raw_content is not None else -1}
    if request.raw_content or request.raw_content is None:
        req["postData"] = body_content(request, request=True)
    raw = response.raw_content if response else None
    content = body_content(response) if response else {"size": -1, "mimeType": "", "_notRecorded": True}
    res = {"status": response.status_code if response else 0, "statusText": response.reason if response else "",
           "httpVersion": response.http_version if response else "", "cookies": [], "headers": headers(response) if response else [],
           "content": content, "redirectURL": response.headers.get("Location", "") if response else "",
           "headersSize": -1, "bodySize": len(raw) if raw is not None else -1}
    start = request.timestamp_start
    end = (response.timestamp_end if response else request.timestamp_end) or start
    return {"startedDateTime": datetime.datetime.fromtimestamp(start, datetime.timezone.utc).isoformat(),
            "time": max(0, (end-start)*1000), "request": req, "response": res, "cache": {},
            "timings": {"send": 0, "wait": max(0, (end-start)*1000), "receive": 0},
            "_timingsApproximate": True, "_cookiesInHeaders": True, "_flowId": flow.id}
def export(source, target):
    temp = Path(str(target) + ".tmp-" + uuid.uuid4().hex)
    try:
        with temp.open("x", encoding="utf-8") as raw_output, open(source, "rb") as source_file:
            os.chmod(temp, 0o600)
            out = LimitedWriter(raw_output)
            out.write('{"log":{"version":"1.2","creator":{"name":"TestCenter","version":"1"},"entries":[')
            first = True
            skipped = 0
            for flow in io.FlowReader(source_file).stream():
                if not isinstance(flow, http.HTTPFlow):
                    skipped += 1
                    continue
                if not first:
                    out.write(",")
                first = False
                json.dump(entry(flow), out, ensure_ascii=True, separators=(",", ":"))
            out.write('],"_skippedNonHTTP":'+str(skipped)+'}}')
        os.replace(temp, target)
    finally:
        temp.unlink(missing_ok=True)
if __name__ == "__main__":
    export(sys.argv[1], sys.argv[2])
