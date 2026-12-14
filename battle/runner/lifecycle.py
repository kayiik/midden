"""Isolated lifecycle management for midden-ui, compa-kernel, and midden-proxy."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

from . import HarnessFailure
from .config import BinarySet
from .evidence import EvidencePack, scrub_text
from .fixtures import create_synthetic_stores, snapshot_store_hashes
from .mock_llm import MockLLMServer
from .session_pile import create_session_pile

sys.dont_write_bytecode = True

LAUNCH_RE = re.compile(r"Midden App [^:]+:\s*(http://127\.0\.0\.1:\d+/\?key=[A-Za-z0-9]+)")
PROXY_RE = re.compile(r"listening on\s+(http://127\.0\.0\.1:\d+)")


def _terminate_process(proc: subprocess.Popen | None, name: str, errors: list[str]):
    if proc is None or proc.poll() is not None:
        return
    try:
        proc.terminate()
        proc.wait(timeout=8)
    except Exception:
        try:
            proc.kill()
            proc.wait(timeout=5)
        except Exception as exc:
            errors.append(f"Failed stopping {name} (pid={proc.pid}): {exc}")


class SyntheticUpstream:
    """Loopback mock OpenAI-compatible upstream to verify midden-proxy injection."""

    def __init__(self):
        self.received: list[dict] = []
        upstream = self

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                raw = self.rfile.read(length) if length else b""
                try:
                    parsed = json.loads(raw.decode("utf-8")) if raw else {}
                except Exception:
                    parsed = {"raw": raw.decode("utf-8", errors="replace")}
                upstream.received.append(
                    {
                        "path": self.path,
                        "headers": {k.lower(): v for k, v in self.headers.items()},
                        "body": parsed,
                    }
                )
                reply = json.dumps(
                    {
                        "id": "chatcmpl-battle-proxy",
                        "object": "chat.completion",
                        "choices": [
                            {
                                "index": 0,
                                "message": {"role": "assistant", "content": "Synthetic upstream OK"},
                                "finish_reason": "stop",
                            }
                        ],
                    }
                ).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(reply)))
                self.end_headers()
                self.wfile.write(reply)

            def log_message(self, format, *args):
                return

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        self.url = f"http://127.0.0.1:{self.port}"
        self._thread = threading.Thread(
            target=self.server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True
        )
        self._thread.start()

    def close(self):
        try:
            self.server.shutdown()
            self.server.server_close()
        except Exception:
            pass


class ScenarioRuntime:
    """Owns isolated stores, MIDDEN_HOME, midden-ui server, and cleanup for one scenario."""

    def __init__(
        self,
        *,
        scenario_id: str,
        scenario_dir: Path,
        binaries: BinarySet,
        evidence: EvidencePack,
        store_mode: str = "synthetic",
        dogfood_cfg: dict | None = None,
        include_security_profiles: bool = False,
        scale_sessions: int = 0,
        include_missing_workspace: bool = False,
        require_write_approval: bool = False,
        discovery_pile: bool = False,
        start_app: bool = True,
    ):
        self.scenario_id = scenario_id
        self.root = scenario_dir
        self.binaries = binaries
        self.evidence = evidence
        self.store_mode = store_mode
        self.dogfood_cfg = dogfood_cfg or {}
        self.include_security_profiles = include_security_profiles
        self.scale_sessions = scale_sessions
        self.include_missing_workspace = include_missing_workspace
        self.require_write_approval = require_write_approval
        self.discovery_pile = discovery_pile
        self.start_app = start_app

        # A live provider may persist credentials beside its private runtime
        # transcript. Neither belongs in a retained evidence directory.
        self.private_run = tempfile.TemporaryDirectory(prefix="midden-live-") if discovery_pile else None
        self.state_root = Path(self.private_run.name) if self.private_run else scenario_dir
        self.data_dir = self.state_root / "data"
        self.core_home = scenario_dir / "core_home"
        self.stores_dir = scenario_dir / "stores"
        self.data_dir.mkdir(parents=True, exist_ok=True)
        self.core_home.mkdir(parents=True, exist_ok=True)

        self.env: dict[str, str] = {}
        self.store_meta: dict = {}
        self.before_hashes: dict[str, str] = {}
        self.real_sessions = False

        self.ui_proc: subprocess.Popen | None = None
        self.ui_log_fh = None
        self.launch_url: str = ""
        self.base_url: str = ""
        self.proxy_procs: list[tuple[str, subprocess.Popen]] = []
        self.upstreams: list[SyntheticUpstream] = []
        self.mock_llm: MockLLMServer | None = None

    def setup(self):
        base_env = dict(os.environ)
        # Never inherit arbitrary user store overrides into synthetic scenarios.
        for key in (
            "MIDDEN_HOME",
            "MIDDEN_CLAUDE_ROOT",
            "MIDDEN_COPILOT_ROOT",
            "MIDDEN_CODEX_ROOT",
            "MIDDEN_OPENCODE_DB",
            "MIDDEN_HARNESS_DIR",
            "MIDDEN_GEMINI_ROOT",
            "MIDDEN_API_KEY_FILE",
        ):
            base_env.pop(key, None)

        base_env["MIDDEN_HOME"] = str(self.core_home)
        base_env["NO_COLOR"] = "1"

        if self.store_mode == "dogfood":
            self.real_sessions = True
            stores = self.dogfood_cfg.get("stores", {}) or {}
            mapping = {
                "claude_root": "MIDDEN_CLAUDE_ROOT",
                "copilot_root": "MIDDEN_COPILOT_ROOT",
                "codex_root": "MIDDEN_CODEX_ROOT",
                "opencode_db": "MIDDEN_OPENCODE_DB",
                "harness_dir": "MIDDEN_HARNESS_DIR",
            }
            any_set = False
            for cfg_key, env_key in mapping.items():
                val = str(stores.get(cfg_key) or "").strip()
                if val:
                    base_env[env_key] = os.path.expandvars(os.path.expanduser(val))
                    any_set = True
                else:
                    base_env[env_key] = ""
            if not any_set:
                raise HarnessFailure("Dogfood store_mode enabled but no stores.* paths configured")
            self.store_meta = {"mode": "dogfood", "env": {k: base_env[k] for k in mapping.values()}}
        else:
            self.store_meta = create_session_pile(self.stores_dir) if self.discovery_pile else create_synthetic_stores(
                self.stores_dir,
                include_security_profiles=self.include_security_profiles,
                scale_sessions=self.scale_sessions,
                include_missing_workspace=self.include_missing_workspace,
            )
            base_env.update(self.store_meta["env"])
            self.before_hashes = snapshot_store_hashes(self.stores_dir)

        if self.discovery_pile:
            if self.store_mode != "synthetic":
                raise HarnessFailure("Live discovery requires isolated synthetic stores")
            home = self.state_root / "host_home"
            home.mkdir(exist_ok=True)
            allowed = {"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "TMP", "TEMP", "COMSPEC", "LANG", "SYSTEMDRIVE"}
            base_env = {k: v for k, v in base_env.items() if k.upper() in allowed}
            base_env.update(self.store_meta["env"], MIDDEN_HOME=str(self.core_home), NO_COLOR="1",
                            HOME=str(home), USERPROFILE=str(home), LOCALAPPDATA=str(home / "local"),
                            APPDATA=str(home / "roaming"), XDG_CONFIG_HOME=str(home / "config"))
            # This live lane is an investigation, not authority to run shell, change files or call other services.
            rules = [{"source": "mcp:midden-core", "tool": "mcp_midden-core_" + name, "action": "allow"}
                     for name in ("midden_list", "midden_find", "midden_read")]
            rules += [{"source": "builtin", "tool": name, "action": "allow"} for name in ("read_file", "ask_user")]
            kernel_dir = self.data_dir / "kernel"
            kernel_dir.mkdir(parents=True, exist_ok=True)
            (kernel_dir / "config.json").write_text(json.dumps({"agents": {"defaults": {"restrict_to_workspace": True}},
                "tools": {"approval": {"default": "hide", "rules": rules}}}), encoding="utf-8")
        elif self.require_write_approval:
            # Pre-seed an approval rule on write_file so real compa-kernel prompts the browser UI!
            kernel_dir = self.data_dir / "kernel"
            kernel_dir.mkdir(parents=True, exist_ok=True)
            (kernel_dir / "config.json").write_text(
                json.dumps({"tools": {"approval": {"rules": [{"tool": "write_file", "action": "ask"}]}}}, indent=2)
                + "\n",
                encoding="utf-8",
            )

        self.env = base_env
        if self.start_app:
            self._start_midden_ui()

    def start_mock_llm(self) -> MockLLMServer:
        if self.mock_llm is None:
            self.mock_llm = MockLLMServer()
        return self.mock_llm

    def _start_midden_ui(self):
        log_path = (self.state_root if self.private_run else self.evidence.logs_dir) / "midden-ui.log"
        cmd = [
            str(self.binaries.midden_ui),
            "-core",
            str(self.binaries.midden),
            "-skills",
            str(self.binaries.skills_dir),
            "-data",
            str(self.data_dir),
            "-listen",
            "127.0.0.1:0",
            "-no-open",
        ]
        if self.binaries.compa_kernel and self.binaries.compa_kernel.is_file():
            cmd.extend(["-kernel", str(self.binaries.compa_kernel)])

        creationflags = 0
        if platform.system() == "Windows":
            creationflags = subprocess.CREATE_NEW_PROCESS_GROUP

        self.ui_log_fh = log_path.open("w+", encoding="utf-8", errors="replace")
        self.ui_proc = subprocess.Popen(
            cmd,
            cwd=str(self.root),
            env=self.env,
            stdin=subprocess.DEVNULL,
            stdout=self.ui_log_fh,
            stderr=subprocess.STDOUT,
            creationflags=creationflags,
        )

        deadline = time.monotonic() + 25.0
        while time.monotonic() < deadline:
            if self.ui_proc.poll() is not None:
                self.ui_log_fh.flush()
                output = scrub_text(log_path.read_text(encoding="utf-8", errors="replace"))
                raise HarnessFailure(
                    f"midden-ui exited prematurely (code {self.ui_proc.returncode}): {output[-800:]}"
                )
            self.ui_log_fh.flush()
            text = log_path.read_text(encoding="utf-8", errors="replace")
            match = LAUNCH_RE.search(text)
            if match:
                self.launch_url = match.group(1)
                self.base_url = self.launch_url.split("/?key=")[0]
                return
            time.sleep(0.15)

        raise HarnessFailure("Timed out waiting for midden-ui launch URL on stdout")

    def start_proxy(self, *, pack_path: Path | None, telemetry_log: Path) -> tuple[str, SyntheticUpstream]:
        upstream = SyntheticUpstream()
        self.upstreams.append(upstream)
        proxy_log = self.evidence.logs_dir / "midden-proxy.log"
        cmd = [
            str(self.binaries.midden_proxy),
            "-listen",
            "127.0.0.1:0",
            "-target",
            upstream.url,
            "-timeout",
            "10s",
            "-log",
            str(telemetry_log),
        ]
        if pack_path:
            cmd.extend(["-pack", str(pack_path)])
        fh = proxy_log.open("w+", encoding="utf-8", errors="replace")
        proc = subprocess.Popen(
            cmd,
            cwd=str(self.root),
            env=self.env,
            stdin=subprocess.DEVNULL,
            stdout=fh,
            stderr=subprocess.STDOUT,
        )
        self.proxy_procs.append(("midden-proxy", proc))
        deadline = time.monotonic() + 15.0
        try:
            while time.monotonic() < deadline:
                if proc.poll() is not None:
                    fh.flush()
                    out = proxy_log.read_text(encoding="utf-8", errors="replace")
                    raise HarnessFailure(f"midden-proxy exited ({proc.returncode}): {out}")
                fh.flush()
                text = proxy_log.read_text(encoding="utf-8", errors="replace")
                m = PROXY_RE.search(text)
                if m:
                    return m.group(1), upstream
                time.sleep(0.1)
            raise HarnessFailure("Timed out waiting for midden-proxy listening address")
        finally:
            fh.close()

    def verify_stores_untouched(self) -> dict:
        if self.store_mode != "synthetic":
            return {"checked": False, "reason": "dogfood stores are external"}
        after = snapshot_store_hashes(self.stores_dir)
        changed = [k for k, v in self.before_hashes.items() if after.get(k) != v]
        added = [k for k in after if k not in self.before_hashes]
        removed = [k for k in self.before_hashes if k not in after]
        return {
            "checked": True,
            "file_count": len(self.before_hashes),
            "untouched": not (changed or added or removed),
            "changed": changed,
            "added": added,
            "removed": removed,
        }

    def copy_kernel_artifacts(self):
        kernel_log = self.data_dir / "app" / "kernel.log"
        if kernel_log.is_file():
            try:
                shutil.copyfile(kernel_log, self.evidence.logs_dir / "kernel.log")
            except Exception as exc:
                self.evidence.cleanup_errors.append(f"Copy kernel.log failed: {exc}")
        kernel_cfg = self.data_dir / "kernel" / "config.json"
        if kernel_cfg.is_file():
            try:
                raw = json.loads(kernel_cfg.read_text(encoding="utf-8"))
                self.evidence.write_snapshot("kernel_config.json", raw)
            except Exception:
                pass

    def teardown(self):
        errors = self.evidence.cleanup_errors
        for name, proc in self.proxy_procs:
            _terminate_process(proc, name, errors)
        for upstream in self.upstreams:
            upstream.close()
        if self.mock_llm is not None:
            self.evidence.write_snapshot("mock_llm_trace.json", self.mock_llm.trace)
            self.mock_llm.close()
        _terminate_process(self.ui_proc, "midden-ui", errors)
        if self.ui_log_fh:
            try:
                self.ui_log_fh.close()
            except Exception:
                pass
        # Scrub any launch key from midden-ui.log on disk too.
        ui_log = self.evidence.logs_dir / "midden-ui.log"
        if ui_log.is_file():
            try:
                ui_log.write_text(
                    scrub_text(ui_log.read_text(encoding="utf-8", errors="replace")),
                    encoding="utf-8",
                )
            except Exception:
                pass
        if self.private_run:
            # Windows can release the kernel's handles just after the UI exits.
            deadline = time.monotonic() + 3
            while True:
                try:
                    self.private_run.cleanup()
                    break
                except OSError as exc:
                    locked = isinstance(exc, PermissionError) or getattr(exc, "winerror", None) in (32, 33, 145)
                    if not locked or time.monotonic() >= deadline:
                        errors.append("Could not remove the private live runtime directory: " + str(self.state_root))
                        break
                    time.sleep(0.1)
        else:
            self.copy_kernel_artifacts()
