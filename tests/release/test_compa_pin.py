"""The App's pinned compa-kernel: every target, its files and the notice line naming Compa."""
from pathlib import Path
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
import release_contract as contract  # noqa: E402


class CompaPinTests(unittest.TestCase):
    def test_every_target_takes_the_kernel_and_compas_license_and_notice(self):
        self.assertEqual(set(contract.COMPA_ARCHIVES), set(contract.TARGETS))
        for target in contract.TARGETS:
            with self.subTest(target=target):
                asset, archive_digest, kernel_digest = contract.COMPA_ARCHIVES[target]
                system, arch = target.split("/")
                suffix = ".zip" if system == "windows" else ".tar.gz"
                self.assertEqual(asset, f"compa_{contract.COMPA_VERSION}_{system}_{arch}{suffix}")
                self.assertTrue(contract.HASH.fullmatch(archive_digest) and contract.HASH.fullmatch(kernel_digest))
                members = contract.compa_members(target)
                executable = ".exe" if system == "windows" else ""
                self.assertEqual([name for _, name, _ in members],
                                 [f"app/compa-kernel{executable}", "app/compa/LICENSE", "app/compa/NOTICE"])
                self.assertEqual(members[0][0], f"compa-kernel{executable}")
                for _, name, digest in members:
                    contract.safe_member(name)
                    self.assertTrue(contract.HASH.fullmatch(digest))
                    self.assertFalse(name.startswith("app/tools/"), "the installer owns app/tools")
                contract.validate_member_set([name for _, name, _ in members] + ["midden-ui" + executable, "app/LICENSE"])

    def test_the_kernel_comes_from_compas_own_release(self):
        self.assertEqual(contract.COMPA_RELEASE, f"https://github.com/kayiik/compa/releases/download/v{contract.COMPA_VERSION}/")
        self.assertEqual(len({digest for _, _, digest in (contract.compa_members(t)[0] for t in contract.TARGETS)}),
                         len(contract.TARGETS), "each target has its own kernel")

    def test_the_notice_names_compa_in_one_line(self):
        text = (contract.COMPA_NOTICE + contract.PANDOC_NOTICE).encode("utf-8")
        self.assertEqual(contract.stray_kayiik_lines(text), [])
        self.assertIn(f"\nCompa \u2014 https://github.com/kayiik/compa \u2014 MIT License\n", contract.COMPA_NOTICE)
        self.assertIn(f"compa-kernel {contract.COMPA_VERSION}", contract.COMPA_NOTICE)

    def test_the_notice_says_the_kernel_is_distributed_under_the_gpl_with_its_source(self):
        # compa-kernel links go.mau.fi/libsignal (GPL-3.0).
        self.assertIn("compa-kernel is distributed under the GPL-3.0", contract.COMPA_NOTICE)
        self.assertIn(f"Its source is the v{contract.COMPA_VERSION} tag of Compa's repository", contract.COMPA_NOTICE)

    def test_the_app_compiles_the_kernels_versions_of_the_modules_they_share(self):
        app = {("github.com/kayiik/llmgw-core", "v0.0.1", "a"), ("github.com/kayiik/llm-translate", "v0.0.1", "b"),
               ("golang.org/x/sys", "v0.40.0", "c")}
        kernel = {("github.com/kayiik/llmgw-core", "v0.0.1", "d"), ("github.com/kayiik/llm-translate", "v0.0.1", "e"),
                  ("golang.org/x/sys", "v0.48.0", "f"), ("github.com/kayiik/llm-provider-auth", "v0.0.2", "g")}
        # Other modules may differ; a module only one of them compiles in is not compared.
        self.assertEqual(contract.kernel_version_skew(app, kernel), [])
        kernel = {module for module in kernel if module[0] != "github.com/kayiik/llmgw-core"} | {("github.com/kayiik/llmgw-core", "v0.0.3", "d")}
        self.assertEqual(contract.kernel_version_skew(app, kernel), [("github.com/kayiik/llmgw-core", "v0.0.1", "v0.0.3")])


if __name__ == "__main__":
    unittest.main()
