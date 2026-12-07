# Capture optional dependencies · 2026-12-03

Fixed runtime contracts; do not update automatically.

- Goja: github.com/dop251/goja, commit 56b1242a5f863cb7e58f0403cdde74ba57ee2784, v0.0.0-20251121114222-56b1242a5f86 (module lock is authoritative), MIT. Pinned to avoid raising the project module go1.25.5 minimum; no automatic latest. Current local builder is Go1.26.5, not installed or upgraded by this feature. Used only in the separate network-none helper.
- go-qrcode: github.com/skip2/go-qrcode, commit da1b6568686e89143e94f980a98bc2dbd5537f13, v0.0.0-20200617195104-da1b6568686e, MIT. Used only to encode platform navigation; not certificate/private-key material.
- Goja production transitive dependencies: regexp2 v1.11.4 (MIT), sourcemap v2.1.3+incompatible (BSD-2-Clause), pprof v0.0.0-20230207041349-798e818bf904 (Apache-2.0), golang.org/x/text v0.3.8 (BSD-3-Clause). Exact module hashes are in go.sum. No goja_nodejs runtime adapter, install hook, fetch/require/file bridge or credentials are provided.
- License texts: licenses/*.txt, also included in the helper image. Go standard library/runtime remains subject to the Go distribution license.
- ProxyPin format source: https://github.com/wanghongenpin/proxypin/tree/d547b85e73c6a60c1223dc625ec9b1a0eece7058 (Hongen Wang, Apache-2.0). TestCenter implements its own conservative JSON adapter; no Dart application source, remote script or CA key copied. Unsupported operations explicitly block batch application.
- mitmproxy runtime and its pre-existing notices are retained in the pinned upstream image; this file does not replace them.

Build commands are maintained by TestCenter and do not grant additional business/network authority. Static source review and synthetic tests are not proof of general sandbox security. Updates require source, dependency, image and behavior review.
