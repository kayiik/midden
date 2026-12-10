"""Model connection UI checks against the synthetic host, not live inference.

Connections come from the roster Midden reports; the browser does not invent providers.
Keyless services are not offered as API-key connections.
No auth endpoint is provided by this fixture.
"""

from playwright.sync_api import expect

from test_frontend import COMPA_VERSION, BrowserCase


class CompaTests(BrowserCase):
    def test_provider_priority_search_and_filters_never_invent_providers(self):
        def provider(provider_id, label, endpoint="https://provider.invalid/v1", base_url=False):
            return dict(id=provider_id, label=label, defaultEndpoint=endpoint,
                        requiresApiKey=True, requiresBaseUrl=base_url, keyless=False)

        self.host.roster = [
            provider("custom_anthropic", "Custom Anthropic", base_url=True),
            provider("ollama", "Ollama", "http://127.0.0.1:11434"),
            provider("loopback-two", "Loopback Two", "http://127.0.0.2:11434"),
            provider("openai", "OpenAI"),
            provider("anthropic", "Anthropic"),
            provider("custom_openai", "Custom OpenAI", "https://custom.invalid/v1", True),
        ]
        self.open("#/models")
        cards = self.page.locator(".prov-card")
        expect(cards).to_have_count(6)

        labels = cards.evaluate_all("(nodes) => nodes.map(node => node.querySelector('.provider-label').textContent)")
        self.assertEqual(labels, ["Anthropic", "OpenAI", "Ollama", "Custom OpenAI", "Custom Anthropic", "Loopback Two"])

        search = self.page.get_by_label("Filter providers", exact=True)
        search.fill("Oll")
        expect(cards.filter(has_text="Ollama")).to_be_visible()
        expect(cards.locator('[data-provider="anthropic"]')).to_be_hidden()

        search.fill("")
        self.page.get_by_role("button", name="Custom", exact=True).click()
        expect(cards.filter(has_text="Custom OpenAI")).to_be_visible()
        expect(cards.filter(has_text="Custom Anthropic")).to_be_visible()
        expect(cards.filter(has_text="Ollama")).to_be_hidden()
        self.page.get_by_role("button", name="Local", exact=True).click()
        expect(self.page.locator('.prov-card[data-provider="loopback-two"]')).to_be_visible()
        expect(self.page.locator('.prov-card[data-provider="ollama"]')).to_be_visible()
    def connections(self):
        return [call[2] for call in self.host.calls if call[:2] == ("POST", "/api/models/instances")]

    def test_released_kernel_name_and_runtime_notice(self):
        self.open()
        expect(self.page.locator("#versions")).to_contain_text(f"powered by Compa {COMPA_VERSION}")
        expect(self.page.locator("#versions")).not_to_contain_text("candidate")
        expect(self.page.locator("#appNotice")).to_contain_text("not an OS sandbox")

    def test_supported_api_key_connections_keep_identity_and_allow_official_endpoint(self):
        self.host.roster.append(dict(id="free_service", label="Free service", defaultEndpoint="https://free.invalid/v1",
                                     requiresApiKey=False, requiresBaseUrl=False, keyless=True))
        self.open("#/models")
        cards = self.page.locator(".prov-card")
        expect(cards).to_have_count(2)
        expect(cards.filter(has_text="Free service")).to_have_count(0)
        for provider, label in (("openai", "OpenAI"), ("anthropic", "Anthropic")):
            with self.subTest(provider=provider):
                cards.filter(has_text=label).get_by_role("button", name="Connect", exact=True).click()
                dialog = self.page.get_by_role("dialog", name=f"Connect {label}")
                expect(dialog.get_by_label("Address")).to_have_value(f"https://{provider}.invalid/v1")
                dialog.get_by_label("API key").fill("synthetic-key-only")
                with self.api_response("POST", "/api/models/instances"):
                    dialog.get_by_role("button", name="Connect", exact=True).click()
                expect(dialog).to_have_count(0)
                expect(cards.filter(has_text=label)).to_contain_text("connected")
                self.assertEqual(self.connections()[-1], {"providerKind": provider, "apiKey": "synthetic-key-only"})
        self.assertNotIn("synthetic-key-only", self.page.evaluate("JSON.stringify([localStorage, sessionStorage])"))
        self.screenshot("compa-models.png")
