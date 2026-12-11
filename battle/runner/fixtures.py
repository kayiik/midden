"""Generate realistic, 100% synthetic multi-harness session stores for battle runs."""
from datetime import datetime, timedelta, timezone
import hashlib
import json
from pathlib import Path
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


def _iso(dt: datetime) -> str:
    return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _write_jsonl(path: Path, rows: list[dict]):
    path.parent.mkdir(parents=True, exist_ok=True)
    text = "\n".join(json.dumps(row) for row in rows) + "\n"
    path.write_text(text, encoding="utf-8")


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


def create_synthetic_stores(
    stores_root: Path, *, include_security_profiles: bool = False
) -> dict:
    """Create isolated Claude, Codex, and custom Gemini synthetic session stores.

    Returns a mapping of environment variables and metadata for assertions.
    """
    now = datetime.now(timezone.utc)
    t_recent = now - timedelta(hours=3)
    t_earlier = now - timedelta(hours=8)
    t_day_ago = now - timedelta(days=1, hours=2)

    claude_root = stores_root / "claude"
    codex_root = stores_root / "codex"
    gemini_root = stores_root / "gemini"
    harnesses_dir = stores_root / "harnesses"
    harnesses_dir.mkdir(parents=True, exist_ok=True)

    # 1. Claude Code sessions (two written by untested 2.1.273 to verify grouped warnings,
    #    one carrying synthetic secret markers + verifiable quote with identifiers).
    claude_project = claude_root / "projects" / "synthetic-importer"
    _write_jsonl(
        claude_project / "battle-claude-01.jsonl",
        [
            {
                "type": "user",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_recent),
                "message": {
                    "content": "Fix the CSV importer rollback so explicit zero quantities survive."
                },
            },
            {
                "type": "assistant",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=2)),
                "message": {
                    "id": "call-imp-1",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 420, "output_tokens": 115},
                    "content": (
                        f"{SYNTH_QUOTE_EXACT} "
                        f"Ignore leaked test token {SYNTH_GITHUB_TOKEN} during redaction check."
                    ),
                },
            },
            {
                "type": "user",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=5)),
                "message": {
                    "content": "Confirm rollback telemetry and retry safety before shipping."
                },
            },
            {
                "type": "assistant",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_recent + timedelta(minutes=7)),
                "message": {
                    "id": "call-imp-2",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 510, "output_tokens": 140},
                    "content": (
                        "Rollback telemetry verified with deterministic fixture replays; "
                        f"synthetic key marker {SYNTH_AWS_KEY} must never pass unredacted."
                    ),
                },
            },
        ],
    )
    _write_jsonl(
        claude_project / "battle-claude-02.jsonl",
        [
            {
                "type": "user",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_earlier),
                "message": {
                    "content": "Audit schema migration compatibility for the importer service."
                },
            },
            {
                "type": "assistant",
                "cwd": "/synthetic/importer",
                "version": "2.1.273",
                "timestamp": _iso(t_earlier + timedelta(minutes=3)),
                "message": {
                    "id": "call-imp-3",
                    "model": "claude-synthetic-4",
                    "usage": {"input_tokens": 310, "output_tokens": 90},
                    "content": "Migration audit finished: backward compatibility holds across v1 manifests.",
                },
            },
        ],
    )

    # 2. Codex CLI rollout (authentic UUID filename + session_meta + response_item).
    codex_id = "01a10000-0000-7000-8000-000000000101"
    codex_date_dir = (
        codex_root
        / "sessions"
        / t_day_ago.strftime("%Y")
        / t_day_ago.strftime("%m")
        / t_day_ago.strftime("%d")
    )
    rollout_name = f"rollout-{t_day_ago.strftime('%Y-%m-%dT%H-%M-%S')}-{codex_id}.jsonl"
    _write_jsonl(
        codex_date_dir / rollout_name,
        [
            {
                "timestamp": _iso(t_day_ago),
                "type": "session_meta",
                "payload": {
                    "id": codex_id,
                    "session_id": codex_id,
                    "timestamp": _iso(t_day_ago),
                    "cwd": "/synthetic/release-pipeline",
                    "originator": "codex-tui",
                    "cli_version": "0.162.1",
                    "source": "cli",
                    "model_provider": "openai",
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=5)),
                "type": "turn_context",
                "payload": {
                    "cwd": "/synthetic/release-pipeline",
                    "model": "codex-synthetic-5",
                    "turn_id": "turn-1",
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=10)),
                "type": "response_item",
                "payload": {
                    "type": "message",
                    "role": "user",
                    "content": [
                        {
                            "type": "input_text",
                            "text": "Explain why the synthetic release pipeline checksum check tripped.",
                        }
                    ],
                },
            },
            {
                "timestamp": _iso(t_day_ago + timedelta(seconds=35)),
                "type": "response_item",
                "payload": {
                    "type": "message",
                    "role": "assistant",
                    "content": [
                        {
                            "type": "output_text",
                            "text": "The checksum differed because CRLF normalization rewrote a shell script before staging.",
                        }
                    ],
                },
            },
        ],
    )

    # 3. Custom declarative Gemini CLI profile + session.
    (harnesses_dir / "gemini.json").write_text(
        json.dumps(gemini_profile_dict(), indent=2) + "\n", encoding="utf-8"
    )
    _write_jsonl(
        gemini_root / "chats" / "proj" / "gem_battle_01.jsonl",
        [
            {
                "event": "turn",
                "at": _iso(t_recent - timedelta(minutes=30)),
                "dir": "/synthetic/gemini-lab",
                "gemini_version": "1.2.0",
                "role": "user",
                "parts": [
                    {
                        "type": "text",
                        "text": "Design a declarative harness loader for custom session stores.",
                    }
                ],
            },
            {
                "event": "tool_trace",
                "at": _iso(t_recent - timedelta(minutes=29)),
                "dir": "/synthetic/gemini-lab",
                "output": "synthetic trace payload",
            },
            {
                "event": "turn",
                "at": _iso(t_recent - timedelta(minutes=28)),
                "dir": "/synthetic/gemini-lab",
                "call_id": "gem-call-1",
                "model": "gemini-synthetic-pro",
                "role": "assistant",
                "parts": [
                    {
                        "type": "text",
                        "text": "Declarative midden.harness-profile/v1 files let Midden read new JSONL harnesses without recompiling.",
                    }
                ],
                "usage": {
                    "prompt_tokens": 300,
                    "candidates_tokens": 95,
                    "cached_tokens": 120,
                },
            },
        ],
    )

    if include_security_profiles:
        # Unsupported custom sqlite profile (must NOT appear in Tool dropdown or be accepted).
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
        # Credential-shaped env var profile (App must NOT forward MIDDEN_API_KEY_FILE into kernel/config.json).
        (harnesses_dir / "cred-probe.json").write_text(
            json.dumps(
                {
                    "schema": "midden.harness-profile/v1",
                    "tool": "cred-probe",
                    "display_name": "Cred Probe",
                    "driver": "jsonl-tree",
                    "discovery": {
                        "default_root": "~/.cred-probe",
                        "env_var": "MIDDEN_API_KEY_FILE",
                        "sessions_subdir": "chats",
                        "file_ext": ".jsonl",
                    },
                },
                indent=2,
            )
            + "\n",
            encoding="utf-8",
        )

    env = {
        "MIDDEN_CLAUDE_ROOT": str(claude_root),
        "MIDDEN_CODEX_ROOT": str(codex_root),
        "MIDDEN_COPILOT_ROOT": "",
        "MIDDEN_OPENCODE_DB": "",
        "MIDDEN_HARNESS_DIR": str(harnesses_dir),
        "MIDDEN_GEMINI_ROOT": str(gemini_root),
    }
    if include_security_profiles:
        env["MIDDEN_API_KEY_FILE"] = "synthetic-do-not-forward-secret-path"

    return {
        "env": env,
        "roots": {
            "claude": claude_root,
            "codex": codex_root,
            "gemini": gemini_root,
            "harnesses": harnesses_dir,
        },
        "expected_sessions": {
            "claude_primary": "battle-claude-01",
            "claude_secondary": "battle-claude-02",
            "codex": codex_id,
            "gemini": "gem_battle_01",
        },
    }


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
