import json
import sys
from debugging import validate
try:
    raw = sys.stdin.buffer.read(65537)
    if len(raw) > 65536:
        raise ValueError("rule_limit")
    validate(json.loads(raw))
    print("valid")
except Exception:
    print("规则过滤器无法由当前原生引擎解析", file=sys.stderr)
    sys.exit(1)
