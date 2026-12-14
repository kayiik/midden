---
name: midden-flow-builder
description: Build a structured, proof-gated flow bundle from a Midden source collection using `midden flow bundle`.
---

# Build a verified flow bundle

Read [sources](../midden-shared/sources.md) and [creation](../midden-shared/creation.md).
Flow intents must be structured JSON (`midden.flow-intent/v1`), never free-form prose, and must declare `privacy_tier`, `proof_gates`, and `rollback`.

## Workflow

1. Write `intent.json` with exactly these fields: `schema` set to
   `midden.flow-intent/v1`, `name`, `intent`, `privacy_tier` (private by
   default), `proof_gates` (a nonempty array of checks) and `rollback`
   (instructions in plain language, not an executable). Only `output` is optional.
2. Build twice into different new workspace folders with `midden_flow_bundle`
   (`intent` is the JSON file path, plus `collection` and `out`). If the tool
   is not offered, use the CLI:
   ```sh
   midden flow bundle intent.json --collection <collection-dir> --out <out-1>
   midden flow bundle intent.json --collection <collection-dir> --out <out-2>
   ```
3. Fail closed if any unknown field, missing proof gate, missing rollback, or unverified collection error is returned. Verify both `flow-bundle.json` outputs carry identical `repeat_key` values and run `midden share-safe` before sharing.

If neither route is available, deliver the intent as a draft only. Never
handwrite the generated manifest or execute the flow.
