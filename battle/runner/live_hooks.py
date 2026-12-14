"""Opt-in live journeys; a completed model connection is not a completed investigation."""
import json
from pathlib import Path
import re
import subprocess
import sys
import time

from playwright.sync_api import expect

from . import BlockedScenario, ExternalFailure, ProductFailure
from .browser import BattleDriver

sys.dont_write_bytecode = True


def _failure_reason(error):
    """Keep useful provider diagnostics, not raw responses, keys or prompts."""
    text = str(error or "").lower()
    if "requires them" in text or "does not support tools" in text:
        return "the selected model does not support tool calls"
    if "quota_exceeded" in text or "insufficient_quota" in text or "http 429" in text:
        return "provider quota or rate limit (429)"
    match = re.search(r"returned http (401|403|5\d\d)\b", text)
    if match:
        return f"provider returned HTTP {match[1]}"
    return ""


def _discovery_turn(driver, prompt, number, timeout):
    page = driver.page
    files = driver.runtime.data_dir / "workspace" / "files"
    if any(p.is_file() for p in files.rglob("*")):
        raise ProductFailure("Discovery started with unexpected material in the delivery folder")
    page.get_by_label("Message", exact=True).fill(prompt)
    with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/turn")) as started:
        page.locator("#send").click()
    response = started.value
    ids = re.search(r"/api/sessions/([a-zA-Z0-9_-]+)/turn$", response.url)
    turn = response.json().get("turnId") if response.ok else None
    if not ids or not turn:
        raise ProductFailure("No scoped acknowledgement for the discovery turn")
    session = ids.group(1)
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if page.locator(".pending-permissions button:not(:disabled)").count():
            raise BlockedScenario("Live turn requested a permission; it was not approved")
        waiting = page.locator(".question-card[data-state=waiting]").first
        if waiting.is_visible():
            driver.evidence.write_snapshot(f"discovery_turn_{number}.json", {"turn": turn, "status": "needs_clarification"})
            raise BlockedScenario("The assistant asked for clarification; no answer was supplied on the person's behalf")
        history = page.request.get(f"{driver.runtime.base_url}/api/sessions/{session}").json()
        outcome = next((o for o in history.get("outcomes", []) if o["turnId"] == turn), {})
        status = outcome.get("status")
        if status and status != "running":
            if status != "completed":
                reason = _failure_reason(outcome.get("error"))
                driver.evidence.write_snapshot(f"discovery_turn_{number}.json",
                                               {"turn": turn, "status": status, "reason": reason or "not attributed"})
                if reason:
                    raise ExternalFailure(f"Live turn {number}: {reason}")
                raise ProductFailure(f"Live turn {number} ended {status}; no provider cause established")
            messages = history.get("messages", [])
            index = outcome["messageIndex"] + 1
            if index >= len(messages) or messages[index]["role"] != "assistant" or not messages[index]["content"].strip():
                raise ProductFailure("The completed turn has no saved assistant answer")
            reply = messages[index]["content"]
            refs = [r["record"] for r in outcome.get("references", []) if r.get("kind") == "record" and r.get("record")]
            trace = {"turn": turn, "session": session, "prompt": prompt, "answer": reply, "visible_record_refs": refs}
            driver.evidence.write_snapshot(f"discovery_turn_{number}.json", trace)
            if any(p.is_file() for p in files.rglob("*")):
                raise ProductFailure("The discovery-only turn wrote an unrequested deliverable")
            return trace
        page.wait_for_timeout(500)
    stop = page.locator("#stop")
    if stop.is_visible() and stop.is_enabled():
        stop.click()
    raise BlockedScenario(f"Live turn exceeded the {timeout}s budget; no cause or completed result established")


def _grounding_proof(driver, turns):
    runtime = driver.runtime
    session = turns[0]["session"]
    def core(*args):
        run = subprocess.run([str(runtime.binaries.midden), *args, "--json"], cwd=runtime.root,
                             env=runtime.env, capture_output=True, timeout=30, check=True)
        return json.loads(run.stdout)
    inventory = core("ls", "--days", "0", "--all", "--limit", "100")
    known = {}
    for item in inventory["sessions"]:
        for r in core("read", "--tool", item["tool"], "--session", item["id"])["records"]:
            known[r["id"]] = str(r.get("text", ""))[:1000]
    cited = sorted(r for r in known if any(r in turn["answer"] for turn in turns))
    visible = sorted(set(known).intersection(r for turn in turns for r in turn["visible_record_refs"]))
    # Inspect only the isolated kernel's own matching chat and retain tool names, not payloads.
    calls = {}
    logs = runtime.data_dir / "workspace" / "sessions"
    for meta in logs.glob("*.meta.json"):
        info = json.loads(meta.read_text(encoding="utf-8"))
        scope = info.get("scope", {})
        if scope.get("channel") != "web" or scope.get("values", {}).get("chat") != "direct:web:" + session:
            continue
        transcript = meta.with_name(meta.name.removesuffix(".meta.json") + ".jsonl")
        if transcript.stat().st_size > 8 << 20:
            raise ProductFailure("Live transcript exceeded the inspection bound")
        for line in transcript.read_text(encoding="utf-8").splitlines():
            msg = json.loads(line)
            for call in msg.get("tool_calls") or []:
                fn = call["function"]
                calls[call["id"]] = [fn["name"], fn.get("arguments", ""), False]
            if msg.get("role") == "tool" and msg.get("tool_call_id") in calls:
                call = calls[msg["tool_call_id"]]
                content = msg.get("content", "")
                if call[0] == "read_file":
                    call[2] = "SKILL.md" in call[1] and "name: midden-" in content
                elif call[0].endswith("_midden_read"):
                    try:
                        call[2] = any(r["id"] in known for r in json.loads(content)["records"])
                    except (ValueError, KeyError, TypeError):
                        pass
    proof = {"cited_records": cited, "openable_records": visible, "tools": [c[0] for c in calls.values()],
             "read_skill": any(c[0] == "read_file" and c[2] for c in calls.values()),
             "read_evidence": any(c[0].endswith("_midden_read") and c[2] for c in calls.values()),
             "human_quality": "not_reviewed"}
    # Synthetic evaluator material only: a reviewer can check the answer,
    # including contrary records, without trusting the model's paraphrase.
    driver.evidence.write_snapshot("discovery_sources.json", known)
    driver.evidence.write_snapshot("discovery_proof.json", proof)
    if not ((cited or visible) and proof["read_skill"] and proof["read_evidence"]):
        raise ProductFailure("Live replies did not demonstrate skill use, evidence reads and an inspectable source reference")
    return proof


def connect_and_exercise_live_model(driver: BattleDriver, step: dict, state: dict):
    """Investigate the synthetic control and follow the lead in the same conversation."""
    lm = (driver.cfg.get("targets", {}) or {}).get("live_model") or {}
    if not lm.get("enabled") or driver.runtime.real_sessions or not driver.runtime.discovery_pile:
        raise BlockedScenario("Live discovery requires an explicitly enabled model and synthetic session pile")

    provider_kind = str(lm.get("provider_kind") or "custom_openai").strip()
    endpoint = str(lm.get("endpoint") or "").strip()
    api_key = ""
    key_file = str(lm.get("api_key_file") or "").strip()
    if key_file:
        p = Path(key_file).expanduser()
        if not p.is_file():
            raise BlockedScenario(f"api_key_file not found: {p}")
        api_key = p.read_text(encoding="utf-8").strip()

    driver.verb_open_route({"route": "#/models", "expect_heading": "Models"})
    driver.page.locator(".prov-card").first.wait_for(state="visible")
    if provider_kind == "free":
        free = driver.page.get_by_role("button", name="Try free models", exact=True)
        free.click()
        expect(free).to_be_enabled(timeout=165000)
    else:
        card = driver.page.locator(f'.prov-card[data-provider="{provider_kind}"]')
        if card.count() == 0:
            raise ExternalFailure(f"Provider {provider_kind!r} not present in Compa roster")
        card.get_by_role("button", name="Connect", exact=True).click()
        dlg = driver.page.locator("dialog.app-dialog")
        dlg.wait_for(state="visible")
        if endpoint:
            dlg.locator("input").first.fill(endpoint)
        if api_key:
            dlg.locator('input[type="password"]').fill(api_key)
        dlg.get_by_role("button", name="Connect", exact=True).click()
        try:
            dlg.wait_for(state="detached", timeout=65000)
        except Exception as exc:
            raise ExternalFailure("The configured live service did not connect") from exc
    if api_key and api_key in driver.page.content():
        raise ProductFailure("Live API key leaked into Models DOM")
    if lm.get("model"):
        select = driver.page.get_by_label("Default model", exact=True)
        if lm["model"] not in select.locator("option").evaluate_all("opts => opts.map(o => o.value)"):
            raise ExternalFailure("The configured model was not offered by the live service")
        if select.input_value() != lm["model"]:
            select.select_option(lm["model"])
            driver.page.get_by_role("button", name="Use as default", exact=True).first.click()
            if provider_kind == "free":
                expect(driver.page.get_by_text(f"Selected: {lm['model']}.", exact=True)).to_be_visible()
                check = driver.page.get_by_role("button", name="Check model for chat", exact=True)
                if check.is_visible():
                    check.click()
                    expect(free).to_be_enabled(timeout=65000)
    if provider_kind == "free" and not driver.page.get_by_role("link", name="Return to chat", exact=True).is_visible():
        raise ExternalFailure("No selected free model passed the tool check")
    try:
        ready = driver.page.locator("#modelChip.ok")
        if lm.get("model"):
            expect(ready).to_have_text(lm["model"], timeout=15000)
        else:
            ready.wait_for(timeout=15000)
    except Exception as exc:
        raise ExternalFailure("No live model was selected after connection") from exc
    model = driver.page.locator("#modelChip").inner_text()
    driver.evidence.write_snapshot("discovery_host.json", {"model": model, "kernel": driver.runtime.binaries.versions.get("compa_kernel"),
                                                          "store_mode": "synthetic", "human_quality": "not_reviewed"})
    driver.verb_open_route({"route": "#/assistant"})
    t1 = _discovery_turn(driver, "What's in here that's worth picking up again?", 1, 180)
    t2 = _discovery_turn(driver, lm.get("follow_up") or "What in the earlier and later conversations supports that lead, and what is still open?", 2, 180)
    if t1["session"] != t2["session"]:
        raise ProductFailure("The discovery follow-up lost its conversation")
    proof = _grounding_proof(driver, [t1, t2])
    return {"model": model, "completed_turns": 2, **proof}


def inspect_dogfood_or_bundle_host(driver: BattleDriver, step: dict, state: dict):
    """Run read-only CLI inspection over opt-in dogfood stores without printing raw transcripts."""
    dogfood = (driver.cfg.get("targets", {}) or {}).get("dogfood") or {}
    if not dogfood.get("enabled") or not dogfood.get("allow_real_sessions"):
        raise BlockedScenario("targets.dogfood requires enabled: true and allow_real_sessions: true")

    proc = subprocess.run(
        [str(driver.runtime.binaries.midden), "doctor", "--json"],
        cwd=str(driver.runtime.root),
        env=driver.runtime.env,
        capture_output=True,
        text=True,
        timeout=60,
    )
    if proc.returncode != 0:
        raise ProductFailure(f"midden doctor failed on dogfood stores (exit {proc.returncode})")
    data = json.loads(proc.stdout)
    summary = {k: data[k] for k in ("total", "tracked_bytes", "store_footprint")}
    summary.update({k: len(data.get(k) or []) for k in ("live", "at_risk", "dead_workspaces")})
    driver.evidence.write_snapshot("dogfood_counts.json", summary)
    return summary
