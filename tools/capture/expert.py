"""Bounded, read-only inspection of the current master; never a command gateway."""
import json
import hashlib
import time
from mitmproxy import contentviews, ctx, version

SAFE_OPTIONS = ("mode", "listen_host", "listen_port", "http2", "http3", "websocket",
                "rawtcp", "ssl_insecure", "block_global", "block_private",
                "connection_strategy", "stream_large_bodies", "body_size_limit")

def text(value, limit=512):
    if value is None:
        return None
    if isinstance(value, bytes):
        value = value.decode("ascii", "backslashreplace")
    return str(value)[:limit]

def inventory(values):
    names = sorted(set(values))
    return {"items": [text(value, 96) for value in names[:200]], "total": len(names),
            "limited": len(names) > 200 or any(len(value) > 96 for value in names)}

def connection_info(conn):
    result = {"id": text(conn.id), "peer": text(conn.peername), "local": text(conn.sockname),
              "tls": conn.tls_established, "sni": text(conn.sni), "cipher": text(conn.cipher),
              "alpn": text(conn.alpn), "tls_version": text(conn.tls_version),
              "started_at": conn.timestamp_start, "tls_at": conn.timestamp_tls_setup,
              "ended_at": conn.timestamp_end}
    certs = conn.certificate_list
    if certs:
        cert = certs[0]
        result["certificate"] = {"sha256": cert.fingerprint().hex(),
            "not_before": cert.notbefore.timestamp(), "not_after": cert.notafter.timestamp(),
            "subject": [[text(k), text(v)] for k, v in cert.subject[:20]],
            "issuer": [[text(k), text(v)] for k, v in cert.issuer[:20]],
            "alt_names": [text(item.value) for item in list(cert.altnames)[:20]],
            "limited": len(cert.subject) > 20 or len(cert.issuer) > 20 or len(cert.altnames) > 20}
    return result

def inspect(controller, payload):
    if not isinstance(payload, dict) or set(payload) - {"flow_id"}:
        raise ValueError("invalid_inspection")
    flow_id = payload.get("flow_id", "")
    if not isinstance(flow_id, str) or len(flow_id) > 128:
        raise ValueError("invalid_inspection")
    master = ctx.master
    options = {}
    for key in SAFE_OPTIONS:
        if key in master.options:
            value = getattr(master.options, key)
            if key == "mode":
                # A future upstream-mode spec may contain credentials/addresses.
                # Only show mode type names, never mode-specific connection data.
                value = [item.split(":", 1)[0].split("@", 1)[0] for item in value]
            options[key] = ([text(item) for item in value[:8]] if isinstance(value, (list, tuple))
                            else value if value is None or isinstance(value, (bool, int)) else text(value))
    result = {"version": version.VERSION, "captured_at": time.time(), "read_only": True,
              "revision": controller.document.get("revision", 0),
              "rules_sha256": controller.bridge.rules_sha256,
              "managed_rules_changed": hashlib.sha256(json.dumps(controller.document, sort_keys=True, ensure_ascii=True).encode()).hexdigest() != controller.document_digest,
              "options": options, "option_names": inventory(master.options.keys()),
              "commands": inventory(master.commands.commands),
              "contentviews": inventory(contentviews.registry.available_views()),
              "scope": "regular; names only, no native commands or option writes"}
    native_view = getattr(controller.bridge, "native_view", None)
    if native_view is not None:
        result["native_configuration"] = native_view.configuration()
    if flow_id:
        flow = controller.flows.get(flow_id)
        if flow is None:
            raise ValueError("inspection_flow_unavailable")
        result["flow"] = {"id": flow.id, "type": flow.type, "modified": flow.modified(),
                          "intercepted": flow.intercepted, "replay": flow.is_replay,
                          "client": connection_info(flow.client_conn),
                          "server": connection_info(flow.server_conn)}
    # The event envelope is limited too. Never let a diagnostic fill the delivery queue.
    if len(json.dumps(result, ensure_ascii=True).encode()) > 96 * 1024:
        raise ValueError("inspection_limit")
    return result
