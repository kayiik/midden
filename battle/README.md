# Midden Standalone Battle-Test Runner

A self-contained, removable local CLI (`battle/run.py`) that runs **real-browser Playwright journeys** against the real compiled `midden`, `midden-ui`, `midden-proxy`, and `compa-kernel` binaries — followed automatically by a fresh-context headless `copilot` CLI vision/transcript judge.

## Companion Boundary
- Complements (never duplicates) `go test ./...`, `apps/midden-ui/webtest` (mock-host Playwright), `tests/bundles`, `tests/release`, `tests/bootstrap`, and `scripts/check-local.py`.
- 100% local execution; no CI pipeline required.
- Zero Go core edits required; removable by deleting `battle/` and its two `.gitignore` lines.
- Always run with `python -B` so no `__pycache__` bytecode enters the checkout.

## Quick Start

```bash
# List scenarios
python -B battle/run.py --list

# Run all enabled scenarios against fresh compiled binaries + automatic vision judge
python -B battle/run.py

# Run a single scenario with visible Chromium
python -B battle/run.py --only s1_first_run_and_discovery --headed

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
- Enable `targets.live_model` for `s4_live_assistant_and_skills` (using `api_key_file`, never inline keys)
- Opt into `targets.dogfood` (`allow_real_sessions: true`) for `s5_dogfood_or_bundle_host`

## Privacy Guard
- `s1`–`s3` run strictly against generated synthetic stores inside `battle/runs/<run_id>/<scenario>/stores/` and verify SHA-256 read-only integrity before and after each scenario.
- If a run touches real personal sessions (`dogfood`), the external vision judge is automatically blocked (`SKIPPED_PRIVACY_GUARD`) unless `judge.allow_real_sessions: true` is explicitly set in `battle/config.local.yaml`.
- Automated judge reports (`REPORT.md` + `report.json`) assist a 5-minute human eyeball review and never replace `midden.human-review/v1`.

## Runner Unit Tests

```bash
python -B -m unittest discover -s battle/tests -p "test_*.py" -v
```
