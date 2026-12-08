"""Signature integration contracts; doubles do not prove cryptographic signing."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
from signing import load_profile, sign_binary, verify_native


class SigningTests(unittest.TestCase):
    def test_profile_requires_a_file_binding_and_expected_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "profile.json"
            value = dict(schema="midden.signing/v1", targets={"windows/amd64": dict(identity="fixture-thumbprint", sign=["signer", "{file}"])})
            path.write_text(json.dumps(value), encoding="utf-8")
            self.assertEqual(load_profile(path, ["windows/amd64"])["windows/amd64"]["identity"], "fixture-thumbprint")
            value["targets"]["windows/amd64"]["sign"] = ["signer"]
            path.write_text(json.dumps(value), encoding="utf-8")
            with self.assertRaises(ValueError):
                load_profile(path, ["windows/amd64"])

    @patch("signing.platform.system", return_value="Windows")
    @patch("signing.shutil.which", return_value="powershell")
    def test_signing_keeps_path_as_one_argument_and_native_verifier_checks_identity(self, *_):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory); binary = root / "a file.exe"; binary.write_bytes(b"fixture")
            calls = []
            def run(argv, log, env=None):
                calls.append(argv)
                if env:
                    self.assertEqual(env["MIDDEN_SIGNATURE_FILE"], str(binary.resolve()))
                    return json.dumps(dict(status="Valid", identity="EXPECTED"))
                return "fixture signer"
            result = sign_binary(binary, "windows/amd64", dict(identity="EXPECTED", sign=["signer", "{file}"]), root / "evidence", run)
            self.assertEqual(calls[0], ["signer", str(binary.resolve())])
            self.assertEqual(result["verification"], "native_valid")
            for status, identity in (("NotSigned", "EXPECTED"), ("Valid", "OTHER")):
                with self.assertRaises(ValueError):
                    verify_native(binary, "windows/amd64", "EXPECTED", root, lambda *args: json.dumps(dict(status=status, identity=identity)))

    @patch("signing.platform.system", return_value="Linux")
    def test_cross_platform_build_cannot_claim_native_signature_verification(self, *_):
        with self.assertRaises(ValueError):
            verify_native(Path("fixture"), "darwin/arm64", "TEAM", Path("evidence"))
