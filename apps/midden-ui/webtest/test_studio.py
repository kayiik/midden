"""Focused studio interaction contracts; real Core/service boundaries are Go tests."""
import base64
import json
import re

from playwright.sync_api import expect

from test_frontend import BrowserCase


class StudioTests(BrowserCase):
    def setUp(self):
        super().setUp()
        self.page.set_default_timeout(5000)

    def sources(self):
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[
            dict(path="sources/synthetic", record_count=4, source_count=2,
                 records_digest="sha256:" + ("a" * 64))])

    def test_sources_cards_keep_four_starters_and_route_offline_outcomes_to_create(self):
        self.sources()
        self.open("#/sources")
        card = self.page.locator('[data-path="sources/synthetic"]')
        for name in ("Investigation", "Article", "Slides", "Long-form document"):
            expect(card.get_by_role("button", name=name, exact=True)).to_be_visible()
        expect(card.get_by_role("link", name="Open in Create", exact=True)).to_have_attribute(
            "href", "#/studio/article/sources%2Fsynthetic")
        details = card.locator("details.more-outcomes")
        expect(details).to_contain_text("More outcomes (11)")
        details.locator("summary").click()
        expect(details.get_by_role("link", name="Session replay", exact=True)).to_have_attribute(
            "href", "#/studio/replay/sources%2Fsynthetic")
        expect(details.get_by_role("link", name="Context pack", exact=True)).to_have_attribute(
            "href", "#/studio/context-pack/sources%2Fsynthetic")

    def test_quote_checker_finds_and_fills_a_matching_record(self):
        self.sources()
        self.host.routes["POST", "/api/core/collection/search"] = lambda *_: dict(
            records=[dict(id="claude:fixture:1", reference=dict(record_index=1),
                          role="assistant", text="The exact synthetic quote appears here.")],
            total=1, offset=0, next_offset=None)
        self.open("#/files")
        details = self.page.get_by_text("Check a quote against a source record", exact=True)
        details.click()
        self.page.get_by_label("Collection", exact=True).select_option("sources/synthetic")
        self.page.get_by_label("Quote", exact=True).fill("**The exact** synthetic quote appears here. Use MIDDEN_API_KEY and `__init__`.")
        self.page.get_by_role("button", name="Find matching records", exact=True).click()
        match = self.page.get_by_role("button", name="#1 (assistant) — The exact synthetic quote appears here.", exact=True)
        expect(match).to_be_visible()
        match.click()
        expect(self.page.get_by_label("Record", exact=True)).to_have_value("claude:fixture:1")
        sent = next(call for call in self.host.calls if call[:2] == ("POST", "/api/core/collection/search"))
        self.assertEqual(sent[2]["query"], "The exact synthetic quote appears here. Use MIDDEN_API_KEY and __init__.")

    def test_offline_deep_link_selects_outcome_and_collection_once(self):
        self.sources()
        self.open("#/studio/replay/sources%2Fsynthetic")
        expect(self.page.get_by_label("What would you like to make?", exact=True)).to_have_value("replay")
        expect(self.page.get_by_label("Source collection", exact=True)).to_have_value("sources/synthetic")

    def test_cold_start_guide_and_disabled_model_reason_are_explicit(self):
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[])
        self.host.model.update(configured=False, defaultModel="", summary="")
        self.open("#/studio")
        guide = self.page.locator(".cold-start")
        expect(guide).to_be_visible()
        expect(guide).to_contain_text("Ask about previous agent sessions")
        expect(guide).to_contain_text("Browse Sessions")

        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[
            dict(path="sources/synthetic", record_count=4, source_count=2)])
        with self.api_response("GET", "/api/core/collections"):
            self.page.get_by_role("button", name="Refresh collections", exact=True).click()
        self.page.get_by_label("Source collection", exact=True).select_option("sources/synthetic")
        self.page.get_by_label("What would you like to make?", exact=True).select_option("lessons")
        expect(self.page.get_by_role("button", name="Prepare conversation", exact=True)).to_be_disabled()
        expect(self.page.locator(".action-reason")).to_have_text(
            "Connect a model to prepare a conversation, or choose a local bundle / replay.")

    def test_standalone_first_use_does_not_auto_choose_collection_topic_or_format(self):
        self.sources()
        self.open("#/studio")
        expect(self.page.get_by_label("Source collection", exact=True)).to_have_value("")
        expect(self.page.get_by_label("What would you like to make?", exact=True)).to_have_value("")
        self.page.get_by_role("button", name="Ask about previous agent sessions", exact=True).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("What's in here that's worth picking up again?")
        expect(self.page.locator("#contextTray")).to_be_hidden()
        self.assert_no_api_calls("POST", f"/api/sessions/{self.routed_session()}/turn")

    def test_model_create_prepares_new_reviewed_draft_without_collection_or_send(self):
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[])
        self.open("#/assistant")
        self.page.get_by_label("Message", exact=True).fill("Keep this standalone draft.")
        self.nav("Create").click()
        self.page.get_by_label("What would you like to make?", exact=True).select_option("investigation")
        self.page.get_by_label("Source collection", exact=True).select_option("")
        self.page.get_by_role("button", name="Prepare conversation", exact=True).click()
        expect(self.page.locator("#sessionTitle")).to_have_text("New Investigation reviewed draft")
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("What's in here that's worth picking up again?")
        expect(self.page.locator("#contextTray")).to_be_hidden()
        self.assert_no_api_calls("POST", f"/api/sessions/{self.routed_session()}/turn")
        self.page.get_by_role("navigation", name="Conversation list").get_by_role("button", name=re.compile("Research notes")).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("Keep this standalone draft.")

    def test_outcome_preparation_preserves_the_previous_draft_and_never_auto_sends(self):
        self.sources()
        self.open("#/assistant")
        self.page.get_by_label("Message", exact=True).fill("Keep the earlier draft.")
        self.nav("Create").click()
        self.page.get_by_label("What would you like to make?", exact=True).select_option("lessons")
        self.page.get_by_label("Source collection", exact=True).select_option("sources/synthetic")
        self.page.get_by_label("Audience, scope and delivery details", exact=True).fill("A reusable skill for the team.")
        self.page.get_by_role("button", name="Prepare conversation", exact=True).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value(re.compile("distinct sessions.*", re.S))
        expect(self.page.locator("#contextChips")).to_contain_text("sources/synthetic")
        self.assert_no_api_calls("POST", f"/api/sessions/{self.routed_session()}/turn")
        self.page.get_by_role("navigation", name="Conversation list").get_by_role("button", name=re.compile("Research notes")).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("Keep the earlier draft.")

    def test_replay_export_uses_selected_collection_without_a_chat_model(self):
        self.sources()
        self.host.model.update(configured=False, defaultModel="", summary="")
        self.host.routes["POST", "/api/core/replay"] = lambda *_: dict(path="demo.cast", metadata="demo.cast.replay.json", records_replayed=2, partial=True)
        self.open("#/studio")
        self.page.get_by_label("What would you like to make?", exact=True).select_option("replay")
        self.page.get_by_label("Source collection", exact=True).select_option("sources/synthetic")
        self.page.get_by_label("Replay output in the workspace", exact=True).fill("demo.cast")
        with self.api_response("POST", "/api/core/replay"):
            self.page.get_by_role("button", name="Export replay", exact=True).click()
        expect(self.page.locator(".studio-report")).to_contain_text("Selection is partial")
        sent = next(call for call in self.host.calls if call[:2] == ("POST", "/api/core/replay"))
        self.assertEqual(sent[2], dict(collection="sources/synthetic", out="demo.cast"))

    def test_context_pack_and_corpus_are_local_studio_actions(self):
        self.sources()
        self.host.model.update(configured=False, defaultModel="", summary="")
        self.host.routes["POST", "/api/core/context/pack"] = lambda *_: dict(
            records_selected=3, estimated_tokens=80, token_budget=4000, privacy_excluded=1)
        self.open("#/studio")
        self.page.get_by_label("What would you like to make?", exact=True).select_option("context-pack")
        self.page.get_by_label("Source collection", exact=True).select_option("sources/synthetic")
        self.page.get_by_label("Bundle output in the workspace", exact=True).fill("context-pack.json")
        with self.api_response("POST", "/api/core/context/pack"):
            self.page.get_by_role("button", name="Build local bundle", exact=True).click()
        expect(self.page.locator(".studio-report")).to_contain_text("3 records")
        sent = next(call for call in self.host.calls if call[:2] == ("POST", "/api/core/context/pack"))
        self.assertEqual(sent[2], dict(collection="sources/synthetic", out="context-pack.json", budget=4000, privacy="private"))

    def test_usage_keeps_recorded_zero_and_missing_cost_distinct(self):
        self.host.routes["GET", "/api/core/usage-summary"] = lambda *_: dict(rows=[
            dict(project="Synthetic project", week="2026-10-12", model="zero-cost", tool="claude", calls=2, input_tokens=10, output_tokens=0, usd=0, calls_without_cost=0),
            dict(project="Synthetic project", week="undated", model="unknown-cost", tool="codex", calls=1, input_tokens=5, output_tokens=3, calls_without_cost=1),
        ], total=2, sessions_scanned=2, sessions_without_usage=0, partial=False)
        self.open("#/usage")
        zero = self.page.get_by_role("row").filter(has_text="zero-cost")
        unknown = self.page.get_by_role("row").filter(has_text="unknown-cost")
        expect(zero.get_by_role("cell").nth(4)).to_have_text("0")
        expect(unknown.get_by_role("cell").nth(4)).to_have_text("Not recorded")
        expect(unknown).to_contain_text("undated")
        expect(self.page.locator("#view-usage")).to_contain_text("not hours worked")

    def test_capabilities_only_offer_declared_voice_models_and_play_real_audio_bytes(self):
        self.host.routes["GET", "/api/capabilities"] = lambda *_: dict(models=[
            dict(target="voice/stt", label="Transcriber", surfaces=["audio_transcriptions"], ready=True),
            dict(target="voice/tts", label="Reader", surfaces=["audio_speech"], ready=True),
            dict(target="chat/image-reader", label="Image input only", surfaces=["chat_completions"], ready=True),
        ], basis="Synthetic stored declarations; no generation probe")
        self.open("#/capabilities")
        self.page.get_by_label("Speech model", exact=True).select_option("voice/tts")
        self.page.get_by_label("Text to read", exact=True).fill("Read this synthetic note.")
        wav = b"RIFF" + (36 + 1600).to_bytes(4, "little") + b"WAVEfmt " + (16).to_bytes(4, "little") + b"\x01\x00\x01\x00" + (8000).to_bytes(4, "little") + (16000).to_bytes(4, "little") + b"\x02\x00\x10\x00data" + (1600).to_bytes(4, "little") + bytes(1600)
        sent = []
        def speech(route):
            sent.append(json.loads(route.request.post_data))
            self.assertEqual(route.request.headers.get("x-midden-csrf"), self.host.csrf)
            route.fulfill(status=200, content_type="audio/wav", body=wav)
        self.page.route("**/api/media/speech", speech)
        self.page.get_by_role("button", name="Generate reading", exact=True).click()
        expect(self.page.get_by_label("Generated reading", exact=True)).to_be_visible()
        expect(self.page.get_by_role("link", name="Save audio", exact=True)).to_be_visible()
        self.assertEqual(sent[0]["target"], "voice/tts")
        options = self.page.get_by_label("Speech model", exact=True).locator("option").all_text_contents()
        self.assertFalse(any("image-reader" in option for option in options))

    def test_revision_comparison_and_image_preview_do_not_execute_source_text(self):
        self.sources()
        self.host.contents.update({"article.md": "An earlier cited result.", "versions/saved/article.md": "A corrected cited result.", "figure.png": "binary listed without a text read"})
        self.original_files = dict(self.host.contents)
        self.open("#/files")
        self.page.get_by_role("button", name=re.compile(r"^article.md")).click()
        self.page.get_by_text("Revisions, receipts and sharing review", exact=True).click()
        self.page.get_by_label("Compare with", exact=True).select_option("versions/saved/article.md")
        self.page.get_by_role("button", name="Compare side by side", exact=True).click()
        expect(self.page.locator(".revision-grid")).to_contain_text("An earlier cited result.")
        expect(self.page.locator(".revision-grid")).to_contain_text("A corrected cited result.")
        pixel = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNQcGj4DwADRAHgMqq/hAAAAABJRU5ErkJggg==")
        self.page.route("**/preview?path=figure.png", lambda route: route.fulfill(status=200, content_type="image/png", body=pixel))
        self.page.get_by_role("button", name=re.compile(r"^figure.png")).click()
        expect(self.page.get_by_role("img", name="Artifact preview: figure.png")).to_be_visible()
        self.assertTrue(self.page.locator("#fileMedia img").evaluate("image => image.complete && image.naturalWidth === 1"))

    def test_project_links_only_the_reported_associations(self):
        self.host.routes["GET", "/api/studio/project"] = lambda *_: dict(repo="synthetic", sessions=dict(sessions=[dict(tool="claude", id="source-one", title="Recorded correction", repo="synthetic")]),
            collections=["sources/synthetic"], outputs=[dict(path="article.md", kind="article", sources="sources/synthetic", receipt="article.receipt.json")], partial=True, basis="Explicit synthetic source IDs")
        self.open("#/project")
        expect(self.page.get_by_role("link", name="Recorded correction", exact=True)).to_have_attribute("href", "#/sessions/claude/source-one")
        expect(self.page.get_by_role("link", name="article.md", exact=True)).to_have_attribute("href", "#/files/article.md")
        expect(self.page.locator("#view-project")).to_contain_text("bounded and partial")

    def test_empty_project_deliverables_link_to_files(self):
        self.host.routes["GET", "/api/studio/project"] = lambda *_: dict(
            repo="synthetic", sessions=dict(sessions=[]), collections=[], outputs=[],
            partial=False, basis="Synthetic empty project snapshot")
        self.open("#/project")
        expect(self.page.get_by_role("link", name="Open Files", exact=True)).to_have_attribute("href", "#/files")

    def test_kernel_job_controls_preserve_disabled_state_and_target_delivery_conversation(self):
        job = dict(id="job-one", name="Weekly digest", enabled=True,
                   schedule=dict(kind="cron", expr="0 9 * * 1-5", tz="UTC"),
                   payload=dict(message="Write the selected digest.", to="web:s1", channel="web"), state={})
        self.host.routes["GET", "/api/jobs"] = lambda *_: dict(jobs=[job], kernel_state="ready", notice="Runs while the App is running.")
        def enabled(_handler, body):
            job["enabled"] = body["enabled"]
            return dict(job=job)
        self.host.routes["POST", "/api/jobs/job-one/enabled"] = enabled
        def edited(_handler, body):
            self.assertEqual(body["conversation"], "s1")
            job["name"] = body["name"]
            return dict(job=job)
        self.host.routes["PUT", "/api/jobs/job-one"] = edited
        self.open("#/jobs")
        with self.api_response("POST", "/api/jobs/job-one/enabled"):
            self.page.get_by_role("button", name="Disable", exact=True).click()
        expect(self.page.get_by_role("button", name="Enable", exact=True)).to_be_visible()
        self.page.get_by_role("button", name="Edit", exact=True).click()
        self.page.get_by_label("Job name", exact=True).fill("A renamed digest")
        with self.api_response("PUT", "/api/jobs/job-one"):
            self.page.get_by_role("button", name="Save job changes", exact=True).click()
        expect(self.page.locator("#view-jobs")).to_contain_text("A renamed digest")
        expect(self.page.get_by_role("link", name="Open conversation", exact=True)).to_have_attribute("href", "#/assistant/s1")
        self.assertFalse(job["enabled"])

    def test_microphone_refusal_and_reviewed_transcription_preserve_the_existing_draft(self):
        self.host.routes["GET", "/api/capabilities"] = lambda *_: dict(models=[dict(target="voice/stt", label="Transcriber", surfaces=["audio_transcriptions"], ready=True)])
        self.context.add_init_script("if (navigator.mediaDevices?.getUserMedia) navigator.mediaDevices.getUserMedia = () => Promise.reject(new DOMException('Permission denied', 'NotAllowedError'));")
        self.open("#/assistant")
        self.page.get_by_label("Message", exact=True).fill("An existing typed request.")
        self.nav("Capabilities").click()
        self.page.get_by_label("Transcription model", exact=True).select_option("voice/stt")
        self.page.get_by_role("button", name="Record a request", exact=True).click()
        expect(self.page.locator("#view-capabilities")).to_contain_text(re.compile("Microphone unavailable|Recording is unavailable"))
        self.page.get_by_label("Review transcription", exact=True).fill("A reviewed spoken addition.")
        self.page.get_by_role("button", name="Add transcription to request", exact=True).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("An existing typed request.\n\nA reviewed spoken addition.")
        self.assert_no_api_calls("POST", "/api/media/transcribe")

    def test_prepared_conversation_isolates_sources_and_restores_the_outgoing_context(self):
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[
            dict(path=path, record_count=2, source_count=1, asset_count=0, records_digest="sha256:" + "a" * 64, warnings=[])
            for path in ("sources/earlier", "sources/selected")])
        self.host.routes["POST", "/api/core/collection/verify"] = lambda *_: dict(valid=True, problems=[])
        self.open("#/assistant")
        self.page.get_by_label("Message", exact=True).fill("Keep this request with its sources.")
        self.nav("Sources").click()
        self.page.locator('[data-path="sources/earlier"]').get_by_role("button", name="Use in chat", exact=True).click()
        expect(self.page.locator("#contextChips")).to_contain_text("sources/earlier")
        self.nav("Create").click()
        self.page.get_by_label("What would you like to make?", exact=True).select_option("lessons")
        self.page.get_by_label("Source collection", exact=True).select_option("sources/selected")
        self.page.get_by_role("button", name="Prepare conversation", exact=True).click()
        expect(self.page.locator("#contextChips")).to_contain_text("sources/selected")
        expect(self.page.locator("#contextChips")).not_to_contain_text("sources/earlier")
        expect(self.page.get_by_label("Message", exact=True)).to_be_focused()
        self.page.get_by_role("navigation", name="Conversation list").get_by_role("button", name=re.compile("Research notes")).click()
        expect(self.page.get_by_label("Message", exact=True)).to_have_value("Keep this request with its sources.")
        expect(self.page.locator("#contextChips")).to_contain_text("sources/earlier")

    def test_file_refresh_and_input_changes_invalidate_check_and_comparison_results(self):
        self.sources()
        self.host.contents.update({"article.md": "Current bytes.", "article.receipt.json": "{}", "versions/old/article.md": "Previous bytes."})
        self.original_files = dict(self.host.contents)
        self.host.routes["GET", "/api/core/receipt/verify"] = lambda *_: dict(valid=True)
        self.open("#/files")
        self.page.get_by_role("button", name=re.compile(r"^article\.md\s")).click()
        self.page.get_by_text("Revisions, receipts and sharing review", exact=True).click()
        self.page.get_by_role("button", name="Verify receipt", exact=True).click()
        expect(self.page.locator(".revision-controls")).to_contain_text("artifact bytes and evidence pack verify")
        self.page.get_by_label("Saved receipt", exact=True).fill("another.receipt.json")
        expect(self.page.locator(".revision-controls")).to_contain_text("out of date")
        self.page.get_by_label("Compare with", exact=True).select_option("versions/old/article.md")
        self.page.get_by_role("button", name="Compare side by side", exact=True).click()
        expect(self.page.locator(".revision-grid")).to_be_visible()
        self.host.contents["versions/new/article.md"] = "New saved version."
        self.original_files = dict(self.host.contents)
        self.host.emit("files_changed")
        expect(self.page.locator(".revision-controls")).to_contain_text("out of date")
        expect(self.page.locator(".revision-grid")).to_have_count(0)
        expect(self.page.get_by_label("Compare with", exact=True).locator('option[value="versions/new/article.md"]')).to_have_count(1)

    def test_job_refresh_preserves_row_action_keyboard_focus(self):
        job = dict(id="focus-job", name="Focused job", enabled=True, schedule=dict(kind="every", everyMs=86400000),
                   payload=dict(to="web:s1", channel="web", message="A report."), state={})
        self.host.routes["GET", "/api/jobs"] = lambda *_: dict(jobs=[job], kernel_state="ready", notice="Synthetic scheduler fixture")
        self.open("#/jobs")
        control = self.page.get_by_role("button", name="Edit", exact=True)
        control.focus()
        with self.api_response("GET", "/api/jobs"):
            self.host.emit("jobs_changed")
        expect(control).to_be_focused()
        delivery = self.page.get_by_role("link", name="Open conversation", exact=True)
        delivery.focus()
        with self.api_response("GET", "/api/jobs"):
            self.host.emit("jobs_changed")
        expect(delivery).to_be_focused()

    def test_accepted_send_clears_only_the_sending_conversations_context(self):
        collection = dict(path="sources/synthetic", record_count=2, source_count=1, asset_count=0, records_digest="a" * 64, warnings=[])
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[collection])
        self.host.routes["POST", "/api/core/collection/verify"] = lambda *_: dict(valid=True, problems=[])
        self.open("#/assistant")
        self.page.get_by_label("Message", exact=True).fill("Send this with its selected source.")
        self.nav("Sources").click()
        card = self.page.locator('[data-path="sources/synthetic"]')
        card.get_by_role("button", name="Use in chat", exact=True).click()
        with self.hold_api("POST", "/api/sessions/s1/turn") as gate:
            self.page.get_by_role("button", name="Send", exact=True).click()
            self.wait_for_gate(gate)
            self.page.get_by_role("navigation", name="Conversation list").get_by_role("button", name=re.compile("Earlier conversation")).click()
            self.nav("Sources").click()
            card.get_by_role("button", name="Use in chat", exact=True).click()
            expect(self.page.locator("#contextChips")).to_contain_text("sources/synthetic")
            with self.api_response("POST", "/api/sessions/s1/turn", 202):
                gate.release.set()
        expect(self.page.locator("#contextChips")).to_contain_text("sources/synthetic")
        self.page.get_by_role("navigation", name="Conversation list").get_by_role("button", name=re.compile("Research notes")).click()
        expect(self.page.locator("#contextTray")).to_be_hidden()

    def test_sources_tucks_standard_policy_notes_below_actions_and_keeps_actionable_warnings_inline(self):
        collection = dict(
            path="sources/synthetic",
            record_count=3,
            source_count=1,
            asset_count=1,
            records_digest="a" * 64,
            warnings=[
                "Embedded bytes are pinned to the source view.",
                "Limits: 24 MiB per raw record.",
                "claude sessions were written by an untested agent version (2.1.273).",
            ],
        )
        self.host.routes["GET", "/api/core/collections"] = lambda *_: dict(collections=[collection])
        self.host.routes["POST", "/api/core/collection/verify"] = lambda *_: dict(valid=True, problems=[])
        self.open("#/sources")
        card = self.page.locator('[data-path="sources/synthetic"]')
        expect(card).to_contain_text("untested agent version (2.1.273)")
        notes = card.locator("details.source-notes")
        expect(notes).to_contain_text("Collection limits & guarantees (2)")
        expect(notes).not_to_have_attribute("open", "")
        notes.locator("summary").click()
        expect(notes).to_contain_text("Embedded bytes are pinned to the source view.")

    def test_usage_and_project_compact_long_workspace_paths_with_full_title(self):
        long_path = r"C:\Users\tester\workspaces\deep\nested\importer"
        self.host.routes["GET", "/api/core/usage-summary"] = lambda *_: dict(
            sessions_scanned=1,
            sessions_without_usage=0,
            partial=False,
            total=1,
            rows=[dict(project=long_path, week="2026-12-07", model="demo-model", tool="claude",
                       calls=2, input_tokens=100, output_tokens=50, usd=0.01, aiu=None, calls_without_cost=0)],
        )
        self.host.routes["GET", "/api/studio/project"] = lambda *_: dict(
            basis="Synthetic test",
            partial=False,
            sessions=dict(sessions=[dict(id="s1", tool="claude", title="Fix CSV", dir=long_path, repo="")]),
            collections=[],
            outputs=[],
        )
        self.open("#/usage")
        cell = self.page.locator("#view-usage table.usage-table tbody tr td strong").first
        expect(cell).to_have_text("…/nested/importer")
        expect(cell).to_have_attribute("title", long_path)
        self.open("#/project")
        meta = self.page.locator("#view-project .plain-list li span.quiet").first
        expect(meta).to_contain_text("…/nested/importer")
        expect(meta).to_have_attribute("title", long_path)

    def test_directory_bundle_deep_link_filters_files_and_opens_manifest(self):
        self.host.contents.update({
            "corpus-export/manifest.json": '{"schema":"midden.corpus/v1"}',
            "corpus-export/train.jsonl": '{"id":"r1"}\n',
            "notes.md": "# Unrelated note",
        })
        self.original_files = dict(self.host.contents)
        self.open("#/files/corpus-export")
        expect(self.page.locator("#fileFilter")).to_have_value("corpus-export/")
        expect(self.page.locator("#fileName")).to_have_text("corpus-export/manifest.json")
        expect(self.page.locator("#fileContent")).to_contain_text("midden.corpus/v1")
        expect(self.page.locator("#fileCount")).to_have_text("2 of 5")


