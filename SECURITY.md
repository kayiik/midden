# Security policy

## Report a vulnerability

Do not open a public issue or pull request for a security vulnerability. Report
it privately through GitHub on this repository's **Security** tab:

<https://github.com/kayiik/midden/security/advisories/new>

Include the affected version or commit, which part of Midden is involved (Core,
skills, App, or installers), minimal reproduction steps, and the impact. Redact
real API keys, tokens, private paths, and personal session transcripts before
sharing diagnostic output.

## Supported versions

Only the latest published release receives security fixes. Update by running the
installer again (see [docs/install.md](docs/install.md)).

## Scope

In scope:

- **Core (`midden`):** local session reading, indexing, search, redaction,
  collections, and `--apply` prune/archive operations. Core has no network code
  and opens session stores read-only unless `--apply` is explicitly passed.
- **The App (`midden-ui`):** the local web server bound to `127.0.0.1`, its
  per-start access key check, model-connection configuration, and local tool
  integration.
- **The skills (`bundles/`):** prompt and script handling packaged into the
  release bundles.
- **Installers and release packaging:** `install.sh`, `install.ps1`,
  `SHA256SUMS` verification, and release workflows.

Out of scope:

- Vulnerabilities inside upstream `compa-kernel` (report at
  <https://github.com/kayiik/compa/security/advisories/new>), Pandoc, or
  third-party model providers and coding agents that Midden connects to or reads
  from.
- Sensitive data you intentionally publish after reviewing generated output:
  Core's redaction hides recognisable credentials, which is not a substitute for
  a privacy review before sharing.

## Verify a release

Every release publishes a `SHA256SUMS` file listing the SHA-256 checksum of all
archives and installers. Both `install.sh` and `install.ps1` verify downloads
against `SHA256SUMS` before installing. Release binaries are not yet
code-signed; checksums verify file integrity against the published release.
