# Contributing to Midden

Thanks for helping improve Midden. Open an issue before starting on a large
change so we can align on scope. For security issues, follow
[SECURITY.md](SECURITY.md) instead of opening a public issue.

All contributors are expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Development setup and tests

Full build, test, and release-packaging instructions live in
[docs/development.md](docs/development.md). The main local checks are:

```sh
# Core (Go)
go test ./...

# App (Go, from apps/midden-ui)
go test ./...

# Release tooling, installers, and skill bundle rendering (Python)
python -B -m unittest discover -s tests/release -p "test_*.py"
python -B -m unittest discover -s tests/bundles -p "test_*.py"
```

## Conventions

- **Never commit real session data.** All tests and examples must use synthetic
  session fixtures with no private paths, tokens, or real user transcripts.
- **Line endings:** LF everywhere except `*.ps1`, which uses CRLF.
- **Third-party notices:** Release notices are generated at build time from the
  compiled Go modules; verify that any new dependency carries a valid license.
- **New skills:** Adding a skill folder requires updating
  `scripts/release_contract.py`, both installers, and the installer tests.
- **Docs:** Update `docs/` when a change alters user-visible behavior or flags.

## Pull requests

- Keep each PR focused on one concern, with tests covering the changed behavior.
- Reference the related issue (for example, `Fixes #12`) when applicable.
- Note any user-visible changes so release notes stay accurate.
