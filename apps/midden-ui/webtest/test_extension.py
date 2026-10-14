"""The Models page's extension service and tool checks, against the synthetic host.

The host stands in for the App and the service: it answers with the providers
a service declares, as the App reports them. No service or model runs.
"""

from playwright.sync_api import expect

from test_frontend import BrowserCase


PROVIDERS = [
    dict(instanceId="ext-signin", provider="signin", name="Signs in", credential="oauth", ready=False, signInMethods=["device", "manual"]),
    dict(instanceId="ext-token", provider="token", name="Takes a token", credential="token", ready=False, signInMethods=[]),
    dict(instanceId="ext-ready", provider="ready", name="Ready one", credential="none", ready=True, signInMethods=[]),
]


class ExtensionTests(BrowserCase):
    def section(self):
        return self.page.locator("section.section").filter(has=self.page.get_by_role("heading", name="From an extension service"))

    def test_the_services_providers_and_their_sign_in_show_whenever_it_is_connected(self):
        self.host.extension = dict(url="http://127.0.0.1:18888", connected=True)
        self.host.routes["GET", "/api/models/extension"] = lambda *_: dict(connected=True, providers=PROVIDERS, added=["Provider G"])
        self.open("#/models")
        section = self.section()
        expect(section.locator("li.ext")).to_have_count(3)
        signin = section.locator("li.ext").filter(has_text="Signs in")
        expect(signin).to_contain_text("Sign-in needed")
        expect(signin.get_by_role("button", name="Sign in (device code)")).to_be_visible()
        expect(signin.get_by_role("button", name="Sign in (paste code)")).to_be_visible()
        expect(section.locator("li.ext").filter(has_text="Takes a token").get_by_label("Token for Takes a token")).to_be_visible()
        expect(section.locator("li.ext").filter(has_text="Ready one")).to_contain_text("Ready")
        expect(section).to_contain_text("The service now also offers Provider G. Choose Reconnect to add it.")
        # Coming back to Models asks again; a service that doesn't answer
        # shows the providers Midden keeps, and why.
        self.nav("Sessions").click()
        self.host.routes["GET", "/api/models/extension"] = lambda *_: dict(
            connected=True, providers=PROVIDERS[2:], error="could not reach the extension service: connection refused")
        with self.api_response("GET", "/api/models/extension"):
            self.nav("Models").click()
        expect(section.locator("li.ext")).to_have_count(1)
        expect(section.locator(".error")).to_contain_text("The service didn't answer")
        expect(section.locator(".error")).to_contain_text("connection refused")
        expect(section).not_to_contain_text("Provider G")

    def test_no_listing_is_asked_for_while_no_service_is_connected(self):
        self.open("#/models")
        expect(self.section().get_by_role("button", name="Connect", exact=True)).to_be_visible()
        self.assert_no_api_calls("GET", "/api/models/extension")

    def test_a_failed_tool_check_says_why_beside_its_model(self):
        refused = ("synthetic/synthetic-model: the provider refused the request the assistant's turns send, so turns on "
                   "this model fail the same way (HTTP 400): Unsupported parameter: max_tokens")
        self.host.routes["POST", "/api/models/instances/synthetic/check"] = lambda *_: dict(
            status="failed", message=refused.split(": ", 1)[1])
        self.open("#/models")
        card = self.page.locator(".card.instance").filter(has_text="Synthetic service")
        card.locator("summary").click()
        with self.api_response("POST", "/api/models/instances/synthetic/check"):
            card.locator(".model-row").filter(has_text="synthetic-model").first.get_by_role("button", name="Test tool calling").click()
        expect(card.get_by_role("alert")).to_have_text(refused)
