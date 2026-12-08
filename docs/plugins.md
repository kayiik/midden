# Source plugins

Midden treats session sources as declared plugins. The built-in Copilot CLI,
Claude Code, OpenCode and Codex CLI adapters are plugins, but existing users
keep the same commands and source roots.

## Contracts

### SourcePlugin

A source plugin declares:

- `Tool`: the source identifier used in composite keys and CLI scope flags.
- `Capabilities`: `read_sessions`, `read_evidence`, `read_assets`,
  `read_usage`, or `resume`.
- `ProviderFactory`: creates a `core.Adapter` from plugin-neutral
  configuration.

Registering a source never changes a core source switch. Unknown
capabilities fail explicitly instead of pretending a read or action succeeded.

### SessionKey

A session key combines source tool, exact source id and source path. The
fingerprint is a SHA-256 of those values, so equal ids in different stores
cannot correlate or overwrite one another.

### ExtractorCandidate

Extractor results use `midden.extractor-candidate/v1`. Every candidate carries
its kind, role, text and one or more `source_refs` containing source tool,
session id, record id and optional source digest.

## Eval kit

`midden eval add FIXTURE.json --name NAME` adds a deterministic JSON fixture.
`midden eval run` executes all fixtures. A fixture is valid only when it has at
least one candidate, every candidate validates, every wanted text is present,
and no seeded regression text is present.

Zero fixtures and any seeded regression make `eval run` fail with a non-zero
exit code.

## Manifest

The built-in manifest is at `plugins/manifest.json`. Each entry names a tool
and its capabilities. Third-party registration must declare capabilities and
source_refs; it must not widen core switches or source-store writes.
