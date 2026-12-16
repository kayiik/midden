"""Local delivery contracts shared by the installed skill files."""
from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parents[2]
BUNDLES = ROOT / "bundles"
SKILLS = ("investigation", "article", "presentation", "long-form", "short-form", "report", "lessons", "teaching", "media")


class CreationContractTests(unittest.TestCase):
    def test_all_skills_have_discoverable_metadata_and_final_sharing_guidance(self):
        for name in SKILLS:
            with self.subTest(skill=name):
                path = BUNDLES / name / "SKILL.md"
                text = path.read_text(encoding="utf-8")
                self.assertTrue(text.startswith("---\nname: midden-" + name + "\n"))
                self.assertRegex(text, r"(?m)^description: .{20,}$")
                self.assertIn("../midden-shared/creation.md", text)
                self.assertIn("midden share-safe", text)
                for target in re.findall(r"\]\(([^)]+)\)", text):
                    if "://" not in target and not target.startswith("#"):
                        self.assertTrue((path.parent / target.split("#")[0]).is_file(), f"missing reference: {name}: {target}")

    def test_lessons_require_counterevidence_scope_and_success_checks(self):
        text = (BUNDLES / "lessons" / "SKILL.md").read_text(encoding="utf-8")
        for requirement in ("distinct sessions", "failed alternative", "one-off project fact", "Trigger and scope", "success checks", "not install"):
            self.assertIn(requirement.lower(), text.lower())
        self.assertIn("draft", text)

    def test_shared_workflow_orders_receipts_before_final_sharing_check(self):
        text = (BUNDLES / "midden-shared" / "creation.md").read_text(encoding="utf-8")
        self.assertLess(text.index("midden receipt article.md"), text.index("midden share-safe article.md"))
        self.assertIn("midden.deliverables/v1", text)
        self.assertIn("evidence pack", text)


if __name__ == "__main__":
    unittest.main()
