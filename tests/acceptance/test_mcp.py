"""A separate stdio client against the actual built Core executable."""
import json
import os
from pathlib import Path
import queue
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
                    sessions = tool("midden_list", dict(tool="claude", all=True))
                    self.assertEqual([s["id"] for s in sessions["sessions"]], ["mcp-session"])
                    found = tool("midden_find", dict(tool="claude", query="--all", all=True))
                    self.assertEqual(found["hits"][0]["session"]["id"], "mcp-session")
                    view = tool("midden_read", dict(tool="claude", session="mcp-session", limit=10))
                    record = next(r for r in view["records"] if "pipeline passed" in r["text"])
                    collection = root / "evidence pack"
                    tool("midden_collect", dict(view=view["view_id"], records=[record["id"]], out=str(collection)))
                    self.assertTrue((collection / "manifest.json").is_file())
                    tool("midden_quote_check", dict(collection=str(collection), record=record["id"], quote="synthetic pipeline passed"))
                    negative = request("tools/call", dict(name="midden_quote_check", arguments=dict(collection=str(collection), record=record["id"], quote="invented words")))
                    self.assertTrue(negative["isError"])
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


if __name__ == "__main__":
    unittest.main()
