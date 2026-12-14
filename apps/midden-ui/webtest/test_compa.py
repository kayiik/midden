"""Model connection UI checks against the synthetic host, not live inference.

Connections come from the roster Midden reports; the browser does not invent providers.
Keyless services are not offered as API-key connections.
No auth endpoint is provided by this fixture.
"""

from playwright.sync_api import expect

from test_frontend import COMPA_VERSION, BrowserCase


class CompaTests(BrowserCase):
    def free_setup(self, default=""):
        self.host.model.update(configured=bool(default), defaultModel=default, summary=default)
        def connect(_handler, _body):
            self.host.instances.append(dict(id="keyless", source="free", state="enabled", credentialReady=True,
                                            label="Public test service", models=[dict(id="example")], checks={}))
            if not default:
                self.host.model.update(configured=True, defaultModel="keyless/example", summary="keyless/example")
            return dict(state=self.host.model_state(),
                        outcomes=[dict(instanceId="keyless", status="answers_text", models=1, label="Public test service")])
        self.host.routes["POST", "/api/models/free"] = connect

    def test_keyless_first_run_checks_default_and_returns_to_unsent_draft(self):
        self.free_setup()
        def check(_handler, body):
            self.host.instances[-1]["checks"][body["model"]] = dict(status="tested")
            return dict(status="tested", message="Synthetic tool check passed.")
        self.host.routes["POST", "/api/models/instances/keyless/check"] = check
        self.open()
        self.page.locator("#message").fill("What did we decide?")
        self.page.locator("#setupModel").click()
        free = self.page.get_by_role("button", name="Try free models")
        expect(self.page.locator("#view-models")).to_contain_text("session text")
        free.click()
        expect(self.page.get_by_role("link", name="Return to chat")).to_be_visible()
        self.page.set_viewport_size({"width": 390, "height": 844})
        self.assertTrue(self.fits_width())
        self.screenshot("keyless-ready-mobile.png")
        self.page.get_by_role("link", name="Return to chat").click()
        expect(self.page.locator("#message")).to_have_value("What did we decide?")
        expect(self.page.locator("#send")).to_be_enabled()
        self.assertEqual([c[2] for c in self.host.calls if c[1].endswith("/keyless/check")], [{"model": "example"}])
        self.assert_no_api_calls("POST", "/api/sessions/s1/turn")

    def test_free_results_preserve_existing_selection_and_do_not_probe_it(self):
        self.free_setup("synthetic/synthetic-model")
        self.open("#/models")
        self.page.get_by_role("button", name="Try free models").click()
        expect(self.page.locator("#view-models")).to_contain_text("Answers text")
        expect(self.page.get_by_label("Default model", exact=True)).to_have_value("synthetic/synthetic-model")
        self.assertFalse(any(c[1].endswith("/check") for c in self.host.calls))

    def test_failed_keyless_check_is_actionable_without_selecting_a_broken_model(self):
        self.free_setup()
        def check(_handler, body):
            self.host.instances[-1]["checks"][body["model"]] = dict(status="failed", message="Provider busy (HTTP 429)")
            self.host.model["freeCheck"] = "failed"
            return dict(status="failed", message="Provider busy (HTTP 429)")
        self.host.routes["POST", "/api/models/instances/keyless/check"] = check
        self.open("#/models")
        self.page.get_by_role("button", name="Try free models").click()
        expect(self.page.locator("#view-models")).to_contain_text("HTTP 429")
        expect(self.page.get_by_role("button", name="Check again")).to_be_enabled()
        expect(self.page.get_by_label("Default model", exact=True).locator('option[value="keyless/example"]')).to_have_js_property("disabled", True)
        expect(self.page.get_by_role("button", name="Use as default", exact=True).first).to_be_disabled()
        self.screenshot("keyless-failure.png")
        self.nav("Assistant").click()
        self.page.locator("#message").fill("Not yet.")
        expect(self.page.locator("#turnStatus")).not_to_have_text("Ready")
        expect(self.page.locator("#send")).to_be_disabled()
        expect(self.page.locator("#modelSetupNotice")).to_contain_text("tool check")
        self.page.locator("#setupModel").click()
        def recheck(_handler, body):
            self.host.instances[-1]["checks"][body["model"]] = dict(status="tested")
            self.host.model["freeCheck"] = "tested"
            return dict(status="tested", message="Tool check succeeded.")
        self.host.routes["POST", "/api/models/instances/keyless/check"] = recheck
        self.page.get_by_role("button", name="Check again").click()
        self.page.get_by_role("link", name="Return to chat").click()
        expect(self.page.locator("#message")).to_have_value("Not yet.")
        expect(self.page.locator("#send")).to_be_enabled()
        self.assert_no_api_calls("POST", "/api/sessions/s1/turn")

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
