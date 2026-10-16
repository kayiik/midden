# Next release — working plan

> Working file for this release cycle. Everything is built offline first:
> no tagging, publishing, or release-workflow runs until every item below is
> built and checked. Then: one local release check, one CI dry run, then
> tag — only on an explicit go-ahead.

## Where things stand

- Released 0.0.4 (main and staging agree; site serves 0.0.4).
- Done, merged into local staging:
  - Compa 0.0.3 pin (archive/kernel/text hashes; test kernel; version
    follows the pin; operator questions as cards in the chat with answers
    sent back; model changes take turns with Compa's instance commands).
  - Extensions (generic): the service's providers and their sign-in
    controls whenever connected; Test tool calling sends what the kernel's
    turns send; failures say why in the provider's words.
  - Codex CLI as a Core source (`~/.codex/sessions` rollouts, version in
    `session_meta.cli_version`).
- Open issues: #1 (Core should warn on sessions from untested agent
  versions — item 4 below); #4 (web-test speed — not in this release).
- Pins: Compa 0.0.3; the App's provider runtime stays on the version the
  kernel builds with (enforced at release-build time); Pandoc 3.12.

## Standing decisions

- No one-off releases: build everything, test locally with one release
  check, one CI dry run, then tag.
- Core stays model-free.
- Content creation first; users: me, developers, teams.
- Harnesses: Copilot CLI, Codex CLI, Claude Code, OpenCode.
- Extensions aren't part of Midden: any service the kernel supports;
  Midden shows what the service declares. Extensions declaring
  capabilities, UI and commands, plugin-style, is future work, not now.
- Start simple.

## In order

1. Compa 0.0.3 pin — done (see above). Keep the App's runtime on the
   version Compa uses.
2. Extensions (generic) — done (see above).
3. Content:
   - a. Codex CLI as a source — done (see above).
   - b. Codex as a skills host — BLOCKED on a decision: Codex CLI 0.162
     reads `~/.agents/skills` (project: `.agents/skills`), with
     `~/.codex/skills` only a deprecated fallback. Options: make `codex`
     an alias of `agents`; install to `~/.codex/skills` as first planned;
     or add no harness and document `agents` as the one for Codex CLI.
     Both installers plus installer tests either way.
   - c. A default style file the person edits — pending.
   - d. A share-safe check: a Core command every skill runs last — pending.
   - e. Short-form and report skills — pending.
4. Core warns on sessions from untested agent versions (#1) — pending.
5. A local release check script: all suites, 6-platform build, install
   smoke on Windows and Linux (Docker), a live round with real models, one
   report — pending.

## Pending your call

- The extension service's refusals (stream options on Responses-only
  models; token/temperature/stream options on some Codex-backed models):
  raise with the service's maker. The local gateway workaround is untried.

## Working flow

- Branch → staging (`--no-ff`) → main (`Midden X.Y.Z: …`) → annotated tag.
- Commits under the release identity in recent history; push with the
  token per command; other sessions push too, so fetch first and use
  `--force-with-lease`.
- Long Go test runs write output to files outside the checkout (piped runs
  have hung the shell); web tests take 1–5 minutes depending on load.
- Never print secrets; refer to them by location only.
