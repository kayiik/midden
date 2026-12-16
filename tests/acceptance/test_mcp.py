"""A separate stdio client against the actual built Core executable."""
import json
import os
from pathlib import Path
import queue
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest


ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from test_support import build_or_use_core


class MCPProductTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build = tempfile.TemporaryDirectory(prefix="midden-mcp-product-")
        cls.addClassCleanup(cls.build.cleanup)
        cls.binary = build_or_use_core(cls.build.name)

    def test_list_find_read_collect_and_quote_check_use_the_same_real_core(self):
        with tempfile.TemporaryDirectory(prefix="midden-mcp-journey-") as directory:
            root = Path(directory)
            store = root / "sources" / "claude"
            transcript = store / "projects" / "fixture" / "mcp-session.jsonl"
            transcript.parent.mkdir(parents=True)
            source = [
                dict(type="user", cwd=str(root / "project"), version="2.1.272", timestamp="2026-10-01T12:00:00Z",
                     message=dict(role="user", content="Check the synthetic pipeline; the literal flag --all was discussed.")),
                dict(type="assistant", timestamp="2026-10-01T12:01:00Z",
                     message=dict(role="assistant", content="The synthetic pipeline passed.")),
            ]
            transcript.write_text("".join(json.dumps(record) + "\n" for record in source), encoding="utf-8")
            before = transcript.read_bytes()
            env = {key: value for key, value in os.environ.items() if not key.upper().startswith("MIDDEN_")}
            env.update(MIDDEN_HOME=str(root / "state"), MIDDEN_CLAUDE_ROOT=str(store))
            messages = queue.Queue()
            with (root / "mcp-stderr.log").open("w", encoding="utf-8") as diagnostics:
                process = subprocess.Popen([str(self.binary), "mcp"], cwd=root, env=env, stdin=subprocess.PIPE,
                                           stdout=subprocess.PIPE, stderr=diagnostics, text=True, encoding="utf-8")
                def reader():
                    try:
                        for line in process.stdout:
                            messages.put(json.loads(line))
                    except Exception as error:
                        messages.put(error)
                thread = threading.Thread(target=reader, daemon=True)
                thread.start()
                def request(method, params, id=1):
                    process.stdin.write(json.dumps(dict(jsonrpc="2.0", id=id, method=method, params=params)) + "\n")
                    process.stdin.flush()
                    response = messages.get(timeout=15)
                    if isinstance(response, Exception):
                        raise response
                    self.assertEqual(response["id"], id)
                    self.assertNotIn("error", response, response)
                    return response["result"]
                def tool(name, arguments):
                    result = request("tools/call", dict(name=name, arguments=arguments))
                    self.assertFalse(result.get("isError"), result)
                    return result["structuredContent"]
                try:
                    init = request("initialize", dict(protocolVersion="2025-06-18", capabilities={}, clientInfo=dict(name="independent-fixture", version="1")))
                    self.assertEqual(init["serverInfo"]["name"], "midden")
                    listed = request("tools/list", {})
                    self.assertIn("midden_collect", {item["name"] for item in listed["tools"]})
                    names = {item["name"] for item in listed["tools"]}
                    self.assertTrue({"midden_collection_read", "midden_collection_search", "midden_collection_verify", "midden_quote_check"} <= names)
                    sessions = tool("midden_list", dict(tool="claude", all=True))
                    self.assertEqual([s["id"] for s in sessions["sessions"]], ["mcp-session"])
                    found = tool("midden_find", dict(tool="claude", query="--all", all=True))
                    self.assertEqual(found["hits"][0]["session"]["id"], "mcp-session")
                    view = tool("midden_read", dict(tool="claude", session="mcp-session", limit=10))
                    record = next(r for r in view["records"] if "pipeline passed" in r["text"])
                    sample = tool("midden_read", dict(tool="claude", session="mcp-session", limit=1))
                    phrase = "pipeline passed" if "pipeline passed" not in sample["records"][0]["text"] else "--all"
                    match = tool("midden_search", dict(view=sample["view_id"], query=phrase))
                    self.assertEqual([r["id"] for r in match["records"]],
                                     [r["id"] for r in view["records"] if phrase in r["text"]])
                    self.assertEqual(match["records"][0]["reference"]["view_id"], match["view_id"])
                    with transcript.open("a", encoding="utf-8") as stream:
                        stream.write(json.dumps(dict(source[0], message=dict(role="user", content="Another later answer."))) + "\n")
                    capped = tool("midden_search", dict(view=sample["view_id"], query="later answer"))
                    self.assertEqual(capped["records"], [])
                    transcript.write_bytes(before)
                    collection = root / "evidence pack"
                    tool("midden_collect", dict(view=view["view_id"], records=[record["id"]], out=str(collection)))
                    self.assertTrue((collection / "manifest.json").is_file())
                    read = tool("midden_collection_read", dict(collection=str(collection), offset=0, limit=1))
                    self.assertEqual(read["total"], 1)
                    self.assertEqual(read["offset"], 0)
                    self.assertEqual([item["id"] for item in read["records"]], [record["id"]])
                    self.assertIn("clipped", read["records"][0])
                    searched = tool("midden_collection_search", dict(collection=str(collection), query="pipeline passed", offset=0, limit=1))
                    self.assertEqual(searched["total"], 1)
                    self.assertEqual(searched["records"][0]["id"], record["id"])
                    verified = tool("midden_collection_verify", dict(collection=str(collection)))
                    self.assertTrue(verified["valid"])
                    later = transcript.with_name("later-session.jsonl")
                    later.write_text(json.dumps(dict(source[0], message=dict(role="user", content="The later check is still pending."))) + "\n", encoding="utf-8")
                    correction = tool("midden_read", dict(tool="claude", session="later-session", limit=1))
                    chosen = [record["id"], correction["records"][0]["id"]]
                    combined = root / "combined"
                    tool("midden_collect", dict(view=view["view_id"], additional_views=[correction["view_id"]],
                                                records=chosen, out=str(combined)))
                    portable = root / "portable"
                    tool("midden_collect", dict(view=view["view_id"], records=[record["id"]],
                                                omit_workspace=True, out=str(portable)))
                    self.assertNotIn("workspace", json.loads((portable / "manifest.json").read_bytes())["sources"][0])
                    self.assertEqual((portable / "records.jsonl").read_bytes(), (collection / "records.jsonl").read_bytes())
                    saved = tool("midden_collection_read", dict(collection=str(combined)))
                    self.assertCountEqual([row["id"] for row in saved["records"]], chosen)
                    intent = dict(schema="midden.flow-intent/v1", name="review", intent="Review a correction",
                                  privacy_tier="private", proof_gates=["Check the original"], rollback="Keep the old draft.")
                    (root / "intent.json").write_text(json.dumps(intent), encoding="utf-8")
                    (root / "go.mod").write_text("module github.com/kayiik/midden\n", encoding="utf-8")
                    skill = root / "bundles" / "review"
                    skill.mkdir(parents=True)
                    (skill / "SKILL.md").write_text("---\nname: review\ndescription: Review evidence.\n---\n", encoding="utf-8")
                    for name, inputs in (("midden_skill_bundle", dict(name="review")),
                                         ("midden_flow_bundle", dict(intent="intent.json")),
                                         ("midden_corpus_export", dict(privacy="private", seed=42)),
                                         ("midden_context_pack", dict(budget=500))):
                        build = dict(inputs, collection="combined", out=name)
                        first = tool(name, build)
                        second = tool(name, dict(build, out=name + "-repeat"))
                        self.assertTrue(first["repeat_key"])
                        self.assertEqual(first["repeat_key"], second["repeat_key"])
                        for dest in (name, "combined/nested-output", "sources/claude/wrong-output"):
                            denied = request("tools/call", dict(name=name, arguments=dict(build, out=dest)))
                            self.assertTrue(denied["isError"], (name, dest))
                        self.assertFalse((combined / "nested-output").exists())
                        self.assertFalse((store / "wrong-output").exists())
                    self.assertEqual(json.loads((root / "midden_corpus_export" / "consent.json").read_bytes())["status"], "pending")
                    self.assertNotIn("records", first)
                    self.assertTrue(json.loads((root / "midden_context_pack").read_bytes())["records"])
                    tool("midden_quote_check", dict(collection=str(collection), record=record["id"], quote="synthetic pipeline passed"))
                    negative = request("tools/call", dict(name="midden_quote_check", arguments=dict(collection=str(collection), record=record["id"], quote="invented words")))
                    self.assertTrue(negative["isError"])
                    corrupt = root / "corrupt-evidence"
                    shutil.copytree(collection, corrupt)
                    (corrupt / "records.jsonl").write_text((corrupt / "records.jsonl").read_text(encoding="utf-8") + "changed\n", encoding="utf-8")
                    bad = request("tools/call", dict(name="midden_collection_verify", arguments=dict(collection=str(corrupt))))
                    self.assertTrue(bad["isError"])
                    self.assertFalse(bad["structuredContent"]["valid"])
                    self.assertTrue(bad["structuredContent"]["problems"])
                    style = tool("midden_style", {})
                    self.assertEqual(style["origin"], "default")
                    artifact = root / "article.md"
                    artifact.write_text("A synthetic outcome. Sources: ./evidence pack\n", encoding="utf-8")
                    receipt = root / "article.receipt.json"
                    tool("midden_receipt", dict(artifact=str(artifact), sources=str(collection), out=str(receipt)))
                    checked = tool("midden_receipt_verify", dict(receipt=str(receipt)))
                    self.assertTrue(checked["valid"])
                    replay = root / "evidence.cast"
                    replayed = tool("midden_replay", dict(collection=str(collection), out=str(replay)))
                    self.assertEqual(replayed["records_replayed"], 1)
                    events = [json.loads(line) for line in replay.read_text(encoding="utf-8").splitlines()]
                    self.assertEqual(events[0]["version"], 2)
                    self.assertEqual(events[0]["midden"]["record_ids"], [record["id"]])
                    self.assertIn("synthetic pipeline passed", events[1][2])
                    metadata = json.loads(Path(replayed["metadata"]).read_text(encoding="utf-8"))
                    self.assertTrue(metadata["collection_digest"].startswith("sha256:"))
                    (root / "slide.mp4").write_bytes(b"plan fixture, not a playable clip")
                    (root / "narration.wav").write_bytes(b"plan fixture, not generated speech")
                    manifest = root / "video.json"
                    manifest.write_text(json.dumps(dict(schema="midden.narrated-video/v1", sources="evidence pack", audio="narration.wav",
                        slides=[dict(id="opening", video="slide.mp4", in_seconds=0, out_seconds=1,
                                     script="The source reports a result.", records=[record["id"]])])), encoding="utf-8")
                    request_file = root / "composition.json"
                    planned = tool("midden_video_plan", dict(manifest=str(manifest), out=str(request_file), video_out=str(root / "new.mp4")))
                    self.assertEqual(planned["action"], "plan")
                    self.assertEqual(json.loads(request_file.read_text(encoding="utf-8"))["edit_decisions"]["render_runtime"], "ffmpeg")
                    self.assertFalse((root / "new.mp4").exists(), "a plan must not pretend to render")
                    shared = tool("midden_share_safe", dict(paths=[str(artifact), str(receipt)]))
                    self.assertFalse(shared["needs_review"])
                    accidental = root / "needs-review.md"
                    synthetic_key = "ghp_" + "Z" * 36
                    accidental.write_text(synthetic_key, encoding="utf-8")
                    review = request("tools/call", dict(name="midden_share_safe", arguments=dict(paths=[str(accidental)])))
                    self.assertTrue(review["isError"])
                    self.assertTrue(review["structuredContent"]["needs_review"])
                    self.assertNotIn(synthetic_key, json.dumps(review))
                    self.assertEqual(before, transcript.read_bytes())
                finally:
                    process.stdin.close()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)
                    process.stdout.close()
                    thread.join(timeout=2)

    def test_real_cli_skill_resolution_installed_override_checkout_and_failures(self):
        with tempfile.TemporaryDirectory(prefix="midden-cli-skills-") as directory:
            root = Path(directory)
            store = root / "sources" / "claude"
            project = store / "projects" / "fixture"
            project.mkdir(parents=True)
            transcript = project / "skill-session.jsonl"
            transcript.write_text(
                json.dumps(dict(
                    type="user", cwd=str(root / "project"), sessionId="skill-session",
                    timestamp="2026-10-01T12:00:00Z",
                    message=dict(role="user", content="Synthetic skill bundle evidence."),
                )) + "\n",
                encoding="utf-8",
            )
            env = {key: value for key, value in os.environ.items() if not key.upper().startswith("MIDDEN_")}
            env.update(MIDDEN_HOME=str(root / "state"), MIDDEN_CLAUDE_ROOT=str(store))

            def run_cli(binary, cwd, *args):
                return subprocess.run(
                    [str(binary), *args], cwd=str(cwd), env=env,
                    capture_output=True, text=True, timeout=30,
                )

            opened = run_cli(self.binary, root, "read", "--tool", "claude", "--session", "skill-session", "--json")
            self.assertEqual(opened.returncode, 0, opened.stderr)
            view = json.loads(opened.stdout)
            self.assertTrue(view["records"])
            record_id = view["records"][0]["id"]
            collection = root / "evidence"
            collected = run_cli(
                self.binary, root, "collect", "--view", view["view_id"],
                "--record", record_id, "--out", str(collection), "--json",
            )
            self.assertEqual(collected.returncode, 0, collected.stderr)

            install = root / "ordinary-install"
            install.mkdir()
            installed_binary = install / ("midden.exe" if os.name == "nt" else "midden")
            shutil.copy2(self.binary, installed_binary)
            installed = install / "skills"
            (installed / "midden-alpha").mkdir(parents=True)
            (installed / "midden-alpha" / "SKILL.md").write_text(
                "---\nname: midden-alpha\ndescription: Installed alpha.\n---\n# Installed alpha\n",
                encoding="utf-8",
            )

            cwd = root / "checkout"
            checkout = cwd / "bundles"
            (checkout / "alpha").mkdir(parents=True)
            (checkout / "alpha" / "SKILL.md").write_text(
                "---\nname: midden-alpha\ndescription: Checkout alpha.\n---\n# Checkout alpha\n",
                encoding="utf-8",
            )
            (checkout / "beta").mkdir(parents=True)
            (checkout / "beta" / "SKILL.md").write_text(
                "---\nname: midden-beta\ndescription: Checkout beta.\n---\n# Checkout beta\n",
                encoding="utf-8",
            )

            installed_out = root / "installed-bundle"
            from_installed = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "alpha",
                "--collection", str(collection), "--out", str(installed_out), "--json",
            )
            self.assertEqual(from_installed.returncode, 0, from_installed.stderr)
            self.assertIn("# Installed alpha", (installed_out / "skill" / "SKILL.md").read_text(encoding="utf-8"))

            override_out = root / "override-bundle"
            from_override = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "alpha",
                "--collection", str(collection), "--out", str(override_out),
                "--skills", str(checkout), "--json",
            )
            self.assertEqual(from_override.returncode, 0, from_override.stderr)
            self.assertIn("# Checkout alpha", (override_out / "skill" / "SKILL.md").read_text(encoding="utf-8"))

            fallback_out = root / "fallback-bundle"
            (cwd / "go.mod").write_text("module github.com/kayiik/midden\n", encoding="utf-8")
            from_fallback = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "beta",
                "--collection", str(collection), "--out", str(fallback_out), "--json",
            )
            self.assertEqual(from_fallback.returncode, 0, from_fallback.stderr)
            self.assertIn("# Checkout beta", (fallback_out / "skill" / "SKILL.md").read_text(encoding="utf-8"))

            unicode_skills = root / "unicode-skills"
            (unicode_skills / "日本 skill").mkdir(parents=True)
            (unicode_skills / "日本 skill" / "SKILL.md").write_text(
                "# Unicode skill\n",
                encoding="utf-8",
            )
            unicode_out = root / "unicode-bundle"
            from_unicode = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "日本 skill",
                "--collection", str(collection), "--out", str(unicode_out),
                "--skills", str(unicode_skills), "--json",
            )
            self.assertEqual(from_unicode.returncode, 0, from_unicode.stderr)
            self.assertIn("# Unicode skill", (unicode_out / "skill" / "SKILL.md").read_text(encoding="utf-8"))

            lexical = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "../outside",
                "--collection", str(collection), "--out", str(root / "invalid-name"), "--json",
            )
            self.assertNotEqual(lexical.returncode, 0)
            self.assertEqual(lexical.stdout, "")
            self.assertFalse((root / "invalid-name").exists())

            missing_override = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "alpha",
                "--collection", str(collection), "--out", str(root / "missing-override-bundle"),
                "--skills", str(root / "missing-skills"), "--json",
            )
            self.assertNotEqual(missing_override.returncode, 0)
            self.assertEqual(missing_override.stdout, "")
            self.assertFalse((root / "missing-override-bundle").exists())

            unrelated = root / "unrelated-skills"
            (unrelated / "random-folder").mkdir(parents=True)
            (unrelated / "random-folder" / "SKILL.md").write_text(
                "---\nname: midden-unrelated\ndescription: Do not guess.\n---\n# Unrelated\n",
                encoding="utf-8",
            )
            unrelated_out = root / "unrelated-bundle"
            not_guessed = run_cli(
                installed_binary, cwd, "skill", "bundle", "--name", "midden-unrelated",
                "--collection", str(collection), "--out", str(unrelated_out),
                "--skills", str(unrelated), "--json",
            )
            self.assertNotEqual(not_guessed.returncode, 0)
            self.assertEqual(not_guessed.stdout, "")
            self.assertFalse(unrelated_out.exists())

    def test_mcp_config_and_harness_snapshot_share_strict_and_default_scope(self):
        with tempfile.TemporaryDirectory(prefix="midden-mcp-scope-") as directory:
            root = Path(directory)
            harness_dir = root / "harnesses"
            harness_dir.mkdir()
            profile = {
                "schema": "midden.harness-profile/v1",
                "tool": "gemini",
                "display_name": "Gemini CLI",
                "driver": "jsonl-tree",
                "discovery": {
                    "default_root": "../sources/gemini",
                    "env_var": "MIDDEN_GEMINI_ROOT",
                    "sessions_subdir": "chats",
                    "file_ext": ".jsonl",
                },
            }
            (harness_dir / "gemini.json").write_text(json.dumps(profile, indent=2), encoding="utf-8")
            env = {key: value for key, value in os.environ.items() if not key.upper().startswith("MIDDEN_")}
            env.update(MIDDEN_HOME=str(root / "state"), MIDDEN_HARNESS_DIR=str(harness_dir))
            def run_core(*args, environment=env):
                return json.loads(subprocess.check_output([self.binary, *args], cwd=root, env=environment, timeout=30))

            def bindings(*args):
                return run_core("mcp-config", "--host", "claude", *args)["mcpServers"]["midden"]["env"]

            report = run_core("harnesses", "--json")
            snapshot = report["source_environment"]
            self.assertFalse(snapshot["strict"])
            expected_default = str((root / "sources" / "gemini").resolve())
            self.assertEqual(snapshot["environment"]["MIDDEN_GEMINI_ROOT"], expected_default)

            mcp_env = bindings()
            self.assertEqual(mcp_env["MIDDEN_GEMINI_ROOT"], expected_default)
            for key in snapshot["environment"]:
                self.assertEqual(mcp_env.get(key, ""), snapshot["environment"][key])

            strict_mcp_env = bindings("--sources-only")
            self.assertEqual(strict_mcp_env["MIDDEN_SOURCES_ONLY"], "1")
            for key in ("MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT",
                        "MIDDEN_OPENCODE_DB", "MIDDEN_GEMINI_ROOT"):
                self.assertEqual(strict_mcp_env[key], "")

            claude_store = root / "sources" / "claude"
            claude_mcp_env = bindings("--sources-only", "--claude-root", str(claude_store))
            self.assertEqual(claude_mcp_env["MIDDEN_CLAUDE_ROOT"], str(claude_store))
            self.assertEqual(claude_mcp_env["MIDDEN_GEMINI_ROOT"], "")

            malformed_env = dict(env)
            malformed_env["MIDDEN_SOURCES_ONLY"] = "garbage"
            malformed_report = run_core("harnesses", "--json", environment=malformed_env)
            malformed = malformed_report["source_environment"]
            self.assertTrue(malformed["strict"])
            for key in ("MIDDEN_CLAUDE_ROOT", "MIDDEN_COPILOT_ROOT", "MIDDEN_CODEX_ROOT",
                        "MIDDEN_OPENCODE_DB", "MIDDEN_GEMINI_ROOT"):
                self.assertEqual(malformed["environment"][key], "")

    def test_custom_gemini_profile_is_discovered_and_read_by_real_mcp(self):
        with tempfile.TemporaryDirectory(prefix="midden-mcp-gemini-") as directory:
            root = Path(directory)
            harness_dir = root / "harnesses"
            harness_dir.mkdir()
            store = root / "sources" / "gemini"
            profile = {
                "schema": "midden.harness-profile/v1",
                "tool": "gemini",
                "display_name": "Gemini CLI",
                "driver": "jsonl-tree",
                "tested_versions": ["1.0.0", "1.5.0"],
                "discovery": {
                    "default_root": "~/.gemini",
                    "env_var": "MIDDEN_GEMINI_ROOT",
                    "sessions_subdir": "chats",
                    "file_ext": ".jsonl",
                    "id_prefix": "gem_",
                },
                "resume": {
                    "command": "gemini --resume {{id}}",
                    "command_with_instruction": "gemini --resume {{id}} {{instruction}}",
                },
                "records": {
                    "peek_lines": 50,
                    "type_path": "event",
                    "timestamp_path": "at",
                    "cwd_path": "dir",
                    "version_paths": ["gemini_version"],
                    "role_path": "role",
                    "text_paths": ["parts"],
                    "text_block_types": ["text"],
                    "turn_types": ["turn"],
                    "turn_roles": ["user", "assistant"],
                    "count_full_turns": True,
                },
                "assay_kinds": {"turn": "signal", "tool_trace": "exhaust"},
            }
            profile["discovery"]["default_root"] = str(store)
            (harness_dir / "gemini.json").write_text(json.dumps(profile, indent=2), encoding="utf-8")
            transcript = store / "chats" / "proj" / "gem_001.jsonl"
            transcript.parent.mkdir(parents=True)
            source = [
                {"event": "turn", "at": "2026-10-01T12:00:00Z", "dir": str(root / "project"),
                 "gemini_version": "1.2.0", "role": "user",
                 "parts": [{"type": "text", "text": "The first Gemini fixture turn."}]},
                {"event": "tool_trace", "at": "2026-10-01T12:00:01Z", "dir": str(root / "project"),
                 "output": "synthetic trace payload"},
                {"event": "turn", "at": "2026-10-01T12:01:00Z", "dir": str(root / "project"),
                 "gemini_version": "1.2.0", "role": "assistant",
                 "parts": [{"type": "text", "text": "The second Gemini fixture turn."}]},
            ]
            transcript.write_text("".join(json.dumps(record) + "\n" for record in source), encoding="utf-8")

            env = {key: value for key, value in os.environ.items() if not key.upper().startswith("MIDDEN_")}
            env.update(MIDDEN_HOME=str(root / "state"), MIDDEN_HARNESS_DIR=str(harness_dir))
            fragment = subprocess.check_output([self.binary, "mcp-config", "--host", "copilot", "--sources-only",
                                                "--source-root", "gemini=" + str(store)], cwd=root, env=env, timeout=30)
            # Use the actual environment emitted for an ordinary host.
            env.update(json.loads(fragment)["mcpServers"]["midden"]["env"])
            messages = queue.Queue()
            with (root / "mcp-stderr.log").open("w", encoding="utf-8") as diagnostics:
                process = subprocess.Popen([str(self.binary), "mcp"], cwd=root, env=env,
                                           stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                           stderr=diagnostics, text=True, encoding="utf-8")
                def reader():
                    try:
                        for line in process.stdout:
                            messages.put(json.loads(line))
                    except Exception as error:
                        messages.put(error)
                thread = threading.Thread(target=reader, daemon=True)
                thread.start()
                def request(method, params, id):
                    process.stdin.write(json.dumps(dict(jsonrpc="2.0", id=id, method=method, params=params)) + "\n")
                    process.stdin.flush()
                    response = messages.get(timeout=15)
                    if isinstance(response, Exception):
                        raise response
                    self.assertEqual(response["id"], id)
                    return response
                try:
                    initialized = request("initialize", dict(protocolVersion="2025-06-18", capabilities={},
                                                               clientInfo=dict(name="gemini-fixture", version="1")), 1)
                    self.assertNotIn("error", initialized)
                    listed = request("tools/list", {}, 2)
                    self.assertNotIn("error", listed)
                    read_tool = next(item for item in listed["result"]["tools"] if item["name"] == "midden_read")
                    enum = read_tool["inputSchema"]["properties"]["tool"]["enum"]
                    self.assertIn("gemini", enum)
                    self.assertIn("claude", enum)
                    sessions = request("tools/call", dict(name="midden_list", arguments=dict(tool="gemini", all=True)), 3)
                    self.assertNotIn("error", sessions)
                    sessions = sessions["result"]["structuredContent"]["sessions"]
                    self.assertEqual([item["id"] for item in sessions], ["gem_001"])
                    view = request("tools/call", dict(name="midden_read", arguments=dict(tool="gemini", session="gem_001", limit=10)), 4)
                    self.assertNotIn("error", view)
                    records = view["result"]["structuredContent"]["records"]
                    self.assertTrue(any("first Gemini fixture turn" in record["text"] for record in records))
                    unknown = request("tools/call", dict(name="midden_read", arguments=dict(tool="unknown", session="missing")), 5)
                    self.assertIn("error", unknown)
                    self.assertEqual(unknown["error"]["message"], "unknown source tool")
                finally:
                    process.stdin.close()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)
                    process.stdout.close()
                    thread.join(timeout=2)


if __name__ == "__main__":
    unittest.main()
