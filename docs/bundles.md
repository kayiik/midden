# Bundle kits

Midden bundle kits turn one verified source collection into a reusable skill,
a structured flow or a consent-gated corpus.

## Skill bundle

```sh
midden skill bundle --name short-form --collection sources --out bundle-short-form
```

The command verifies the collection, copies the named skill folder and writes
`bundle.json`. The manifest records the collection digest, skill digest,
record/source counts, repeat key and redaction findings.

Use an exact folder name or its installed/source alias, such as
`midden-short-form` or `short-form`. Core resolves names before collection work:

- `--skills DIR` is an explicit override; it is the only skill root consulted.
- Otherwise Core prefers the canonical `skills` directory next to the resolved
  Midden executable.
- The legacy `bundles` directory is consulted from the Midden source checkout
  when the installed skill isn't found. In any other project, point at its
  own skills explicitly; its folders do not silently replace an installed skill.
- Within each root, Core checks the exact folder name first, then the
  prefixed/unprefixed `midden-*` alias. It does not guess from SKILL.md
  frontmatter or unrelated directories.

Names remain ordinary folder names: spaces and Unicode are allowed when safe.
Separators, absolute/nonlocal names, control characters, reserved Windows
names and trailing dots/spaces are rejected. Skill folders and `SKILL.md`
must be ordinary, nonsymlink files/directories.

## Flow bundle

A flow intent is JSON rather than prose:

```json
{
  "schema": "midden.flow-intent/v1",
  "name": "release-flow",
  "intent": "Summarize the verified delivery.",
  "privacy_tier": "team",
  "proof_gates": ["Collection verifies", "Output repeats"],
  "rollback": "Preserve the collection and stop.",
  "output": "release.md"
}
```

```sh
midden flow bundle intent.json --collection sources --out bundle-flow
```

Unknown fields, missing proof gates, missing rollback or an invalid collection
fail closed.

## Corpus export

```sh
midden corpus export --collection sources --out corpus --privacy private --seed 42
```

The export assigns stable SHA-256 record ids and deterministic train,
validation and test splits. It writes `corpus.jsonl`, `manifest.json` and
`consent.json`. The privacy tier labels the corpus, not a record-exclusion
policy. All tiers retain filtered text and its `redacted` flag. Reports count
each previously filtered record once as `source_redacted`, separately from
new matches. Consent remains pending until an operator reviews rights,
privacy, redaction and data use.

## Builder skills

Three thin builder skills drive these commands directly and verify repeatability:

- `midden-skill-builder` (`bundles/skill-builder/SKILL.md`) — drives `midden skill bundle`
- `midden-flow-builder` (`bundles/flow-builder/SKILL.md`) — drives `midden flow bundle`
- `midden-corpus-builder` (`bundles/corpus-builder/SKILL.md`) — drives `midden corpus export`
