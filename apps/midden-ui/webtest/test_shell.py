"""Journey shell checks against the synthetic host, not live core or kernel work.

Covers hash routes and the default view, navigation state, the model chip,
footer versions, deep links and the composer's separate context tray.
"""

import re

from playwright.sync_api import expect

from test_frontend import COMPA_VERSION, BrowserCase


VIEWS = ("studio", "project", "usage", "capabilities", "jobs", "sessions", "evidence", "sources", "files", "assistant", "models")
COLLECTION = dict(path="sources/synthetic", record_count=3, source_count=1, asset_count=0,
                  records_digest="c" * 64, warnings=[])
ARTICLE = "Write an article from the selected evidence, with editable source, citations and the final checks."
CONTEXT = "Context selected in Midden:\n- Collection: sources/synthetic · sha256:" + ("c" * 64)


class ShellTests(BrowserCase):
    def shows_only(self, name):
        for view in VIEWS:
            section = self.page.locator(f"#view-{view}")
            if view == name:
                expect(section).to_be_visible()
            else:
                expect(section).to_be_hidden()

    def test_default_route_starts_in_chat_and_keeps_offline_inspection_available(self):
        self.host.sessions.clear()
        self.host.model.update(configured=False, defaultModel="", summary="")
        self.open("")
        self.shows_only("assistant")
        expect(self.nav("Assistant")).to_have_attribute("aria-current", "page")
        self.page.get_by_label("Message", exact=True).fill("A question for later")
        expect(self.page.locator("#send")).to_be_disabled()
        expect(self.page.locator("#setupModel")).to_be_visible()
        self.page.locator("#welcome").get_by_role("link", name="Browse sessions offline").click()
        self.shows_only("sessions")
        self.page.locator(".brand").click()
        expect(self.page.locator("#message")).to_have_value("A question for later")
        self.page.evaluate("location.hash = '#/not-a-view'")
        self.shows_only("assistant")
        self.assert_no_api_calls()

    def test_only_exact_confirmed_citations_are_actionable_in_followups(self):
        record = "claude:example:12@0-198"
        session = self.host.sessions["s1"]
        session["messages"] = [
            dict(role="user", content="Find the decision."),
            dict(role="assistant", content="I found it.", turnId="first"),
            dict(role="user", content="Where?"),
            dict(role="assistant", content=f"Here: `{record}`. Unconfirmed: `{record}9`.", turnId="second"),
        ]
        session["outcomes"] = [
            dict(turnId="first", messageIndex=0, status="completed",
                 references=[dict(kind="record", view="v-" + "a"*64, record=record)]),
            dict(turnId="second", messageIndex=2, status="completed"),
        ]
        self.host.routes["GET", "/api/sessions/s1/result"] = lambda *_: session["outcomes"][0]["references"][0]
        self.host.routes["POST", "/api/core/views/v-" + "a"*64 + "/context"] = lambda *_: dict(
            records=[], view_id="v-" + "a"*64)
        self.open("#/assistant/s1")
        reply = self.page.locator("#messages .assistant").last
        expect(reply.get_by_role("button")).to_have_count(1)
        expect(reply.locator("code")).to_have_text(record + "9")
        with self.page.expect_request(lambda r: "/result?" in r.url) as sent:
            reply.get_by_role("button").click()
        self.assertIn("/api/sessions/s1/result?turn=first&index=0", sent.value.url)
        expect(self.page.locator("#view-evidence")).to_contain_text("The exact referenced record is no longer available")

    def test_different_source_versions_with_the_same_record_id_need_explicit_selection(self):
        record = "claude:example:12@0-198"
        session = self.host.sessions["s1"]
        session["messages"] = [dict(role="user", content="Compare."),
                               dict(role="assistant", content=f"See `{record}`.", turnId="compare")]
        session["outcomes"] = [dict(turnId="compare", status="completed", messageIndex=0,
                                    references=[dict(kind="record", view="v-" + x*64, record=record, digest="sha256:" + x*64)
                                                for x in ("a", "b")])]
        self.open("#/assistant/s1")
        reply = self.page.locator("#messages .assistant")
        expect(reply.locator("code")).to_have_text(record)
        expect(reply.get_by_role("button")).to_have_count(0)
        self.page.locator(".record-results summary").click()
        expect(self.page.locator(".record-results button")).to_have_count(2)

    def test_plain_and_bracketed_ids_reopen_only_the_matching_portable_record(self):
        record = "copilot:example:13@0-1613"
        ref = dict(kind="record", path="sources/retained", record=record, digest="sha256:" + "a"*64)
        session = self.host.sessions["s1"]
        session["messages"] = [
            dict(role="user", content="Which part was an example?"),
            dict(role="assistant", turnId="find", content=(
                f"Source: [{record}]. Again: {record}.\n\n"
                f"Not citations: x{record} {record}9 [{record}](https://example.org/).\n\n"
                f"```\n{record}\n```")),
        ]
        session["outcomes"] = [dict(turnId="find", status="completed", messageIndex=0, references=[ref])]
        self.host.routes["GET", "/api/sessions/s1/result"] = lambda *_: dict(
            ref, entry=dict(id=record, role="user", text="This was an illustration."))
        self.open("#/assistant/s1")
        reply = self.page.locator("#messages .assistant")
        expect(reply.get_by_role("button")).to_have_count(2)
        expect(reply.locator("pre")).to_have_text(record)
        expect(reply.get_by_role("link")).to_have_text(record)
        reply.get_by_role("button").first.click()
        modal = self.page.get_by_role("dialog")
        expect(modal.locator(".rec")).to_have_attribute("data-record", record)
        expect(modal).to_contain_text("This was an illustration.")
        modal.get_by_role("button", name="Close").click()
        expect(self.page.locator("#messages .assistant")).to_be_visible()

    def test_repeated_edits_in_one_turn_expose_the_latest_index_for_each_file(self):
        session = self.host.sessions["s1"]
        session["messages"] = [dict(role="user", content="Revise."), dict(role="assistant", content="Done.", turnId="edit")]
        refs = [dict(kind="file", path=path, digest=digest * 64)
                for path, digest in (("note.md", "a"), ("guide.md", "b"), ("note.md", "c"))]
        session["outcomes"] = [dict(turnId="edit", messageIndex=0, status="completed", references=refs)]
        self.host.routes["GET", "/api/sessions/s1/result"] = lambda *_: refs[-1]
        self.open()
        expect(self.page.locator(".result-links button")).to_have_count(2)
        with self.page.expect_request(lambda r: "/result?" in r.url) as request:
            self.page.get_by_role("button", name="Open file: note.md", exact=True).click()
        self.assertIn("turn=edit&index=2", request.value.url)

    def test_navigation_marks_only_the_current_view(self):
        self.open("")
        current = self.page.locator("nav.side [aria-current]")
        for name in ("Sources", "Files", "Assistant", "Models", "Sessions"):
            with self.subTest(view=name):
                self.nav(name).click()
                self.shows_only(name.lower())
                expect(self.nav(name)).to_have_attribute("aria-current", "page")
                expect(current).to_have_count(1)
        self.page.evaluate("location.hash = '#/evidence'")
        self.shows_only("evidence")
        expect(self.page.get_by_text("No view open", exact=True)).to_be_visible()
        expect(self.nav("Sessions")).to_have_attribute("aria-current", "page")
        expect(current).to_have_count(1)
        self.page.go_back()
        self.shows_only("sessions")

    def test_model_chip_reports_configured_missing_and_failed_setup(self):
        self.open()
        chip = self.page.locator("#modelChip")
        expect(chip).to_have_text("synthetic/synthetic-model")
        expect(chip).to_have_class(re.compile(r"\bok\b"))
        expect(self.page.locator("#modelSetupNotice")).to_be_hidden()
        expect(self.page.locator("#setupModel")).to_be_hidden()
        self.host.model.update(configured=False, defaultModel="", summary="")
        with self.api_response("GET", "/api/status"):
            self.host.emit("status")
        expect(chip).to_have_text("No model connected")
        expect(chip).to_have_class(re.compile(r"\bwarn\b"))
        expect(self.page.locator("#modelSetupNotice")).to_be_hidden()
        expect(self.page.get_by_role("button", name="Set up model", exact=True)).to_be_visible()
        self.host.model.update(configured=True, defaultModel="synthetic/retired", summary="synthetic/retired",
                               setupError="The default model synthetic/retired is no longer offered.")
        with self.api_response("GET", "/api/status"):
            self.host.emit("status")
        expect(chip).to_have_text("Model setup needed")
        expect(self.page.locator("#modelSetupNotice")).to_be_visible()
        expect(self.page.locator("#modelSetupNotice")).to_contain_text("no longer offered")
        expect(self.page.locator("#turnStatus")).to_have_text("Model setup needed")
        self.page.get_by_label("Message", exact=True).fill("Wait until a model works.")
        expect(self.page.locator("#send")).to_be_disabled()
        chip.click()
        self.shows_only("models")
        expect(self.nav("Models")).to_have_attribute("aria-current", "page")
        expect(self.page.locator("#view-models .error")).to_contain_text("no longer offered")

    def test_footer_reports_versions_and_live_updates(self):
        self.open()
        footer = self.page.locator("footer")
        expect(footer.locator("#versions")).to_have_text(f"Midden test-ui · powered by Compa {COMPA_VERSION} · core test-core")
        expect(footer.locator("#connection")).to_have_text("Live updates connected")
        self.host.versions.update(uiVersion="", coreVersion="midden v9.9.9")
        with self.api_response("GET", "/api/status"):
            self.host.emit("status")
        expect(footer.locator("#versions")).to_have_text(
            f"Midden (version not reported) · powered by Compa {COMPA_VERSION} · core v9.9.9")

    def test_deep_links_open_a_file_and_a_conversation(self):
        self.open("#/files/sample.html")
        self.shows_only("files")
        expect(self.page.locator("#fileName")).to_have_text("sample.html")
        expect(self.page.locator('#fileList [aria-current="true"]')).to_contain_text("sample.html")
        expect(self.page.frame_locator("#fileFrame").get_by_role("heading")).to_have_text("Rendered sample")
        self.page.evaluate("location.hash = '#/assistant/s2'")
        self.shows_only("assistant")
        expect(self.page.locator("#sessionTitle")).to_have_text("Earlier conversation")
        expect(self.page.locator("#messages")).to_contain_text("An earlier observation.")
        self.page.reload()
        expect(self.page.locator('#sessionList [aria-current="true"]')).to_contain_text("Earlier conversation")
        expect(self.page.locator("#messages")).to_contain_text("An earlier observation.")

    def collections(self):
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[COLLECTION])
        self.host.routes["POST", "/api/core/collection/verify"] = lambda _handler, body: dict(
            valid=True, problems=[], path=body["path"])
        return self.page.locator(".collection").filter(has_text="sources/synthetic")

    def test_direct_sources_load_checks_integrity_once_the_host_supplies_csrf(self):
        card = self.collections()
        with self.hold_api("GET", "/api/status") as gate:
            with self.api_response("GET", "/api/core/collections"):
                self.page.goto(self.url + "/#/sources")
            self.wait_for_gate(gate)
            expect(card).to_contain_text("Not checked")
            self.assert_no_api_calls("POST", "/api/core/collection/verify")
            with self.api_response("POST", "/api/core/collection/verify"):
                gate.release.set()
        expect(card).to_contain_text("Integrity verified")
        self.assertEqual([call[2] for call in self.host.calls if call[1] == "/api/core/collection/verify"],
                         [{"path": "sources/synthetic"}])

    def test_sources_starter_hands_context_to_the_assistant(self):
        card = self.collections()
        self.open("#/sources")
        expect(card).to_contain_text("Integrity verified")
        card.get_by_role("button", name="Article", exact=True).click()
        self.shows_only("assistant")
        expect(self.nav("Assistant")).to_have_attribute("aria-current", "page")
        message = self.page.get_by_label("Message", exact=True)
        expect(message).to_have_value(ARTICLE)
        expect(self.page.locator("#contextChips")).to_contain_text("sources/synthetic")
        toggle = self.page.get_by_role("button", name="Preview what's sent")
        preview = self.page.locator("#contextPreview")
        expect(toggle).to_have_attribute("aria-expanded", "false")
        expect(preview).to_be_hidden()
        toggle.click()
        expect(toggle).to_have_attribute("aria-expanded", "true")
        expect(preview).to_be_visible()
        self.assertEqual(preview.text_content(), CONTEXT)
        with self.api_response("POST", "/api/sessions/s1/turn", 202):
            self.page.get_by_role("button", name="Send", exact=True).click()
        sent = [call[2] for call in self.host.calls if call[:2] == ("POST", "/api/sessions/s1/turn")]
        self.assertEqual(sent, [{"message": ARTICLE, "expectedModel": "synthetic/synthetic-model",
                                 "context": [{"kind": "collection", "path": "sources/synthetic",
                                              "digest": "sha256:" + ("c" * 64)}]}])
        expect(self.page.locator("#contextTray")).to_be_hidden()
        expect(message).to_have_value("")
        expect(self.page.locator("#messages .user pre")).to_have_text(ARTICLE)
        expect(self.page.locator("#messages .user .message-context")).to_contain_text("sources/synthetic")
        message.fill("Keep my own words.")
        self.nav("Sources").click()
        card.get_by_role("button", name="Slides", exact=True).click()
        self.shows_only("assistant")
        expect(message).to_have_value("Keep my own words.")
        self.page.get_by_role("button", name="Remove sources/synthetic from the next message").click()
        expect(self.page.locator("#contextTray")).to_be_hidden()
        expect(message).to_be_focused()

    def test_workspace_file_context_is_typed_separate_and_survives_a_failed_send(self):
        self.open("#/files")
        self.page.get_by_role("button", name="draft & notes.txt", exact=False).click()
        self.page.get_by_role("button", name="Ask for a revision", exact=True).click()
        expect(self.page.locator("#contextChips")).to_contain_text("draft & notes.txt")
        self.page.get_by_label("Message", exact=True).fill("Revise only this workspace file.")
        preview_toggle = self.page.get_by_role("button", name="Preview what's sent")
        preview_toggle.click()
        preview = self.page.locator("#contextPreview")
        expect(preview).to_contain_text("Workspace file: draft & notes.txt")
        self.host.failures["POST", "/api/sessions/s1/turn"] = "Synthetic turn rejection"
        self.page.get_by_role("button", name="Send", exact=True).click()
        expect(self.page.locator("#notice")).to_contain_text("Synthetic turn rejection")
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("Revise only this workspace file.")
        expect(self.page.locator("#contextChips")).to_contain_text("draft & notes.txt")
        expect(preview).to_be_visible()
        self.page.reload()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("Revise only this workspace file.")
        expect(self.page.locator("#contextChips")).to_contain_text("draft & notes.txt")
        del self.host.failures["POST", "/api/sessions/s1/turn"]
        with self.api_response("POST", "/api/sessions/s1/turn", 202):
            self.page.get_by_role("button", name="Send", exact=True).click()
        sent = [call[2] for call in self.host.calls if call[:2] == ("POST", "/api/sessions/s1/turn")]
        self.assertEqual(sent[-1], {
            "message": "Revise only this workspace file.",
            "expectedModel": "synthetic/synthetic-model",
            "context": [{"kind": "file", "path": "draft & notes.txt", "digest": "a" * 64}],
        })
        expect(self.page.locator("#messages .user pre")).to_have_text("Revise only this workspace file.")
        expect(self.page.locator("#messages .user .message-context")).to_contain_text("draft & notes.txt")

    def test_normal_file_download_does_not_use_preview_bytes_as_a_pinned_lock(self):
        self.open("#/files")
        self.page.get_by_role("button", name="draft & notes.txt", exact=False).click()
        expect(self.page.locator("#fileHash")).to_have_text("a" * 64)
        with self.page.expect_request(lambda request: request.url.endswith(
                "/download?path=draft%20%26%20notes.txt")) as download_request:
            with self.page.expect_download():
                self.page.get_by_role("button", name="Download", exact=True).click()
        self.assertNotIn("sha256=", download_request.value.url)

    def test_rejected_first_turn_keeps_unassigned_evidence_and_creates_no_blank_chat(self):
        self.host.sessions.clear()
        self.open("#/files")
        self.page.get_by_role("button", name="draft & notes.txt", exact=False).click()
        self.page.get_by_role("button", name="Ask for a revision", exact=True).click()
        self.page.get_by_label("Message", exact=True).fill("What's changed in this note?")
        self.host.failures["POST", "/api/sessions/new/turn"] = "The selected file changed"
        with self.api_response("POST", "/api/sessions/new/turn", 409):
            self.page.get_by_role("button", name="Send", exact=True).click()
        self.assertFalse(self.host.sessions)
        self.page.reload()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("What's changed in this note?")
        expect(self.page.locator("#contextChips")).to_contain_text("draft & notes.txt")
        del self.host.failures["POST", "/api/sessions/new/turn"]
        with self.api_response("POST", "/api/sessions/new/turn", 202):
            self.page.get_by_role("button", name="Send", exact=True).click()
        expect(self.page.locator("#messages .user pre")).to_have_text("What's changed in this note?")
        expect(self.page.locator("#contextTray")).to_be_hidden()
        self.assertEqual(len(self.host.sessions), 1)
