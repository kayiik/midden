"""Linux container suite entry point. Checkout is mounted read-only."""
import os
from pathlib import Path
import subprocess
import sys


def main():
    output = Path("/evidence")
    env = dict(os.environ, HOME="/tmp/midden-profile", MIDDEN_HOME="/tmp/midden-state", GOWORK="off",
               MIDDEN_CLAUDE_ROOT="/tmp/no-sources/claude", MIDDEN_COPILOT_ROOT="/tmp/no-sources/copilot",
               MIDDEN_CODEX_ROOT="/tmp/no-sources/codex", MIDDEN_OPENCODE_DB="/tmp/no-sources/opencode.db",
               MIDDEN_TEST_KERNEL="/kernel/compa-kernel", PYTHONDONTWRITEBYTECODE="1", GIT_OPTIONAL_LOCKS="0")
    env.update(GIT_CONFIG_COUNT="1",GIT_CONFIG_KEY_0="safe.directory",GIT_CONFIG_VALUE_0="/source")
    commands = [
        ("core", ["go", "test", "-json", "-count=1", "-timeout=600s", "./..."], "/source", 660),
        ("app", ["go", "test", "-json", "-count=1", "-timeout=600s", "./..."], "/source/apps/midden-ui", 660),
        ("unix-installer", ["python3", "-B", "-m", "unittest", "discover", "-s", "tests/bootstrap", "-p", "test_unix.py", "-v"], "/source", 900),
    ]
    failed = False
    for name, argv, cwd, timeout in commands:
        with (output / (name + ".log")).open("wb") as log:
            try:
                result = subprocess.run(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL, stdout=log, stderr=log, timeout=timeout)
                code = result.returncode
            except subprocess.TimeoutExpired:
                code = 124
        print(f"{'PASS' if code == 0 else 'FAIL'}: Linux {name}", flush=True)
        failed = failed or code != 0
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
