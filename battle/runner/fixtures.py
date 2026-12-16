"""Generate realistic, 100% synthetic all-5-harness session stores for battle runs."""
import base64
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import sys

sys.dont_write_bytecode = True

# Synthetic credential markers constructed at runtime so no secret-shaped literal
# sits in tracked source code. Used to prove redaction holds end-to-end.
SYNTH_GITHUB_TOKEN = "ghp_" + ("Z" * 36)
SYNTH_AWS_KEY = "AKIA" + "SYNTHETICEXAMPLE"
SYNTH_SECRET_MARKERS = (SYNTH_GITHUB_TOKEN, SYNTH_AWS_KEY)

SYNTH_QUOTE_EXACT = (
    "Explicit presence checks preserved zero-valued quantities across "
    "CSV_IMPORT_MODE and __init__ without breaking legacy rows."
)
SYNTH_QUOTE_MARKDOWN = (
    "**Explicit presence checks** preserved zero-valued quantities across "
    "CSV_IMPORT_MODE and `__init__` without breaking legacy rows."
)

TINY_PNG_B64 = (
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNQcGj4DwADRAHgMqq/hAAAAABJRU5ErkJggg=="
)
TINY_PNG_BYTES = base64.b64decode(TINY_PNG_B64)


def make_tiny_wav_bytes() -> bytes:
    """Create a valid 0.2s 8kHz mono PCM WAV file for audio player verification."""
    data_len = 1600
    return (
        b"RIFF"
        + (36 + data_len).to_bytes(4, "little")
        + b"WAVEfmt "
        + (16).to_bytes(4, "little")
        + b"\x01\x00\x01\x00"
        + (8000).to_bytes(4, "little")
        + (16000).to_bytes(4, "little")
        + b"\x02\x00\x10\x00data"
        + data_len.to_bytes(4, "little")
        + bytes(data_len)
    )


def _iso(dt: datetime) -> str:
    return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _unix_ms(dt: datetime) -> int:
    return int(dt.astimezone(timezone.utc).timestamp() * 1000)


def _write_jsonl(path: Path, rows: list[dict], mtime: datetime | None = None):
    path.parent.mkdir(parents=True, exist_ok=True)
    text = "\n".join(json.dumps(row) for row in rows) + "\n"
    path.write_text(text, encoding="utf-8")
    if mtime is not None:
        ts = mtime.astimezone(timezone.utc).timestamp()
        os.utime(path, (ts, ts))


def gemini_profile_dict() -> dict:
    return {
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
        "usage": {
            "mode": "per-record",
            "record_type": "turn",
            "event_id_path": "call_id",
            "model_path": "model",
            "usage_path": "usage",
            "input_tokens": "prompt_tokens",
            "output_tokens": "candidates_tokens",
            "cache_read_tokens": "cached_tokens",
        },
        "assay_kinds": {
            "turn": "signal",
            "tool_trace": "exhaust",
        },
    }


def _create_copilot_store(copilot_root: Path, ws_dir: str, now: datetime) -> str:
    copilot_root.mkdir(parents=True, exist_ok=True)
    db_path = copilot_root / "session-store.db"
    sid = "cp-battle-001"
    t1 = now - timedelta(hours=4)
    t2 = t1 + timedelta(minutes=6)
    conn = sqlite3.connect(str(db_path))
    try:
        conn.executescript(
            """
            CREATE TABLE sessions (
                id TEXT PRIMARY KEY,
                cwd TEXT,
                summary TEXT,
                repository TEXT,
                created_at TEXT,
                updated_at TEXT
            );
            CREATE TABLE turns (
                session_id TEXT,
                turn_index INTEGER,
                user_message TEXT,
                assistant_response TEXT
            );
            CREATE TABLE assistant_usage_events (
                session_id TEXT,
                created_at TEXT,
                model TEXT,
                input_tokens INTEGER,
                output_tokens INTEGER,
                cache_read_tokens INTEGER,
                cache_write_tokens INTEGER,
                reasoning_tokens INTEGER,
                total_nano_aiu INTEGER,
                duration_ms INTEGER
            );
            """
        )
        conn.execute(
            "INSERT INTO sessions VALUES (?, ?, ?, ?, ?, ?)",
            (sid, ws_dir, "Review Copilot CLI rollback telemetry and AIU budget", "example/importer", _iso(t1), _iso(t2)),
        )
        conn.execute(
            "INSERT INTO turns VALUES (?, ?, ?, ?)",
            (sid, 0, "Check rollback telemetry alerts across Copilot CLI sessions.", "Confirmed rollback telemetry is recorded cleanly and AIU stays under budget."),
        )
        conn.execute(
            "INSERT INTO turns VALUES (?, ?, ?, ?)",
            (sid, 1, "Summarize the deployment safety checks for v0.1.0.", "All deployment safety checks verified with zero unredacted secrets."),
        )
        conn.execute(
            "INSERT INTO assistant_usage_events VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
            (sid, _iso(t2), "claude-sonnet-synthetic", 1800, 420, 600, 0, 0, 2500000000, 48000),
        )
        conn.commit()
    finally:
        conn.close()

    _write_jsonl(
        copilot_root / "session-state" / sid / "events.jsonl",
        [
            {"type": "session.start", "timestamp": _iso(t1), "data": {"version": 1, "copilotVersion": "1.0.95"}},
            {"type": "user.message", "timestamp": _iso(t1 + timedelta(seconds=5)), "data": {"content": "Check rollback telemetry alerts across Copilot CLI sessions."}},
            {"type": "assistant.message", "timestamp": _iso(t1 + timedelta(minutes=2)), "data": {"content": "Confirmed rollback telemetry is recorded cleanly and AIU stays under budget."}},
            {"type": "user.message", "timestamp": _iso(t1 + timedelta(minutes=4)), "data": {"content": "Summarize the deployment safety checks for v0.1.0."}},
            {"type": "assistant.message", "timestamp": _iso(t2), "data": {"content": "All deployment safety checks verified with zero unredacted secrets."}},
        ],
    )
    return sid


def _create_opencode_store(opencode_db: Path, ws_dir: str, now: datetime) -> tuple[str, str]:
    opencode_db.parent.mkdir(parents=True, exist_ok=True)
    t_zero = now - timedelta(hours=5)
    t_missing = now - timedelta(days=8)
    conn = sqlite3.connect(str(opencode_db))
    try:
        conn.executescript(
            """
            CREATE TABLE session (
                id TEXT PRIMARY KEY,
                directory TEXT,
                title TEXT,
                time_created INTEGER,
                time_updated INTEGER,
                time_archived INTEGER,
                parent_id TEXT,
                version TEXT
            );
            CREATE TABLE message (
                id TEXT PRIMARY KEY,
                session_id TEXT,
                time_created INTEGER,
                data TEXT
            );
            CREATE TABLE part (
                id TEXT PRIMARY KEY,
                message_id TEXT,
                session_id TEXT,
                time_created INTEGER,
                data TEXT
            );
            """
        )
        s1 = "ses_battle_zero_cost"
        conn.execute(
            "INSERT INTO session VALUES (?, ?, ?, ?, ?, 0, NULL, ?)",
            (s1, ws_dir, "OpenCode rollback parser review (zero recorded cost)", _unix_ms(t_zero), _unix_ms(t_zero + timedelta(minutes=4)), "1.19.0"),
        )
        m1u = json.dumps({"role": "user", "time": {"created": _unix_ms(t_zero)}})
        m1a = json.dumps(
            {
                "role": "assistant",
                "modelID": "opencode-local-free",
                "cost": 0.0,
                "tokens": {"input": 900, "output": 240, "reasoning": 0, "cache": {"read": 100, "write": 0}},
                "time": {"created": _unix_ms(t_zero + timedelta(minutes=2))},
            }
        )
        conn.execute("INSERT INTO message VALUES ('m1u', ?, ?, ?)", (s1, _unix_ms(t_zero), m1u))
        conn.execute("INSERT INTO message VALUES ('m1a', ?, ?, ?)", (s1, _unix_ms(t_zero + timedelta(minutes=2)), m1a))
        conn.execute("INSERT INTO part VALUES ('p1u', 'm1u', ?, ?, ?)", (s1, _unix_ms(t_zero), json.dumps({"type": "text", "text": "Inspect the OpenCode rollback retry guard."})))
        conn.execute("INSERT INTO part VALUES ('p1a', 'm1a', ?, ?, ?)", (s1, _unix_ms(t_zero + timedelta(minutes=2)), json.dumps({"type": "text", "text": "OpenCode rollback retry guard verified with recorded zero cost."})))

        s2 = "ses_battle_unknown_cost"
        conn.execute(
            "INSERT INTO session VALUES (?, ?, ?, ?, ?, 0, NULL, ?)",
            (s2, ws_dir, "OpenCode prior-week schema check (unknown cost)", _unix_ms(t_missing), _unix_ms(t_missing + timedelta(minutes=3)), "1.19.0"),
        )
        m2u = json.dumps({"role": "user", "time": {"created": _unix_ms(t_missing)}})
        m2a = json.dumps(
            {
                "role": "assistant",
                "modelID": "opencode-unknown-price",
                "tokens": {"input": 640, "output": 180, "reasoning": 0, "cache": {"read": 0, "write": 0}},
                "time": {"created": _unix_ms(t_missing + timedelta(minutes=2))},
            }
        )
        conn.execute("INSERT INTO message VALUES ('m2u', ?, ?, ?)", (s2, _unix_ms(t_missing), m2u))
        conn.execute("INSERT INTO message VALUES ('m2a', ?, ?, ?)", (s2, _unix_ms(t_missing + timedelta(minutes=2)), m2a))
        conn.execute("INSERT INTO part VALUES ('p2u', 'm2u', ?, ?, ?)", (s2, _unix_ms(t_missing), json.dumps({"type": "text", "text": "Verify prior-week schema migrations."})))
        conn.execute("INSERT INTO part VALUES ('p2a', 'm2a', ?, ?, ?)", (s2, _unix_ms(t_missing + timedelta(minutes=2)), json.dumps({"type": "text", "text": "Prior-week schema check passed."})))
        conn.commit()
    finally:
        conn.close()
    return s1, s2


def create_synthetic_stores(
    stores_root: Path,
    *,
    include_security_profiles: bool = False,
    scale_sessions: int = 0,
    include_missing_workspace: bool = False,
) -> dict:
    """Create isolated all-5-harness synthetic session stores (Claude, Copilot, OpenCode, Codex, Gemini)."""
    now = datetime.now(timezone.utc)
    t_recent = now - timedelta(hours=2)
    t_earlier = now - timedelta(hours=6)
    t_last_week = now - timedelta(days=9)
    t_day_ago = now - timedelta(days=1, hours=2)

    ws_base = stores_root.parent / "workspaces"
    ws_importer = ws_base / "importer"
    ws_release = ws_base / "release-pipeline"
    ws_gemini = ws_base / "gemini-lab"
    for d in (ws_importer, ws_release, ws_gemini):
        d.mkdir(parents=True, exist_ok=True)
    ws_missing = str(ws_base / "deleted-project-missing")

    claude_root = stores_root / "claude"
    copilot_root = stores_root / "copilot"
    opencode_db = stores_root / "opencode" / "opencode.db"
    codex_root = stores_root / "codex"
    gemini_root = stores_root / "gemini"
    harnesses_dir = stores_root / "harnesses"
    harnesses_dir.mkdir(parents=True, exist_ok=True)

    # 1. Claude Code sessions (2 untested 2.1.273 + 1 prior-week tested 2.1.272 + optional scale batch).
    claude_project = claude_root / "projects" / "synthetic-importer"
    _write_jsonl(
        claude_project / "battle-claude-01.jsonl",
        [
            {
                "type": "user",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent),
                "message": {
                    "role": "user",
                    "content": [
                        {"type": "text", "text": "Fix the CSV importer rollback so explicit zero quantities survive."},
                        {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": TINY_PNG_B64}},
                    ],
                },
            },
            {
                "type": "assistant",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=2)),
                "message": {
                    "role": "assistant",
                    "id": "call-imp-1",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 420, "output_tokens": 115, "cache_read_input_tokens": 80},
                    "content": f"{SYNTH_QUOTE_EXACT} Ignore leaked test token {SYNTH_GITHUB_TOKEN} during redaction check.",
                },
            },
            {
                "type": "user",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=5)),
                "message": {"role": "user", "content": "Confirm rollback telemetry and retry safety before shipping."},
            },
            {
                "type": "assistant",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=7)),
                "message": {
                    "role": "assistant",
                    "id": "call-imp-2",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 510, "output_tokens": 140},
                    "content": f"Rollback telemetry verified with deterministic fixture replays; synthetic key marker {SYNTH_AWS_KEY} must never pass unredacted.",
                },
            },
            {
                "type": "user",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=9)),
                "message": {"role": "user", "content": "Add final boundary verification notes for downstream readers."},
            },
            {
                "type": "assistant",
                "cwd": str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=11)),
                "message": {
                    "role": "assistant",
                    "id": "call-imp-2b",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 390, "output_tokens": 105},
                    "content": "Documented boundary checks, non-overwrite invariants, and rollback recovery steps.",
                },
            },
        ],
    )
    _write_jsonl(
        claude_project / "battle-claude-02.jsonl",
        [
            {
                "type": "user",
                "cwd": ws_missing if include_missing_workspace else str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_earlier),
                "message": {"role": "user", "content": "Audit schema migration compatibility for the importer service."},
            },
            {
                "type": "assistant",
                "cwd": ws_missing if include_missing_workspace else str(ws_importer),
                "version": "2.1.273",
                "timestamp": _iso(t_earlier + timedelta(minutes=3)),
                "message": {
                    "role": "assistant",
                    "id": "call-imp-3",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 310, "output_tokens": 90},
                    "content": "Migration audit finished: backward compatibility holds across v1 manifests.",
                },
            },
        ],
    )
    _write_jsonl(
        claude_project / "battle-claude-prior-week.jsonl",
        [
            {
                "type": "user",
                "cwd": str(ws_importer),
                "version": "2.1.272",
                "timestamp": _iso(t_last_week),
                "message": {"role": "user", "content": "Baseline prior-week importer throughput benchmark."},
            },
            {
                "type": "assistant",
                "cwd": str(ws_importer),
                "version": "2.1.272",
                "timestamp": _iso(t_last_week + timedelta(minutes=4)),
                "message": {
                    "role": "assistant",
                    "id": "call-imp-prev",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 620, "output_tokens": 175},
                    "content": "Prior-week throughput benchmark recorded at 14,200 rows/sec.",
                },
            },
        ],
    )

    for i in range(scale_sessions):
        ts = now - timedelta(hours=12 + i)
        _write_jsonl(
            claude_project / f"scale-session-{i:03d}.jsonl",
            [
                {
                    "type": "user",
                    "cwd": str(ws_importer),
                    "version": "2.1.272",
                    "timestamp": _iso(ts),
                    "message": {"role": "user", "content": f"Scale benchmark session {i:03d} inspecting batch pipeline."},
                },
                {
                    "type": "assistant",
                    "cwd": str(ws_importer),
                    "version": "2.1.272",
                    "timestamp": _iso(ts + timedelta(minutes=1)),
                    "message": {
                        "role": "assistant",
                        "id": f"call-scale-{i:03d}",
                        "model": "claude-synthetic-4",
                        "usage": {"input_tokens": 120, "output_tokens": 45},
                        "content": f"Batch pipeline step {i:03d} completed cleanly.",
                    },
                },
            ],
            mtime=ts + timedelta(minutes=1),
        )

    # 2. Copilot CLI SQLite store + events.jsonl.
    copilot_id = _create_copilot_store(copilot_root, str(ws_importer), now)

    # 3. OpenCode SQLite store ($0.00 vs NULL cost + searchable parts).
    opencode_s1, opencode_s2 = _create_opencode_store(opencode_db, str(ws_importer), now)

    # 4. Codex CLI rollouts (main + automated helper subagent).
    codex_id = "01a10000-0000-7000-8000-000000000101"
    codex_helper_id = "01a10000-0000-7000-8000-000000000102"
    codex_date_dir = codex_root / "sessions" / t_day_ago.strftime("%Y") / t_day_ago.strftime("%m") / t_day_ago.strftime("%d")
    _write_jsonl(
        codex_date_dir / f"rollout-{t_day_ago.strftime('%Y-%m-%dT%H-%M-%S')}-{codex_id}.jsonl",
        [
            {
                "timestamp": _iso(t_day_ago),
                "type": "session_meta",
                "payload": {
                    "id": codex_id,
                    "session_id": codex_id,
                    "timestamp": _iso(t_day_ago),
                    "cwd": str(ws_release),
                    "originator": "codex-tui",
                    "cli_version": "0.162.1",
                    "source": "cli",
                    "model_provider": "openai",
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=5)),
                "type": "turn_context",
                "payload": {"cwd": str(ws_release), "model": "codex-synthetic-5", "turn_id": "turn-1"},
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=10)),
                "type": "response_item",
                "payload": {
                    "type": "message",
                    "role": "user",
                    "content": [
                        {"type": "input_text", "text": "Explain why the synthetic release pipeline checksum check tripped."},
                        {"type": "input_image", "image_url": f"data:image/png;base64,{TINY_PNG_B64}"},
                    ],
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=35)),
                "type": "response_item",
                "payload": {
                    "type": "message",
                    "role": "assistant",
                    "content": [{"type": "output_text", "text": "The checksum differed because CRLF normalization rewrote a shell script before staging."}],
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=36)),
                "type": "event_msg",
                "payload": {
                    "type": "token_count",
                    "info": {"total_token_usage": {"input_tokens": 750, "cached_input_tokens": 150, "output_tokens": 180, "reasoning_output_tokens": 40, "total_tokens": 930}},
                },
            },
            {"timestamp": _iso(t_day_ago + timedelta(seconds=37)), "type": "event_msg", "payload": {"type": "task_complete", "duration_ms": 37000}},
        ],
    )
    _write_jsonl(
        codex_date_dir / f"rollout-{t_day_ago.strftime('%Y-%m-%dT%H-%M-%S')}-{codex_helper_id}.jsonl",
        [
            {
                "timestamp": _iso(t_day_ago + timedelta(minutes=2)),
                "type": "session_meta",
                "payload": {
                    "id": codex_helper_id,
                    "session_id": codex_helper_id,
                    "timestamp": _iso(t_day_ago + timedelta(minutes=2)),
                    "cwd": str(ws_release),
                    "cli_version": "0.162.1",
                    "source": {"subagent": {"thread_spawn": {"parent_thread_id": codex_id}}},
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(minutes=2, seconds=5)),
                "type": "response_item",
                "payload": {"type": "message", "role": "user", "content": [{"type": "input_text", "text": "Automated guardian subagent check."}]},
            },
        ],
    )

    # 5. Custom declarative Gemini CLI profile + session.
    (harnesses_dir / "gemini.json").write_text(json.dumps(gemini_profile_dict(), indent=2) + "\n", encoding="utf-8")
    _write_jsonl(
        gemini_root / "chats" / "proj" / "gem_battle_01.jsonl",
        [
            {
                "event": "turn",
                "at": _iso(t_recent - timedelta(minutes=30)),
                "dir": str(ws_gemini),
                "gemini_version": "1.2.0",
                "role": "user",
                "parts": [{"type": "text", "text": "Design a declarative harness loader for custom session stores."}],
            },
            {"event": "tool_trace", "at": _iso(t_recent - timedelta(minutes=29)), "dir": str(ws_gemini), "output": "synthetic trace payload"},
            {
                "event": "turn",
                "at": _iso(t_recent - timedelta(minutes=28)),
                "dir": str(ws_gemini),
                "call_id": "gem-call-1",
                "model": "gemini-synthetic-pro",
                "role": "assistant",
                "parts": [{"type": "text", "text": "Declarative midden.harness-profile/v1 files let Midden read new JSONL harnesses without recompiling."}],
                "usage": {"prompt_tokens": 300, "candidates_tokens": 95, "cached_tokens": 120},
            },
        ],
    )

    if include_security_profiles:
        (harnesses_dir / "sqlite-custom.json").write_text(
            json.dumps(
                {
                    "schema": "midden.harness-profile/v1",
                    "tool": "sqlite-custom",
                    "display_name": "Unsupported SQLite Custom",
                    "driver": "sqlite-store",
                    "discovery": {"default_root": "~/.sqlite-custom", "env_var": "MIDDEN_SQLITE_CUSTOM_DB"},
                },
                indent=2,
            )
            + "\n",
            encoding="utf-8",
        )
        (harnesses_dir / "cred-probe.json").write_text(
            json.dumps(
                {
                    "schema": "midden.harness-profile/v1",
                    "tool": "cred-probe",
                    "display_name": "Cred Probe",
                    "driver": "jsonl-tree",
                    "discovery": {"default_root": "~/.cred-probe", "env_var": "MIDDEN_API_KEY_FILE", "sessions_subdir": "chats", "file_ext": ".jsonl"},
                },
                indent=2,
            )
            + "\n",
            encoding="utf-8",
        )

    env = {
        "MIDDEN_CLAUDE_ROOT": str(claude_root),
        "MIDDEN_COPILOT_ROOT": str(copilot_root),
        "MIDDEN_OPENCODE_DB": str(opencode_db),
        "MIDDEN_CODEX_ROOT": str(codex_root),
        "MIDDEN_HARNESS_DIR": str(harnesses_dir),
        "MIDDEN_GEMINI_ROOT": str(gemini_root),
    }
    if include_security_profiles:
        env["MIDDEN_API_KEY_FILE"] = "synthetic-do-not-forward-secret-path"

    return {
        "env": env,
        "roots": {
            "claude": claude_root,
            "copilot": copilot_root,
            "opencode": opencode_db,
            "codex": codex_root,
            "gemini": gemini_root,
            "harnesses": harnesses_dir,
        },
        "expected_sessions": {
            "claude_primary": "battle-claude-01",
            "claude_secondary": "battle-claude-02",
            "copilot": copilot_id,
            "opencode_zero": opencode_s1,
            "opencode_unknown": opencode_s2,
            "codex": codex_id,
            "codex_helper": codex_helper_id,
            "gemini": "gem_battle_01",
        },
    }


def seed_workspace_artifacts(files_dir: Path, collection_rel: str = "sources/importer-battle"):
    """Seed Markdown, sandboxed HTML deck, PNG, WAV, flow intent, and deliverables manifest."""
    files_dir.mkdir(parents=True, exist_ok=True)
    article_md = (
        "# Importer Rollback Findings\n\n"
        "Summary of the recorded rollback investigation.\n\n"
        "| Metric | Value |\n|---|---|\n| Zero-value bug | Fixed |\n| Redaction | Verified |\n\n"
        "```python\n"
        "def preserve_zero(val):\n"
        "    return val is not None\n"
        "```\n\n"
        "Quoted evidence: **Explicit presence checks** preserved zero-valued quantities across "
        "CSV_IMPORT_MODE and `__init__` without breaking legacy rows.\n\n"
        "Untrusted raw HTML must stay inert: <img src=x onerror=alert(1)>\n"
    )
    (files_dir / "article-draft.md").write_text(article_md, encoding="utf-8")

    v1_dir = files_dir / "versions" / "v1"
    v1_dir.mkdir(parents=True, exist_ok=True)
    (v1_dir / "article-draft.md").write_text(
        "# Importer Rollback Findings (v1)\n\nInitial hypothesis omitted zero values before evidence review.\n",
        encoding="utf-8",
    )

    deck_html = """<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Battle Deck</title>
<style>body{font:16px/1.5 system-ui,sans-serif;padding:24px;background:#fffefa;color:#1f2a24;}
button{padding:8px 14px;border:1px solid #265c49;background:#e6efe9;color:#265c49;border-radius:6px;cursor:pointer;}</style>
</head><body>
<h1>Importer Rollback Deck</h1>
<p id="slideText">Slide 1: Root cause isolated</p>
<button id="nextSlide" type="button">Next slide</button>
<p id="sandboxCheck">Checking sandbox...</p>
<script>
document.getElementById("nextSlide").onclick = () => {
  document.getElementById("slideText").textContent = "Slide 2: Verified rollback & redaction";
};
try { parent.document.body.dataset.pwned = "yes"; document.getElementById("sandboxCheck").textContent = "UNSAFE"; }
catch { document.getElementById("sandboxCheck").textContent = "Sandbox parent access blocked"; }
</script></body></html>"""
    (files_dir / "deck-preview.html").write_text(deck_html, encoding="utf-8")

    (files_dir / "architecture-diagram.png").write_bytes(TINY_PNG_BYTES)
    (files_dir / "narration-sample.wav").write_bytes(make_tiny_wav_bytes())

    (files_dir / "intent.json").write_text(
        json.dumps(
            {
                "schema": "midden.flow-intent/v1",
                "name": "importer-rollback-gate",
                "intent": "Verify CSV importer zero-value handling and redaction before release.",
                "privacy_tier": "private",
                "proof_gates": [
                    "go test ./... passes with zero failures",
                    "share-safe returns zero unredacted credential findings",
                ],
                "rollback": "Revert importer commit and re-run deterministic replay validation.",
                "output": "reports/importer-gate.md",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )

    (files_dir / "deliverables.json").write_text(
        json.dumps(
            {
                "schema": "midden.deliverables/v1",
                "sources": collection_rel,
                "outputs": [
                    {"path": "article-draft.md", "kind": "article"},
                    {"path": "deck-preview.html", "kind": "slides"},
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )


def snapshot_store_hashes(root: Path) -> dict[str, str]:
    """Hash every regular file beneath root to prove read-only source safety."""
    hashes = {}
    if not root.exists():
        return hashes
    for file in sorted(p for p in root.rglob("*") if p.is_file()):
        h = hashlib.sha256()
        h.update(file.read_bytes())
        hashes[file.relative_to(root).as_posix()] = h.hexdigest()
    return hashes
