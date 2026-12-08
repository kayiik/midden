"""Writer compatibility metadata shown by the Sessions screen."""
from playwright.sync_api import expect

from test_frontend import BrowserCase


class CompatibilityTests(BrowserCase):
    def test_session_writer_version_and_warning_are_visible(self):
        warning = "codex session fixture was written by untested agent version 0.163.0; tested with 0.147.0 to 0.162.1."
        session = dict(id="fixture", tool="codex", dir="/synthetic/work", title="Synthetic compatibility record",
                       created="2026-10-01T00:00:00Z", updated="2026-10-02T00:00:00Z", turns=3, bytes=400,
                       version="0.163.0", version_status="untested", version_warning=warning)
        self.host.routes["GET", "/api/core/sessions"] = lambda *_: dict(
            sessions=[session], total=1, matched=1, excluded_noise=0, offset=0, stores_read=["codex"], warnings=[], partial=False)
        self.host.routes["GET", "/api/core/show"] = lambda *_: session
        self.host.routes["GET", "/api/core/usage"] = lambda *_: dict(input_tokens=1, output_tokens=2)
        self.host.routes["GET", "/api/core/brief"] = lambda *_: dict(recent=[])
        self.open("#/sessions")
        self.page.get_by_text("Synthetic compatibility record", exact=True).click()
        expect(self.page.locator(".facts")).to_contain_text("Writer version")
        expect(self.page.locator(".facts")).to_contain_text("0.163.0")
        expect(self.page.get_by_role("note").filter(has_text="untested agent version")).to_have_text(warning)
