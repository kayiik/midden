"""Deterministic loopback OpenAI-compatible streaming/tool-calling server for real compa-kernel turns."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import sys
import threading
import time

sys.dont_write_bytecode = True


class MockLLMServer:
    """Answers compa-kernel /v1/models and /v1/chat/completions with real tool calls & SSE."""

    def __init__(self):
        self.trace: list[dict] = []
        server_ref = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                if self.path.rstrip("/") == "/v1/models":
                    body = json.dumps(
                        {
                            "object": "list",
                            "data": [
                                {"id": "battle-tool-model", "object": "model"},
                                {"id": "battle-fast-model", "object": "model"},
                            ],
                        }
                    ).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                self.send_response(404)
                self.end_headers()

            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                raw = self.rfile.read(length) if length else b""
                req = json.loads(raw.decode("utf-8")) if raw else {}
                messages = req.get("messages") or []
                tools = req.get("tools") or []
                stream = bool(req.get("stream"))

                # Find the latest user turn and all tool results after it.
                last_user_idx = 0
                for idx, msg in enumerate(messages):
                    if msg.get("role") == "user":
                        last_user_idx = idx
                user_text = str(messages[last_user_idx].get("content") or "") if messages else ""
                tool_results = [
                    str(m.get("content") or "")
                    for m in messages[last_user_idx + 1 :]
                    if m.get("role") == "tool"
                ]
                tool_names = []
                for entry in tools:
                    fn = (entry or {}).get("function") or {}
                    if fn.get("name"):
                        tool_names.append(fn["name"])

                server_ref.trace.append(
                    {
                        "path": self.path,
                        "stream": stream,
                        "user_excerpt": user_text[:200],
                        "tool_count": len(tool_names),
                        "tool_result_count": len(tool_results),
                    }
                )

                # Slow turn for testing Stop / cancellation in the browser UI.
                if "BATTLE_SLOW_TURN" in user_text:
                    for _ in range(150):
                        time.sleep(0.1)
                        if self.wfile.closed:
                            return

                def make_tool_call(call_id: str, name: str, arguments: dict):
                    return (
                        {
                            "role": "assistant",
                            "tool_calls": [
                                {
                                    "id": call_id,
                                    "type": "function",
                                    "index": 0,
                                    "function": {
                                        "name": name,
                                        "arguments": json.dumps(arguments),
                                    },
                                }
                            ],
                        },
                        "tool_calls",
                    )

                msg_payload = {"role": "assistant", "content": "Battle reply ready."}
                finish_reason = "stop"

                # 1. Handle Midden's "Test tool calling" probe (offers a single harmless probe tool).
                if len(tool_names) == 1 and len(tool_results) == 0:
                    probe_tool = tool_names[0]
                    probe_args = {"ok": True} if probe_tool == "midden_connection_check" else {}
                    msg_payload, finish_reason = make_tool_call("call-probe-1", probe_tool, probe_args)

                # 2. Multi-step real assistant workflow:
                #    Step A -> call real midden-core MCP midden_list
                #    Step B -> ask user a real interactive Question card via ask_user
                #    Step C -> write a real Markdown article via write_file (triggers approval card!)
                #    Step D -> return formatted Markdown summary referencing the written file
                elif "BATTLE_FULL_WORKFLOW" in user_text:
                    step = len(tool_results)
                    mcp_list = next((n for n in tool_names if "midden_list" in n), "")
                    mcp_read = next((n for n in tool_names if n.endswith("_midden_read")), "")
                    if step == 0 and mcp_list:
                        msg_payload, finish_reason = make_tool_call(
                            "call-mcp-list", mcp_list, {"days": 0, "limit": 10}
                        )
                    elif step == 1 and mcp_read:
                        msg_payload, finish_reason = make_tool_call(
                            "call-mcp-read", mcp_read, {"tool": "claude", "session": "battle-claude-01", "limit": 1}
                        )
                    elif step == 2 and "ask_user" in tool_names:
                        msg_payload, finish_reason = make_tool_call(
                            "call-ask-audience",
                            "ask_user",
                            {
                                "questions": [
                                    {
                                        "header": "Audience",
                                        "question": "Who is this importer postmortem article for?",
                                        "options": [
                                            {
                                                "label": "Engineers",
                                                "description": "Include exact CSV_IMPORT_MODE root cause and rollback checks",
                                                "recommended": True,
                                            },
                                            {
                                                "label": "Leadership",
                                                "description": "High-level timeline and customer impact summary",
                                            },
                                        ],
                                    }
                                ]
                            },
                        )
                    elif step == 3 and "write_file" in tool_names:
                        article = (
                            "# Importer Rollback Postmortem\n\n"
                            "## Root Cause\n\n"
                            "Explicit presence checks preserved zero-valued quantities across "
                            "`CSV_IMPORT_MODE` and `__init__` without breaking legacy rows.\n\n"
                            "## Sources\n\n"
                            "- Verified via `midden-core` MCP session discovery.\n"
                        )
                        msg_payload, finish_reason = make_tool_call(
                            "call-write-article",
                            "write_file",
                            {"path": "files/battle-article.md", "content": article},
                        )
                    else:
                        msg_payload = {
                            "role": "assistant",
                            "content": (
                                "## Draft Ready\n\n"
                                "I checked your recorded sessions via **`midden_list`**, incorporated your "
                                "audience preference, and saved **`battle-article.md`** in your workspace files.\n\n"
                                "- Root cause documented with `CSV_IMPORT_MODE` and `__init__`\n"
                                "- Ready to inspect in **Files** and verify quotes\n"
                            ),
                        }
                        finish_reason = "stop"

                elif len(tool_results) > 0:
                    msg_payload = {
                        "role": "assistant",
                        "content": f"Completed with tool result: {tool_results[-1][:160]}",
                    }
                    finish_reason = "stop"

                choice = {"index": 0, "finish_reason": finish_reason}
                try:
                    if stream:
                        choice["delta"] = msg_payload
                        chunk = f"data: {json.dumps({'choices': [choice]})}\n\ndata: [DONE]\n\n".encode("utf-8")
                        self.send_response(200)
                        self.send_header("Content-Type", "text/event-stream")
                        self.send_header("Content-Length", str(len(chunk)))
                        self.end_headers()
                        self.wfile.write(chunk)
                        return

                    choice["message"] = msg_payload
                    body = json.dumps({"choices": [choice]}).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                except (BrokenPipeError, ConnectionAbortedError, ConnectionResetError):
                    return

            def log_message(self, format, *args):
                return

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        self.url = f"http://127.0.0.1:{self.port}/v1"
        self._thread = threading.Thread(
            target=self.server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True
        )
        self._thread.start()

    def close(self):
        try:
            self.server.shutdown()
            self.server.server_close()
        except Exception:
            pass
