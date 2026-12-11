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
)
from .lifecycle import ScenarioRuntime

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
        self.page.wait_for_load_state("networkidle")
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
        dlg.get_by_role("button", name="Collect", exact=True).click()
        self.page.wait_for_function("() => location.hash.startsWith('#/sources')")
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
            for item in ("Browse Sessions", "Collect Evidence", "Create"):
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
