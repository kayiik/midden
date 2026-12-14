"""Search selection and bounded ranking in the Sessions screen."""
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect

from test_frontend import BrowserCase


class SearchTests(BrowserCase):
    def test_failed_inventory_is_not_an_empty_history(self):
        self.host.failures["GET", "/api/core/sessions"] = "Recorded work could not be read"
        self.open("#/sessions")
        view = self.page.locator("#view-sessions")
        expect(view.get_by_role("alert")).to_contain_text("Recorded work could not be read")
        expect(view).not_to_contain_text("No sessions in this range")
        del self.host.failures["GET", "/api/core/sessions"]
        self.host.routes["GET", "/api/core/sessions"] = lambda *_: dict(
            sessions=[], total=0, excluded_noise=0, offset=0, stores_read=["copilot"],
            warnings=["One session was skipped"], partial=True)
        view.get_by_role("button", name="Apply", exact=True).click()
        expect(view).to_contain_text("One session was skipped")
        expect(view).to_contain_text("Copilot CLI")

    def test_failed_search_is_not_no_matches(self):
        self.host.failures["GET", "/api/core/find"] = "The store is unavailable"
        self.open("#/sessions")
        self.page.get_by_label("Find text across sessions", exact=True).fill("the correction")
        self.page.get_by_role("button", name="Find", exact=True).click()
        view = self.page.locator("#view-sessions")
        expect(view.get_by_role("alert")).to_contain_text("The store is unavailable")
        expect(view).not_to_contain_text("No matches")

    def test_session_titles_are_real_links_without_row_tab_stops(self):
        session = dict(id="fixture", tool="claude", dir="/synthetic/work", title="Synthetic title",
                       created="2026-10-01T00:00:00Z", updated="2026-10-02T00:00:00Z", turns=3, bytes=400)
        self.host.routes["GET", "/api/core/sessions"] = lambda *_: dict(
            sessions=[session], total=1, matched=1, excluded_noise=0, offset=0,
            stores_read=["claude"], warnings=[], partial=False)
        self.open("#/sessions")
        link = self.page.get_by_role("link", name="Synthetic title", exact=True)
        expect(link).to_have_attribute("href", "#/sessions/claude/fixture")
        row = self.page.locator("table.sessions tbody tr")
        self.assertEqual(row.evaluate("node => node.getAttribute('tabindex')"), None)

    def test_dynamic_harness_options_preserve_the_selected_tool(self):
        self.host.harnesses["gemini"] = "Gemini CLI"
        self.host.routes["GET", "/api/core/sessions"] = lambda *_: dict(
            sessions=[], total=0, matched=0, excluded_noise=0, offset=0,
            stores_read=["gemini", "opencode"], warnings=[], partial=False)
        self.open("#/sessions")
        tool = self.page.get_by_label("Tool", exact=True)
        tool.select_option("gemini")
        expect(tool).to_have_value("gemini")
        expect(tool.locator('option[value="gemini"]')).to_have_text("Gemini CLI")
        expect(tool.locator('option[value="opencode"]')).to_have_text("OpenCode")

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
