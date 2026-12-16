"""Fresh-context headless Copilot CLI vision + transcript judge for battle runs."""
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys

from .config import BATTLE_DIR

sys.dont_write_bytecode = True

RUBRIC_PATH = BATTLE_DIR / "rubric.yaml"
JSON_FENCE_RE = re.compile(r"```json\s*(\{.*?\})\s*```", re.DOTALL)


def extract_judge_json(text: str) -> dict | None:
    """Extract the structured JSON block from judge output, tolerating prose around it."""
    if not text:
        return None
    matches = JSON_FENCE_RE.findall(text)
    for candidate in reversed(matches):
        try:
            parsed = json.loads(candidate)
            if isinstance(parsed, dict):
                return parsed
        except Exception:
            continue
    # Fallback: try raw JSON if the whole output is a JSON object.
    stripped = text.strip()
    if stripped.startswith("{") and stripped.endswith("}"):
        try:
            parsed = json.loads(stripped)
            if isinstance(parsed, dict):
                return parsed
        except Exception:
            pass
    return None


def build_judge_prompt(run_dir: Path, rubric_path: Path) -> str:
    return (
        "You are an independent, brutally honest Staff Product Designer & Principal Engineer acting as a fresh-context UX/product judge for a full Midden end-to-end battle-test run.\n"
        f"Evidence directory: {run_dir}\n"
        f"Scoring rubric: {rubric_path}\n\n"
        "Instructions:\n"
        f"1. Read `{rubric_path}` and `{run_dir / 'run_summary.json'}` using your read-only tools.\n"
        "2. Inspect every scenario's `result.json`, key snapshots/logs, and VISUALLY INSPECT every PNG screenshot under `*/screenshots/` using the `view` tool.\n"
        "3. Score every dimension defined in `rubric.yaml` from 1 to 5 with concrete citations (exact screenshot filenames, snapshot paths, or log lines).\n"
        "4. Hunt specifically for **little UX/copy/visual/workflow frictions** that prevent Midden from feeling like a $10/month daily-driver product.\n"
        "5. Explicitly distinguish suspected PRODUCT findings vs. HARNESS/fixture/config issues.\n"
        "6. Provide: (a) a candid '$10/Month Verdict', (b) ranked Feature & UX Recommendations, and (c) concrete 'Other High-Value Things to Create with Midden' grounded in Midden's multi-harness session data.\n"
        "7. Never fabricate observations or claim perfection without viewing the screenshots. Note that this automated judge assists—never replaces—human release sign-off.\n"
        "8. Output TWO parts in your response:\n"
        "   Part A: A sharp, scannable Markdown report covering: Verdict & Score Table, Little Frictions & Concrete Findings (with citations), $10/Month Gap & Top Feature Recommendations, Other Things Users Could Create with Midden, and a 5-Minute Human Eyeball Checklist.\n"
        "   Part B: At the very end, a single fenced ```json block with this exact shape:\n"
        '   {"verdict": "PASS|WARN|FAIL", "overall_score": 4.2, "worth_10_usd_today": false, "dimensions": [{"id": "...", "score": 4, "summary": "...", "citations": ["..."]}], '
        '"product_findings": [{"severity": "high|medium|low", "title": "...", "citation": "...", "detail": "..."}], '
        '"harness_findings": [{"severity": "high|medium|low", "title": "...", "citation": "...", "detail": "..."}], '
        '"feature_recommendations": [{"priority": "P0|P1|P2", "title": "...", "why": "..."}], '
        '"new_creation_ideas": [{"title": "...", "why": "..."}], '
        '"human_eyeball_checklist": ["..."]}\n'
    )


def render_fallback_report(run_summary: dict, judge_meta: dict, body: str) -> str:
    lines = [
        f"# Midden Battle-Test Report — `{run_summary.get('run_id', 'unknown')}`",
        "",
        f"- **Generated:** {datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')}",
        f"- **Source:** `{run_summary.get('source', {}).get('branch', '?')}` @ `{str(run_summary.get('source', {}).get('revision', '?'))[:10]}` (dirty={run_summary.get('source', {}).get('dirty')})",
        f"- **Deterministic counts:** `{json.dumps(run_summary.get('counts', {}))}`",
        f"- **Judge status:** `{judge_meta.get('status')}`",
        "",
        "> *Note: Automated vision/transcript triage report. Assists a 5-minute human eyeball review; does not replace `midden.human-review/v1`.*",
        "",
    ]
    if body:
        lines.append(body.strip())
    return "\n".join(lines) + "\n"


def run_judge(run_dir: Path, cfg: dict, *, run_summary: dict | None = None) -> dict:
    """Invoke fresh-context headless copilot CLI judge and write REPORT.md + report.json."""
    summary_path = run_dir / "run_summary.json"
    if run_summary is None:
        if not summary_path.is_file():
            return {"status": "ERROR", "reason": f"Missing {summary_path}"}
        run_summary = json.loads(summary_path.read_text(encoding="utf-8"))

    judge_cfg = cfg.get("judge", {}) or {}
    if not judge_cfg.get("enabled", True):
        return {"status": "SKIPPED_DISABLED", "reason": "Judge disabled in config"}

    # Privacy guard: never send real personal sessions to external vision model without opt-in.
    if run_summary.get("real_sessions_used") and not judge_cfg.get("allow_real_sessions", False):
        reason = (
            "Privacy guard blocked external vision judge because this run used real personal "
            "sessions (dogfood). Set judge.allow_real_sessions: true in battle/config.local.yaml "
            "only if you explicitly want those captures sent to the judge model."
        )
        meta = {"status": "SKIPPED_PRIVACY_GUARD", "reason": reason}
        (run_dir / "report.json").write_text(
            json.dumps({"run_id": run_summary.get("run_id"), "judge": meta}, indent=2) + "\n",
            encoding="utf-8",
        )
        (run_dir / "REPORT.md").write_text(
            render_fallback_report(run_summary, meta, f"## Privacy Guard\n\n{reason}"),
            encoding="utf-8",
        )
        return meta

    cli = judge_cfg.get("command", "copilot")
    resolved = shutil.which(cli)
    if not resolved:
        reason = f"Judge executable {cli!r} not found on PATH"
        meta = {"status": "SKIPPED_UNAVAILABLE", "reason": reason}
        (run_dir / "report.json").write_text(
            json.dumps({"run_id": run_summary.get("run_id"), "judge": meta}, indent=2) + "\n",
            encoding="utf-8",
        )
        (run_dir / "REPORT.md").write_text(
            render_fallback_report(run_summary, meta, f"## Judge Unavailable\n\n{reason}"),
            encoding="utf-8",
        )
        return meta

    prompt = build_judge_prompt(run_dir.resolve(), RUBRIC_PATH.resolve())
    cmd = [
        resolved,
        "-p",
        prompt,
        "--silent",
        "--no-ask-user",
        "--no-custom-instructions",
        "--disable-builtin-mcps",
        "--add-dir",
        str(run_dir.resolve()),
        "--add-dir",
        str(BATTLE_DIR.resolve()),
        "--available-tools",
        "view",
        "glob",
        "grep",
        "--allow-all-tools",
    ]
    if judge_cfg.get("model"):
        cmd.extend(["--model", str(judge_cfg["model"])])
    if judge_cfg.get("reasoning_effort"):
        cmd.extend(["--reasoning-effort", str(judge_cfg["reasoning_effort"])])

    timeout = int(judge_cfg.get("timeout_seconds", 300))
    try:
        proc = subprocess.run(
            cmd,
            cwd=str(run_dir),
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=timeout,
        )
    except subprocess.TimeoutExpired:
        meta = {"status": "TIMEOUT", "reason": f"Judge timed out after {timeout}s"}
        (run_dir / "report.json").write_text(
            json.dumps({"run_id": run_summary.get("run_id"), "judge": meta}, indent=2) + "\n",
            encoding="utf-8",
        )
        (run_dir / "REPORT.md").write_text(
            render_fallback_report(run_summary, meta, f"## Judge Timeout\n\n{meta['reason']}"),
            encoding="utf-8",
        )
        return meta

    raw_out = proc.stdout or ""
    (run_dir / "judge_raw.txt").write_text(
        raw_out + (f"\n--- STDERR ---\n{proc.stderr}" if proc.stderr else ""),
        encoding="utf-8",
    )

    if proc.returncode != 0:
        meta = {
            "status": "ERROR",
            "exit_code": proc.returncode,
            "reason": (proc.stderr or raw_out).strip()[-500:],
        }
        (run_dir / "report.json").write_text(
            json.dumps({"run_id": run_summary.get("run_id"), "judge": meta}, indent=2) + "\n",
            encoding="utf-8",
        )
        (run_dir / "REPORT.md").write_text(
            render_fallback_report(run_summary, meta, f"## Judge Error\n\n```\n{meta['reason']}\n```"),
            encoding="utf-8",
        )
        return meta

    parsed = extract_judge_json(raw_out)
    md_body = JSON_FENCE_RE.sub("", raw_out).strip()
    md_body = re.sub(r"\n+#+\s*Part B[^\n]*\s*$", "", md_body, flags=re.IGNORECASE).strip()
    meta = {
        "status": "COMPLETED",
        "verdict": (parsed or {}).get("verdict", "UNPARSED"),
        "overall_score": (parsed or {}).get("overall_score"),
        "product_finding_count": len((parsed or {}).get("product_findings") or []),
        "harness_finding_count": len((parsed or {}).get("harness_findings") or []),
    }
    report_json = {
        "schema": "midden.battle-report/v1",
        "run_id": run_summary.get("run_id"),
        "source": run_summary.get("source"),
        "counts": run_summary.get("counts"),
        "judge": meta,
        "review": parsed or {"raw_excerpt": raw_out[:4000]},
    }
    (run_dir / "report.json").write_text(
        json.dumps(report_json, indent=2) + "\n", encoding="utf-8"
    )
    (run_dir / "REPORT.md").write_text(
        render_fallback_report(run_summary, meta, md_body), encoding="utf-8"
    )
    return meta
