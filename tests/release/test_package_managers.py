import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
from package_managers import generate
from release_contract import TARGETS, archive_name, release_tsv


class PackageManagerTests(unittest.TestCase):
    def fixture(self, root):
        root.mkdir()
        entries, checksums = [], []
        for target in TARGETS:
            name = archive_name("core", "0.0.0-test", target)
            data = ("synthetic archive " + target).encode()
            (root / name).write_bytes(data)
            checksums.append(hashlib.sha256(data).hexdigest() + "  " + name)
            entries.append(("core", target, name, {"midden.exe" if target.startswith("windows/") else "midden": "a" * 64}))
        (root / "manifest.tsv").write_text(release_tsv("0.0.0-test", "a" * 40, entries, []), encoding="utf-8")
        (root / "SHA256SUMS").write_text("\n".join(checksums) + "\n", encoding="utf-8")

    def test_definitions_use_actual_target_archive_hashes_and_remain_local(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory); self.fixture(root / "release")
            plan = generate(root / "release", root / "packages")
            self.assertEqual(plan["product"], "core")
            self.assertEqual(set(plan["managers"]), {"winget", "scoop", "homebrew"})
            scoop = json.loads((root / "packages/scoop/midden-core.json").read_text())
            name = archive_name("core", "0.0.0-test", "windows/amd64")
            self.assertEqual(scoop["architecture"]["64bit"]["hash"], hashlib.sha256((root / "release" / name).read_bytes()).hexdigest())
            self.assertIn("midden.exe", (root / "packages/winget/kayiik.MiddenCore.yaml").read_text())
            self.assertIn('bin.install "midden"', (root / "packages/homebrew/midden-core.rb").read_text())
            with self.assertRaises(ValueError):
                generate(root / "release", root / "packages")

    def test_tampering_or_credential_bearing_download_urls_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory); self.fixture(root / "release")
            with self.assertRaises(ValueError):
                generate(root / "release", root / "packages", base_url="https://user:secret@example.invalid/")
            (root / "release" / archive_name("core", "0.0.0-test", "linux/amd64")).write_bytes(b"changed")
            with self.assertRaises(ValueError):
                generate(root / "release", root / "packages")
