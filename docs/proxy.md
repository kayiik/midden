# Midden proxy beta

The separate `midden-proxy` binary accepts loopback traffic and forwards it to
one explicitly configured HTTP or HTTPS upstream. It refuses non-loopback
listeners and upstream URLs containing credentials.

```sh
midden-proxy --listen 127.0.0.1:8088 --target https://provider.example/v1
```

`/midden/status` reports request, error and response-byte counts plus the
target. Core remains read-only and never sees proxy traffic. Provider/model
execution is outside Midden's source-store boundary and requires explicit
live-acceptance evidence.
