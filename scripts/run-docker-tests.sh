#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
IMAGE=${MIDDEN_TEST_IMAGE:-midden-test:local}
ENGINE=${CONTAINER_ENGINE:-$(command -v docker || command -v podman)}

"$ENGINE" build -f "$ROOT/Dockerfile.test" -t "$IMAGE" "$ROOT"
"$ENGINE" run --rm \
  -v "$ROOT:/src:ro" \
  "$IMAGE" \
  bash -c 'mkdir -p /workspace && tar -C /src -cf - . | tar -C /workspace -xf - && cd /workspace && python -B scripts/run-docker-tests.py "$@"' -- "$@"
