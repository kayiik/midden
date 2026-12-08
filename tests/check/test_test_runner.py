import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class TimingRunnerTests(unittest.TestCase):
    def test_failed_assertions_and_subtests_remain_failures_with_timing_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "test_fixture.py").write_text(
                "import unittest\nclass Fixture(unittest.TestCase):\n"
                " def test_pass(self): self.assertTrue(True)\n"
                " def test_fail(self):\n"
                "  with self.subTest(value='fixture'): self.assertTrue(False)\n",
                encoding="utf-8")
            timings = root / "timings.json"
            result = subprocess.run([sys.executable, "-B", str(ROOT / "scripts/test_runner.py"),
                "discover", "-s", str(root), "-v"], env=dict(os.environ, MIDDEN_CHECK_TIMINGS=str(timings)),
                capture_output=True, text=True, timeout=15)
            self.assertEqual(result.returncode, 1, result.stderr)
            report = json.loads(timings.read_text(encoding="utf-8"))
            self.assertEqual({row["test"].rsplit(".", 1)[1]: row["status"] for row in report["tests"]},
                             {"test_pass": "pass", "test_fail": "fail"})
            self.assertGreaterEqual(report["outside_test_seconds"], 0)
            self.assertIn("Ran 2 tests", result.stderr)


if __name__ == "__main__":
    unittest.main()
