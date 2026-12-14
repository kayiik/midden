# Midden proxy beta

The separate `midden-proxy` binary (packaged as the `proxy` release product across
all six OS/arch targets) accepts loopback traffic and forwards it to one explicitly
configured HTTP or HTTPS upstream. It refuses non-loopback listeners and upstream
URLs containing credentials.

```sh
midden-proxy --listen 127.0.0.1:8088 \
  --target https://provider.example/v1 \
  --pack context-pack.json \
  --log proxy-telemetry.jsonl
```

- `--pack <file>` (optional): loads a verified `midden.context-pack/v1` manifest
  and prepends its budgeted records as a system message on JSON `messages` requests.
  The proxy rechecks the repeat key before starting. Rebuild edited or incomplete
  packs with `midden context pack`. This checks integrity, not authorship,
  accuracy or permission to share. Selected record IDs and text go upstream;
  the proxy does not include the local collection path in that message.
- `--log <file>` (optional): appends one sanitized JSONL telemetry record per
  forwarded request (timestamp, method, path, status, latency, byte counts, pack
  injection stats — never logging `Authorization` or credential headers).
- `--version`: prints `midden-proxy <version>` without creating state.

`/midden/status` reports version, request, error, response-byte and pack-injection
counts plus the redacted target. Core remains read-only and never sees proxy traffic.
Offline eval deltas for context packs and `midden-proxy` are tracked in
`docs/eval/v0.1.0-eval-delta.json`.
