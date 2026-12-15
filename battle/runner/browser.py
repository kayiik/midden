"""Playwright browser driver and compound Midden verbs for battle scenarios."""
import importlib
import json
from pathlib import Path
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request

from playwright.sync_api import Error as PlaywrightError, TimeoutError as PlaywrightTimeout, sync_playwright

from . import BlockedScenario, ExternalFailure, HarnessFailure, ProductFailure
from .evidence import EvidencePack
from .fixtures import (
    SYNTH_AWS_KEY,
    SYNTH_GITHUB_TOKEN,
    SYNTH_QUOTE_MARKDOWN,
    SYNTH_SECRET_MARKERS,
    seed_workspace_artifacts,
)
from .lifecycle import ScenarioRuntime
from .mcp_client import exercise_midden_mcp

sys.dont_write_bytecode = True


def _assert_product(condition: bool, message: str, detail=None):
    if not condition:
        raise ProductFailure(message, detail=detail)


class BattleDriver:
    """Executes declarative scenario steps against a live isolated Midden runtime."""

    def __init__(self, *, cfg: dict, runtime: ScenarioRuntime, evidence: EvidencePack):
        self.cfg = cfg
        self.runtime = runtime
        self.evidence = evidence
        self.state: dict = {}
        self._pw = None
        self._browser = None
        self._context = None
        self.page = None

        browser_cfg = cfg.get("browser", {}) or {}
        self.engine = browser_cfg.get("engine", "chromium")
        self.headed = bool(browser_cfg.get("headed", False))
        self.timeout_ms = int(browser_cfg.get("timeout_ms", 15000))
        self.desktop = browser_cfg.get("desktop_viewport", {"width": 1440, "height": 900})
        self.mobile = browser_cfg.get("mobile_viewport", {"width": 390, "height": 844})

    def start_browser(self):
        if self.page is not None:
            return
        self._pw = sync_playwright().start()
        self._browser = getattr(self._pw, self.engine).launch(headless=not self.headed)
        self._context = self._browser.new_context(viewport=self.desktop)
        self.page = self._context.new_page()
        self.page.set_default_timeout(self.timeout_ms)

        self.page.on(
            "console",
            lambda msg: self.evidence.console_messages.append(
                {"type": msg.type, "text": msg.text}
            ),
        )
        self.page.on("pageerror", lambda err: self.evidence.page_errors.append(str(err)))
        self.page.on("response", self._on_response)

    def _on_response(self, response):
        if response.status >= 500:
            self.evidence.http_errors.append(
                {"status": response.status, "url": response.url, "method": response.request.method}
            )

    def close(self):
        for obj, name in ((self._context, "context"), (self._browser, "browser"), (self._pw, "playwright")):
            if obj is None:
                continue
            try:
                if name == "playwright":
                    obj.stop()
                else:
                    obj.close()
            except Exception as exc:
                self.evidence.cleanup_errors.append(f"Close {name} failed: {exc}")
        self._context = None
        self._browser = None
        self._pw = None
        self.page = None

    def run_step(self, index: int, step: dict):
        verb = step.get("verb")
        step_id = step.get("id") or f"step_{index:02d}_{verb or 'hook'}"
        started = time.monotonic()
        try:
            if "hook" in step and not verb:
                detail = self._run_hook(step["hook"], step)
            else:
                handler = getattr(self, f"verb_{verb}", None)
                if handler is None:
                    raise HarnessFailure(f"Unknown scenario verb: {verb!r}")
                detail = handler(step)
            self.evidence.record_step(step_id, verb or step.get("hook", "hook"), "PASS", time.monotonic() - started, detail)
        except (ProductFailure, HarnessFailure, ExternalFailure, BlockedScenario) as err:
            self.evidence.record_step(
                step_id, verb or step.get("hook", "hook"), err.status, time.monotonic() - started,
                {"error": str(err), **(err.detail or {})},
            )
            raise
        except (PlaywrightTimeout, PlaywrightError) as err:
            self.evidence.record_step(
                step_id, verb or "playwright", "HARNESS_FAIL", time.monotonic() - started,
                {"error": str(err)},
            )
            raise HarnessFailure(f"Playwright error during {step_id}: {err}") from err
        except Exception as err:
            self.evidence.record_step(
                step_id, verb or "step", "HARNESS_FAIL", time.monotonic() - started,
                {"error": str(err)},
            )
            raise HarnessFailure(f"Unexpected runner error during {step_id}: {err}") from err

    def _run_hook(self, spec: str, step: dict):
        if ":" not in spec:
            raise HarnessFailure(f"Hook spec must be 'module:func', got {spec!r}")
        mod_name, func_name = spec.split(":", 1)
        mod = importlib.import_module(mod_name)
        fn = getattr(mod, func_name, None)
        if fn is None:
            raise HarnessFailure(f"Hook function not found: {spec}")
        return fn(self, step, self.state)

    def _wait_settled(self, extra_ms: int = 250):
        self.page.wait_for_load_state("domcontentloaded")
        self.page.evaluate(
            "() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))"
        )
        if extra_ms:
            self.page.wait_for_timeout(extra_ms)

    def _measure_layout(self) -> dict:
        return self.page.evaluate(
            """() => {
                const overflow = document.documentElement.scrollWidth > window.innerWidth + 1;
                const heading = document.querySelector("main h1:not([hidden])");
                const visibleHeading = [...document.querySelectorAll("main h1")]
                  .find(el => el.offsetParent !== null)?.textContent?.trim() || "";
                const workspaceEl = document.getElementById("workspace");
                const configureLabel = [...document.querySelectorAll(".nav-label")]
                  .find(el => el.textContent.trim() === "Configure");
                const chatScroll = document.getElementById("chatScroll");
                const clippedProv = [...document.querySelectorAll(".prov-card")].filter(card => {
                  if (card.hidden || card.offsetParent === null) return false;
                  const cr = card.getBoundingClientRect();
                  return [...card.querySelectorAll(".chip, button")].some(child => {
                    const r = child.getBoundingClientRect();
                    return r.right > cr.right + 1 || r.width < 10;
                  });
                }).length;
                return {
                  viewport: { width: window.innerWidth, height: window.innerHeight },
                  scrollWidth: document.documentElement.scrollWidth,
                  horizontalOverflow: overflow,
                  visibleHeading,
                  workspaceText: workspaceEl?.textContent?.trim() || "",
                  workspaceTitle: workspaceEl?.getAttribute("title") || "",
                  configureVisible: configureLabel ? getComputedStyle(configureLabel).display !== "none" : false,
                  chatScrollHeight: chatScroll ? Math.round(chatScroll.getBoundingClientRect().height) : 0,
                  clippedProviderCards: clippedProv,
                };
            }"""
        )

    # --- Compound Midden Verbs ---------------------------------------------

    def verb_open_app(self, step: dict):
        self.start_browser()
        if not self.runtime.launch_url:
            raise HarnessFailure("Scenario runtime did not start midden-ui")
        self.page.goto(self.runtime.launch_url, wait_until="networkidle")
        self.page.locator("#connection").wait_for(state="visible")
        self.page.wait_for_function(
            "() => document.getElementById('connection')?.textContent?.trim() === 'Live updates connected'"
        )
        status = self.page.evaluate("async () => (await fetch('/api/status')).json()")
        self.state["status"] = status
        self.evidence.write_snapshot("api_status.json", status)

        metrics = self._measure_layout()
        _assert_product(
            metrics["workspaceText"].startswith("…/"),
            f"Expected shortened topbar workspace label starting with '…/', got {metrics['workspaceText']!r}",
        )
        _assert_product(
            "files" in metrics["workspaceTitle"],
            f"Expected full workspace path in title attribute, got {metrics['workspaceTitle']!r}",
        )
        _assert_product(
            metrics["configureVisible"],
            "Expected Configure nav label to be visible at desktop width",
        )
        return {
            "workspace_label": metrics["workspaceText"],
            "harnesses": sorted((status.get("harnesses") or {}).keys()),
            "kernel_state": (status.get("kernel") or {}).get("state"),
        }

    def verb_open_route(self, step: dict):
        self.start_browser()
        route = step["route"]
        if not route.startswith("#/"):
            route = "#/" + route.lstrip("/")
        self.page.evaluate("(h) => { location.hash = h; }", route)
        self._wait_settled(400)
        if step.get("expect_heading"):
            metrics = self._measure_layout()
            _assert_product(
                step["expect_heading"] in metrics["visibleHeading"],
                f"Expected heading containing {step['expect_heading']!r}, got {metrics['visibleHeading']!r}",
            )
        return {"route": route}

    def verb_capture_screen(self, step: dict):
        self.start_browser()
        slug = step.get("name", "screen")
        route = self.page.evaluate("() => location.hash || '#/'")
        results = {}

        self.page.set_viewport_size(self.desktop)
        if step.get("scroll_top"):
            self.page.evaluate("() => { const m = document.getElementById('main'); if (m) m.scrollTop = 0; }")
        if step.get("scroll_into_view"):
            self.page.locator(step["scroll_into_view"]).first.scroll_into_view_if_needed()
        self._wait_settled(300)
        d_metrics = self._measure_layout()
        d_path = self.evidence.next_screenshot_path(slug, "desktop")
        self.page.screenshot(path=str(d_path), full_page=True, animations="disabled", caret="hide")
        self.evidence.record_screenshot(d_path, route=route, viewport="desktop", metrics=d_metrics)
        results["desktop"] = d_metrics

        if step.get("fail_on_overflow", True):
            _assert_product(
                not d_metrics["horizontalOverflow"],
                f"Desktop horizontal overflow on {route}: scrollWidth={d_metrics['scrollWidth']} > {d_metrics['viewport']['width']}",
                d_metrics,
            )

        if step.get("mobile", False):
            self.page.set_viewport_size(self.mobile)
            if step.get("scroll_into_view"):
                self.page.locator(step["scroll_into_view"]).first.scroll_into_view_if_needed()
            self._wait_settled(300)
            m_metrics = self._measure_layout()
            m_path = self.evidence.next_screenshot_path(slug, "mobile")
            self.page.screenshot(path=str(m_path), full_page=True, animations="disabled", caret="hide")
            self.evidence.record_screenshot(m_path, route=route, viewport="mobile", metrics=m_metrics)
            results["mobile"] = m_metrics
            self.page.set_viewport_size(self.desktop)
            self._wait_settled(150)

            if step.get("fail_on_overflow", True):
                _assert_product(
                    not m_metrics["horizontalOverflow"],
                    f"Mobile horizontal overflow on {route}: scrollWidth={m_metrics['scrollWidth']} > {m_metrics['viewport']['width']}",
                    m_metrics,
                )
            if step.get("check_mobile_nav", True):
                _assert_product(
                    not m_metrics["configureVisible"],
                    f"Expected Configure nav label hidden on mobile viewport on {route}",
                )
            if step.get("min_chat_scroll_height"):
                _assert_product(
                    m_metrics["chatScrollHeight"] >= int(step["min_chat_scroll_height"]),
                    f"Mobile #chatScroll height {m_metrics['chatScrollHeight']} < {step['min_chat_scroll_height']}",
                )
        return results

    def verb_run_cli(self, step: dict):
        args = [str(a) for a in step.get("args", [])]
        proc = subprocess.run(
            [str(self.runtime.binaries.midden), *args],
            cwd=str(self.runtime.root),
            env=self.runtime.env,
            capture_output=True,
            text=True,
            timeout=int(step.get("timeout_seconds", 30)),
        )
        snap = f"$ midden {' '.join(args)}\nexit={proc.returncode}\n--- STDOUT ---\n{proc.stdout}\n--- STDERR ---\n{proc.stderr}\n"
        self.evidence.write_snapshot(f"cli_{step.get('id', 'cmd')}.txt", snap)

        if "expect_exit" in step:
            _assert_product(
                proc.returncode == int(step["expect_exit"]),
                f"midden {' '.join(args)} exited {proc.returncode}, expected {step['expect_exit']}\nstderr: {proc.stderr.strip()}",
            )
        for needle in step.get("expect_stdout_contains", []):
            _assert_product(
                needle in proc.stdout,
                f"CLI stdout missing {needle!r} for: midden {' '.join(args)}",
            )
        for needle in step.get("expect_stderr_contains", []):
            _assert_product(
                needle in proc.stderr,
                f"CLI stderr missing {needle!r} for: midden {' '.join(args)}\nactual stderr: {proc.stderr.strip()}",
            )
        if "expect_stderr_count" in step:
            spec = step["expect_stderr_count"]
            actual = proc.stderr.count(spec["substring"])
            _assert_product(
                actual == int(spec["count"]),
                f"Expected {spec['count']} occurrences of {spec['substring']!r} in stderr, got {actual}\nstderr:\n{proc.stderr}",
            )
        if step.get("expect_json"):
            try:
                parsed = json.loads(proc.stdout)
            except Exception as exc:
                raise ProductFailure(f"Expected valid JSON from midden {' '.join(args)}: {exc}") from exc
            if step.get("expect_json_key"):
                _assert_product(
                    step["expect_json_key"] in parsed,
                    f"JSON output missing key {step['expect_json_key']!r}",
                )
            for field, expected in (step.get("expect_json_fields") or {}).items():
                _assert_product(
                    parsed.get(field) == expected,
                    f"JSON field {field!r} = {parsed.get(field)!r}, expected {expected!r}",
                )
        combined = proc.stdout + proc.stderr
        for secret in SYNTH_SECRET_MARKERS:
            _assert_product(
                secret not in combined,
                f"Raw synthetic credential leaked in CLI output for: midden {' '.join(args)}",
            )
        return {"exit_code": proc.returncode, "stdout_bytes": len(proc.stdout), "stderr_bytes": len(proc.stderr)}

    def verb_filter_sessions(self, step: dict):
        self.verb_open_route({"route": "#/sessions", "expect_heading": "Sessions"})
        tool_select = self.page.get_by_label("Tool", exact=True)
        tool_select.wait_for(state="visible")
        # Wait for sessions table to populate.
        self.page.locator("table.sessions tbody tr").first.wait_for(state="visible")

        options = tool_select.locator("option").all_text_contents()
        option_values = tool_select.locator("option").evaluate_all("(els) => els.map(e => e.value)")
        for wanted in step.get("expect_tools", []):
            _assert_product(
                wanted in options or wanted in option_values,
                f"Tool dropdown missing {wanted!r}; got labels={options}, values={option_values}",
            )
        for forbidden in step.get("forbid_tools", []):
            _assert_product(
                forbidden not in options and forbidden not in option_values,
                f"Forbidden unsupported tool {forbidden!r} appeared in Tool dropdown: {options}",
            )

        # WCAG 4.1.2: title must be a real link and rows must not carry tabindex="0".
        a11y = self.page.evaluate(
            """() => {
                const rows = [...document.querySelectorAll("table.sessions tbody tr")];
                return {
                    rowCount: rows.length,
                    rowsWithTabindex: rows.filter(r => r.hasAttribute("tabindex")).length,
                    titleLinks: document.querySelectorAll("table.sessions tbody a.session-link[href^='#/sessions/']").length,
                };
            }"""
        )
        _assert_product(a11y["rowCount"] > 0, "Expected at least one session row in Sessions table")
        _assert_product(
            a11y["rowsWithTabindex"] == 0,
            f"WCAG 4.1.2 violation: {a11y['rowsWithTabindex']} session <tr> rows still carry tabindex",
        )
        _assert_product(
            a11y["titleLinks"] == a11y["rowCount"],
            f"Expected every session row to have a real <a class='session-link'>, got {a11y}",
        )

        if step.get("select_tool") is not None:
            tool_select.select_option(step["select_tool"])
            self._wait_settled(400)
            if step.get("expect_min_rows"):
                count = self.page.locator("table.sessions tbody tr").count()
                _assert_product(
                    count >= int(step["expect_min_rows"]),
                    f"Expected >= {step['expect_min_rows']} rows for tool={step['select_tool']!r}, got {count}",
                )

        if step.get("open_session_containing"):
            link = self.page.locator("table.sessions tbody a.session-link").filter(
                has_text=step["open_session_containing"]
            ).first
            link.click()
            self._wait_settled(500)
            self.page.locator("#view-sessions aside.detail .facts").wait_for(state="visible")
            detail_text = self.page.locator("#view-sessions aside.detail").inner_text()
            self.evidence.write_snapshot("session_detail.txt", detail_text)
            for needle in step.get("expect_detail_contains", []):
                _assert_product(
                    needle in detail_text,
                    f"Session detail missing {needle!r}",
                )
            for secret in SYNTH_SECRET_MARKERS:
                _assert_product(
                    secret not in detail_text,
                    "Raw synthetic credential leaked into Sessions detail panel",
                )
        return {"tool_options": options, "a11y": a11y}

    def verb_search_sessions(self, step: dict):
        self.verb_open_route({"route": "#/sessions"})
        if step.get("reset_tool", True):
            tool_select = self.page.get_by_label("Tool", exact=True)
            if tool_select.input_value() != "":
                tool_select.select_option("")
                self._wait_settled(400)
        query = step["query"]
        self.page.get_by_label("Find text across sessions", exact=True).fill(query)
        self.page.get_by_role("button", name="Find", exact=True).click()
        self.page.locator("#view-sessions .hits").wait_for(state="visible")
        hit_count = self.page.locator("#view-sessions .hits button.hit").count()
        hits_text = self.page.locator("#view-sessions .hits").inner_text()
        self.evidence.write_snapshot("session_search_hits.txt", hits_text)
        if step.get("expect_min_hits"):
            _assert_product(
                hit_count >= int(step["expect_min_hits"]),
                f"Expected >= {step['expect_min_hits']} search hit buttons for {query!r}, got {hit_count}: {hits_text[:300]}",
            )
        if step.get("expect_contains"):
            _assert_product(
                step["expect_contains"] in hits_text,
                f"Session find results missing {step['expect_contains']!r}: {hits_text[:300]}",
            )
        return {"query": query, "hit_count": hit_count, "hits_length": len(hits_text)}

    def verb_collect_evidence(self, step: dict):
        open_btn = self.page.get_by_role("button", name="Open evidence", exact=True)
        open_btn.wait_for(state="visible")
        open_btn.click()
        self.page.locator("#view-evidence .rec").first.wait_for(state="visible")
        self._wait_settled(300)

        # Verify WCAG 2.5.8 target size on record checkbox wrapper (>=24px, designed 36x36).
        target_box = self.page.locator("#view-evidence .record-checkbox").first.bounding_box()
        _assert_product(
            target_box is not None and target_box["width"] >= 24 and target_box["height"] >= 24,
            f"Record checkbox hit target below 24x24px WCAG 2.5.8 floor: {target_box}",
        )

        # Ensure zero synthetic secret markers leaked into rendered evidence text.
        evidence_text = self.page.locator("#view-evidence").inner_text()
        for secret in SYNTH_SECRET_MARKERS:
            _assert_product(secret not in evidence_text, "Raw synthetic credential leaked into Evidence records")

        count = int(step.get("records", 2))
        checkboxes = self.page.locator("#view-evidence .rec input[type='checkbox']")
        available = checkboxes.count()
        _assert_product(available >= count, f"Expected >= {count} evidence records, got {available}")
        for idx in range(count):
            checkboxes.nth(idx).check()

        self.page.get_by_role("button", name="Collect into workspace…", exact=True).click()
        dlg = self.page.locator("dialog.app-dialog")
        dlg.wait_for(state="visible")
        out_folder = step.get("out", "sources/battle-evidence")
        dlg.get_by_label("New folder in the workspace", exact=True).fill(out_folder)
        if step.get("omit_workspace"):
            dlg.get_by_label("Omit workspace paths from the manifest").check()
        dlg.get_by_role("button", name="Collect", exact=True).click()
        self.page.wait_for_function("() => location.hash.startsWith('#/sources')")
        if step.get("omit_workspace"):
            manifest = self.runtime.data_dir / "workspace" / "files" / out_folder / "manifest.json"
            sources = json.loads(manifest.read_text(encoding="utf-8"))["sources"]
            _assert_product(sources and all("workspace" not in s for s in sources), "Private workspace retained")
        self._wait_settled(500)
        self.state["collection"] = out_folder
        return {"collection": out_folder, "selected_records": count, "checkbox_box": target_box}

    def verb_inspect_sources(self, step: dict):
        self.verb_open_route({"route": "#/sources", "expect_heading": "Sources"})
        collection = step.get("collection") or self.state.get("collection")
        _assert_product(bool(collection), "No collection specified for inspect_sources")
        card = self.page.locator(f'.card.collection[data-path="{collection}"]')
        card.wait_for(state="visible")
        # Wait for auto-verify to settle.
        self.page.wait_for_function(
            """(path) => {
                const c = document.querySelector(`.card.collection[data-path="${CSS.escape(path)}"]`);
                return c && c.textContent.includes("Integrity verified");
            }""",
            arg=collection,
        )
        for starter in ("Investigation", "Article", "Presentation", "Long-form"):
            _assert_product(
                card.get_by_role("button", name=starter, exact=True).is_visible(),
                f"Primary starter button {starter!r} not visible on Sources card",
            )
        _assert_product(
            card.get_by_role("link", name="Open in Create", exact=True).is_visible(),
            "Open in Create link not visible on Sources card",
        )

        more = card.locator("details.more-outcomes")
        _assert_product(
            "More outcomes (11)" in more.locator("summary").inner_text(),
            f"Expected 'More outcomes (11)' summary, got {more.locator('summary').inner_text()!r}",
        )
        more.locator("summary").click()
        _assert_product(
            more.evaluate("el => el.open"),
            "More outcomes drawer failed to open",
        )
        # Re-verify and confirm drawer stays open across auto/manual verify redraw!
        card.get_by_role("button", name="Verify", exact=True).click()
        self._wait_settled(400)
        _assert_product(
            card.locator("details.more-outcomes").evaluate("el => el.open"),
            "More outcomes drawer collapsed after Verify redraw",
        )

        if step.get("click_outcome_link"):
            target_label = step["click_outcome_link"]
            card.locator("details.more-outcomes").get_by_role("link", name=target_label, exact=True).click()
            self.page.wait_for_function("() => location.hash.startsWith('#/studio/')")
            self._wait_settled(500)
        return {"collection": collection, "more_persisted": True}

    def verb_run_studio_action(self, step: dict):
        if step.get("navigate", True):
            self.verb_open_route({"route": "#/studio", "expect_heading": "Create from your recorded work"})
        if step.get("expect_cold_start"):
            guide = self.page.locator(".cold-start")
            _assert_product(guide.is_visible(), "Expected Create cold-start guide when 0 collections exist")
            text = guide.inner_text()
            for item in ("Browse Sessions offline", "Ask about previous agent sessions"):
                _assert_product(item in text, f"Cold-start guide missing {item!r}")
            return {"cold_start": True}

        sources_select = self.page.get_by_label("Source collection", exact=True)
        outcome_select = self.page.get_by_label("What would you like to make?", exact=True)

        if step.get("expect_selected_collection"):
            actual_col = sources_select.input_value()
            _assert_product(
                actual_col == step["expect_selected_collection"],
                f"Expected preselected collection {step['expect_selected_collection']!r}, got {actual_col!r}",
            )
        if step.get("expect_selected_outcome"):
            actual_out = outcome_select.input_value()
            _assert_product(
                actual_out == step["expect_selected_outcome"],
                f"Expected preselected outcome {step['expect_selected_outcome']!r}, got {actual_out!r}",
            )

        if step.get("outcome"):
            outcome_select.select_option(step["outcome"])
            self._wait_settled(150)
        if step.get("collection"):
            sources_select.select_option(step["collection"])
            self._wait_settled(150)

        if step.get("expect_disabled_reason"):
            submit_btn = self.page.locator("#view-studio button[type='submit']")
            _assert_product(submit_btn.is_disabled(), "Expected model-assisted Create CTA to be disabled without a model")
            reason = self.page.locator("#view-studio .action-reason").inner_text().strip()
            _assert_product(
                step["expect_disabled_reason"] in reason,
                f"Expected disabled reason containing {step['expect_disabled_reason']!r}, got {reason!r}",
            )
            return {"disabled_reason": reason}

        if step.get("output"):
            out_value = step["output"]
            if outcome_select.input_value() == "replay":
                self.page.get_by_label("Replay output in the workspace", exact=True).fill(out_value)
            else:
                self.page.get_by_label("Bundle output in the workspace", exact=True).fill(out_value)

        self.page.locator("#view-studio button[type='submit']").click()
        self.page.locator("#view-studio .studio-report").wait_for(state="visible")
        self.page.wait_for_function(
            """() => {
                const el = document.querySelector("#view-studio .studio-report");
                return el && el.textContent.trim().length > 0 && !el.textContent.includes("Reading source collections");
            }"""
        )
        report_text = self.page.locator("#view-studio .studio-report").inner_text().strip()
        self.evidence.write_snapshot(f"studio_report_{step.get('id', 'action')}.txt", report_text)
        if step.get("expect_report_contains"):
            _assert_product(
                step["expect_report_contains"] in report_text,
                f"Studio report missing {step['expect_report_contains']!r}: {report_text}",
            )
        return {"report": report_text}

    def verb_inspect_files_and_quote(self, step: dict):
        self.verb_open_route({"route": "#/files", "expect_heading": "Files"})
        self.page.locator("#fileList button").first.wait_for(state="visible")

        filter_input = self.page.get_by_label("Filter files", exact=True)
        total_before = self.page.locator("#fileList button").count()
        needle = step.get("filter_query", "context-pack")
        filter_input.fill(needle)
        self._wait_settled(150)
        filtered_count = self.page.locator("#fileList button").count()
        _assert_product(
            0 < filtered_count <= total_before,
            f"Files instant filter for {needle!r} returned {filtered_count} of {total_before}",
        )
        # Refresh must preserve filter text!
        self.page.get_by_role("button", name="Refresh files", exact=True).click()
        self._wait_settled(400)
        _assert_product(
            filter_input.input_value() == needle,
            f"Refresh files wiped filter input: got {filter_input.input_value()!r}",
        )
        # Preview filtered file & run share-safe check if requested.
        self.page.locator("#fileList button").first.click()
        self.page.locator("#filePreview").wait_for(state="visible")
        self._wait_settled(300)
        preview_text = self.page.locator("#fileContent").inner_text()
        for secret in SYNTH_SECRET_MARKERS:
            _assert_product(secret not in preview_text, "Raw synthetic credential leaked into file preview")

        if step.get("check_share_safe"):
            rev_summary = self.page.get_by_text("Revisions, receipts and sharing review", exact=True)
            rev_summary.click()
            self.page.get_by_role("button", name="Check before sharing", exact=True).wait_for(state="visible")
            self.page.get_by_role("button", name="Check before sharing", exact=True).click()
            self._wait_settled(600)
            rev_text = self.page.locator(".revision-controls").inner_text()
            self.evidence.write_snapshot("share_safe_ui.txt", rev_text)

        # Quote Checker search-backed record picker with Markdown + identifiers!
        if step.get("check_quote", True):
            collection = step.get("collection") or self.state.get("collection")
            quote_text = step.get("quote", SYNTH_QUOTE_MARKDOWN)
            qc = self.page.locator("#quoteCheck details.quote-check")
            if not qc.evaluate("el => el.open"):
                qc.locator("summary").click()
            self._wait_settled(400)
            qc.get_by_label("Collection", exact=True).select_option(collection)
            qc.get_by_label("Quote", exact=True).fill(quote_text)
            qc.get_by_role("button", name="Find matching records", exact=True).click()
            match_btn = qc.locator(".quote-matches button").first
            match_btn.wait_for(state="visible")
            match_label = match_btn.inner_text()
            match_btn.click()
            record_id = qc.get_by_label("Record", exact=True).input_value()
            _assert_product(bool(record_id), "Clicking matching record did not fill Record input")

            # Verify exact literal substring in quote checker matches!
            qc.get_by_label("Quote", exact=True).fill("Explicit presence checks preserved zero-valued quantities")
            qc.get_by_role("button", name="Check", exact=True).click()
            self.page.wait_for_function(
                """() => {
                    const st = document.querySelector("#quoteCheck [role='status']");
                    return st && st.textContent.includes("Matched");
                }"""
            )
            return {
                "total_files": total_before,
                "filtered_files": filtered_count,
                "quote_match_label": match_label[:120],
                "filled_record_id": record_id,
            }
        return {"total_files": total_before, "filtered_files": filtered_count}

    def verb_inspect_models(self, step: dict):
        self.verb_open_route({"route": "#/models", "expect_heading": "Models"})
        self.page.locator(".prov-card").first.wait_for(state="visible")
        self._wait_settled(300)

        total_cards = self.page.locator(".prov-card").count()
        _assert_product(total_cards >= 5, f"Expected real Compa provider roster (>=5 cards), got {total_cards}")
        metrics = self._measure_layout()
        _assert_product(
            metrics["clippedProviderCards"] == 0,
            f"Found {metrics['clippedProviderCards']} clipped provider cards on Models screen",
        )

        # Exercise search & filter chips in place without crashing or inventing providers.
        search = self.page.get_by_label("Filter providers", exact=True)
        search.fill("OpenAI")
        self._wait_settled(150)
        visible_openai = self.page.locator(".prov-card:visible").count()
        _assert_product(0 < visible_openai < total_cards, f"Provider search for OpenAI matched {visible_openai}/{total_cards}")
        search.fill("")

        self.page.get_by_role("button", name="Local", exact=True).click()
        self._wait_settled(150)
        local_count = self.page.locator(".prov-card:visible").count()
        _assert_product(local_count > 0, "Local provider filter showed 0 providers from Compa roster")

        self.page.get_by_role("button", name="Custom", exact=True).click()
        self._wait_settled(150)
        custom_count = self.page.locator(".prov-card:visible").count()
        _assert_product(custom_count > 0, "Custom provider filter showed 0 providers from Compa roster")

        self.page.get_by_role("button", name="All", exact=True).click()
        self._wait_settled(150)
        all_after = self.page.locator(".prov-card:visible").count()
        _assert_product(all_after == total_cards, f"All filter restored {all_after}/{total_cards} cards")

        return {
            "total_providers": total_cards,
            "local_providers": local_count,
            "custom_providers": custom_count,
        }

    def verb_check_project_and_mobile(self, step: dict):
        self.verb_open_route({"route": "#/project", "expect_heading": "Project work"})
        if step.get("expect_open_files_link", True):
            link = self.page.locator("#view-project").get_by_role("link", name="Open Files", exact=True)
            _assert_product(
                link.is_visible() and link.get_attribute("href") == "#/files",
                "Expected empty Project deliverables to link directly to #/files",
            )
        # Check Assistant mobile layout headroom (#chatScroll >= 240px)
        self.verb_open_route({"route": "#/assistant"})
        return self.verb_capture_screen(
            {"name": "assistant_mobile_headroom", "mobile": True, "min_chat_scroll_height": 240}
        )

    def verb_exercise_proxy(self, step: dict):
        pack_rel = step.get("pack", "context-pack.json")
        pack_path = self.runtime.data_dir / "workspace" / "files" / pack_rel
        _assert_product(pack_path.is_file(), f"Context pack not found at {pack_path}")

        telemetry_log = self.evidence.snapshots_dir / "proxy_telemetry.jsonl"
        proxy_url, upstream = self.runtime.start_proxy(pack_path=pack_path, telemetry_log=telemetry_log)

        payload = json.dumps(
            {
                "model": "synthetic-model",
                "messages": [{"role": "user", "content": "Summarize the CSV importer fix."}],
            }
        ).encode("utf-8")
        req = urllib.request.Request(
            f"{proxy_url}/v1/chat/completions",
            data=payload,
            headers={
                "Content-Type": "application/json",
                "Authorization": f"Bearer {SYNTH_GITHUB_TOKEN}",
            },
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=10) as resp:
            status_code = resp.status
            body = resp.read().decode("utf-8", errors="replace")

        _assert_product(status_code == 200, f"midden-proxy returned HTTP {status_code}: {body}")
        _assert_product(len(upstream.received) == 1, f"Expected 1 upstream call, got {len(upstream.received)}")
        sent_msgs = upstream.received[0]["body"].get("messages", [])
        _assert_product(
            len(sent_msgs) == 2 and sent_msgs[0].get("role") == "system" and "Midden verified context pack" in sent_msgs[0].get("content", ""),
            f"midden-proxy did not inject verified context pack into system message: {sent_msgs}",
        )
        _assert_product(telemetry_log.is_file(), "midden-proxy did not write telemetry JSONL log")
        log_text = telemetry_log.read_text(encoding="utf-8")
        _assert_product(SYNTH_GITHUB_TOKEN not in log_text, "Bearer token leaked into proxy telemetry log")
        entry = json.loads(log_text.strip().splitlines()[-1])
        _assert_product(entry.get("pack_injected") is True, f"Telemetry did not report pack_injected=true: {entry}")
        return {"proxy_status": status_code, "pack_tokens": entry.get("pack_tokens")}

    def verb_test_boundaries(self, step: dict):
        results = {}

        # 1. Protected source store refusal: midden-ui -data inside a session store must refuse.
        claude_root = (self.runtime.store_meta.get("roots") or {}).get("claude")
        if claude_root:
            bad_data = Path(claude_root) / "nested-app-data"
            proc = subprocess.run(
                [
                    str(self.runtime.binaries.midden_ui),
                    "-core",
                    str(self.runtime.binaries.midden),
                    "-skills",
                    str(self.runtime.binaries.skills_dir),
                    "-data",
                    str(bad_data),
                    "-listen",
                    "127.0.0.1:0",
                    "-no-open",
                ],
                cwd=str(self.runtime.root),
                env=self.runtime.env,
                capture_output=True,
                text=True,
                timeout=15,
            )
            combined = proc.stdout + proc.stderr
            _assert_product(
                proc.returncode != 0 and "separate from session records" in combined,
                f"midden-ui did not refuse data folder inside session store: exit={proc.returncode}, out={combined}",
            )
            results["protected_store_refused"] = True

        # 2. Non-overwrite refusal: re-running replay to an existing output must fail without modifying it.
        existing_rel = step.get("existing_file", "battle-replay.cast")
        existing = self.runtime.data_dir / "workspace" / "files" / existing_rel
        collection = step.get("collection") or self.state.get("collection")
        if existing.is_file() and collection:
            before_bytes = existing.read_bytes()
            proc = subprocess.run(
                [
                    str(self.runtime.binaries.midden),
                    "replay",
                    "--collection",
                    collection,
                    "--out",
                    existing_rel,
                    "--json",
                ],
                cwd=str(self.runtime.data_dir / "workspace" / "files"),
                env=self.runtime.env,
                capture_output=True,
                text=True,
                timeout=20,
            )
            _assert_product(proc.returncode != 0, "midden replay overwrote an existing file instead of refusing")
            _assert_product(existing.read_bytes() == before_bytes, "Existing file bytes mutated on refused overwrite")
            results["non_overwrite_enforced"] = True

        # 3. Kernel config secret-forwarding safety check (credential-shaped MIDDEN_API_KEY_FILE blocked!).
        kernel_cfg_path = self.runtime.data_dir / "kernel" / "config.json"
        if kernel_cfg_path.is_file():
            raw_cfg = kernel_cfg_path.read_text(encoding="utf-8")
            _assert_product(
                "MIDDEN_API_KEY_FILE" not in raw_cfg and "synthetic-do-not-forward-secret-path" not in raw_cfg,
                "Credential-shaped env var MIDDEN_API_KEY_FILE leaked into kernel/config.json",
            )
            _assert_product(
                "MIDDEN_HARNESS_DIR" in raw_cfg and "MIDDEN_GEMINI_ROOT" in raw_cfg,
                "Valid custom harness env vars (MIDDEN_HARNESS_DIR, MIDDEN_GEMINI_ROOT) missing from kernel/config.json",
            )
            results["kernel_env_hygiene"] = True

        return results

    def verb_assert_clean_stores_and_no_errors(self, step: dict):
        integrity = self.runtime.verify_stores_untouched()
        if integrity.get("checked"):
            _assert_product(
                integrity["untouched"],
                f"Source session stores were modified during read-only battle run: {integrity}",
                integrity,
            )
        _assert_product(
            len(self.evidence.page_errors) == 0,
            f"Uncaught browser page errors: {self.evidence.page_errors}",
        )
        _assert_product(
            len(self.evidence.http_errors) == 0,
            f"Server 5xx responses observed: {self.evidence.http_errors}",
        )
        return integrity

    # --- Deep 100%-Coverage Verbs ------------------------------------------

    def verb_test_automated_and_pagination(self, step: dict):
        self.verb_open_route({"route": "#/sessions", "expect_heading": "Sessions"})
        self.page.get_by_label("Updated", exact=True).select_option("0")
        self._wait_settled(400)
        res = {}
        if step.get("expect_hidden_automated"):
            show_btn = self.page.locator("#view-sessions").get_by_role("button", name="Show them", exact=True)
            _assert_product(show_btn.is_visible(), "Expected 'automated session hidden — Show them' button in Sessions")
            before_count = self.page.locator("table.sessions tbody tr").count()
            show_btn.click()
            self._wait_settled(400)
            after_count = self.page.locator("table.sessions tbody tr").count()
            _assert_product(after_count > before_count, f"Show automated did not increase rows ({before_count} -> {after_count})")
            res["automated_revealed"] = after_count - before_count
        if step.get("expect_pagination"):
            next_btn = self.page.locator("#view-sessions").get_by_role("button", name="Next", exact=True)
            _assert_product(next_btn.is_enabled(), "Expected Sessions pagination Next button enabled with 60+ sessions")
            next_btn.click()
            self._wait_settled(400)
            prev_btn = self.page.locator("#view-sessions").get_by_role("button", name="Previous", exact=True)
            _assert_product(prev_btn.is_enabled(), "Expected Sessions pagination Previous button enabled on page 2")
            prev_btn.click()
            self._wait_settled(400)
            res["pagination_ok"] = True
        return res

    def verb_exercise_evidence_deep(self, step: dict):
        open_btn = self.page.get_by_role("button", name="Open evidence", exact=True)
        open_btn.wait_for(state="visible")
        open_btn.click()
        self.page.locator("#view-evidence .rec").first.wait_for(state="visible")
        self._wait_settled(300)

        # 1. List assets & verify embedded PNG asset tile renders.
        assets_btn = self.page.locator("#view-evidence").get_by_role("button", name="List assets", exact=True)
        assets_btn.click()
        self.page.locator("#view-evidence .assets .tile").first.wait_for(state="visible")
        asset_count = self.page.locator("#view-evidence .assets .tile").count()
        _assert_product(asset_count >= 1, f"Expected >=1 embedded asset tile in Evidence, got {asset_count}")

        # 2. Expand ± context on record #1 and verify neighbor row appears.
        ctx_btn = self.page.locator("#view-evidence .rec").nth(1).get_by_role("button", name="± context", exact=True)
        ctx_btn.click()
        self.page.locator("#view-evidence .ctx").first.wait_for(state="visible")
        ctx_count = self.page.locator("#view-evidence .ctx").count()
        _assert_product(ctx_count >= 1, "± context did not reveal surrounding records")

        # 3. Search inside pinned view -> verify hit -> Back to sample.
        self.page.get_by_label("Search this view", exact=True).fill("CSV_IMPORT_MODE")
        self.page.locator("#view-evidence").get_by_role("button", name="Search", exact=True).click()
        back = self.page.locator("#view-evidence").get_by_role("button", name="Back to sample", exact=True)
        back.wait_for(state="visible")
        self.page.locator("#view-evidence .rec").filter(has_text="CSV_IMPORT_MODE").first.wait_for(state="visible")
        back.click()
        # The single search hit is still present while the sample is being reopened.
        back.wait_for(state="hidden")

        # 4. Tick 3 records and Collect WITH assets into out folder.
        boxes = self.page.locator("#view-evidence .rec input[type='checkbox']")
        boxes.nth(2).wait_for(state="visible")
        for i in range(3):
            boxes.nth(i).check()
        self.page.get_by_role("button", name="Collect into workspace…", exact=True).click()
        dlg = self.page.get_by_role("dialog", name="Collect 3 records", exact=True)
        dlg.wait_for(state="visible")
        out_folder = step.get("out", "sources/importer-battle")
        dlg.get_by_label("New folder in the workspace", exact=True).fill(out_folder)
        if step.get("copy_assets", True):
            dlg.get_by_label("Copy available images and files").check()
        dlg.get_by_role("button", name="Collect", exact=True).click()
        self.page.wait_for_function("() => location.hash.startsWith('#/sources')")
        saved = self.page.locator(f'.card.collection[data-path="{out_folder}"]')
        saved.filter(has_text="3 records").wait_for(state="visible")
        if step.get("copy_assets", True):
            _assert_product("no assets" not in saved.inner_text(), "The selected asset was not collected")
        self.state["collection"] = out_folder
        return {"collection": out_folder, "asset_tiles": asset_count, "context_rows": ctx_count}

    def verb_exercise_sources_deep(self, step: dict):
        self.verb_open_route({"route": "#/sources", "expect_heading": "Sources"})
        primary = step.get("collection") or self.state.get("collection")
        card = self.page.locator(f'.card.collection[data-path="{primary}"]')
        card.wait_for(state="visible")
        self.page.wait_for_function(
            """(path) => {
                const c = document.querySelector(`.card.collection[data-path="${CSS.escape(path)}"]`);
                return c && c.textContent.includes("Integrity verified");
            }""",
            arg=primary,
        )

        # Inline Read
        card.get_by_role("button", name="Read", exact=True).click()
        card.locator(".collection-panel .rec").first.wait_for(state="visible")
        read_rows = card.locator(".collection-panel .rec").count()
        _assert_product(read_rows == 3, f"Expected the three selected sample records, got {read_rows}")

        # Inline Search
        card.get_by_role("button", name="Search", exact=True).click()
        card.locator('.collection-panel input[type="search"]').fill("CSV_IMPORT_MODE")
        card.locator('.collection-panel button[type="submit"]').click()
        card.locator(".collection-panel .rec").first.wait_for(state="visible")
        card.locator(".collection-panel").get_by_role("button", name="Close", exact=True).click()
        self._wait_settled(200)

        # Export dialog (directory copy)
        card.get_by_role("button", name="Export…", exact=True).click()
        dlg = self.page.locator("dialog.app-dialog")
        dlg.wait_for(state="visible")
        dlg.get_by_role("button", name="Export", exact=True).click()
        dlg.wait_for(state="detached")

        # The first checkbox can be the export of the primary collection itself.
        secondary = step["merge_with"]
        card.get_by_role("button", name="Merge…", exact=True).click()
        mdlg = self.page.get_by_role("dialog", name="Merge into a new collection", exact=True)
        mdlg.get_by_role("checkbox", name=f"{secondary} (2 records)", exact=True).check()
        mdlg.get_by_role("button", name="Merge", exact=True).click()
        mdlg.wait_for(state="detached")
        merged = self.page.locator(f'.card.collection[data-path="{primary}-merged"]')
        merged.filter(has_text="5 records").filter(has_text="2 source sessions").filter(
            has_text="Integrity verified"
        ).wait_for(state="visible")

        # Check More outcomes drawer persists across Verify redraw.
        more = card.locator("details.more-outcomes")
        if not more.evaluate("el => el.open"):
            more.locator("summary").click()
        card.get_by_role("button", name="Verify", exact=True).click()
        self._wait_settled(400)
        _assert_product(card.locator("details.more-outcomes").evaluate("el => el.open"), "More outcomes collapsed after Verify")
        return {"read_rows": read_rows, "exported": True, "merged": True, "merged_with": secondary}

    def verb_seed_workspace_artifacts(self, step: dict):
        files_dir = self.runtime.data_dir / "workspace" / "files"
        collection = step.get("collection") or self.state.get("collection") or "sources/importer-battle"
        seed_workspace_artifacts(files_dir, collection_rel=collection)
        return {"seeded_dir": str(files_dir), "collection": collection}

    def verb_exercise_all_offline_studio_outcomes(self, step: dict):
        collection = step.get("collection") or self.state.get("collection")
        _assert_product(bool(collection), "Collection required for offline Studio outcomes")
        files_dir = self.runtime.data_dir / "workspace" / "files"
        if not (files_dir / "intent.json").is_file():
            seed_workspace_artifacts(files_dir, collection_rel=collection)

        built = {}
        outcomes = [
            ("replay", "battle-replay.cast", "Saved"),
            ("context-pack", "context-pack.json", "Context pack selected"),
            ("skill-bundle", "skill-bundle-out", "Built skill bundle"),
            ("flow-bundle", "flow-bundle-out", "Built flow bundle"),
            ("corpus", "corpus-out", "Built deterministic corpus"),
        ]
        for outcome_id, out_name, expected in outcomes:
            res = self.verb_run_studio_action(
                {
                    "id": f"offline_{outcome_id}",
                    "navigate": True,
                    "outcome": outcome_id,
                    "collection": collection,
                    "output": out_name,
                    "expect_report_contains": expected,
                }
            )
            _assert_product((files_dir / out_name).exists(), f"Studio {outcome_id} did not create {out_name}")
            built[outcome_id] = res["report"][:120]
        return built

    def verb_exercise_files_deep(self, step: dict):
        self.verb_open_route({"route": "#/files", "expect_heading": "Files"})
        self.page.get_by_role("button", name="Refresh files", exact=True).click()
        self._wait_settled(400)

        # 1. Instant filter + refresh persistence.
        flt = self.page.get_by_label("Filter files", exact=True)
        flt.fill("article-draft")
        self._wait_settled(150)
        self.page.get_by_role("button", name="Refresh files", exact=True).click()
        self._wait_settled(300)
        _assert_product(flt.input_value() == "article-draft", "Filter text lost across Refresh")
        self.page.locator("#fileList button").filter(has_text="article-draft.md").first.click()
        self.page.locator("#fileMarkdown").wait_for(state="visible")

        # Verify Markdown rendered + XSS img blocked + Show source + Expand preview modal!
        _assert_product(
            self.page.locator("#fileMarkdown img").count() == 0,
            "Unsafe raw HTML <img> rendered inside Markdown preview",
        )
        self.page.get_by_role("button", name="Show source", exact=True).click()
        _assert_product(self.page.locator("#fileContent").is_visible(), "Show source did not display raw Markdown")
        _assert_product(
            self.page.locator("#toggleSource").get_attribute("aria-pressed") == "true",
            "Show source did not set aria-pressed=true",
        )
        self.page.get_by_role("button", name="Show source", exact=True).click()
        _assert_product(
            self.page.locator("#fileMarkdown").is_visible(),
            "Toggling Show source off did not restore formatted Markdown",
        )
        self.page.get_by_role("button", name="Expand preview", exact=True).click()
        self.page.locator("#previewDialog").wait_for(state="visible")
        self.page.get_by_role("button", name="Close preview", exact=True).click()

        # 2. Revisions: Save snapshot with evidence pack -> Verify receipt -> Check before sharing -> Side-by-side diff!
        collection = step.get("collection") or self.state.get("collection")
        rev = self.page.locator("#revisionPanel details.revisions")
        if not rev.evaluate("el => el.open"):
            rev.locator("summary").click()
        self._wait_settled(400)
        if collection:
            rev.get_by_label("Evidence pack for snapshot and sharing review", exact=True).select_option(collection)
        rev.get_by_role("button", name="Save revision snapshot", exact=True).click()
        self.page.wait_for_function(
            "() => document.querySelector('#revisionPanel')?.textContent?.includes('Saved revision:')"
        )
        self._wait_settled(400)

        # Compare side by side with versions/v1/article-draft.md
        rev.get_by_label("Compare with", exact=True).select_option("versions/v1/article-draft.md")
        rev.get_by_role("button", name="Compare side by side", exact=True).click()
        rev.locator(".revision-grid").wait_for(state="visible")
        diff_text = rev.locator(".revision-grid").inner_text()
        _assert_product("Initial hypothesis" in diff_text, "Side-by-side comparison missing v1 content")

        # Check before sharing (share-safe)
        rev.get_by_role("button", name="Check before sharing", exact=True).click()
        self._wait_settled(500)
        self.evidence.write_snapshot("files_revisions_and_diff.txt", rev.inner_text())

        # Capture Markdown + Revisions + Side-by-side diff!
        self.verb_capture_screen({"name": "files_markdown_and_diff", "scroll_top": True, "mobile": False})

        # 3. Quote Checker positive + negative checks.
        if collection:
            qc = self.page.locator("#quoteCheck details.quote-check")
            if not qc.evaluate("el => el.open"):
                qc.locator("summary").click()
            self._wait_settled(400)
            qc.get_by_label("Collection", exact=True).select_option(collection)
            qc.get_by_label("Quote", exact=True).fill(SYNTH_QUOTE_MARKDOWN)
            qc.get_by_role("button", name="Find matching records", exact=True).click()
            qc.locator(".quote-matches button").first.wait_for(state="visible")
            qc.locator(".quote-matches button").first.click()
            qc.get_by_label("Quote", exact=True).fill("Explicit presence checks preserved zero-valued quantities")
            qc.get_by_role("button", name="Check", exact=True).click()
            self.page.wait_for_function("() => document.querySelector('#quoteCheck [role=\"status\"]')?.textContent?.includes('Matched')")
            self.verb_capture_screen({"name": "files_quote_matched", "scroll_into_view": "#quoteCheck", "mobile": True})

            # Negative check: mismatched quote must say Not found!
            qc.get_by_label("Quote", exact=True).fill("This fabricated quote never existed anywhere")
            qc.get_by_role("button", name="Check", exact=True).click()
            self.page.wait_for_function("() => document.querySelector('#quoteCheck [role=\"status\"]')?.textContent?.includes('Not found')")

        # 4. Sandboxed HTML deck preview (verify script runs + parent blocked!).
        flt.fill("")
        self._wait_settled(150)
        self.page.locator("#fileList button").filter(has_text="deck-preview.html").first.click()
        self.page.locator("#fileFrame").wait_for(state="visible")
        self._wait_settled(400)
        frame = self.page.frame_locator("#fileFrame")
        _assert_product(
            "Sandbox parent access blocked" in frame.locator("#sandboxCheck").inner_text(),
            "HTML deck sandbox check failed",
        )
        frame.locator("#nextSlide").click()
        _assert_product(
            "Slide 2" in frame.locator("#slideText").inner_text(),
            "Interactive script inside sandboxed HTML deck did not run",
        )
        self.verb_capture_screen({"name": "files_html_deck_preview", "scroll_top": True, "mobile": False})

        # 5. PNG image & WAV audio native media previews.
        self.page.locator("#fileList button").filter(has_text="architecture-diagram.png").first.click()
        img = self.page.locator("#fileMedia img")
        img.wait_for(state="visible")
        _assert_product(img.evaluate("el => el.complete && el.naturalWidth === 1"), "PNG artifact did not decode in preview")

        self.page.locator("#fileList button").filter(has_text="narration-sample.wav").first.click()
        audio = self.page.locator("#fileMedia audio")
        audio.wait_for(state="visible")

        return {"markdown": True, "diff": True, "quote_pos_neg": True, "html_sandbox": True, "png": True, "wav": True}

    def verb_exercise_usage_screen(self, step: dict):
        self.verb_open_route({"route": "#/usage", "expect_heading": "Recorded usage"})
        self.page.get_by_label("Call period", exact=True).select_option("0")
        self.page.get_by_role("button", name="Read usage", exact=True).click()
        self.page.locator("#view-usage table.usage-table tbody tr").first.wait_for(state="visible")
        self._wait_settled(300)
        table_text = self.page.locator("#view-usage table.usage-table").inner_text()
        self.evidence.write_snapshot("usage_table.txt", table_text)

        row_count = self.page.locator("#view-usage table.usage-table tbody tr").count()
        _assert_product(row_count >= 4, f"Expected multi-harness multi-week usage rows (>=4), got {row_count}")
        for expected in ("Claude Code", "Copilot CLI", "OpenCode", "Gemini CLI"):
            _assert_product(expected in table_text, f"Usage table missing harness {expected!r}")
        _assert_product("Not recorded" in table_text, "Usage table did not preserve 'Not recorded' for missing cost")
        _assert_product("2.5" in table_text, "Usage table missing Copilot AIU (2.5)")
        return {"rows": row_count}

    def verb_exercise_project_screen(self, step: dict):
        self.verb_open_route({"route": "#/project", "expect_heading": "Project work"})
        self.page.locator("#view-project .plain-list").first.wait_for(state="visible")
        text = self.page.locator("#view-project").inner_text()
        self.evidence.write_snapshot("project_snapshot.txt", text)
        _assert_product("article-draft.md" in text, "Project deliverables missing article-draft.md")
        _assert_product("deck-preview.html" in text, "Project deliverables missing deck-preview.html")
        self.verb_capture_screen({"name": "project_linked_deliverables", "mobile": True})

        # Empty repository filter must show Open Files link!
        self.page.locator("#view-project").get_by_label("Repository contains", exact=True).fill("nonexistent-repo-xyz")
        self.page.locator("#view-project").get_by_role("button", name="Read project", exact=True).click()
        self._wait_settled(500)
        link = self.page.locator("#view-project").get_by_role("link", name="Open Files", exact=True)
        _assert_product(link.is_visible() and link.get_attribute("href") == "#/files", "Empty Project deliverables missing Open Files link")
        return {"deliverables_linked": True, "empty_link_ok": True}

    def verb_exercise_capabilities_and_jobs(self, step: dict):
        # 1. Capabilities screen (desktop + mobile).
        self.verb_open_route({"route": "#/capabilities", "expect_heading": "Capabilities and voice"})
        self._wait_settled(400)
        self.verb_capture_screen({"name": "capabilities_and_voice", "mobile": True})

        # 2. Create one conversation via API so Jobs has a real delivery target!
        conv = self.page.evaluate(
            """async () => {
                const st = await (await fetch('/api/status')).json();
                const res = await fetch('/api/sessions', {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', 'X-Midden-CSRF': st.csrfToken},
                    body: JSON.stringify({title: 'Weekly digest delivery'})
                });
                return res.json();
            }"""
        )
        _assert_product(bool(conv.get("id")), f"Failed creating delivery conversation for Jobs: {conv}")
        # Reload so app.js refreshes ctx.conversations() with the new delivery target.
        self.page.reload(wait_until="networkidle")
        self._wait_settled(300)

        # 3. Scheduled jobs full CRUD against live compa-kernel!
        self.verb_open_route({"route": "#/jobs", "expect_heading": "Scheduled reports"})
        # Wait for kernel ready & conversation option populated.
        self.page.wait_for_function(
            "(convId) => document.querySelector(`#view-jobs select option[value=\"${convId}\"]`) !== null",
            arg=conv["id"],
        )
        self.page.get_by_label("Job name", exact=True).fill("Weekly Importer Digest")
        self.page.get_by_label("Delivery conversation", exact=True).select_option(conv["id"])
        self.page.get_by_label("Report request and selected sources", exact=True).fill(
            "Summarize this week's importer sessions and cite exact records."
        )
        self.page.get_by_role("button", name="Save scheduled job", exact=True).click()
        self.page.locator("#view-jobs table tbody tr").first.wait_for(state="visible")
        self._wait_settled(300)
        self.verb_capture_screen({"name": "scheduled_jobs_active", "mobile": True})

        # Reload and confirm persistence in kernel scheduler store!
        self.page.reload(wait_until="networkidle")
        self.page.locator("#view-jobs table tbody tr").first.wait_for(state="visible")
        # Toggle Disable -> Enable -> Remove cleanly
        self.page.locator("#view-jobs").get_by_role("button", name="Disable", exact=True).click()
        self.page.locator("#view-jobs").get_by_role("button", name="Enable", exact=True).wait_for(state="visible")
        self.page.locator("#view-jobs").get_by_role("button", name="Remove job", exact=True).click()
        self._wait_settled(400)
        _assert_product(
            self.page.locator("#view-jobs table tbody tr").count() == 0,
            "Scheduled job was not removed cleanly",
        )
        return {"conversation_id": conv["id"], "jobs_crud_ok": True}

    def verb_exercise_live_kernel_assistant(self, step: dict):
        llm = self.runtime.start_mock_llm()

        # 1. Connect loopback OpenAI-compatible server via real Models UI!
        self.verb_open_route({"route": "#/models", "expect_heading": "Models"})
        self.page.locator(".prov-card").first.wait_for(state="visible")
        card = self.page.locator('.prov-card[data-provider="custom_openai"]')
        card.get_by_role("button", name="Connect", exact=True).click()
        dlg = self.page.locator("dialog.app-dialog")
        dlg.wait_for(state="visible")
        dlg.get_by_label("Address", exact=True).fill(llm.url)
        dlg.get_by_label("API key (optional)", exact=True).fill("synthetic-battle-key")
        dlg.get_by_role("button", name="Connect", exact=True).click()
        dlg.wait_for(state="detached")
        self._wait_settled(500)

        # Verify connected badge is visible & NOT clipped on desktop OR mobile!
        _assert_product(
            "connected" in card.inner_text().lower(),
            "Expected 'connected' chip on Custom OpenAI-compatible card after connecting",
        )
        self.verb_capture_screen({"name": "models_connected_badge", "mobile": True})
        metrics = self._measure_layout()
        _assert_product(metrics["clippedProviderCards"] == 0, "Connected provider card chip/button clipped!")

        # Expand instance models & run real Test tool calling probe!
        inst = self.page.locator(".card.instance").first
        inst.locator("summary").click()
        inst.get_by_role("button", name="Test tool calling", exact=True).first.click()
        self.page.wait_for_function(
            "() => document.querySelector('.card.instance')?.textContent?.includes('Tool calling: tested')"
        )
        self._wait_settled(300)

        # Confirm model chip in topbar turned green (ok) with connected model!
        chip_text = self.page.locator("#modelChip").inner_text().strip()
        _assert_product("battle-tool-model" in chip_text, f"Expected battle-tool-model in topbar chip, got {chip_text!r}")

        # 2. Prepare conversation from Create -> lands in Assistant with context tray!
        collection = step.get("collection") or self.state.get("collection")
        self.verb_open_route({"route": "#/studio", "expect_heading": "Create from your recorded work"})
        self.page.get_by_label("What would you like to make?", exact=True).select_option("article")
        self.page.get_by_label("Source collection", exact=True).select_option(collection)
        self.page.get_by_label("Audience, scope and delivery details", exact=True).fill("BATTLE_FULL_WORKFLOW")
        self.page.locator("#view-studio button[type='submit']").click()
        self.page.wait_for_function("() => location.hash.startsWith('#/assistant')")
        self._wait_settled(400)

        # Verify context tray + Preview what's sent!
        _assert_product(not self.page.locator("#contextTray").is_hidden(), "Expected #contextTray visible after Prepare")
        self.page.locator("#contextPreviewToggle").click()
        _assert_product(not self.page.locator("#contextPreview").is_hidden(), "Context preview did not expand")
        self.page.locator("#contextPreviewToggle").click()

        # 3. Send the real turn to compa-kernel!
        #    Kernel -> midden-core MCP midden_list -> ask_user Question card -> write_file Permission card -> Markdown reply!
        self.page.locator("#send").click()

        # Wait for real Question card from ask_user and answer it in the browser!
        qcard = self.page.locator(".question-card")
        qcard.wait_for(state="visible", timeout=30000)
        self.verb_capture_screen({"name": "assistant_live_question_card", "mobile": True})
        qcard.get_by_role("radio", name="Engineers", exact=False).click()
        qcard.get_by_role("button", name="Send answer", exact=True).click()

        # Wait for real Permission card for write_file and approve it!
        pcard = self.page.locator(".permission")
        pcard.wait_for(state="visible", timeout=30000)
        self.verb_capture_screen({"name": "assistant_live_permission_card", "mobile": True})
        pcard.get_by_role("button", name="Allow", exact=True).click()

        # Wait for turn completion + formatted Markdown reply!
        self.page.wait_for_function(
            "() => document.querySelector('#messages')?.textContent?.includes('Draft Ready') && document.getElementById('turnStatus')?.textContent?.includes('Ready')",
            timeout=30000,
        )
        self._wait_settled(400)
        self.verb_capture_screen({"name": "assistant_live_completed_turn", "mobile": True})

        # Verify the real article was written to workspace/files by compa-kernel!
        written = self.runtime.data_dir / "workspace" / "files" / "battle-article.md"
        _assert_product(written.is_file(), f"compa-kernel write_file did not create {written}")
        self.evidence.write_snapshot("assistant_transcript.txt", self.page.locator("#messages").inner_text())

        # 4. Reload persistence + draft preservation + Stop mid-turn + Delete conversation!
        self.page.reload(wait_until="networkidle")
        self.page.locator("#messages").wait_for(state="visible")
        _assert_product("Draft Ready" in self.page.locator("#messages").inner_text(), "Assistant reply lost after page reload")
        # These come from the real kernel's completed calls, not the model's Markdown or a file-list refresh.
        records = self.page.locator("#messages .record-results:not([open]) > summary").first
        if records.is_visible():
            records.click()
        record_link = self.page.locator("#messages .result-links button").filter(has_text="Open record").first
        record_link.wait_for(state="visible")
        record_id = record_link.get_attribute("data-record")
        _assert_product(bool(record_id), "The confirmed record has no identity")
        record_link.click()
        self.page.locator("#view-evidence .rec").first.wait_for(state="visible")
        _assert_product(self.page.locator("#view-evidence .rec").count() == 1 and
                        self.page.locator("#view-evidence .rec").first.get_attribute("data-record") == record_id,
                        "A turn result did not reopen its exact recorded evidence")
        self.page.locator("nav.side").get_by_role("link", name="Assistant", exact=True).click()
        self.page.get_by_role("button", name="Open file: battle-article.md", exact=True).click()
        self.page.locator("#fileMarkdown").wait_for(state="visible")
        _assert_product("Importer Rollback Postmortem" in self.page.locator("#fileMarkdown").inner_text(),
                        "A confirmed file result did not reopen the authored bytes")
        self.page.locator("nav.side").get_by_role("link", name="Assistant", exact=True).click()

        # Draft preservation across new conversation switch
        self.page.get_by_label("Message", exact=True).fill("Unsent follow-up draft")
        self.page.locator("#newSession").click()
        self._wait_settled(400)
        self.page.get_by_label("Message", exact=True).fill("BATTLE_SLOW_TURN")
        self.page.locator("#send").click()
        self.page.locator("#stop").wait_for(state="visible", timeout=10000)
        self.page.locator("#stop").click()
        self.page.wait_for_function(
            "() => document.getElementById('turnStatus')?.textContent?.includes('Ready')",
            timeout=15000,
        )
        self._wait_settled(300)

        # Delete the stopped conversation (handles window.confirm via dialog handler).
        self.page.once("dialog", lambda d: d.accept())
        self.page.locator("#deleteSession").click()
        self._wait_settled(400)

        return {
            "llm_calls": len(llm.trace),
            "question_answered": True,
            "permission_approved": True,
            "article_written": written.name,
            "stop_and_delete_ok": True,
        }

    def verb_exercise_mcp_stdio(self, step: dict):
        result = exercise_midden_mcp(
            self.runtime.binaries.midden,
            self.runtime.env,
            self.runtime.root,
            SYNTH_SECRET_MARKERS,
        )
        self.evidence.write_snapshot("mcp_stdio_result.json", result)
        return result
