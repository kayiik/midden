"""Structured evidence pack writer for battle scenarios and run summaries."""
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sys

sys.dont_write_bytecode = True

KEY_PARAM_RE = re.compile(r"([?&]key=)[^&\s\"']+", re.IGNORECASE)


SENSITIVE_KEY_RE = re.compile(
    r"(?:secret|api[_-]?key|password|credential|authorization|cookie|launchkey|csrftoken|(?:access|refresh|auth|session|bearer|web)[_-]?token|^token$)",
    re.IGNORECASE,
)


def scrub_text(text: str) -> str:
    """Remove ephemeral launch keys from saved logs/snapshots."""
    return KEY_PARAM_RE.sub(r"\1[redacted]", str(text or ""))


def scrub_object(obj):
    if isinstance(obj, dict):
        out = {}
        for k, v in obj.items():
            if SENSITIVE_KEY_RE.search(str(k)):
                out[k] = "[redacted]"
            else:
                out[k] = scrub_object(v)
        return out
    if isinstance(obj, list):
        return [scrub_object(item) for item in obj]
    if isinstance(obj, str):
        return scrub_text(obj)
    return obj


class EvidencePack:
    """Per-scenario evidence writer inside battle/runs/<run_id>/<scenario_id>/."""

    def __init__(self, scenario_dir: Path, scenario_id: str):
        self.root = scenario_dir
        self.scenario_id = scenario_id
        self.screens_dir = scenario_dir / "screenshots"
        self.snapshots_dir = scenario_dir / "snapshots"
        self.logs_dir = scenario_dir / "logs"
        self.artifacts_dir = scenario_dir / "artifacts"
        for d in (self.root, self.screens_dir, self.snapshots_dir, self.logs_dir, self.artifacts_dir):
            d.mkdir(parents=True, exist_ok=True)
        self._screen_seq = 0
        self.screenshots: list[dict] = []
        self.steps: list[dict] = []
        self.console_messages: list[dict] = []
        self.page_errors: list[str] = []
        self.http_errors: list[dict] = []
        self.cleanup_errors: list[str] = []
        self.notes: list[str] = []

    def next_screenshot_path(self, slug: str, viewport: str) -> Path:
        self._screen_seq += 1
        safe = re.sub(r"[^a-z0-9_-]+", "_", slug.lower()).strip("_") or "screen"
        return self.screens_dir / f"{self._screen_seq:02d}_{viewport}_{safe}.png"

    def record_screenshot(self, path: Path, *, route: str, viewport: str, metrics: dict):
        self.screenshots.append(
            {
                "file": path.relative_to(self.root).as_posix(),
                "route": route,
                "viewport": viewport,
                "metrics": metrics,
            }
        )

    def write_snapshot(self, name: str, data) -> Path:
        safe = re.sub(r"[^a-zA-Z0-9._-]+", "_", name)
        path = self.snapshots_dir / safe
        if isinstance(data, (dict, list)):
            path.write_text(
                json.dumps(scrub_object(data), indent=2) + "\n", encoding="utf-8"
            )
        else:
            path.write_text(scrub_text(str(data)), encoding="utf-8")
        return path

    def record_step(self, step_id: str, verb: str, status: str, seconds: float, detail=None):
        entry = {
            "id": step_id,
            "verb": verb,
            "status": status,
            "seconds": round(seconds, 3),
        }
        if detail:
            entry["detail"] = scrub_object(detail)
        self.steps.append(entry)

    def flush_browser_logs(self):
        if self.console_messages:
            self.logs_dir.joinpath("browser_console.jsonl").write_text(
                "\n".join(json.dumps(scrub_object(m)) for m in self.console_messages) + "\n",
                encoding="utf-8",
            )
        if self.page_errors:
            self.logs_dir.joinpath("page_errors.log").write_text(
                "\n".join(scrub_text(e) for e in self.page_errors) + "\n",
                encoding="utf-8",
            )
        if self.http_errors:
            self.logs_dir.joinpath("http_errors.jsonl").write_text(
                "\n".join(json.dumps(scrub_object(e)) for e in self.http_errors) + "\n",
                encoding="utf-8",
            )

    def write_result(
        self,
        *,
        status: str,
        summary: str,
        duration_seconds: float,
        real_sessions: bool = False,
        store_integrity: dict | None = None,
        extra: dict | None = None,
    ) -> Path:
        self.flush_browser_logs()
        payload = {
            "schema": "midden.battle-scenario-result/v1",
            "scenario_id": self.scenario_id,
            "status": status,
            "summary": scrub_text(summary),
            "duration_seconds": round(duration_seconds, 3),
            "real_sessions": real_sessions,
            "finished_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "steps": self.steps,
            "screenshots": self.screenshots,
            "console_error_count": sum(
                1 for m in self.console_messages if m.get("type") == "error"
            ),
            "page_error_count": len(self.page_errors),
            "http_error_count": len(self.http_errors),
            "store_integrity": store_integrity or {},
            "cleanup_errors": [scrub_text(e) for e in self.cleanup_errors],
            "notes": [scrub_text(n) for n in self.notes],
        }
        if extra:
            payload["extra"] = scrub_object(extra)
        result_path = self.root / "result.json"
        result_path.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
        return result_path


def write_run_summary(
    run_dir: Path,
    *,
    run_id: str,
    source_info: dict,
    binaries: dict,
    results: list[dict],
    wall_seconds: float,
    judge_result: dict | None = None,
) -> Path:
    counts: dict[str, int] = {}
    for res in results:
        st = res.get("status", "UNKNOWN")
        counts[st] = counts.get(st, 0) + 1
    payload = {
        "schema": "midden.battle-run/v1",
        "run_id": run_id,
        "finished_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "wall_seconds": round(wall_seconds, 3),
        "source": source_info,
        "binaries": binaries,
        "counts": counts,
        "real_sessions_used": any(res.get("real_sessions") for res in results),
        "scenarios": results,
        "judge": judge_result or {"status": "NOT_RUN"},
    }
    path = run_dir / "run_summary.json"
    path.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
    return path
