import hashlib
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
sys.path.insert(0, str(ROOT / "apps/midden-ui/webtest"))
from browser_fixture import BrowserSession
from test_support import build_or_use_core, provided_test_core


class SharedFixtureTests(unittest.TestCase):
    def test_classes_share_one_browser_but_own_distinct_contexts_and_close_once(self):
        driver = Mock()
        session = BrowserSession(start=Mock(return_value=driver))
        _, first = session.get("chromium")
        _, second = session.get("chromium")
        self.assertIs(first, second)
        driver.chromium.launch.assert_called_once()
        first.new_context.side_effect = [object(), object()]
        self.assertIsNot(first.new_context(), second.new_context())
        session.close()
        session.close()
        first.close.assert_called_once()
        driver.stop.assert_called_once()

    def test_failed_browser_launch_releases_driver_and_can_be_retried(self):
        failed, ready = Mock(), Mock()
        failed.chromium.launch.side_effect = RuntimeError("fixture launch failed")
        session = BrowserSession(start=Mock(side_effect=[failed, ready]))
        with self.assertRaisesRegex(RuntimeError, "launch failed"):
            session.get("chromium")
        failed.stop.assert_called_once()
        session.get("chromium")
        with self.assertRaisesRegex(RuntimeError, "separate test processes"):
            session.get("firefox")
        session.close()

    def test_shared_core_requires_hash_bound_unchanged_bytes_and_never_falls_back(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "fixture-core"
            binary.write_bytes(b"synthetic build")
            binding = dict(MIDDEN_TEST_CORE=str(binary),
                           MIDDEN_TEST_CORE_SHA256=hashlib.sha256(binary.read_bytes()).hexdigest())
            with patch.dict(os.environ, binding), patch("test_support.subprocess.run") as build:
                self.assertEqual(build_or_use_core(directory), binary)
                build.assert_not_called()
                binary.write_bytes(b"different bytes")
                with self.assertRaisesRegex(RuntimeError, "SHA-256"):
                    build_or_use_core(directory)
                build.assert_not_called()
            with patch.dict(os.environ, dict(MIDDEN_TEST_CORE=str(binary), MIDDEN_TEST_CORE_SHA256="")):
                with self.assertRaisesRegex(RuntimeError, "binding"):
                    provided_test_core()


if __name__ == "__main__":
    unittest.main()
