"""Unit tests for Midden's standalone battle-test runner."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

sys.dont_write_bytecode = True

BATTLE_DIR = Path(__file__).resolve().parent.parent
if str(BATTLE_DIR) not in sys.path:
    sys.path.insert(0, str(BATTLE_DIR))

from runner import HARNESS_FAIL, PASS, PRODUCT_FAIL, SKIPPED_BLOCKED, HarnessFailure  # noqa: E402
from runner.config import BinarySet, load_config, validate_config  # noqa: E402
from runner.evidence import scrub_object, scrub_text  # noqa: E402
from runner.fixtures import create_synthetic_stores, snapshot_store_hashes  # noqa: E402
from runner.live_hooks import _failure_reason  # noqa: E402
from runner.lifecycle import ScenarioRuntime  # noqa: E402
from runner.evidence import EvidencePack  # noqa: E402
from runner.judge import extract_judge_json, run_judge  # noqa: E402
from runner.scheduler import check_slot_available, execute_one_scenario, load_scenarios, run_scenarios  # noqa: E402


class BattleRunnerTests(unittest.TestCase):
    def test_example_config_loads_and_rejects_inline_api_key(self):
        cfg = load_config()
        self.assertEqual(cfg["browser"]["engine"], "chromium")
        bad = dict(cfg)
        bad["targets"] = {"live_model": {"enabled": True, "api_key": "synthetic-inline"}}
        with self.assertRaises(HarnessFailure):
            validate_config(bad)

    def test_all_tracked_scenarios_parse_cleanly(self):
        scenarios = load_scenarios(BATTLE_DIR / "scenarios")
        ids = [s["id"] for s in scenarios]
        for expected in (
            "s1_cli_and_five_harness_discovery",
            "s2_evidence_sources_and_all_bundles",
            "s3_files_media_revisions_and_quotes",
            "s4_usage_project_capabilities_jobs",
            "s5_models_assistant_mcp_and_turns",
            "s6_scale_security_mcp_and_proxy",
            "s7_live_real_model_and_skills",
            "s8_dogfood_real_stores",
        ):
            self.assertIn(expected, ids)

    def test_synthetic_stores_and_integrity_hash_detection(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "stores"
            meta = create_synthetic_stores(root, include_security_profiles=True)
            before = snapshot_store_hashes(root)
            self.assertGreaterEqual(len(before), 9)
            self.assertTrue((meta["roots"]["copilot"] / "session-store.db").is_file())
            self.assertTrue(meta["roots"]["opencode"].is_file())
            self.assertTrue((meta["roots"]["harnesses"] / "gemini.json").is_file())
            self.assertTrue((meta["roots"]["harnesses"] / "sqlite-custom.json").is_file())
            # Tamper with one file and verify hash catches it.
            target = next(root.rglob("*.jsonl"))
            target.write_text(target.read_text(encoding="utf-8") + "\n", encoding="utf-8")
            after = snapshot_store_hashes(root)
            self.assertNotEqual(before, after)

    def test_evidence_scrubbing_removes_launch_keys_and_csrf_tokens(self):
        cleaned = scrub_text("Midden App: http://127.0.0.1:18991/?key=abcdef123456 ready")
        self.assertIn("?key=[redacted]", cleaned)
        self.assertNotIn("abcdef123456", cleaned)
        obj = scrub_object(
            {
                "csrfToken": "secret-csrf",
                "MIDDEN_KERNEL_RELAY_SECRET": "relay-secret-value",
                "pack_tokens": 17,
                "nested": {"apiKey": "k", "ok": "yes"},
            }
        )
        self.assertEqual(obj["csrfToken"], "[redacted]")
        self.assertEqual(obj["MIDDEN_KERNEL_RELAY_SECRET"], "[redacted]")
        self.assertEqual(obj["pack_tokens"], 17)
        self.assertEqual(obj["nested"]["apiKey"], "[redacted]")
        self.assertEqual(obj["nested"]["ok"], "yes")

    def test_live_discovery_starts_with_sessions_and_no_write_or_shell_permission(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            runtime = ScenarioRuntime(scenario_id="discovery", scenario_dir=root,
                                      binaries=None, evidence=EvidencePack(root, "discovery"),
                                      discovery_pile=True, start_app=False)
            self.addCleanup(runtime.teardown)
            runtime.setup()
            self.assertEqual(set(runtime.store_meta["roots"]), {"claude", "codex"})
            self.assertFalse(Path(runtime.env["HOME"]).is_relative_to(root))
            self.assertFalse((runtime.data_dir / "workspace" / "files").exists())
            config = json.loads((runtime.data_dir / "kernel" / "config.json").read_text())
            self.assertTrue(config["agents"]["defaults"]["restrict_to_workspace"])
            policy = config["tools"]["approval"]
            self.assertEqual(policy["default"], "hide")
            self.assertEqual({rule["tool"] for rule in policy["rules"] if rule["action"] == "allow"},
                             {"read_file", "ask_user", "mcp_midden-core_midden_list",
                              "mcp_midden-core_midden_find", "mcp_midden-core_midden_read"})
            self.assertTrue(runtime.verify_stores_untouched()["untouched"])
            runtime.teardown()
            self.assertFalse(runtime.state_root.exists())

    def test_live_cleanup_retries_transient_lock_and_never_passes_leftover_state(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            runtime = ScenarioRuntime(scenario_id="discovery", scenario_dir=root, binaries=None,
                                      evidence=EvidencePack(root, "discovery"), discovery_pile=True, start_app=False)
            cleanup = runtime.private_run.cleanup
            self.addCleanup(cleanup)
            locked = [True, False]

            def release():
                if locked.pop(0):
                    raise PermissionError("busy")
                cleanup()

            with patch.object(runtime.private_run, "cleanup", side_effect=release):
                runtime.teardown()
                self.assertFalse(runtime.state_root.exists())
                self.assertFalse(runtime.evidence.cleanup_errors)

            def lock_private_state(owned):
                self.addCleanup(owned.private_run.cleanup)
                owned.private_run.cleanup = Mock(side_effect=OSError("permanent"))

            with patch.object(ScenarioRuntime, "setup", lock_private_state):
                result = execute_one_scenario(dict(id="test", discovery_pile=True, start_app=False, steps=[]),
                                              cfg={}, binaries=None, run_dir=root)
                self.assertEqual(result["status"], HARNESS_FAIL)

    def test_quota_and_tool_refusal_are_external_but_a_kernel_error_is_not(self):
        self.assertIn("429", _failure_reason("OpenAI-compatible returned HTTP 429: private-text"))
        self.assertNotIn("private-text", _failure_reason("OpenAI-compatible returned HTTP 429: private-text"))
        self.assertIn("tool calls", _failure_reason("the assistant requires them"))
        self.assertFalse(_failure_reason("the kernel disconnected"))

    def test_scheduler_skip_on_failure_and_resource_poisoning(self):
        specs = [
            {"id": "a_fails", "title": "A", "resource_key": "shared"},
            {"id": "b_dependent", "title": "B", "depends_on": ["a_fails"]},
            {"id": "c_same_resource", "title": "C", "resource_key": "shared"},
            {"id": "d_independent", "title": "D", "resource_key": "other"},
        ]

        def fake_exec(spec, *, cfg, binaries, run_dir):
            sid = spec["id"]
            if sid == "a_fails":
                return {"scenario_id": sid, "status": PRODUCT_FAIL, "summary": "boom", "duration_seconds": 0.1, "screenshots": 0, "real_sessions": False}
            return {"scenario_id": sid, "status": PASS, "summary": "ok", "duration_seconds": 0.1, "screenshots": 0, "real_sessions": False}

        with tempfile.TemporaryDirectory() as tmp:
            run_dir = Path(tmp)
            bins = BinarySet(run_dir / "m", run_dir / "u", run_dir / "p", None, run_dir)
            results = run_scenarios(specs, cfg={}, binaries=bins, run_dir=run_dir, jobs=2, executor=fake_exec)
            by_id = {r["scenario_id"]: r["status"] for r in results}
            self.assertEqual(by_id["a_fails"], PRODUCT_FAIL)
            self.assertEqual(by_id["b_dependent"], SKIPPED_BLOCKED)
            self.assertEqual(by_id["c_same_resource"], SKIPPED_BLOCKED)
            self.assertEqual(by_id["d_independent"], PASS)

    def test_optional_slot_gates_unconfigured_targets(self):
        cfg = load_config()
        ok_syn, _ = check_slot_available(cfg, "synthetic")
        ok_live, _ = check_slot_available(cfg, "live_model")
        ok_dog, _ = check_slot_available(cfg, "dogfood")
        self.assertTrue(ok_syn)
        self.assertFalse(ok_live)
        self.assertFalse(ok_dog)

    def test_judge_json_parsing_and_privacy_guard(self):
        sample = '## Review\nLooks calm.\n```json\n{"verdict": "PASS", "overall_score": 4.7, "product_findings": []}\n```\n'
        parsed = extract_judge_json(sample)
        self.assertEqual(parsed["verdict"], "PASS")
        self.assertEqual(parsed["overall_score"], 4.7)

        with tempfile.TemporaryDirectory() as tmp:
            run_dir = Path(tmp)
            summary = {
                "run_id": "20261210T000000Z",
                "source": {"branch": "test", "revision": "deadbeef", "dirty": False},
                "counts": {"PASS": 1},
                "real_sessions_used": True,
            }
            (run_dir / "run_summary.json").write_text(json.dumps(summary), encoding="utf-8")
            cfg = load_config()
            meta = run_judge(run_dir, cfg)
            self.assertEqual(meta["status"], "SKIPPED_PRIVACY_GUARD")
            self.assertTrue((run_dir / "REPORT.md").is_file())
            self.assertIn("Privacy Guard", (run_dir / "REPORT.md").read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
