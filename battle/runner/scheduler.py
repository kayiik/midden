"""Skip-on-failure scenario scheduler with resource_key locking and 5-way fault classification."""
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path
import sys
import threading
import time
import yaml

from . import (
    BlockedScenario,
    EXTERNAL_FAIL,
    ExternalFailure,
    HARNESS_FAIL,
    HarnessFailure,
    PASS,
    PRODUCT_FAIL,
    ProductFailure,
    SKIPPED_BLOCKED,
)
from .browser import BattleDriver
from .config import BinarySet
from .evidence import EvidencePack
from .lifecycle import ScenarioRuntime

sys.dont_write_bytecode = True


def load_scenarios(scenarios_dir: Path, only: list[str] | None = None) -> list[dict]:
    """Load declarative YAML scenario specs sorted by filename."""
    files = sorted(scenarios_dir.glob("*.yaml"))
    loaded = []
    for file in files:
        spec = yaml.safe_load(file.read_text(encoding="utf-8"))
        if not isinstance(spec, dict) or not spec.get("id"):
            raise HarnessFailure(f"Invalid scenario YAML (missing 'id'): {file}")
        spec["_file"] = file.name
        loaded.append(spec)
    if only:
        wanted = set(only)
        found = {s["id"] for s in loaded}
        missing = sorted(wanted - found)
        if missing:
            raise HarnessFailure(f"Unknown scenario id(s): {', '.join(missing)}")
        loaded = [s for s in loaded if s["id"] in wanted]
    return loaded


def check_slot_available(cfg: dict, slot: str | None) -> tuple[bool, str]:
    """Check whether an optional target slot is enabled in config.local.yaml."""
    if not slot or slot == "synthetic":
        return True, ""
    targets = cfg.get("targets", {}) or {}
    slot_cfg = targets.get(slot)
    if not isinstance(slot_cfg, dict) or not slot_cfg.get("enabled"):
        return False, f"Optional target slot '{slot}' is not enabled in battle/config.local.yaml"
    if slot == "dogfood" and not slot_cfg.get("allow_real_sessions"):
        return False, "Target slot 'dogfood' requires explicit allow_real_sessions: true"
    return True, ""


def _order_by_dependencies(scenarios: list[dict]) -> list[dict]:
    by_id = {s["id"]: s for s in scenarios}
    ordered = []
    visiting = set()
    visited = set()

    def visit(sid):
        if sid in visited:
            return
        if sid in visiting:
            raise HarnessFailure(f"Cyclic scenario dependency involving {sid!r}")
        visiting.add(sid)
        for dep in by_id[sid].get("depends_on") or []:
            if dep in by_id:
                visit(dep)
        visiting.remove(sid)
        visited.add(sid)
        ordered.append(by_id[sid])

    for s in scenarios:
        visit(s["id"])
    return ordered


def execute_one_scenario(spec: dict, *, cfg: dict, binaries: BinarySet, run_dir: Path) -> dict:
    sid = spec["id"]
    scenario_dir = run_dir / sid
    evidence = EvidencePack(scenario_dir, sid)
    started = time.monotonic()

    slot = spec.get("requires_slot")
    ok, reason = check_slot_available(cfg, slot)
    if not ok:
        evidence.notes.append(reason)
        evidence.write_result(status=SKIPPED_BLOCKED, summary=reason, duration_seconds=0.0)
        return {
            "scenario_id": sid,
            "title": spec.get("title", sid),
            "status": SKIPPED_BLOCKED,
            "summary": reason,
            "duration_seconds": 0.0,
            "screenshots": 0,
            "real_sessions": False,
        }

    store_mode = spec.get("store_mode", "synthetic")
    runtime = ScenarioRuntime(
        scenario_id=sid,
        scenario_dir=scenario_dir,
        binaries=binaries,
        evidence=evidence,
        store_mode=store_mode,
        dogfood_cfg=(cfg.get("targets", {}) or {}).get("dogfood"),
        include_security_profiles=bool(spec.get("include_security_profiles", False)),
        scale_sessions=int(spec.get("scale_sessions", 0)),
        include_missing_workspace=bool(spec.get("include_missing_workspace", False)),
        require_write_approval=bool(spec.get("require_write_approval", False)),
        discovery_pile=bool(spec.get("discovery_pile", False)),
        start_app=bool(spec.get("start_app", True)),
    )
    driver = BattleDriver(cfg=cfg, runtime=runtime, evidence=evidence)
    status = PASS
    summary = ("Live execution checks passed; human usefulness has not been judged."
               if spec.get("discovery_pile") else "All deterministic checks passed.")
    integrity = {}

    try:
        runtime.setup()
        for idx, step in enumerate(spec.get("steps") or [], start=1):
            driver.run_step(idx, step)
        integrity = runtime.verify_stores_untouched()
        if integrity.get("checked") and not integrity.get("untouched"):
            raise ProductFailure(f"Source session stores were modified: {integrity}", detail=integrity)
    except ProductFailure as err:
        status = PRODUCT_FAIL
        summary = str(err)
    except ExternalFailure as err:
        status = EXTERNAL_FAIL
        summary = str(err)
    except BlockedScenario as err:
        status = SKIPPED_BLOCKED
        summary = str(err)
    except HarnessFailure as err:
        status = HARNESS_FAIL
        summary = str(err)
    except Exception as err:
        status = HARNESS_FAIL
        summary = f"Unhandled scenario exception: {err}"
    finally:
        if status != PASS and runtime.discovery_pile and runtime.before_hashes:
            integrity = runtime.verify_stores_untouched()
            if not integrity["untouched"]:
                status, summary = PRODUCT_FAIL, "Live execution modified the synthetic source history"
        if status in (PRODUCT_FAIL, HARNESS_FAIL, EXTERNAL_FAIL) and driver.page is not None and not runtime.discovery_pile:
            try:
                fail_path = evidence.next_screenshot_path("failure_state", "desktop")
                driver.page.screenshot(path=str(fail_path), full_page=True, animations="disabled", caret="hide")
                evidence.record_screenshot(
                    fail_path,
                    route=driver.page.evaluate("() => location.hash || '#/'"),
                    viewport="desktop",
                    metrics={"failure_capture": True},
                )
            except Exception:
                pass
        driver.close()
        runtime.teardown()

    if status == PASS and evidence.cleanup_errors:
        status, summary = HARNESS_FAIL, "Scenario checks passed but cleanup did not finish; see cleanup_errors."
    duration = round(time.monotonic() - started, 3)
    evidence.write_result(
        status=status,
        summary=summary,
        duration_seconds=duration,
        real_sessions=runtime.real_sessions,
        store_integrity=integrity,
    )
    return {
        "scenario_id": sid,
        "title": spec.get("title", sid),
        "status": status,
        "summary": summary,
        "duration_seconds": duration,
        "screenshots": len(evidence.screenshots),
        "real_sessions": runtime.real_sessions,
        "cleanup_errors": len(evidence.cleanup_errors),
    }


def run_scenarios(
    scenarios: list[dict],
    *,
    cfg: dict,
    binaries: BinarySet,
    run_dir: Path,
    jobs: int = 1,
    executor=execute_one_scenario,
) -> list[dict]:
    """Run scenarios with skip-on-failure dependency propagation and resource_key locking."""
    ordered = _order_by_dependencies(scenarios)
    jobs = max(1, min(int(jobs), 4))
    completed: dict[str, dict] = {}
    poisoned_resources: dict[str, str] = {}
    resource_locks: dict[str, threading.Lock] = {}
    lock_guard = threading.Lock()

    def get_resource_lock(key: str | None):
        if not key:
            return None
        with lock_guard:
            return resource_locks.setdefault(key, threading.Lock())

    def record_blocked(spec: dict, reason: str) -> dict:
        sid = spec["id"]
        evidence = EvidencePack(run_dir / sid, sid)
        evidence.notes.append(reason)
        evidence.write_result(status=SKIPPED_BLOCKED, summary=reason, duration_seconds=0.0)
        return {
            "scenario_id": sid,
            "title": spec.get("title", sid),
            "status": SKIPPED_BLOCKED,
            "summary": reason,
            "duration_seconds": 0.0,
            "screenshots": 0,
            "real_sessions": False,
        }

    def run_wrapped(spec: dict) -> dict:
        rkey = spec.get("resource_key")
        rlock = get_resource_lock(rkey)
        if rlock:
            rlock.acquire()
        try:
            with lock_guard:
                if rkey and rkey in poisoned_resources:
                    return record_blocked(
                        spec, f"Blocked by poisoned resource_key '{rkey}' (from {poisoned_resources[rkey]})"
                    )
            res = executor(spec, cfg=cfg, binaries=binaries, run_dir=run_dir)
            if rkey and res["status"] in (PRODUCT_FAIL, HARNESS_FAIL, EXTERNAL_FAIL):
                with lock_guard:
                    poisoned_resources.setdefault(rkey, spec["id"])
            return res
        finally:
            if rlock:
                rlock.release()

    pending = list(ordered)
    while pending:
        ready = []
        still_waiting = []
        wave_keys = set()
        for spec in pending:
            deps = [d for d in (spec.get("depends_on") or []) if d in {s["id"] for s in ordered}]
            if all(d in completed for d in deps):
                failed_dep = next((d for d in deps if completed[d]["status"] != PASS), None)
                if failed_dep:
                    res = record_blocked(
                        spec, f"Blocked by failed/skipped dependency '{failed_dep}' ({completed[failed_dep]['status']})"
                    )
                    completed[spec["id"]] = res
                    print(f"[{res['status']:15}] {spec['id']} — {res['summary']}", flush=True)
                else:
                    rkey = spec.get("resource_key")
                    if rkey and rkey in poisoned_resources:
                        res = record_blocked(
                            spec, f"Blocked by poisoned resource_key '{rkey}' (from {poisoned_resources[rkey]})"
                        )
                        completed[spec["id"]] = res
                        print(f"[{res['status']:15}] {spec['id']} — {res['summary']}", flush=True)
                    elif rkey and rkey in wave_keys:
                        still_waiting.append(spec)
                    else:
                        if rkey:
                            wave_keys.add(rkey)
                        ready.append(spec)
            else:
                still_waiting.append(spec)

        if not ready:
            if still_waiting:
                for spec in still_waiting:
                    completed[spec["id"]] = record_blocked(spec, "Unresolved scenario dependency")
            break

        if jobs == 1 or len(ready) == 1:
            for spec in ready:
                print(f"[RUNNING        ] {spec['id']} ({spec.get('title', '')})", flush=True)
                res = run_wrapped(spec)
                completed[spec["id"]] = res
                print(
                    f"[{res['status']:15}] {spec['id']} ({res['duration_seconds']:.1f}s, {res['screenshots']} screens) — {res['summary']}",
                    flush=True,
                )
        else:
            with ThreadPoolExecutor(max_workers=min(jobs, len(ready))) as pool:
                fmap = {}
                for spec in ready:
                    print(f"[RUNNING        ] {spec['id']} ({spec.get('title', '')})", flush=True)
                    fmap[pool.submit(run_wrapped, spec)] = spec
                for fut in as_completed(fmap):
                    spec = fmap[fut]
                    res = fut.result()
                    completed[spec["id"]] = res
                    print(
                        f"[{res['status']:15}] {spec['id']} ({res['duration_seconds']:.1f}s, {res['screenshots']} screens) — {res['summary']}",
                        flush=True,
                    )
        pending = still_waiting

    return [completed[s["id"]] for s in ordered]
