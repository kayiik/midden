---
name: midden-corpus-builder
description: Export a deterministic, consent-gated training/eval corpus from a Midden source collection using `midden corpus export`.
---

# Export a consent-gated corpus bundle

Read [sources](../midden-shared/sources.md) and [creation](../midden-shared/creation.md).
Every exported corpus carries stable SHA-256 record IDs, deterministic splits, a redaction report, and a pending consent manifest.

## Workflow

1. Confirm the source collection verifies cleanly:
   ```sh
   midden collection verify <collection-dir>
   ```
2. Export the corpus twice with the same `--seed` and `--privacy` tier to confirm deterministic output:
   ```sh
   midden corpus export --collection <collection-dir> --out <out-1> --privacy private --seed 42
   midden corpus export --collection <collection-dir> --out <out-2> --privacy private --seed 42
   ```
3. Check `manifest.json` and `consent.json` in the output folder. Never mark consent approved automatically; keep consent pending until the operator reviews rights, privacy, redaction, and intended use.
