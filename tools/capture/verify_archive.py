"""Bounded native archive validation. Output is counts only, never traffic data."""
import json
import resource
import sys
from mitmproxy import flow
from mitmproxy.io import compat, tnetstring

def read_record(source):
    prefix = bytearray()
    while True:
        char = source.read(1)
        if char == b":":
            break
        if not char.isdigit() or len(prefix) >= 9:
            raise ValueError("invalid record length")
        prefix.extend(char)
    size = int(prefix)
    if size > 16 * 1024 * 1024:
        raise ValueError("record budget")
    payload = source.read(size + 1)
    if len(payload) != size + 1:
        raise ValueError("truncated record")
    return tnetstring.loads(bytes(prefix) + b":" + payload)

def verify(path):
    counts = {}
    records = missing = 0
    with open(path, "rb") as source:
        # Parse explicit records, not FlowReader's EOF recovery. A truncated
        # trailing record must fail instead of being mistaken for normal EOF.
        while source.peek(1):
            item = flow.Flow.from_state(compat.migrate_flow(read_record(source)))
            records += 1
            if records > 30000:
                raise ValueError("record budget")
            kind = item.type
            counts[kind] = counts.get(kind, 0) + 1
            if kind == "http":
                for message in (item.request, item.response):
                    if message is None or message.raw_content is None:
                        missing += 1
    return {"records": records, "protocols": counts, "missing_bodies": missing}

if __name__ == "__main__":
    # Darwin rejects lowering RLIMIT_AS for its large reserved address space.
    # All platforms bound each record to 16 MiB; Linux adds an AS hard limit.
    if sys.platform.startswith("linux"):
        resource.setrlimit(resource.RLIMIT_AS, (512*1024*1024, 512*1024*1024))
    resource.setrlimit(resource.RLIMIT_CPU, (20, 20))
    try:
        print(json.dumps(verify(sys.argv[1]), separators=(",", ":")))
    except Exception:
        sys.exit(2)
