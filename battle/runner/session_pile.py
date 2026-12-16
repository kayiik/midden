"""Authored synthetic histories for repeatable discovery and return-visit checks."""
from datetime import datetime, timedelta, timezone
from pathlib import Path

from .fixtures import _iso, _write_jsonl


def create_session_pile(stores: Path) -> dict:
    now = datetime.now(timezone.utc).replace(microsecond=0)
    roots = {tool: stores / tool for tool in ("claude", "codex")}
    works = stores.parent / "workspaces"

    def session(tool, number, days, workspace, messages):
        start = now - timedelta(days=days, hours=1)
        cwd = works / workspace
        cwd.mkdir(parents=True, exist_ok=True)
        sid = f"01ab0000-0000-7000-8000-{number:012d}"
        if tool == "claude":
            path = roots[tool] / "projects" / workspace / f"{sid}.jsonl"
            rows = [
                {"type": role, "sessionId": sid, "cwd": str(cwd), "version": "2.1.272",
                 "timestamp": _iso(start + timedelta(minutes=i)),
                 "message": {"role": role, "content": text}}
                for i, (role, text) in enumerate(messages)
            ]
        else:
            path = roots[tool] / "sessions" / start.strftime("%Y/%m/%d") / f"rollout-{start:%Y-%m-%dT%H-%M-%S}-{sid}.jsonl"
            rows = [{"type": "session_meta", "timestamp": _iso(start), "payload": {
                "id": sid, "cwd": str(cwd), "timestamp": _iso(start), "cli_version": "0.162.1", "source": "cli"}}]
            rows.extend(
                {"type": "response_item", "timestamp": _iso(start + timedelta(minutes=i + 1)),
                 "payload": {"type": "message", "role": role,
                             "content": [{"type": "input_text" if role == "user" else "output_text", "text": text}]}}
                for i, (role, text) in enumerate(messages)
            )
        _write_jsonl(path, rows, start + timedelta(minutes=len(messages)))

    session("claude", 1, 5, "lark", [
        ("user", "Let's think through renewals for Lark Studio. I wonder if a lower price would bring people back."),
        ("assistant", "We could try a discount. We don't know why the non-renewers left."),
        ("user", "Put that idea aside until we hear from them. I don't want a guess to become a promise."),
    ])
    session("codex", 2, 1, "lark", [
        ("user", "Help me sort out the replies for Lark. Three people brought up the unpredictable pickup window; nobody mentioned the fee."),
        ("assistant", "Then cut the price and extend pickup hours?"),
        ("user", "No price change. I edited the partner note to say 'Keep the fee steady.' Offer a fixed pickup slot as a trial. Nobody has signed up for that trial yet."),
    ])
    session("codex", 3, 4, "lantern", [
        ("user", "For the Lantern printmaking workshop, adults kept stopping at the first ink mix. Maybe we need a longer introduction."),
        ("assistant", "A longer demo is one explanation. Did they have a sample to compare their first print against?"),
        ("user", "No. Let's bring a reference card once before changing the whole workshop."),
    ])
    session("claude", 4, 1, "lantern", [
        ("user", "Debrief the Lantern class: I put a reference card at each table. Two people used it to adjust ink without asking me."),
        ("assistant", "Sounds like the longer introduction worked."),
        ("user", "We didn't change the introduction. This was one small class, not proof it will work for the evening group."),
    ])
    session("claude", 5, 2, "copper", [
        ("user", "Copper Club asked me about their membership fee. They want to try a discount in January."),
        ("assistant", "I'll keep that proposal separate from the Lark renewal decision."),
    ])
    return {"roots": roots, "env": {
        "MIDDEN_CLAUDE_ROOT": str(roots["claude"]), "MIDDEN_CODEX_ROOT": str(roots["codex"]),
        "MIDDEN_COPILOT_ROOT": "", "MIDDEN_OPENCODE_DB": "", "MIDDEN_HARNESS_DIR": "",
    }}
