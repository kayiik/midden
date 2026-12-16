import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from check_registry import CHECKS, Check, FEATURES, MATRIX, SUITES, selection
from local_check import check_env, prepare_output, result_evidence, run_check, run_parallel, source_state, write_report


class LocalCheckTests(unittest.TestCase):
    def test_clean_commits_do_not_share_a_review_fingerprint(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            subprocess.run(["git", "init", "-q", directory], check=True)
            fingerprints = set()
            for edition in ("first", "second"):
                (root / "example").write_text(edition)
                subprocess.run(["git", "add", "example"], cwd=root, check=True)
                subprocess.run(["git", "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid",
                                "commit", "--quiet", "-m", edition], cwd=root, check=True)
                state = source_state(root)
                self.assertFalse(state["dirty"])
                fingerprints.add(state["fingerprint"])
            self.assertEqual(len(fingerprints), 2)

    def test_daily_suites_and_release_matrix_keep_the_complete_final_inventory(self):
        daily = {check.id for check in selection("suites")}
        matrix = {check.id for check in selection("matrix")}
        self.assertTrue({"core-suite", "app-suite", "web-suite", "mcp-product"} <= daily)
        self.assertTrue({"windows-installer", "web-firefox", "web-webkit", "cross-builds"} <= matrix)
        self.assertFalse(daily & matrix)
        full = {check.id for check in selection("full", live=True)}
        self.assertEqual(full, set(SUITES) | set(MATRIX) | {"release-products", "live-content", "product-e2e"})
        native = "test_powershell.py" if os.name == "nt" else "test_unix.py"
        self.assertIn(native, CHECKS["codex-installer"].command)
        for name in ("linux-suite", "web-firefox", "web-webkit", "diagram-render", "browser-repair-firefox", "browser-repair-webkit"):
            self.assertEqual(CHECKS[name].resource, "docker")

    def test_docker_checks_share_one_slot_even_when_more_workers_are_requested(self):
        lock, active, maximum = threading.Lock(), 0, 0
        def run(check):
            nonlocal active, maximum
            with lock:
                active += 1
                maximum = max(maximum, active)
            threading.Event().wait(0.02)
            with lock:
                active -= 1
            return dict(id=check.id, status="pass")
        checks = [Check(str(index), resource="docker") for index in range(4)]
        run_parallel(checks, run, lambda *_: None, 4, threading.Event())
        self.assertEqual(maximum, 1)

    def test_independent_checks_overlap_with_a_bounded_number_of_workers(self):
        barrier = threading.Barrier(2, timeout=3)
        lock = threading.Lock()
        active, maximum = 0, 0
        results = []
        def run(check):
            nonlocal active, maximum
            with lock:
                active += 1
                maximum = max(maximum, active)
            barrier.wait()
            with lock:
                active -= 1
            return dict(id=check.id, status="pass")
        checks = [Check(str(index)) for index in range(4)]
        run_parallel(checks, run, lambda check, result: results.append(result), 2, threading.Event())
        self.assertEqual(maximum, 2)
        self.assertEqual({row["id"] for row in results}, {check.id for check in checks})

    def test_interrupt_cancels_running_workers_before_the_pool_is_joined(self):
        started, cancelled = threading.Event(), threading.Event()
        def run(check):
            if check.id == "waiting":
                started.set()
                self.assertTrue(cancelled.wait(3), "worker was joined before receiving cancellation")
            else:
                self.assertTrue(started.wait(3))
            return dict(id=check.id, status="pass")
        def interrupt(check, result):
            raise KeyboardInterrupt
        with self.assertRaises(KeyboardInterrupt):
            run_parallel([Check("waiting"), Check("interrupt")], run, interrupt, 2, cancelled)
        self.assertTrue(cancelled.is_set())

    def test_unknown_and_unimplemented_features_cannot_pass(self):
        with self.assertRaises(ValueError):
            selection("feature", "typo")
        with patch.dict(FEATURES, {"unfinished-fixture": ()}):
            self.assertTrue(selection("feature", "unfinished-fixture")[0].blocked)
            self.assertTrue(selection("full")[0].blocked)

    def test_evidence_must_be_outside_checkout_and_cannot_be_overwritten(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            checkout = root / "checkout"
            checkout.mkdir()
            with self.assertRaises(ValueError):
                prepare_output(checkout / "logs", checkout)
            out = prepare_output(root / "evidence", checkout)
            (out / "report.json").write_text("existing evidence")
            with self.assertRaises(ValueError):
                prepare_output(out, checkout)

    def test_success_failure_and_timeout_produce_file_evidence(self):
        with tempfile.TemporaryDirectory() as folder:
            output = Path(folder)
            passed = run_check(Check("pass", (sys.executable, "-c", "print('fixture passed')")), output)
            failed = run_check(Check("fail", (sys.executable, "-c", "raise SystemExit(7)")), output)
            timeout = run_check(Check("timeout", (sys.executable, "-c", "import time; time.sleep(30)"), timeout=0.2), output)
            self.assertEqual((passed["status"], failed["status"], timeout["status"]), ("pass", "fail", "fail"))
            self.assertEqual(failed["exit_code"], 7)
            self.assertIn("Timed out", timeout["reason"])
            self.assertIn("fixture passed", (output / "pass.log").read_text())

    def test_missing_kernel_is_blocked_before_start(self):
        with tempfile.TemporaryDirectory() as folder:
            result = run_check(Check("kernel", (sys.executable, "-c", "raise Exception('must not run')"), kernel=True), Path(folder))
            self.assertEqual(result["status"], "blocked")
            self.assertNotIn("log", result)

    def test_zero_tests_and_skipped_required_tests_are_not_success(self):
        with tempfile.TemporaryDirectory() as folder:
            log = Path(folder) / "go.jsonl"
            log.write_text(json.dumps({"Action": "pass", "Package": "fixture"}) + "\n")
            self.assertIn("no tests", result_evidence(Check("zero", engine="go"), log)[1])
            log.write_text(json.dumps({"Action": "run", "Test": "Required"}) + "\n" +
                           json.dumps({"Action": "skip", "Test": "Required"}) + "\n")
            self.assertIn("Required", result_evidence(Check("required", engine="go", required_tests=("Required",)), log)[1])
            self.assertIn("skipped", result_evidence(Check("all-skipped", engine="go"), log)[1])
            log.write_text("Ran 1 test in 0.1s\n\nOK (skipped=1)\n")
            self.assertIn("skipped", result_evidence(Check("python-skipped", engine="unittest"), log)[1])

    def test_timeout_also_stops_a_spawned_child(self):
        with tempfile.TemporaryDirectory() as folder:
            output = Path(folder)
            pid_file = output / "child.pid"
            child = "import time; time.sleep(60)"
            parent = ("import pathlib,subprocess,sys,time; "
                      f"p=subprocess.Popen([sys.executable,'-c',{child!r}]); "
                      f"pathlib.Path({str(pid_file)!r}).write_text(str(p.pid)); time.sleep(60)")
            result = run_check(Check("tree", (sys.executable, "-c", parent), timeout=1.0), output)
            self.assertEqual(result["status"], "fail")
            self.assertTrue(pid_file.is_file(), "the parent never started its child")
            pid = int(pid_file.read_text())
            if os.name == "nt":
                listed = subprocess.check_output(["tasklist", "/FI", f"PID eq {pid}", "/FO", "CSV", "/NH"],
                                                 text=True, timeout=10)
                self.assertNotIn(f'"{pid}"', listed)
            else:
                # A killed orphan may briefly be a zombie until reaped;
                # it must not still execute. Linux exposes that state.
                try:
                    os.kill(pid, 0)
                except ProcessLookupError:
                    pass
                else:
                    state = subprocess.run(["ps", "-o", "stat=", "-p", str(pid)], capture_output=True, text=True, timeout=10).stdout.strip()
                    self.assertTrue(not state or state.startswith("Z"), state)

    def test_regular_checks_do_not_inherit_live_test_configuration(self):
        original = os.environ.get("MIDDEN_LIVE_EXTENSION")
        os.environ["MIDDEN_LIVE_EXTENSION"] = "http://must-not-contact.invalid"
        try:
            env = check_env(Path(tempfile.gettempdir()) / "synthetic-check")
            self.assertNotIn("MIDDEN_LIVE_EXTENSION", env)
            self.assertIn("MIDDEN_CODEX_ROOT", env)
            self.assertEqual(env["MIDDEN_CHECK_ARTIFACTS"], str(Path(tempfile.gettempdir()) / "synthetic-check" / "artifacts"))
        finally:
            if original is None:
                del os.environ["MIDDEN_LIVE_EXTENSION"]
            else:
                os.environ["MIDDEN_LIVE_EXTENSION"] = original

    @unittest.skipUnless(os.name == "nt", "Windows descendant job cleanup")
    def test_a_successful_command_cannot_leave_a_windows_helper_running(self):
        with tempfile.TemporaryDirectory() as folder:
            output = Path(folder)
            pid_file = output / "helper.pid"
            code = ("import pathlib,subprocess,sys; "
                    "p=subprocess.Popen([sys.executable,'-c','import time; time.sleep(60)']); "
                    f"pathlib.Path({str(pid_file)!r}).write_text(str(p.pid))")
            result = run_check(Check("helper", (sys.executable, "-c", code)), output)
            self.assertEqual(result["status"], "pass")
            pid = int(pid_file.read_text())
            listed = subprocess.check_output(["tasklist", "/FI", f"PID eq {pid}", "/FO", "CSV", "/NH"], text=True, timeout=10)
            self.assertNotIn(f'"{pid}"', listed)

    @unittest.skipUnless(os.name == "nt", "Windows atomic job assignment")
    def test_fast_commands_are_attached_before_their_first_instruction(self):
        with tempfile.TemporaryDirectory() as folder:
            output=Path(folder)
            for index in range(8):
                with self.subTest(index=index):
                    result=run_check(Check("fast-"+str(index),(sys.executable,"-c","raise SystemExit(0)")),output)
                    self.assertEqual(result["status"],"pass")

    def test_report_preserves_incomplete_status_and_log_links(self):
        with tempfile.TemporaryDirectory() as folder:
            report = {"stage": "feature", "status": "blocked", "source": {"revision": "a" * 40, "dirty": True, "fingerprint": "f" * 64},
                      "scope": "Focused only", "checks": [{"id": "missing", "status": "blocked", "seconds": 0, "tests": 0, "reason": "not implemented"}]}
            write_report(Path(folder), report)
            self.assertEqual(json.loads((Path(folder) / "report.json").read_text())["status"], "blocked")
            self.assertIn("not implemented", (Path(folder) / "report.md").read_text())


if __name__ == "__main__":
    unittest.main()
