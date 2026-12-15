# The `midden` command

Core is the `midden` command. It finds, reads, measures and collects the
sessions that AI agents record on your computer. It never calls a model and
makes no network connections. It opens session stores read-only; only
`prune --apply --replace` and `archive --apply` change them.

```
midden <command> [flags]
```

`midden help` lists the commands, and every command has `--help`. Flags may
come after the command, not before it. For example, use
`midden ls --days 7`. A leading flag such as `--days 7` prints an actionable
placement message and exits 2. `midden version` prints the version.

## Sources

| `--tool` | Agent | What Midden reads | Default location | Override |
|---|---|---|---|---|
| `claude` | Claude Code | `projects/**/*.jsonl` | `~/.claude` | `MIDDEN_CLAUDE_ROOT` (a folder) |
| `copilot` | GitHub Copilot CLI | `session-store.db` and `session-state/` | `~/.copilot` | `MIDDEN_COPILOT_ROOT` (a folder) |
| `opencode` | OpenCode | `opencode.db` | `~/.local/share/opencode/opencode.db` | `MIDDEN_OPENCODE_DB` (a file) |
| `codex` | Codex CLI | `sessions/YYYY/MM/DD/rollout-*.jsonl` | `~/.codex` | `MIDDEN_CODEX_ROOT` (a folder) |

`~` is your home folder (`%USERPROFILE%` on Windows), and the paths are the
same on every system. A store that doesn't exist is skipped. Once you set
any of the four variables, Midden reads only the stores you set.

In `ls --json`, `stores_read` includes stores that could be read only in
part. Check `partial` and `warnings` even when no sessions match a filter.
If no store could be read, the command fails instead of returning an empty list.

When two JSONL transcripts share a session ID, `ls` and `find` append a
path-specific suffix such as `~a1b2c3d4` to each ID. Pass the complete ID
to `read --session`; the unsuffixed ID is ambiguous.

Codex CLI sessions that a helper agent ran for another, such as a review or
a guardian's check, count as automated, as do sessions in a temporary
folder.

### Supported versions

Each release states the versions of each agent whose sessions it was tested
with:

| Agent | Versions |
|---|---|
| Claude Code | 2.1.233 to 2.1.272 |
| GitHub Copilot CLI | 1.0.63 to 1.0.96 |
| OpenCode | 1.17.11 to 1.19.0 |
| Codex CLI | 0.147.0 to 0.162.1 |

Midden read every session these versions wrote on the maintainer's computer
(2,444 sessions, 5.9 GB of transcripts) without a failure. Sessions from
other versions usually read too, but are untested; if one doesn't, report
it with the agent's version. See [Testing](testing.md#supported-harness-versions).

Session metadata includes the recorded writer `version`, a `version_status`
of `tested`, `untested` or `unknown`, and a `version_warning` where needed.
Core warns about untested versions while continuing to read the session.
Missing or unrecognised writer metadata is unknown, not a supported-version
claim. These fields refer to the session's writer, not the installed CLI.

Session-list text and usage-summary text group repeated compatibility warnings
by source tool and tested version range. Each session in `ls --json` and
other JSON session results keeps its own `version_warning` verbatim.

## Commands

### Discover and measure

| Command | What it does |
|---|---|
| `ls`, `list` | List sessions, newest first, 20 per page. Filter with `--tool`, `--days N`, `--workspace TEXT` and `--repo TEXT`; `--all` includes automated sessions; `--offset N` pages; `--group` groups by tool. |
| `find TEXT` | Search live transcripts, including OpenCode's text parts, ignoring case, even after `scan --assay`. Scans up to 300 sessions (`--scan`) before ranking by occurrence count, recency and stable source identity; pages with `--offset`/`--limit`, reports omissions and returns the excerpt and selector for the first matching record. JSON pages shrink to the inline bound. `--workspace`, `--repo` and `--all` control scope. |
| `show ID` | One session: workspace, repository, times, turns, size, resume risk and the command that resumes it. ID may be a unique prefix, or use `--session ID`. |
| `brief ID` | A short brief of a session: its goal, its last 10 turns (`--turns`) and its last answer. `--handoff` formats it as a prompt for a fresh session and saves it in `~/.midden/artifacts`. |
| `doctor` | Sessions and bytes per tool, live sessions, sessions whose workspace is gone, and sessions at resume risk. |
| `harnesses` | List active declarative harness profiles (`midden.harness-profile/v1`), their drivers, tested version ranges, default roots and whether each is built-in or overridden via `MIDDEN_HARNESS_DIR`. |
| `scan` | Refresh the index. `--assay` also measures transcripts, skipping unchanged ones unless `--force`. |
| `assay` | What transcripts are made of: record kinds, bytes and duplication. Without a session it reports the totals of the last `scan --assay`; with a session or `--live` it measures now. |
| `resume ID` | Print the command that resumes a session in its own agent, such as `cd '<dir>' && claude --resume ID`. `--with TEXT` adds a first message. It doesn't run anything. |
| `watch` | Every 5 minutes (`--interval`), report sessions at or above a resume risk (`--min-risk watch\|warn\|critical`). `--once` checks once, for cron or Task Scheduler. |

Resume risk is about transcript size: an agent can fail to resume a very
large session (Copilot CLI at about 680 MiB). Midden flags transcripts from
300 MiB as `watch`, from 450 MiB as `warn` and from 640 MiB as `critical`.

### Work with material

| Command | What it does |
|---|---|
| `read` | Open a view of a session (`--tool T --session ID`), page through a view (`--view V --offset N`), or read chosen records with their neighbours (`--view V --record R --before 2 --after 2`). |
| `search PHRASE --view V` | Find a literal phrase (3 to 300 bytes, ignoring case) in a view. The matches become a new view. |
| `collect --view V --out DIR` | Save records into a new collection. Add `--record R` to choose records (otherwise all records of the views) and `--assets` to copy their images and files. |
| `collection OP PATH` | Work with a collection; see [Collections](#collections). |
| `assets` | List the images and files recorded in a view (`--view V`) or session (`--tool T --session ID`). With `--record R` and `--out DIR` it copies the available ones. Remote references are never downloaded. |
| `skill bundle` | Package a named skill with a verified source collection and repeatability/redaction manifest. `--skills DIR` explicitly selects the only root; otherwise installed `skills` beside the resolved executable is checked first (exact folder, then alias), with `cwd/bundles` used only if it has no match. |
| `flow bundle INTENT.json` | Package a structured intent with proof gates, rollback and privacy tier after collection verification. |
| `corpus export` | Write stable, deterministically split corpus records plus redaction and pending-consent manifests. |
| `context pack` | Select verified collection records into an estimated-token budget with privacy exclusion and rationale. |
| `usage --tool T --session ID` | Model usage the agent recorded: model, tokens, duration, and Copilot's AIU or OpenCode's cost when recorded. For Codex CLI, input tokens leave out the cached input, which is counted apart, as Claude Code records them. |
| `usage summary` | Group recorded calls by project, UTC Monday week, model and tool. `--days 0` includes all dates; `--offset`/`--limit` page the result. Missing cost remains unknown, not zero; undated calls stay undated. |
| `usage activity` | Group actual model-call timestamps into observed spans (`--gap-minutes 1..60`, default 5), with source-session pointers. These are not continuous attention or hours worked; undated calls are counted separately. |
| `style show`, `style init` | Read effective editable writing guidance, or create a new work-area/user style file without overwriting it. |
| `share-safe PATH...` | Review saved text, sidecars and exported evidence for credentials/private-detail patterns. Findings and uninspected media produce an explicit review verdict. |
| `receipt ARTIFACT --sources DIR` | Link final artifact bytes to a verified evidence collection; `receipt verify SIDECAR` rechecks integrity, not truth or privacy. |
| `replay` | Export selected evidence as asciinema v2, GIF or MP4, with exact source metadata. See [Media](media.md). |
| `video plan`, `video render` | Validate a cited narrated-video manifest, or compose already-created local clips/audio through an explicitly selected toolkit. Core does not generate speech/images. See the [integration contract](media-pipeline.md). |
| `mcp` | Serve these deterministic operations over MCP stdio, for an existing host or the App's kernel. |
| `mcp-config --host HOST` | Print or save a native four-host setup fragment without replacing existing host settings; see [MCP setup](mcp.md). |

Custom profiles are discovered from `MIDDEN_HARNESS_DIR`. A custom profile
must declare `driver: "jsonl-tree"` and the App forwards only its declared
`MIDDEN_*` discovery environment variable, not arbitrary environment values.
`mcp-config` accepts `--source-root tool=path` for an explicit custom source.
Relative roots and relative profile `default_root` values are anchored as
absolute paths. `--sources-only` adds an explicit scope marker and excluded
source variables remain empty in the generated fragment.

`read` shows up to 24 records per page (`--limit`, 1 to 256) and up to 800
characters of each (`--chars`, 80 to 8192). `--include-tools` adds recorded
tool output. `--out FILE` saves the complete result to a new file.
Use `read --view VIEW --record RECORD --exact` to recheck the source and
reopen the same retained window, including its original clipping. Omit
`--exact` to request a different width or surrounding context.

`read`, `search`, `collect`, `assets` and `usage` also take
`--claude-root`, `--copilot-root`, `--opencode-db`, `--codex-root`,
`--sources-only` and `--state`, which set the stores and the state folder
for one run.

### Explicit source maintenance

These print what they would do. Only `--apply` changes anything.

| Command | What it does |
|---|---|
| `prune` | Make smaller copies of transcripts of 50 MiB or more (`--min-session`) by replacing large payloads with a short marker. `--apply` writes the copies to `~/.midden/pruned`; `--replace` then swaps a verified copy in and keeps the original beside it as `.original`. `--artifacts` also prunes images. |
| `archive` | Move Claude Code and Copilot CLI transcripts out of the agent's store into `~/.midden/archive`, each with a `manifest.json`. Live sessions are skipped. The archive then holds the only copy. |
| `ops` | The log of prune and archive operations. |

Both take a session prefix and the same filters as `ls`; `archive` without
any targets every Claude Code and Copilot CLI transcript. Neither changes
OpenCode's database or Codex CLI's rollouts.

## Views and records

For Copilot, an assistant's final reply can be a `session.task_complete`
summary. `brief` includes those replies and follows the main conversation,
not embedded worker conversations. New evidence views retain the workers'
messages with `subagent:user` and `subagent:assistant` roles so a task
delegated by an agent is not mistaken for the operator's own request.

A view is a pinned selection of one session's records, with an ID of `v-`
and a hash. It covers the records that existed when it was opened: newer
activity needs a new view, and a view whose records changed in the source is
refused. Views are saved in `~/.midden/views` and never change.

A record carries its text (clipped to `--chars`), kind, role, time and an
opaque ID; keep record IDs exactly as given. By default records are the
messages of the conversation and references to its images and files;
`--include-tools` adds tool output. Instructions injected by an agent are left
out.

## Collections

`collect --omit-workspace` (`omit_workspace: true` in `midden_collect`)
omits the optional local workspace from each source in the new manifest.
It does not remove paths inside records, warnings or assets. Merging views
of the same source preserves an omitted workspace. The records, source
digests and boundaries still have to agree.

A collection is a portable folder of chosen records:

| Path | What it holds |
|---|---|
| `manifest.json` | The sources with their checksums, counts, assets and warnings. It is written last and marks the collection complete. |
| `records.jsonl` | The records, by time. |
| `assets/` | Copied images and files. |

`midden collection OP PATH`:

| OP | What it does |
|---|---|
| `inspect` | Read the manifest without checking it. |
| `read` | Page through the records (`--offset`, `--limit`, `--record R`). |
| `search --query TEXT` | Records containing TEXT, ignoring case. |
| `select --record R --out NEW` | A new collection with chosen records and their assets. |
| `merge A B --out NEW` | A new collection from several. Conflicting versions of a record are refused. |
| `verify` | Check the collection against its manifest. Exits 1 if it is not valid. |
| `verify --record R --quote TEXT` | Check that TEXT appears in record R. This checks the text, not whether it is true. |
| `export --out NEW --format directory\|jsonl\|markdown\|html` | Write it out. JSON Lines, Markdown and the offline HTML receipt need a collection without assets. |
| `migrate --out NEW` | Copy a verified v1 collection to a new directory or refuse an unsupported schema explicitly. |

A collection holds at most 10,000 records. Output paths must not exist yet;
Midden never overwrites.

HTML receipts check up to 64 distinct commit citations per record together
against local Git objects. Label an all-digit short hash with `commit` or
`SHA:` to distinguish it from timestamps and other decimal IDs.

### Review embedded images

`share-safe` reports an inline base64 image as `embedded_media`, not a
credential. Review the image visually. To acknowledge just that image,
add its `image_uri_sha256` from `--json` to the `reviewed_image_uri_sha256`
array in the sharing policy. The digest covers the exact data URI. Changing
it requires another review. This does not clear other findings, uninspected
files or scan limits.

## JSON output

`--json` prints exactly one JSON document on standard output:

- Lists are always arrays, empty as `[]`; fields are never `null`, and
  optional fields are left out. Names are `snake_case`.
- On failure nothing is printed on standard output; the reason goes to
  standard error with a non-zero exit code. `collection verify` is the
  exception: it prints its report, then exits 1 when the collection is not
  valid. Quote/receipt verification and `share-safe` likewise retain their
  structured report with a non-zero review/failure verdict.
- `ls` and the material commands keep a result under 16 KiB. A page shrinks
  to fit and gives `next_offset`; use `--out` for complete results.

Progress, warnings and errors go to standard error. Colour is used only on a
terminal, and `NO_COLOR` turns it off.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. |
| 1 | The command failed, or a collection or quote didn't verify. |
| 2 | Unknown command, or invalid flags for some commands. |
| 3 | `watch --once` found a session at or above the risk level. |

## State

Core keeps derived data in `~/.midden`, or in `$MIDDEN_HOME`:

| Path | What it holds |
|---|---|
| `core-index.db` | The index that `scan` refreshes, measurements, and the log of prune and archive operations. |
| `views/` | Pinned views. |
| `artifacts/` | Handoff notes from `brief --handoff`. |
| `pruned/` | Copies made by `prune --apply`. |
| `archive/` | Transcripts moved by `archive --apply`: the only copy of each. |

Commands read the session stores directly every time; the index only speeds
some of them up. Views and the index can be rebuilt, but the operation log
in `core-index.db` and everything in `archive/` cannot.

## Credentials in output

Core hides recognisable credentials in what it shows, in text and JSON: API
keys and tokens (GitHub, AWS, Slack, OpenAI, Anthropic, Google and others),
private keys, JSON Web Tokens, passwords in connection strings and
assignments, and bearer tokens. IDs, paths and numbers are shown as they
are. This is not a privacy review: check what you share.
