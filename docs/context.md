# Context packs

`midden context pack --collection sources --budget 4000 --privacy private --out context-pack.json`

Add `--summary` to return just the path, counts, budget, privacy tier and
digests without printing the material in the new file.

A context pack verifies the collection and checks each record for redaction.
The default `private` tier excludes records flagged at collection time or
during packing. `team` and `public` can include the filtered text and retain
its `redacted` flag. Neither is clearance to share. The pack fills the
estimated-token budget in deterministic source/record order. The JSON report
contains exact record references, source digests, estimated tokens,
rationales, excluded counts and a repeat key.

The evaluated delta is an explicit comparison of full evidence tokens with pack
tokens. A reduction is measurable only when the pack uses fewer tokens; a
larger or unchanged pack is not a success.
