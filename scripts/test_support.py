"""Shared test-build binding. This module is development tooling, not runtime code."""
import hashlib
import os
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[1]


def provided_test_core():
    name, expected = os.environ.get("MIDDEN_TEST_CORE", ""), os.environ.get("MIDDEN_TEST_CORE_SHA256", "")
    if not name and not expected:
        return None
    path = Path(name)
    if (not name or not re.fullmatch(r"[0-9a-f]{64}", expected) or not path.is_absolute()
            or path.is_symlink() or not path.is_file() or path.stat().st_size > 256 << 20):
        raise RuntimeError("Invalid shared test Core binding")
    if hashlib.sha256(path.read_bytes()).hexdigest() != expected:
        raise RuntimeError("Shared test Core bytes do not match their SHA-256 binding")
    return path


def build_or_use_core(directory):
    provided = provided_test_core()
    if provided is not None:
        return provided
    binary = Path(directory) / ("midden.exe" if os.name == "nt" else "midden")
    result = subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-o", str(binary), "./cmd/midden"],
                            cwd=ROOT, capture_output=True, text=True, timeout=120)
    if result.returncode:
        raise RuntimeError("Core build failed: " + result.stderr[-4000:])
    return binary
