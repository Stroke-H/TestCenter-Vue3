"""Bounded HTTP body preview decompression helper for Brotli/gzip/deflate."""
import resource
import sys

MAX_INPUT = 1024 * 1024
MAX_OUTPUT = 256 * 1024


def decompress_brotli(raw: bytes, limit: int = MAX_OUTPUT):
    import brotli

    decompressor = brotli.Decompressor()
    chunks = []
    total = 0
    out = decompressor.process(raw, output_buffer_limit=limit + 1)
    if out:
        chunks.append(out)
        total += len(out)
    while total <= limit and not decompressor.is_finished() and not decompressor.can_accept_more_data():
        out = decompressor.process(b"", output_buffer_limit=(limit + 1) - total)
        if not out:
            break
        chunks.append(out)
        total += len(out)
    data = b"".join(chunks)
    if len(data) > limit:
        return data[:limit], True
    if not decompressor.is_finished():
        raise ValueError("incomplete brotli stream")
    return data, False


if __name__ == "__main__":
    if sys.platform.startswith("linux"):
        resource.setrlimit(resource.RLIMIT_AS, (256 * 1024 * 1024, 256 * 1024 * 1024))
    resource.setrlimit(resource.RLIMIT_CPU, (5, 5))
    encoding = (sys.argv[1] if len(sys.argv) > 1 else "").strip().lower()
    if encoding != "br":
        sys.exit(2)
    payload = sys.stdin.buffer.read(MAX_INPUT + 1)
    if len(payload) > MAX_INPUT:
        sys.exit(2)
    try:
        output, truncated = decompress_brotli(payload)
    except Exception:
        sys.exit(2)
    sys.stdout.buffer.write(output)
    sys.exit(3 if truncated else 0)
