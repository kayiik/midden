"""Container entrypoint: run Midden's full test suite inside a disposable container."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parent.parent


def run(cmd, *, cwd=ROOT, env=None):
    print("+", " ".join(str(part) for part in cmd), flush=True)
    subprocess.run(cmd, cwd=cwd, env=env, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--browsers",
        nargs="+",
        default=["chromium", "firefox", "webkit"],
        choices=["chromium", "firefox", "webkit"],
        help="Playwright browser engines to run webtest against",
    )
    parser.add_argument("--skip-app", action="store_true", help="skip App Go tests")
    parser.add_argument("--skip-web", action="store_true", help="skip Playwright web tests")
    parser.add_argument("--skip-bundles", action="store_true", help="skip Pandoc bundle rendering tests")
    parser.add_argument("--skip-release", action="store_true", help="skip release/installer tests")
    args = parser.parse_args()

    base_env = dict(os.environ, GOWORK="off", CGO_ENABLED="0")

    print("=== 1. Core Go tests + go vet ===", flush=True)
    run(["python", "-B", "scripts/run-suite-with-proof.py", "go", "--", "./...", "-count=1"], env=base_env)
    run(["go", "vet", "./..."], env=base_env)

    if not args.skip_app:
        print("=== 2. App Go tests (with pinned compa-kernel) ===", flush=True)
        with tempfile.TemporaryDirectory(prefix="midden-compa-") as compa_dir:
            kernel = subprocess.check_output(
                ["python", "-B", "scripts/fetch-compa.py", "--out", compa_dir],
                cwd=ROOT,
                text=True,
            ).splitlines()[0].strip()
            app_env = dict(base_env, MIDDEN_TEST_KERNEL=kernel)
            run(
                ["python", "-B", "../../scripts/run-suite-with-proof.py", "go", "--", "./...", "-count=1", "-timeout=600s"],
                cwd=ROOT / "apps" / "midden-ui",
                env=app_env,
            )
            run(["go", "vet", "./..."], cwd=ROOT / "apps" / "midden-ui", env=app_env)

    if not args.skip_web:
        for engine in args.browsers:
            print(f"=== 3. Web tests ({engine}) ===", flush=True)
            web_env = dict(base_env, MIDDEN_TEST_BROWSER_ENGINE=engine)
            run(
                [
                    "python", "-B", "scripts/run-suite-with-proof.py",
                    "unittest", "-s", "apps/midden-ui/webtest", "-p", "test_*.py",
                    "-j", "2", "--max-test-seconds", "15", "-q",
                ],
                env=web_env,
            )

    if not args.skip_bundles:
        print("=== 4. Bundle rendering tests ===", flush=True)
        if not shutil.which("pandoc"):
            raise SystemExit("pandoc not found on PATH")
        run(
            ["python", "-B", "scripts/run-suite-with-proof.py", "unittest", "-s", "tests/bundles", "-p", "test_*.py", "-v"],
            env=base_env,
        )

    if not args.skip_release:
        print("=== 5. Release and Unix installer contract tests ===", flush=True)
        run(
            ["python", "-B", "scripts/run-suite-with-proof.py", "unittest", "-s", "tests/release", "-p", "test_*.py", "-v"],
            env=base_env,
        )
        run(
            ["python", "-B", "scripts/run-suite-with-proof.py", "unittest", "-s", "tests/bootstrap", "-p", "test_unix.py", "--max-test-seconds", "60", "-v"],
            env=base_env,
        )

    print("ALL_DISPOSABLE_CONTAINER_TESTS_PASSED", flush=True)


if __name__ == "__main__":
    main()
