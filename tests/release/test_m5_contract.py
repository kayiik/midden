"""Freeze and release-boundary checks for the v0.1.0 contract."""
import json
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

    def test_release_notes_declare_harness_versions_and_upgrade_path(self):
        notes = (ROOT / "docs" / "releases" / "v0.1.0.md").read_text(encoding="utf-8")
        for expected in ("Claude Code", "GitHub Copilot CLI", "OpenCode", "Codex CLI", "v0.0.4", "midden-proxy"):
            self.assertIn(expected, notes)

    def test_committed_eval_delta_exists_and_is_measurable(self):
        delta_path = ROOT / "docs" / "eval" / "v0.1.0-eval-delta.json"
        data = json.loads(delta_path.read_text(encoding="utf-8"))
        self.assertEqual(data["schema"], "midden.eval-delta/v1")
        self.assertTrue(data["valid"])
        names = {item["feature"] for item in data["features"]}
        self.assertEqual(names, {"context-packs", "midden-proxy"})
        for item in data["features"]:
            self.assertTrue(item["measurable"])


if __name__ == "__main__":
    unittest.main()
