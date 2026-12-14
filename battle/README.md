# Midden Standalone Battle-Test Runner

A self-contained, removable local CLI (`battle/run.py`) that runs **real-browser Playwright journeys** against the real compiled `midden`, `midden-ui`, `midden-proxy`, and `compa-kernel` binaries — followed automatically by a fresh-context headless `copilot` CLI vision/transcript judge.

## Companion Boundary
- Complements (never duplicates) `go test ./...`, `apps/midden-ui/webtest` (mock-host Playwright), `tests/bundles`, `tests/release`, `tests/bootstrap`, and `scripts/check-local.py`.
- 100% local execution; no CI pipeline required.
- Zero Go core edits required; removable by deleting `battle/` and its two `.gitignore` lines.
- Always run with `python -B` so no `__pycache__` bytecode enters the checkout.

## Scenarios (`python -B battle/run.py --list`)
- **`s1_cli_and_five_harness_discovery`** — Full CLI (`ls`, `find`, `scan --assay`, `usage`, `harnesses`, `mcp-config`), cold-start Create, all 5 harnesses (Claude, Copilot SQLite, OpenCode SQLite, Codex + automated noise toggle, custom Gemini), cross-harness search & Models discovery.
- **`s2_evidence_sources_and_all_bundles`** — Deep Evidence (`± context`, search, embedded PNG assets, collect with assets), Sources (`Read`, `Search`, `Export`, `Merge`, `More outcomes` persistence) & all 5 offline Studio bundles (`replay`, `context-pack`, `skill-bundle`, `flow-bundle`, `corpus`).
- **`s3_files_media_revisions_and_quotes`** — Files instant filter, Markdown + `Show source` + `Expand preview`, sandboxed HTML deck preview, PNG + WAV players, Revisions snapshot/receipt/`share-safe`/side-by-side diff, and Quote Checker positive/negative verification.
- **`s4_usage_project_capabilities_jobs`** — Multi-week Usage (`$0` vs unknown cost vs Copilot AIU), Project (`midden.deliverables/v1` + empty filter link), Capabilities, and Scheduled jobs full CRUD with live `compa-kernel`.
- **`s5_models_assistant_mcp_and_turns`** — Real `compa-kernel` + real `midden-core` MCP + loopback OpenAI tool-calling LLM: connect provider, non-clipped `"connected"` badge, `Test tool calling`, Create → Assistant `Preview what's sent`, live MCP tool call, interactive Question & Permission cards, Markdown reply, reload persistence, `Stop`, and `Delete conversation`.
- **`s6_scale_security_mcp_and_proxy`** — 70+ session pagination stress, missing-workspace `doctor`, real `midden mcp` stdio client, `midden-proxy` context-pack injection & sanitized telemetry, protected store refusal, non-overwrite, credential redaction, and SHA-256 read-only verification across all 5 stores.
- **`s7_live_real_model_and_skills`** *(opt-in via `targets.live_model`)* — Two real model turns on deliberately authored synthetic Claude/Codex sessions. No starting collection or file request. This tests live access to shared skills and evidence, not open-ended usefulness on genuine accumulated work. The isolated host offers only discovery tools, retains answers and resolvable evidence separately, and never auto-approves permission prompts.
- **`s8_dogfood_real_stores`** *(opt-in via `targets.dogfood`)* — Read-only personal stores (privacy-guarded).

## Quick Start

```bash
# List scenarios
python -B battle/run.py --list

# Run all enabled scenarios against fresh compiled binaries + automatic vision judge
python -B battle/run.py

# Run a single scenario with visible Chromium
python -B battle/run.py --only s5_models_assistant_mcp_and_turns --headed

# Run independent scenarios in parallel (disjoint resource_keys)
python -B battle/run.py --jobs 2

# Capture evidence without running the post-run vision judge
python -B battle/run.py --no-judge

# Re-run the fresh-context vision judge on an existing run directory
python -B battle/run.py --judge-only battle/runs/<run_id>
```

## Local Configuration (Optional)
Copy `battle/config.example.yaml` to `battle/config.local.yaml` (gitignored) to:
- Point at prebuilt binaries or an existing `compa-kernel`
- Enable `targets.live_model` for `s7_live_real_model_and_skills` (using `api_key_file`, never inline keys). `provider_kind: free` explicitly tries public keyless providers; otherwise configure the chosen provider. Set `model` to require an exact selection and `follow_up` to supply a natural follow-up. A model that declines tools is a provider failure, not a discovery result.
- Opt into `targets.dogfood` (`allow_real_sessions: true`) for `s8_dogfood_real_stores`. Never combine these stores with the live-model investigation.

## Privacy Guard
- `s1`–`s3` run strictly against generated synthetic stores inside `battle/runs/<run_id>/<scenario>/stores/` and verify SHA-256 read-only integrity before and after each scenario.
- If a run touches real personal sessions (`dogfood`), the external vision judge is automatically blocked (`SKIPPED_PRIVACY_GUARD`) unless `judge.allow_real_sessions: true` is explicitly set in `battle/config.local.yaml`.
- Automated judge reports (`REPORT.md` + `report.json`) assist a 5-minute human eyeball review and never replace `midden.human-review/v1`.
- The live discovery lane retains synthetic answers, source references and classified failures, not its temporary provider configuration or raw kernel transcript.
- A scenario that cannot finish cleanup is not a pass. Check `cleanup_errors` in the local result.

## Runner Unit Tests

```bash
python -B -m unittest discover -s battle/tests -p "test_*.py" -v
```
