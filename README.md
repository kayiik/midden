# Midden

Midden gives your agent tools and skills to work with what previous AI
sessions left behind. Ask what changed your mind, follow an unfinished
idea across conversations, or put a lesson to work on a new task. Check
the original records as you go. An answer can be enough.

Use the bundle in a compatible agent or use the standalone App, which
packages the same bundle with Compa and a local interface. Core can also
read and check recorded work offline without a model.

Supported harness versions for `v0.1.0` ([details](docs/core.md#supported-versions)):
- **Claude Code** `2.1.233` to `2.1.272`
- **GitHub Copilot CLI** `1.0.63` to `1.0.96`
- **OpenCode** `1.17.11` to `1.19.0`
- **Codex CLI** `0.147.0` to `0.162.1`

It has four release products, built and verified together by SHA-256 checksums:

| Part | What it is |
|---|---|
| **Core** | The `midden` command. It lists sessions, searches live transcripts, collects, redacts, verifies receipts, builds skill/flow/corpus bundles and creates budgeted context packs. It opens source stores read-only, never calls a model and makes no network connections. |
| **The skills** | Twelve shared workflows for your existing agent: nine authoring/investigation skills plus three thin builder skills (`midden-skill-builder`, `midden-flow-builder`, `midden-corpus-builder`) that drive Midden's bundle and corpus commands. |
| **The App** | A local studio with outcome/source selection, project associations, previews/revisions, recorded usage, declared capabilities, voice and kernel-managed reports. Its assistant uses the same Core and skills with a model you choose. |
| **Proxy (beta)** | The separate `midden-proxy` loopback binary for sanitized request/latency telemetry and optional context-pack injection (`--pack`), keeping Core strictly offline and separate from live traffic ([proxy docs](docs/proxy.md)). |

## Install

Windows, in PowerShell:

```powershell
irm https://kayiik.github.io/midden/install.ps1 | iex
```

macOS and Linux:

```sh
curl -fsSL https://kayiik.github.io/midden/install.sh | sh
```

This installs the App, with Core and the skills, for your user account only,
then starts it and opens it in your browser. Choose **Quit Midden** in the
page to stop it, and start it again from the Start menu, your Applications
folder or your application menu.

To install the skills for your agent, with Core:

```powershell
& ([scriptblock]::Create((irm https://kayiik.github.io/midden/install.ps1))) -Mode bundle -Harness claude
```

```sh
curl -fsSL https://kayiik.github.io/midden/install.sh | sh -s -- --mode bundle --harness claude
```

Use `claude`, `copilot`, `codex` or `agents` for the harness, or `core` as the mode
for Core alone. On macOS and Linux the commands are linked into
`~/.local/bin`, which must be on your PATH. [Installing](docs/install.md)
covers every option, updates and removal.

## Use it

**The App** opens in Assistant. Connect a tool-capable model in Models to
send a message. No collection or format is required. You can browse
Sessions, inspect evidence and check a quote offline. Use **Use in chat**
to bring selected records into a draft without sending them. **Create**
offers optional shortcuts and offline exports. Saved work appears in Files.

**In your agent**, ask for the outcome you want:

- "What did I keep correcting, and did the later work reflect it?"
- "Investigate my sessions on this repository from the last two weeks and
  suggest what is worth writing up."
- "Write a tutorial from the sessions where I set up the release pipeline."
- "Make a 10-minute presentation about the release as HTML slides."
- "Start a handbook about our release process; write the first chapter."
- "Find repeated corrections across these sessions and propose a reusable skill."
- "Reuse this investigation for an article, thread and weekly digest."

**In a terminal**, Core works on its own:

```sh
midden ls --days 7
midden find "release pipeline"
midden brief SESSION_ID
midden read --tool claude --session SESSION_ID
```

## Documentation

- [Installing, updating and removing](docs/install.md)
- [The App](docs/app.md)
- [The skills](docs/skills.md)
- [The `midden` command](docs/core.md)
- [MCP setup for four hosts](docs/mcp.md)
- [Replay and media contracts](docs/media.md)
- [Development and releases](docs/development.md)
- [Testing](docs/testing.md)

## Privacy

- Core opens session stores read-only. Only `prune --apply --replace` and
  `archive --apply`, which you have to run yourself, change them.
- Core never calls a model and has no network code.
- The App listens only on 127.0.0.1 and answers only pages opened with the
  key it prints at each start. What you send to its assistant goes to the
  model provider you connect, and the assistant's web tools can reach the
  internet.
- Voice requests send the selected audio/text to the declared media service
  you choose; review transcription before adding it to an assistant request.
- Midden sends no telemetry.
- Core hides recognisable credentials in what it shows. That is not a
  privacy review: check what you share.

## License

Midden is under the [MIT License](LICENSE). The App includes Compa's
`compa-kernel`, unchanged. Compa is under the MIT License, but
`compa-kernel` links go.mau.fi/libsignal, which is under the GPL-3.0, so
the App distributes `compa-kernel` under the GPL-3.0. Its source is
[Compa's repository](https://github.com/kayiik/compa) at the release the App
pins. The installer downloads Pandoc (GPL-2.0-or-later) from Pandoc's own
release. See [NOTICE](NOTICE).
