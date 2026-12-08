"""Real local diagram rendering. No model or original session is involved."""
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET


ROOT = Path(__file__).resolve().parents[2]
CONFIG = ROOT / "bundles/media/templates/mermaid.json"
RENDERER = ROOT / "bundles/media/render_diagram.mjs"


class MermaidRenderTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        script = os.environ.get("MIDDEN_TEST_MERMAID_CLI")
        if not script:
            raise unittest.SkipTest("explicit local Mermaid CLI required for diagram acceptance")
        cls.script = Path(script)
        if not cls.script.is_file() or not shutil.which("node"):
            raise RuntimeError("Configured Mermaid CLI/Node is unavailable")
        cls.browser = os.environ.get("MIDDEN_TEST_BROWSER")
        if not cls.browser or not Path(cls.browser).is_file():
            raise RuntimeError("Diagram acceptance requires an explicit installed browser")
        package=json.loads((cls.script.parent.parent/"package.json").read_text(encoding="utf-8"))
        cls.font_args=["--no-font-embed"] if int(package["version"].split(".")[0])>=12 else []

    def test_mermaid_renders_local_svg_and_decodable_png(self):
        with tempfile.TemporaryDirectory(prefix="midden-diagram-") as scratch:
            root = Path(os.environ.get("MIDDEN_CHECK_ARTIFACTS", scratch)) / "diagram"
            root.mkdir(parents=True)
            source = root / "correction.mmd"
            source.write_text('flowchart LR\n A[Recorded attempt] --> B[Recorded correction]\n B --> C[Reported outcome]\n B -. Assumption .-> D[Proposed reusable practice]\n', encoding="utf-8")
            for extension in ("svg", "png"):
                output = root / ("correction." + extension)
                log_path = root / ("render-" + extension + ".log")
                with log_path.open("wb") as log:
                    try:
                        result = subprocess.run([shutil.which("node"),str(RENDERER),"--input",str(source),"--out",str(output),
                                                 "--config",str(CONFIG),"--mermaid-cli",str(self.script),"--browser",self.browser,"--fixture-browser"],
                                                cwd=root, stdin=subprocess.DEVNULL, stdout=log, stderr=log, timeout=110)
                    except subprocess.TimeoutExpired:
                        self.fail("Mermaid " + extension + " exceeded 110s: " + log_path.read_text(encoding="utf-8", errors="replace")[-4000:])
                self.assertEqual(result.returncode, 0, log_path.read_text(encoding="utf-8", errors="replace")[-4000:])
                self.assertTrue(output.is_file())
                if extension == "svg":
                    svg = ET.parse(output).getroot()
                    self.assertTrue(svg.tag.endswith("svg"))
                    tags = {element.tag.rsplit("}", 1)[-1] for element in svg.iter()}
                    self.assertNotIn("script", tags)
                    self.assertNotIn("foreignObject", tags)
                    text = " ".join(" ".join(" ".join(element.itertext()) for element in svg.iter()
                                             if element.tag.rsplit("}", 1)[-1] == "text").split())
                    for phrase in ("Recorded correction", "Reported outcome", "Assumption"):
                        self.assertIn(phrase, text)
                else:
                    data = output.read_bytes()
                    self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
                    width, height = struct.unpack(">II", data[16:24])
                    self.assertGreater(width, 300)
                    self.assertGreater(height, 100)
                    self.assertIsNotNone(shutil.which("ffmpeg"), "FFmpeg required to decode diagram fixture")
                    decoded = subprocess.run(["ffmpeg", "-v", "error", "-i", str(output), "-f", "null", "-"],
                                             capture_output=True, text=True, timeout=15)
                    self.assertEqual(decoded.returncode, 0, decoded.stderr)


if __name__ == "__main__":
    unittest.main()
