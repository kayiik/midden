from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "run-suite-with-proof.py"


class SuiteProofTests(unittest.TestCase):
    def run_proof(self, *args, cwd=None):
        return subprocess.run(
            [sys.executable, "-B", str(SCRIPT), *args],
            cwd=str(cwd or ROOT),
            capture_output=True,
            text=True,
            check=False,
        )

    def test_unittest_empty_directory_fails_non_zero(self):
        with tempfile.TemporaryDirectory() as temporary:
            proc = self.run_proof("unittest", "-s", temporary, "-p", "test_*.py")
            self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("FAIL", proc.stderr)

    def test_unittest_all_skipped_suite_fails_non_zero(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "test_only_skipped.py"
            path.write_text(
                "import unittest\n"
                "class T(unittest.TestCase):\n"
                "    @unittest.skip('intentionally skipped negative control')\n"
                "    def test_skip(self):\n"
                "        pass\n",
                encoding="utf-8",
            )
            proc = self.run_proof("unittest", "-s", temporary, "-p", "test_*.py")
            self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("observed 0", proc.stderr)

    def test_unittest_passing_suite_reports_count_and_succeeds(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "test_ok.py"
            path.write_text(
                "import unittest\n"
                "class T(unittest.TestCase):\n"
                "    def test_ok(self):\n"
                "        self.assertTrue(True)\n",
                encoding="utf-8",
            )
            proc = self.run_proof("unittest", "-s", temporary, "-p", "test_*.py")
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("executed=1", proc.stdout)

    def test_go_package_without_tests_fails_non_zero(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "go.mod").write_text("module example.com/notests\n\ngo 1.27.3\n", encoding="utf-8")
            (root / "empty.go").write_text("package notests\n", encoding="utf-8")
            proc = self.run_proof("go", "--", "./...", cwd=root)
            self.assertNotEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("observed 0", proc.stderr)

    def test_go_passing_package_succeeds(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "go.mod").write_text("module example.com/oktests\n\ngo 1.27.3\n", encoding="utf-8")
            (root / "ok_test.go").write_text(
                "package oktests\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n",
                encoding="utf-8",
            )
            proc = self.run_proof("go", "--", "./...", cwd=root)
            self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
            self.assertIn("passed=1", proc.stdout)


if __name__ == "__main__":
    unittest.main()
