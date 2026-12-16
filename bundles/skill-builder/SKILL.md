---
name: midden-skill-builder
description: Build a repeatable, verified skill bundle from a Midden source collection using `midden skill bundle`.
---

# Build a verified skill bundle

Read [sources](../midden-shared/sources.md) and [creation](../midden-shared/creation.md).
Verify the source collection before building, and never invent unverified citations.

## Workflow

1. Confirm the source collection verifies cleanly:
   ```sh
   midden collection verify <collection-dir>
   ```
2. Use `midden_skill_bundle` with `name`, `collection` and `out` if the
   host offers it. Build twice into distinct new workspace folders. Otherwise
   run the equivalent CLI command for each copy:
   ```sh
   midden skill bundle --name <skill-name> --collection <collection-dir> --out <out-1>
   midden skill bundle --name <skill-name> --collection <collection-dir> --out <out-2>
   ```
   `<skill-name>` may be the source folder name or the installed `midden-*`
   name. Core checks an exact folder first, then the prefixed/unprefixed
   alias, and does not guess from SKILL.md frontmatter. For a separate
   explicit skills directory, add `--skills <skills-dir>`; that override is
   the only root Core consults.
3. Confirm both `bundle.json` manifests report the same `repeat_key`, `collection_digest`, and `skill_digest`, and run `midden share-safe` on the bundle before sharing.

Never imitate a built bundle by hand. If Core cannot build it, keep the
draft, report what prevented the build, and do not claim it is validated.
