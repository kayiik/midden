"""Batched desktop/mobile evidence for the studio's incumbent-system extension."""
from playwright.sync_api import expect
import re

from test_frontend import BrowserCase


class StudioVisualReview(BrowserCase):
    def setUp(self):
        super().setUp()
        self.page.set_default_timeout(5000)

    def test_studio_views_reflow_and_capture_together(self):
        self.host.contents.update({"article.md": "# A recorded correction\n\nThe source reports that explicit presence checks fixed the importer.\n\n## Sources\n\nSee sources/importer-corrections.",
                                   "versions/saved/article.md": "# Earlier draft\n\nThe original approach omitted zero values; this draft predates the recorded correction."})
        self.original_files = dict(self.host.contents)
        collection = dict(path="sources/importer-corrections", record_count=12, source_count=3)
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[collection])
        self.host.routes["GET", "/api/capabilities"] = lambda *_: dict(models=[
            dict(target="synthetic/chat", label="Synthetic chat", surfaces=["chat_completions"], ready=True),
            dict(target="synthetic/speech", label="Synthetic reading service", surfaces=["audio_speech"], ready=True),
        ], basis="Synthetic declaration fixtures; not a live generation check")
        self.host.routes["GET", "/api/core/usage-summary"] = lambda *_: dict(rows=[
            dict(project="example/importer", week="2026-10-12", tool="claude", model="synthetic-model", calls=8, input_tokens=12500, output_tokens=2100, usd=0, calls_without_cost=0),
            dict(project="example/importer", week="undated", tool="codex", model="synthetic-model", calls=2, input_tokens=1200, output_tokens=400, calls_without_cost=2),
        ], total=2, sessions_scanned=3, sessions_without_usage=1, partial=False)
        self.host.routes["GET", "/api/studio/project"] = lambda *_: dict(sessions=dict(sessions=[
            dict(tool="claude", id="fixture-one", title="Correct the importer presence checks", repo="example/importer"),
            dict(tool="codex", id="fixture-two", title="Record the regression and outcome", repo="example/importer"),
        ]), collections=[collection["path"]], outputs=[dict(path="article.md", kind="article", receipt="article.receipt.json", sources=collection["path"]),
                                                      dict(path="lessons.md", kind="lessons", sources=collection["path"])], partial=False,
            basis="Synthetic project fixture. Associations use exact source IDs and saved manifests.")
        self.host.routes["GET", "/api/jobs"] = lambda *_: dict(kernel_state="ready", notice="Synthetic schedule fixture. Jobs run while the App's kernel runs.", jobs=[
            dict(id="fixture-job", name="Weekly importer digest", enabled=True, schedule=dict(kind="cron", expr="0 9 * * 1", tz="UTC"),
                 payload=dict(to="web:s1", message="Summarise the selected evidence.", channel="web"), state=dict(nextRunAtMs=1792390800000)),
        ])
        for width, height, size in ((1440, 960, "desktop"), (390, 844, "mobile")):
            self.page.set_viewport_size(dict(width=width, height=height))
            for route, heading in (("studio", "Create from your recorded work"), ("project", "Project work"),
                                   ("usage", "Recorded usage"), ("capabilities", "Capabilities and voice"), ("jobs", "Scheduled reports")):
                self.open("#/" + route)
                expect(self.page.get_by_role("heading", name=heading, exact=True)).to_be_visible()
                if route == "studio":
                    self.page.get_by_label("What would you like to make?", exact=True).select_option("article")
                    self.page.get_by_label("Source collection", exact=True).select_option(collection["path"])
                    expect(self.page.get_by_role("button", name="Prepare conversation", exact=True)).to_be_enabled()
                elif route == "project":
                    expect(self.page.get_by_role("link", name="article.md", exact=True)).to_be_visible()
                elif route == "usage":
                    expect(self.page.get_by_role("row").filter(has_text="example/importer")).to_have_count(2)
                elif route == "capabilities":
                    expect(self.page.get_by_role("cell", name="Synthetic chat", exact=False)).to_be_visible()
                else:
                    expect(self.page.get_by_role("button", name="Queue run now", exact=True)).to_be_visible()
                self.assertTrue(self.fits_width(), f"horizontal overflow: {route}/{size}")
                if size == "mobile":
                    heading_box = self.page.get_by_role("heading", name=heading, exact=True).bounding_box()
                    navigation_box = self.page.get_by_role("navigation", name="Main").bounding_box()
                    self.assertGreaterEqual(heading_box["y"], navigation_box["y"] + navigation_box["height"] - 1)
                    active = self.page.locator('nav.side a[aria-current="page"]').bounding_box()
                    self.assertGreaterEqual(active["x"], 0)
                    self.assertLessEqual(active["x"] + active["width"], width + 1)
                self.screenshot(f"{route}-{size}.png")
            self.open("#/files")
            self.page.get_by_role("button", name=re.compile(r"^article\.md\s")).click()
            if not self.page.locator("#revisionPanel details").evaluate("element => element.open"):
                self.page.get_by_text("Revisions, receipts and sharing review", exact=True).click()
            self.page.get_by_label("Compare with", exact=True).select_option("versions/saved/article.md")
            self.page.get_by_role("button", name="Compare side by side", exact=True).click()
            expect(self.page.locator(".revision-grid")).to_contain_text("Earlier draft")
            self.page.locator(".revision-grid").scroll_into_view_if_needed()
            self.assertTrue(self.fits_width(), "comparison overflow: " + size)
            self.assertTrue(self.page.locator(".revision-grid .quiet").evaluate_all("nodes => nodes.every(node => node.scrollWidth <= node.clientWidth)"), "fingerprints escape their comparison columns")
            self.screenshot(f"comparison-{size}.png")
