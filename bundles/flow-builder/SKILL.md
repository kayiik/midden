---
name: midden-flow-builder
description: Build a structured, proof-gated flow bundle from a Midden source collection using `midden flow bundle`.
---

# Build a verified flow bundle

Read [sources](../midden-shared/sources.md) and [creation](../midden-shared/creation.md).
Flow intents must be structured JSON (`midden.flow-intent/v1`), never free-form prose, and must declare `privacy_tier`, `proof_gates`, and `rollback`.

## Workflow

1. Author a minimal `intent.json` conforming to `midden.flow-intent/v1` with explicit `proof_gates` and `rollback`.
2. Build the flow bundle twice from the verified collection to prove repeatability:
   ```sh
   midden flow bundle intent.json --collection <collection-dir> --out <out-1>
   midden flow bundle intent.json --collection <collection-dir> --out <out-2>
   ```
3. Fail closed if any unknown field, missing proof gate, missing rollback, or unverified collection error is returned. Verify both `bundle.json` outputs carry identical `repeat_key` values and run `midden share-safe` before sharing.
