"""Real host configuration/discovery, isolated from user profiles and models.

This does not claim that a host/model executed a skill or judged its output.
"""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from local_check import ProcessLease, stop_tree, process_options
from test_support import build_or_use_core


class MCPHostConfigurationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build = tempfile.TemporaryDirectory(prefix="midden-host-core-")
        cls.addClassCleanup(cls.build.cleanup)
        cls.core = build_or_use_core(cls.build.name)

    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory(prefix="midden-host-profile-")
        self.addCleanup(self.scratch.cleanup)
        self.root = Path(self.scratch.name)
        self.home, self.work = self.root / "home", self.root / "work"
        self.home.mkdir(); self.work.mkdir()
        allowed = {"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "TMP", "TEMP", "COMSPEC", "LANG"}
        self.env = {key: value for key, value in os.environ.items() if key.upper() in allowed}
        self.env.update(HOME=str(self.home), USERPROFILE=str(self.home), APPDATA=str(self.root / "roaming"),
                        LOCALAPPDATA=str(self.root / "local"), XDG_CONFIG_HOME=str(self.root / "config"),
                        XDG_DATA_HOME=str(self.root / "data"), XDG_CACHE_HOME=str(self.root / "cache"),
                        CODEX_HOME=str(self.home / ".codex"), CLAUDE_CONFIG_DIR=str(self.home / ".claude"),
                        COPILOT_HOME=str(self.home / ".copilot"), GH_CONFIG_DIR=str(self.root / "gh"),
                        OPENCODE_PURE="1", OPENCODE_DISABLE_DEFAULT_PLUGINS="1", OPENCODE_DISABLE_AUTOUPDATE="1",
                        DISABLE_TELEMETRY="1", DISABLE_ERROR_REPORTING="1", NO_COLOR="1", GOWORK="off",
                        MIDDEN_HOME=str(self.root / "state"), MIDDEN_CLAUDE_ROOT=str(self.root / "sources" / "claude"),
                        MIDDEN_COPILOT_ROOT=str(self.root / "sources" / "copilot"), MIDDEN_CODEX_ROOT=str(self.root / "sources" / "codex"),
                        MIDDEN_OPENCODE_DB=str(self.root / "sources" / "opencode.db"))
        self.logs = Path(os.environ.get("MIDDEN_CHECK_ARTIFACTS", self.root)) / self._testMethodName
        self.logs.mkdir(parents=True)
        self.sequence = 0

    def executable(self, name):
        path = shutil.which(name)
        if not path:
            self.skipTest(name + " must be installed for this required host contract")
        path = Path(path)
        if os.name == "nt" and path.suffix.lower() in (".cmd", ".bat", ".ps1"):
            script = path.with_suffix(".ps1")
            if script.is_file():
                return [shutil.which("pwsh") or shutil.which("powershell"), "-NoProfile", "-NonInteractive", "-File", str(script)]
            raise RuntimeError("Host needs a directly executable or PowerShell launcher")
        return [str(path)]

    def run_host(self, command, timeout=40):
        self.sequence += 1
        log_path = self.logs / f"command-{self.sequence}.log"
        error_path = self.logs / f"command-{self.sequence}.stderr.log"
        with log_path.open("wb") as log, error_path.open("wb") as diagnostics:
            options = process_options()
            process = subprocess.Popen(command, cwd=self.work, env=self.env, stdin=subprocess.DEVNULL,
                                       stdout=log, stderr=diagnostics, **options)
            lease = ProcessLease(process)
            try:
                code = process.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                stop_tree(process)
                self.fail("Host configuration command exceeded its deadline; see " + str(log_path))
            finally:
                lease.close()
        output = log_path.read_text(encoding="utf-8", errors="replace")
        self.assertEqual(code, 0, output[-2000:] + error_path.read_text(encoding="utf-8", errors="replace")[-2000:])
        return output

    def fragment(self, host):
        return self.run_host([str(self.core), "mcp-config", "--host", host, "--core", str(self.core)])

    def test_codex_accepts_the_generated_stdio_configuration(self):
        command = self.executable("codex")
        directory = Path(self.env["CODEX_HOME"]); directory.mkdir(parents=True)
        (directory / "config.toml").write_text(self.fragment("codex"), encoding="utf-8")
        result = json.loads(self.run_host([*command, "mcp", "list", "--json"]))
        self.assertTrue(any(item.get("name") == "midden" for item in result), result)

    def test_claude_accepts_and_connects_the_generated_stdio_configuration(self):
        command = self.executable("claude")
        config = json.loads(self.fragment("claude"))["mcpServers"]["midden"]
        self.run_host([*command, "mcp", "add-json", "--scope", "user", "midden", json.dumps(config)])
        output = self.run_host([*command, "mcp", "get", "midden"])
        self.assertIn(str(self.core), output)
        self.assertRegex(output.lower(), r"connected")

    def test_copilot_accepts_the_generated_local_configuration(self):
        command = self.executable("copilot")
        directory = self.home / ".copilot"; directory.mkdir(parents=True)
        (directory / "mcp-config.json").write_text(self.fragment("copilot"), encoding="utf-8")
        output = self.run_host([*command, "mcp", "get", "midden", "--json"])
        value = json.loads(output)
        self.assertIn("midden", json.dumps(value))
        self.assertIn(str(self.core).replace("\\", "\\\\"), json.dumps(value))

    def test_opencode_accepts_and_connects_the_generated_local_configuration(self):
        command = self.executable("opencode")
        config = json.loads(self.fragment("opencode"))
        config.update(autoupdate=False, share="disabled", snapshot=False)
        path = self.work / "opencode.json"
        path.write_text(json.dumps(config), encoding="utf-8")
        self.env["OPENCODE_CONFIG"] = str(path)
        output = self.run_host([*command, "mcp", "list"])
        plain = re.sub(r"\x1b\[[0-?]*[ -/]*[@-~]", "", output).lower()
        self.assertIn("midden", plain)
        self.assertIn("connected", plain)


if __name__ == "__main__":
    unittest.main()
