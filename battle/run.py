"""Local CLI entrypoint for the standalone Midden Battle-Test Runner."""
import argparse
from datetime import datetime, timezone
from pathlib import Path
import sys
import time

sys.dont_write_bytecode = True

BATTLE_DIR = Path(__file__).resolve().parent
if str(BATTLE_DIR) not in sys.path:
    sys.path.insert(0, str(BATTLE_DIR))

from runner import EXTERNAL_FAIL, HARNESS_FAIL, PASS, PRODUCT_FAIL, SKIPPED_BLOCKED  # noqa: E402
from runner.config import ensure_binaries, git_source_info, load_config  # noqa: E402
from runner.evidence import write_run_summary  # noqa: E402
from runner.judge import run_judge  # noqa: E402
from runner.scheduler import load_scenarios, run_scenarios  # noqa: E402


def main(argv=None):
    parser = argparse.ArgumentParser(
        description="Run end-to-end real-binary Playwright battle scenarios against Midden with automatic post-run vision judge."
    )
    parser.add_argument("--config", type=Path, help="Optional YAML config override (default: battle/config.local.yaml if present)")
    parser.add_argument("--only", nargs="+", help="Run only the named scenario ID(s)")
    parser.add_argument("--jobs", type=int, default=1, help="Parallel worker count for disjoint resource_keys (1..4)")
    parser.add_argument("--headed", action="store_true", help="Run browser visibly instead of headless")
    parser.add_argument("--engine", choices=("chromium", "firefox", "webkit"), help="Override Playwright browser engine")
    parser.add_argument("--no-judge", action="store_true", help="Skip the automatic post-run vision judge")
    parser.add_argument("--judge-only", type=Path, help="Re-run the vision judge against an existing battle/runs/<id> directory")
    parser.add_argument("--list", action="store_true", help="List available scenarios and exit")
    args = parser.parse_args(argv)

    cfg = load_config(args.config)
    if args.headed:
        cfg.setdefault("browser", {})["headed"] = True
    if args.engine:
        cfg.setdefault("browser", {})["engine"] = args.engine
    if args.no_judge:
        cfg.setdefault("judge", {})["enabled"] = False

    scenarios_dir = BATTLE_DIR / "scenarios"
    if args.list:
        for spec in load_scenarios(scenarios_dir):
            slot = spec.get("requires_slot") or "synthetic"
            print(f"{spec['id']:38} slot={slot:12} {spec.get('title', '')}")
        return 0

    if args.judge_only:
        target = args.judge_only.resolve()
        print(f"Running fresh-context judge on {target} ...", flush=True)
        result = run_judge(target, cfg)
        print(f"Judge finished: {result}", flush=True)
        print(f"Report: {target / 'REPORT.md'}", flush=True)
        return 0 if result.get("status") in ("COMPLETED", "SKIPPED_PRIVACY_GUARD") else 1

    scenarios = load_scenarios(scenarios_dir, args.only)
    run_id = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    run_dir = BATTLE_DIR / "runs" / run_id
    run_dir.mkdir(parents=True, exist_ok=True)

    started = time.monotonic()
    source_info = git_source_info()
    print(f"Midden Battle Run {run_id} ({source_info['branch']} @ {source_info['revision'][:10]})", flush=True)
    binaries = ensure_binaries(cfg, run_dir)
    print(
        f"Binaries ready: midden={binaries.versions.get('midden')}, "
        f"ui={binaries.versions.get('midden_ui')}, kernel={binaries.versions.get('compa_kernel')}",
        flush=True,
    )

    results = run_scenarios(scenarios, cfg=cfg, binaries=binaries, run_dir=run_dir, jobs=args.jobs)
    wall = time.monotonic() - started
    write_run_summary(
        run_dir,
        run_id=run_id,
        source_info=source_info,
        binaries=binaries.to_dict(),
        results=results,
        wall_seconds=wall,
    )

    judge_meta = {"status": "SKIPPED_CLI_FLAG"}
    if cfg.get("judge", {}).get("enabled", True):
        print("Running automatic post-run fresh-context vision judge...", flush=True)
        judge_meta = run_judge(run_dir, cfg)
        write_run_summary(
            run_dir,
            run_id=run_id,
            source_info=source_info,
            binaries=binaries.to_dict(),
            results=results,
            wall_seconds=time.monotonic() - started,
            judge_result=judge_meta,
        )

    print("\n=== Battle Run Summary ===", flush=True)
    for r in results:
        print(f"  {r['status']:15} {r['scenario_id']:36} ({r['duration_seconds']:.1f}s)")
    print(f"  Judge:          {judge_meta.get('status')} (verdict={judge_meta.get('verdict', '-')}, score={judge_meta.get('overall_score', '-')})")
    print(f"  Evidence dir:   {run_dir}")
    if (run_dir / "REPORT.md").is_file():
        print(f"  Report:         {run_dir / 'REPORT.md'}")

    bad = [r for r in results if r["status"] in (PRODUCT_FAIL, HARNESS_FAIL, EXTERNAL_FAIL)]
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
