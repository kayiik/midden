"""Freeze and release-boundary checks for the M5 contract."""
from pathlib import Path
import unittest


ROOT = Path(__file__).resolve().parents[2]


class M5ContractTests(unittest.TestCase):
    def test_v1_contract_freeze_names_the_public_schemas(self):
        text = (ROOT / "docs" / "contracts" / "v0.1.md").read_text(encoding="utf-8")
        for schema in (
            "midden.collection/v1",
            "midden.receipt/v1",
            "midden.source-view/v1",
            "midden.replay/v1",
            "midden.signing/v1",
            "midden.context-pack/v1",
            "midden.corpus/v1",
        ):
            self.assertIn(schema, text)

    def test_release_notes_and_demo_are_not_false_publication_claims(self):
        notes = (ROOT / "docs" / "releases" / "v0.1.0.md").read_text(encoding="utf-8")
        demo = (ROOT / "docs" / "releases" / "v0.1.0-90-second-demo.md").read_text(encoding="utf-8")
        self.assertIn("Draft only", notes)
        self.assertIn("does not claim publication", notes)
        self.assertIn("UAT", notes)
        self.assertIn("independent UAT", demo)

    def test_independent_verdict_is_pending_and_not_author_signed(self):
        verdict = (ROOT / "docs" / "uat" / "v0.1.0-verdict.md").read_text(encoding="utf-8")
        self.assertIn("Status: pending", verdict)
        self.assertIn("did not author", verdict)
        self.assertIn("Signing identity", verdict)


if __name__ == "__main__":
    unittest.main()
