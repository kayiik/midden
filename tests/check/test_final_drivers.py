import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parents[2]/"scripts"))
from final_drivers import Driver, container_checkout, live, products, record_browser_tests
from local_check import cleanup_driver_resources
from local_check import reusable_checks


class FinalDriverTests(unittest.TestCase):
    def test_packaged_linux_e2e_clones_a_clean_independent_checkout(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source, output = root / "source", root / "output"
            source.mkdir()
            output.mkdir()
            subprocess.run(["git", "init", "--quiet", str(source)], check=True)
            (source / "tracked.txt").write_text("reviewed\n", encoding="utf-8")
            subprocess.run(["git", "-C", str(source), "add", "."], check=True)
            subprocess.run(["git", "-C", str(source), "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                            "commit", "--quiet", "-m", "fixture"], check=True)
            checkout = container_checkout(Driver(output), source)
            self.assertTrue((checkout / ".git").is_dir())
            self.assertEqual((checkout / "tracked.txt").read_text(encoding="utf-8"), "reviewed\n")
            self.assertEqual(subprocess.check_output(["git", "-C", str(checkout), "status", "--porcelain"]), b"")

    def test_focused_browser_container_requires_actual_selected_test_passes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            log = root / "browser-firefox.log"
            driver = Driver(root)
            log.write_text("Ran 0 tests in 0.01s\nOK\n", encoding="utf-8")
            record_browser_tests(driver, "firefox", ("test_needed",))
            self.assertEqual(driver.steps[-1]["status"], "blocked")
            log.write_text("test_needed (fixture.Case.test_needed) ... ok\nRan 1 test in 0.01s\nOK\n", encoding="utf-8")
            record_browser_tests(driver, "firefox", ("test_needed",))
            self.assertEqual(driver.steps[-1]["status"], "pass")
            self.assertEqual(driver.steps[-1]["tests"], 1)

    def test_reuse_never_upgrades_failed_checks_or_a_different_source_fingerprint(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);path=root/"report.json"
            source=dict(revision="fixture",dirty=True,fingerprint="one");tools=dict(python="fixture");bindings={}
            path.write_text(json.dumps(dict(schema="midden-local-check-v1",source=source,toolchain=tools,capability_bindings=bindings,
                checks=[dict(id="pass",status="pass",seconds=1),dict(id="fail",status="fail")])),encoding="utf-8")
            self.assertEqual(set(reusable_checks([path],source,tools,bindings)),{"pass"})
            first = reusable_checks([path],source,tools,bindings)["pass"]
            path.write_text(json.dumps(dict(schema="midden-local-check-v1",source=source,toolchain=tools,capability_bindings=bindings,
                checks=[first])),encoding="utf-8")
            self.assertEqual(reusable_checks([path],source,tools,bindings)["pass"]["original_seconds"],1)
            with self.assertRaises(ValueError):reusable_checks([path],dict(source,fingerprint="changed"),tools,bindings)

    def test_driver_cleanup_only_touches_its_reserved_resource_names(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory)
            path=root/"docker-resources.json"
            path.write_text(json.dumps(dict(container="someone-elses-container",image="unrelated")),encoding="utf-8")
            with patch("local_check.shutil.which",return_value="docker"),patch("local_check.subprocess.run") as run:
                cleanup_driver_resources(root);run.assert_not_called()
                name="midden-check-0123456789ab"
                path.write_text(json.dumps(dict(container=name,image="midden-local-check:"+name)),encoding="utf-8")
                cleanup_driver_resources(root)
                self.assertEqual(run.call_count,2)

    def test_dirty_source_blocks_packaging_without_creating_commits_or_products(self):
        with tempfile.TemporaryDirectory() as directory:
            driver=Driver(Path(directory))
            with patch("final_drivers.source_state",return_value=dict(dirty=True)),patch.object(driver,"run") as run:
                self.assertIsNone(products(driver))
                run.assert_not_called()
            self.assertEqual(driver.steps[0]["status"],"blocked")
            self.assertEqual(list(Path(directory).iterdir()),[])

    def test_no_live_profile_is_incomplete_and_never_calls_a_provider(self):
        with tempfile.TemporaryDirectory() as directory:
            driver=Driver(Path(directory))
            with patch.object(driver,"run") as run:
                live(driver,None);run.assert_not_called()
            self.assertEqual(driver.steps[0]["status"],"blocked")

    def test_bad_live_artifact_paths_are_rejected_before_any_model_command(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);profile=root/"profile.json"
            profile.write_text(json.dumps(dict(schema="midden.live-profile/v1",cases=[dict(argv=["must-not-run"],mode="bundle",expected_artifacts=["../outside.md"])])),encoding="utf-8")
            driver=Driver(root)
            with patch.object(driver,"run") as run,self.assertRaises(ValueError):
                live(driver,profile)
            run.assert_not_called()

    def test_conversational_investigation_requires_a_grounded_answer_not_a_deliverable(self):
        for grounded in (True, False):
            with self.subTest(grounded=grounded), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                case = dict(argv=["fixture"], mode="bundle", host="copilot", model="example",
                            outcome="investigation", delivery="answer")
                profile = root / "profile.json"
                profile.write_text(json.dumps(dict(schema="midden.live-profile/v1", cases=[case])))
                driver = Driver(root)
                def command(*args, **kwargs):
                    trace = dict(schema="midden.host-run/v1", generation_kind="real", status="completed",
                                 model="example", host="copilot", skill_read=True, tool_calls=["midden_read"],
                                 answer="An earlier request was withdrawn.", record_ids=["fixture:123:2@0-80"] if grounded else [],
                                 checks=dict(citations="pass", share_safe="pass", no_unrequested_files="pass"))
                    (kwargs["cwd"] / "run-result.json").write_text(json.dumps(trace))
                    return True
                with patch.object(driver, "run", side_effect=command):
                    live(driver, profile)
                self.assertEqual(any(s["id"] == "live-1-answer" and s["status"] == "pass" for s in driver.steps), grounded)
                self.assertTrue(any(s["id"] == "human-quality-and-media-review" and s["status"] == "blocked" for s in driver.steps))

    def test_exit_zero_and_a_file_do_not_prove_real_generation_or_human_quality(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);profile=root/"profile.json"
            profile.write_text(json.dumps(dict(schema="midden.live-profile/v1",cases=[dict(argv=["fixture"],mode="bundle",outcome="article",expected_artifacts=["article.md"])])),encoding="utf-8")
            driver=Driver(root)
            def command(*args,**kwargs):
                (kwargs["cwd"]/"article.md").write_text("Synthetic placeholder",encoding="utf-8")
                return True
            with patch.object(driver,"run",side_effect=command):
                live(driver,profile)
            self.assertTrue(any(step["id"].endswith("execution-trace") and step["status"]=="blocked" for step in driver.steps))
            self.assertTrue(any(step["id"]=="human-quality-and-media-review" and step["status"]=="blocked" for step in driver.steps))
