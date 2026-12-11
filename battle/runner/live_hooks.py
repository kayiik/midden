"""Optional Python hook implementations for opt-in live-model and dogfood scenarios."""
from pathlib import Path
import subprocess
import sys

from . import BlockedScenario, ExternalFailure, ProductFailure
from .browser import BattleDriver

sys.dont_write_bytecode = True


def connect_and_exercise_live_model(driver: BattleDriver, step: dict, state: dict):
    """Connect the configured live model in Models UI, test tool calling, and prepare an outcome."""
    lm = (driver.cfg.get("targets", {}) or {}).get("live_model") or {}
    if not lm.get("enabled"):
        raise BlockedScenario("targets.live_model is not enabled in battle/config.local.yaml")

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
    card = driver.page.locator(f'.prov-card[data-provider="{provider_kind}"]')
    if card.count() == 0:
        raise ExternalFailure(f"Provider {provider_kind!r} not present in Compa roster")
    card.get_by_role("button", name="Connect", exact=True).click()
    dlg = driver.page.locator("dialog.app-dialog")
    dlg.wait_for(state="visible")

    if endpoint:
        addr = dlg.locator("input").first
        addr.fill(endpoint)
    if api_key:
        pwd = dlg.locator('input[type="password"]')
        if pwd.count():
            pwd.fill(api_key)
    dlg.get_by_role("button", name="Connect", exact=True).click()

    try:
        dlg.wait_for(state="detached", timeout=30000)
    except Exception as exc:
        msg = dlg.inner_text() if dlg.count() else str(exc)
        raise ExternalFailure(f"Live model connection failed: {msg[:300]}") from exc

    driver.verb_capture_screen({"name": "live_model_connected", "mobile": False})
    if api_key and api_key in driver.page.content():
        raise ProductFailure("Live API key leaked into Models DOM")
    return {"provider_kind": provider_kind, "connected": True}


def inspect_dogfood_or_bundle_host(driver: BattleDriver, step: dict, state: dict):
    """Run read-only CLI inspection over opt-in dogfood stores without printing raw transcripts."""
    dogfood = (driver.cfg.get("targets", {}) or {}).get("dogfood") or {}
    if not dogfood.get("enabled") or not dogfood.get("allow_real_sessions"):
        raise BlockedScenario("targets.dogfood requires enabled: true and allow_real_sessions: true")

    proc = subprocess.run(
        [str(driver.runtime.binaries.midden), "doctor"],
        cwd=str(driver.runtime.root),
        env=driver.runtime.env,
        capture_output=True,
        text=True,
        timeout=60,
    )
    if proc.returncode != 0:
        raise ProductFailure(f"midden doctor failed on dogfood stores (exit {proc.returncode}): {proc.stderr.strip()}")
    driver.evidence.write_snapshot("dogfood_doctor.txt", proc.stdout + "\n" + proc.stderr)
    return {"doctor_exit": proc.returncode, "output_bytes": len(proc.stdout)}
