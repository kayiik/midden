"""Load, merge, and validate local battle-test configuration and binaries."""
from dataclasses import dataclass, field
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys

import yaml

from . import HarnessFailure

sys.dont_write_bytecode = True

BATTLE_DIR = Path(__file__).resolve().parent.parent
REPO_ROOT = BATTLE_DIR.parent
EXAMPLE_CONFIG = BATTLE_DIR / "config.example.yaml"
LOCAL_CONFIG = BATTLE_DIR / "config.local.yaml"


def _deep_merge(base, override):
    if not isinstance(base, dict) or not isinstance(override, dict):
        return override if override is not None else base
    merged = dict(base)
    for key, value in override.items():
        if key in merged and isinstance(merged[key], dict) and isinstance(value, dict):
            merged[key] = _deep_merge(merged[key], value)
        elif value is not None:
            merged[key] = value
    return merged


@dataclass
class BinarySet:
    midden: Path
    midden_ui: Path
    midden_proxy: Path
    compa_kernel: Path | None
    skills_dir: Path
    versions: dict[str, str] = field(default_factory=dict)
    sha256: dict[str, str] = field(default_factory=dict)

    def to_dict(self):
        return {
            "midden": str(self.midden),
            "midden_ui": str(self.midden_ui),
            "midden_proxy": str(self.midden_proxy),
            "compa_kernel": str(self.compa_kernel) if self.compa_kernel else "",
            "skills_dir": str(self.skills_dir),
            "versions": dict(self.versions),
            "sha256": dict(self.sha256),
        }


def load_config(config_path=None):
    """Load config.example.yaml overlaid with config.local.yaml (or explicit path)."""
    if not EXAMPLE_CONFIG.is_file():
        raise HarnessFailure(f"Missing template config: {EXAMPLE_CONFIG}")
    base = yaml.safe_load(EXAMPLE_CONFIG.read_text(encoding="utf-8")) or {}
    override_path = Path(config_path) if config_path else LOCAL_CONFIG
    if config_path and not override_path.is_file():
        raise HarnessFailure(f"Explicit config file not found: {override_path}")
    override = {}
    if override_path.is_file():
        override = yaml.safe_load(override_path.read_text(encoding="utf-8")) or {}
        if not isinstance(override, dict):
            raise HarnessFailure(f"Config must be a YAML mapping: {override_path}")
    cfg = _deep_merge(base, override)
    validate_config(cfg)
    return cfg


def validate_config(cfg):
    """Validate structural invariants and refuse inline secrets."""
    if not isinstance(cfg, dict):
        raise HarnessFailure("Top-level config must be a YAML mapping")
    browser = cfg.get("browser", {})
    engine = browser.get("engine", "chromium")
    if engine not in ("chromium", "firefox", "webkit"):
        raise HarnessFailure(f"Unsupported browser engine: {engine!r}")
    targets = cfg.get("targets", {})
    if not isinstance(targets, dict):
        raise HarnessFailure("targets must be a mapping")
    live_model = targets.get("live_model", {}) or {}
    if isinstance(live_model, dict) and live_model.get("api_key"):
        raise HarnessFailure(
            "Do not put inline api_key in config; set api_key_file or an environment variable name."
        )
    judge = cfg.get("judge", {}) or {}
    timeout = judge.get("timeout_seconds", 300)
    if not isinstance(timeout, int) or timeout < 30 or timeout > 1800:
        raise HarnessFailure(f"judge.timeout_seconds must be 30..1800, got {timeout!r}")


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _exe_suffix() -> str:
    return ".exe" if platform.system() == "Windows" else ""


def _resolve_optional_path(raw: str | None) -> Path | None:
    if not raw or not str(raw).strip():
        return None
    p = Path(os.path.expandvars(os.path.expanduser(str(raw).strip())))
    return p if p.is_absolute() else (REPO_ROOT / p).resolve()


def _probe_version(binary: Path, args: list[str]) -> str:
    try:
        out = subprocess.check_output(
            [str(binary), *args],
            stderr=subprocess.STDOUT,
            text=True,
            timeout=15,
        )
        return out.strip().splitlines()[0] if out.strip() else ""
    except Exception:
        return ""


def _build_go_binary(package_dir: Path, target_pkg: str, output: Path, *, gowork_off: bool = False):
    go_bin = shutil.which("go")
    if not go_bin:
        raise HarnessFailure("go executable not found on PATH; build binaries manually or configure binaries.*")
    env = dict(os.environ, CGO_ENABLED="0")
    if gowork_off:
        env["GOWORK"] = "off"
    output.parent.mkdir(parents=True, exist_ok=True)
    proc = subprocess.run(
        [go_bin, "build", "-trimpath", "-o", str(output), target_pkg],
        cwd=str(package_dir),
        env=env,
        capture_output=True,
        text=True,
        timeout=300,
    )
    if proc.returncode != 0:
        raise HarnessFailure(
            f"go build {target_pkg} failed (exit {proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}"
        )


def _resolve_kernel(cfg: dict, runs_root: Path) -> Path | None:
    bins = cfg.get("binaries", {}) or {}
    configured = _resolve_optional_path(bins.get("compa_kernel"))
    if configured:
        if not configured.is_file():
            raise HarnessFailure(f"Configured compa_kernel not found: {configured}")
        return configured
    env_kernel = _resolve_optional_path(os.environ.get("MIDDEN_TEST_KERNEL"))
    if env_kernel and env_kernel.is_file():
        return env_kernel
    suffix = _exe_suffix()
    cache_dir = runs_root / "_cache" / "compa"
    cached = cache_dir / f"compa-kernel{suffix}"
    if cached.is_file():
        return cached
    if not bins.get("auto_fetch_kernel", True):
        return None
    fetch_script = REPO_ROOT / "scripts" / "fetch-compa.py"
    if not fetch_script.is_file():
        return None
    cache_dir.mkdir(parents=True, exist_ok=True)
    proc = subprocess.run(
        [sys.executable, "-B", str(fetch_script), "--out", str(cache_dir)],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        timeout=300,
    )
    if proc.returncode != 0:
        return None
    first_line = (proc.stdout.strip().splitlines() or [""])[0].strip()
    candidate = Path(first_line) if first_line else cached
    return candidate if candidate.is_file() else None


def ensure_binaries(cfg: dict, run_dir: Path) -> BinarySet:
    """Resolve configured binaries or compile fresh ones into run_dir/_bin/."""
    bins = cfg.get("binaries", {}) or {}
    suffix = _exe_suffix()
    bin_dir = run_dir / "_bin"

    midden = _resolve_optional_path(bins.get("midden"))
    if midden is None:
        midden = bin_dir / f"midden{suffix}"
        _build_go_binary(REPO_ROOT, "./cmd/midden", midden, gowork_off=True)
    elif not midden.is_file():
        raise HarnessFailure(f"Configured midden binary not found: {midden}")

    midden_ui = _resolve_optional_path(bins.get("midden_ui"))
    if midden_ui is None:
        midden_ui = bin_dir / f"midden-ui{suffix}"
        _build_go_binary(REPO_ROOT / "apps" / "midden-ui", ".", midden_ui, gowork_off=True)
    elif not midden_ui.is_file():
        raise HarnessFailure(f"Configured midden_ui binary not found: {midden_ui}")

    midden_proxy = _resolve_optional_path(bins.get("midden_proxy"))
    if midden_proxy is None:
        midden_proxy = bin_dir / f"midden-proxy{suffix}"
        _build_go_binary(REPO_ROOT, "./cmd/midden-proxy", midden_proxy, gowork_off=True)
    elif not midden_proxy.is_file():
        raise HarnessFailure(f"Configured midden_proxy binary not found: {midden_proxy}")

    skills_dir = _resolve_optional_path(bins.get("skills_dir")) or (REPO_ROOT / "bundles")
    if not skills_dir.is_dir():
        raise HarnessFailure(f"Skills directory not found: {skills_dir}")

    kernel = _resolve_kernel(cfg, run_dir.parent)

    versions = {
        "midden": _probe_version(midden, ["version"]),
        "midden_ui": _probe_version(midden_ui, ["-version"]),
        "midden_proxy": _probe_version(midden_proxy, ["-version"]),
        "compa_kernel": _probe_version(kernel, ["version"]) if kernel else "unavailable",
    }
    hashes = {
        "midden": _sha256_file(midden),
        "midden_ui": _sha256_file(midden_ui),
        "midden_proxy": _sha256_file(midden_proxy),
    }
    if kernel:
        hashes["compa_kernel"] = _sha256_file(kernel)

    result = BinarySet(
        midden=midden,
        midden_ui=midden_ui,
        midden_proxy=midden_proxy,
        compa_kernel=kernel,
        skills_dir=skills_dir,
        versions=versions,
        sha256=hashes,
    )
    (run_dir / "binaries.json").write_text(
        json.dumps(result.to_dict(), indent=2) + "\n", encoding="utf-8"
    )
    return result


def git_source_info() -> dict:
    """Capture current git revision, branch, and dirty flag for run provenance."""
    info = {"revision": "unknown", "branch": "unknown", "dirty": True}
    try:
        info["revision"] = subprocess.check_output(
            ["git", "-C", str(REPO_ROOT), "rev-parse", "HEAD"], text=True, timeout=10
        ).strip()
        info["branch"] = subprocess.check_output(
            ["git", "-C", str(REPO_ROOT), "branch", "--show-current"], text=True, timeout=10
        ).strip()
        porcelain = subprocess.check_output(
            ["git", "-C", str(REPO_ROOT), "status", "--porcelain"], text=True, timeout=10
        ).strip()
        info["dirty"] = bool(porcelain)
    except Exception:
        pass
    return info
