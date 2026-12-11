"""Real stdio JSON-RPC MCP client to exercise `midden mcp` end-to-end."""
import json
from pathlib import Path
import subprocess
import sys

from . import ProductFailure

sys.dont_write_bytecode = True


def _write_message(stream, payload: dict):
    raw = json.dumps(payload).encode("utf-8")
    stream.write(raw + b"\n")
    stream.flush()


def _read_message(stream) -> dict:
    while True:
        line = stream.readline()
        if not line:
            raise ProductFailure("midden mcp closed stdout before replying")
        text = line.decode("utf-8", errors="replace").strip()
        if not text:
            continue
        return json.loads(text)


def exercise_midden_mcp(midden_bin: Path, env: dict, cwd: Path, secret_markers: tuple[str, ...]) -> dict:
    """Start real `midden mcp`, list tools, invoke midden_list and midden_find, and verify redaction."""
    proc = subprocess.Popen(
        [str(midden_bin), "mcp"],
        cwd=str(cwd),
        env=env,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    try:
        _write_message(
            proc.stdin,
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "initialize",
                "params": {
                    "protocolVersion": "2024-11-05",
                    "capabilities": {},
                    "clientInfo": {"name": "midden-battle", "version": "1.0"},
                },
            },
        )
        init_resp = _read_message(proc.stdout)
        if "result" not in init_resp:
            raise ProductFailure(f"midden mcp initialize failed: {init_resp}")

        _write_message(proc.stdin, {"jsonrpc": "2.0", "method": "notifications/initialized"})

        _write_message(proc.stdin, {"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}})
        tools_resp = _read_message(proc.stdout)
        tools = [t.get("name") for t in ((tools_resp.get("result") or {}).get("tools") or [])]
        if "midden_list" not in tools or "midden_find" not in tools:
            raise ProductFailure(f"midden mcp missing core tools: {tools}")

        _write_message(
            proc.stdin,
            {
                "jsonrpc": "2.0",
                "id": 3,
                "method": "tools/call",
                "params": {"name": "midden_list", "arguments": {"days": 0, "limit": 20}},
            },
        )
        list_resp = _read_message(proc.stdout)
        if "error" in list_resp or (list_resp.get("result") or {}).get("isError"):
            raise ProductFailure(f"midden_list MCP call failed: {list_resp}")

        _write_message(
            proc.stdin,
            {
                "jsonrpc": "2.0",
                "id": 4,
                "method": "tools/call",
                "params": {"name": "midden_find", "arguments": {"query": "rollback", "days": 0}},
            },
        )
        find_resp = _read_message(proc.stdout)
        if "error" in find_resp or (find_resp.get("result") or {}).get("isError"):
            raise ProductFailure(f"midden_find MCP call failed: {find_resp}")

        combined = json.dumps(list_resp) + json.dumps(find_resp)
        for secret in secret_markers:
            if secret in combined:
                raise ProductFailure("Raw synthetic credential leaked over midden mcp stdio")

        return {
            "tool_count": len(tools),
            "tools_sample": tools[:8],
            "list_ok": True,
            "find_ok": True,
        }
    finally:
        try:
            proc.stdin.close()
        except Exception:
            pass
        try:
            proc.terminate()
            proc.wait(timeout=5)
        except Exception:
            try:
                proc.kill()
            except Exception:
                pass
