"""Search selection and bounded ranking in the Sessions screen."""
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect

from test_frontend import BrowserCase


class SearchTests(BrowserCase):
    def test_find_uses_the_selected_source_scope_and_reports_omitted_hits(self):
        self.host.routes["GET", "/api/core/find"] = lambda *_: dict(hits=[], scanned=2, skipped=0, omitted=4, matched=4, truncated=False)
        self.open("#/sessions")
        self.page.get_by_label("Tool", exact=True).select_option("opencode")
        self.page.get_by_label("Workspace contains", exact=True).fill("synthetic-work")
        with self.api_response("GET", "/api/core/sessions"):
            self.page.get_by_label("Include automated").check()
        self.page.get_by_label("Find text across sessions", exact=True).fill("release pipeline")
        with self.page.expect_request(lambda r: urlsplit(r.url).path == "/api/core/find") as sent:
            self.page.get_by_role("button", name="Find", exact=True).click()
        query = parse_qs(urlsplit(sent.value.url).query)
        self.assertEqual(query["tool"], ["opencode"])
        self.assertEqual(query["workspace"], ["synthetic-work"])
        self.assertEqual(query["all"], ["1"])
        expect(self.page.locator(".hits")).to_contain_text("ranked")
        expect(self.page.locator(".hits")).to_contain_text("4 additional matches omitted")
