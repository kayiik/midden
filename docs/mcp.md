# Use Core from an MCP host

`midden mcp` serves deterministic Core tools over stdio. The host starts the
local process; Core does not call a model or listen on a network address.
Install Core first, then choose an absolute executable path when the host's
PATH differs from your terminal.

## Generate the native setup fragment

```text
midden mcp-config --host claude --out midden-claude.json
midden mcp-config --host copilot --out midden-copilot.json
midden mcp-config --host codex --out midden-codex.toml
midden mcp-config --host opencode --out midden-opencode.json
```

`--core PATH` selects the executable (default: the running Core). Source/state
flags match other material commands. The fragment binds the same selected
stores and state explicitly, including hosts that pass only PATH to child
processes; provider credentials are not copied. Inspect it before merging.
Without `--out`, print the fragment. `--json` returns structured metadata.
Existing output and source-store destinations are refused.

Use `--source-root tool=path` for a caller-provided custom JSONL source, together
with `--sources-only` when the fragment must exclude every source not explicitly
selected. Strict fragments include an explicit scope marker and leave excluded
built-in/custom source variables empty, so the host child cannot inherit a
personal source HOME fallback. Relative source paths are anchored as absolute
paths. Active custom profiles may bind only their declared safe `MIDDEN_*`
source variable; credentials, unsupported SQLite profiles and undeclared
variables are excluded. Custom profile `default_root` values are resolved into
the fragment as absolute bindings.

These are **fragments**, not a command to replace your existing settings.
Keep other servers, providers, permissions and personal edits.

| Host | Where to merge | Check |
|---|---|---|
| Claude Code | `mcpServers.midden` in project `.mcp.json`, or use `claude mcp add-json --scope user midden ENTRY_JSON` with the generated entry | `claude mcp get midden`; project configuration can require the host's normal workspace/server choice |
| GitHub Copilot CLI | `mcpServers.midden` in `~/.copilot/mcp-config.json`; project `.mcp.json`/`.github/mcp.json` follows the CLI's trust rules | `copilot mcp get midden --json` or `/mcp show midden` |
| Codex CLI | Merge `[mcp_servers.midden]` and its `.env` table into `~/.codex/config.toml` (`$CODEX_HOME/config.toml` when selected) | `codex mcp list --json`, then `/mcp` in a fresh session for active discovery |
| OpenCode | Merge `mcp.midden` into project `opencode.json` or user `~/.config/opencode/opencode.json`; retain `$schema` and other fields | `opencode mcp list`; **quit and restart OpenCode** after configuration changes |

Claude uses a scalar `command` plus `args` and `type:"stdio"`; Copilot uses
`type:"local"` plus `tools:["*"]`; OpenCode's `command` is an array with
`type:"local"`. Codex uses TOML. Do not interchange those shapes.

Setup/discovery checks in disposable profiles do not establish that a model
executed a skill or produced a good result. Host/model/skill journeys are
separate acceptance cases. The local `mcp-hosts` check requires every chosen
CLI; missing/skipped required hosts remain incomplete.

## Evidence workflow

Use the offered tools for a bounded list/find → exact read → focused context
→ collection → quote check workflow. `midden_find` reports scan limits,
ranked paging and a `record_selector` for its first matching stored record.
Open the exact source to pin a view, then pass that selector as `records` to
`midden_read` with the view ID. A stored-line match can be metadata or a tool
record; do not present it as a verified conversational quotation before
reading its visible source window.

Use `midden_search` with `view` and a literal `query` (3 to 300 bytes) to
search one pinned session beyond its sample. It returns a new view, so
later appends stay out of scope. Use `midden_read` on that view and its
record IDs for surrounding context. With `exact: true` and one retained
record, the same tool checks the source and returns the original window
instead of selecting a different amount of text.

Read beyond opening samples to later corrections, outcomes and contrary
evidence. Keep view/record IDs exactly as returned. Collection verification
checks integrity; quote checks match words; neither proves factual truth.
When evidence spans sessions, give `midden_collect` the original `view` and
up to 24 `additional_views` with the selected record IDs. This uses Core's
repeatable `--view` option and produces one portable pack for the output.

For a verified collection inside the host workspace, `midden_skill_bundle`
(`name`), `midden_flow_bundle` (`intent` JSON file), `midden_corpus_export`
(`privacy`, `seed`) and `midden_context_pack` (`privacy`, `budget`) also take
`collection` and `out`. These are local writes, not installations, uploads
or permission to train. Use workspace-relative paths without symlinks and
a new destination outside the collection and session stores. Context tools
return counts and a repeat key; the selected texts stay in the saved file.
If the host uses a separate installed skill directory, start the server
with `midden mcp --skills DIR`. The App passes its configured directory
automatically. A tool call cannot select a different skill root.

Dedicated collection tools expose existing Core operations without expanding
the quote-check tool:

- `midden_collection_read` pages collection records with `offset`/`limit`,
  optionally narrows exact IDs with `records`, and preserves record IDs plus
  `clipped`/`redacted` state.
- `midden_collection_search` searches literal text, optionally narrows exact
  IDs, and pages matches with `offset`/`limit`.
- `midden_collection_verify` returns the collection integrity verdict and
  problem list; invalid collections return `isError:true` with the structured
  report.

Keep collection and record identifiers opaque. Collection read/search are
bounded by the same 256-record page limit and 16 KiB JSON result bound as Core.

Additional tools read the active style, recorded usage/activity, run the
sharing review, create/recheck artifact receipts, export replay and prepare
the local narrated-video request. Replay only displays recorded commands;
video planning does not generate speech or render a movie.

Arguments are schema-checked and mapped to fixed argv without a shell. Output
is bounded, cancellation reaches running calls, and writes retain Core's
source-store/overwrite protections. A sharing/verification verdict can return
structured JSON with `isError:true`; inspect it rather than treating the
result as missing data.

## App integration

The App configures the same Core executable as its `midden-core` stdio server
through the kernel. It preserves other configured servers and an explicit
global MCP opt-out. Tool discovery is asynchronous: a ready gateway does not
by itself mean every server has finished connecting. Available CLI workflows
remain the fallback when a person has opted out.

## Source references

- [Claude Code MCP](https://code.claude.com/docs/en/mcp)
- [Copilot CLI MCP](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers)
- [Codex MCP](https://developers.openai.com/codex/extend/mcp)
- [OpenCode MCP](https://opencode.ai/docs/mcp-servers/)
