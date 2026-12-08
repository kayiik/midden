#!/usr/bin/env python3
"""Run a Go or Python unittest suite and fail if zero tests actually ran."""
import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
import os
from pathlib import Path
import subprocess
import sys
import time
import unittest

# GitHub's Windows runners use a cp1252 console. Captured test output is
# decoded as UTF-8, so write it back as UTF-8 with replacement instead of
# crashing on the first character the console cannot encode.
for _stream in (sys.stdout, sys.stderr):
    if hasattr(_stream, "reconfigure"):
        _stream.reconfigure(encoding="utf-8", errors="replace")


def run_go(args, min_tests):
    cmd = ["go", "test", "-json", *args]
    proc = subprocess.Popen(
        cmd,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    passed = 0
    failed = 0
    skipped = 0
    pkg_failed = False
    for raw in proc.stdout:
        line = raw.rstrip("\r\n")
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            if line:
                print(line, flush=True)
            continue
        action = event.get("Action")
        test_name = event.get("Test", "")
        if test_name:
            if action == "pass":
                passed += 1
            elif action == "fail":
                failed += 1
            elif action == "skip":
                skipped += 1
        elif action == "fail":
            pkg_failed = True
        if action == "output":
            text = event.get("Output", "")
            if text and (failed > 0 or pkg_failed or "FAIL" in text):
                sys.stdout.write(text)
    rc = proc.wait()
    print(
        f"suite-proof: go passed={passed} failed={failed} skipped={skipped} min={min_tests}",
        flush=True,
    )
    if rc != 0:
        return rc
    if passed < min_tests:
        print(
            f"suite-proof: FAIL — expected at least {min_tests} passing Go test(s), observed {passed}",
            file=sys.stderr,
        )
        return 1
    return 0


class TimedResult(unittest.TextTestResult):
    def __init__(self, stream, descriptions, verbosity, max_test_seconds):
        super().__init__(stream, descriptions, verbosity)
        self.max_test_seconds = max_test_seconds
        self.started = {}

    def startTest(self, test):
        self.started[id(test)] = time.monotonic()
        super().startTest(test)

    def stopTest(self, test):
        started = self.started.pop(id(test), None)
        if started is not None:
            elapsed = time.monotonic() - started
            if elapsed > self.max_test_seconds:
                exc = AssertionError(
                    f"test exceeded {self.max_test_seconds:.1f}s: {elapsed:.3f}s"
                )
                self.addFailure(test, (AssertionError, exc, None))
        super().stopTest(test)


def timed_unittest(start_dir, pattern, verbosity, min_tests, max_test_seconds):
    loader = unittest.TestLoader()
    suite = loader.discover(start_dir=start_dir, pattern=pattern)
    runner = unittest.TextTestRunner(
        verbosity=verbosity,
        resultclass=lambda stream, descriptions, runner_verbosity:
            TimedResult(stream, descriptions, runner_verbosity, max_test_seconds),
    )
    started = time.monotonic()
    result = runner.run(suite)
    wall = time.monotonic() - started
    ran = result.testsRun
    skipped = len(result.skipped)
    executed = ran - skipped
    print(
        f"suite-proof: unittest ran={ran} executed={executed} skipped={skipped} "
        f"failures={len(result.failures)} errors={len(result.errors)} "
        f"wall_seconds={wall:.3f} max_test_seconds={max_test_seconds:.1f} min={min_tests}",
        flush=True,
    )
    if not result.wasSuccessful():
        return 1
    if executed < min_tests:
        print(
            f"suite-proof: FAIL — expected at least {min_tests} executed unittest test(s), "
            f"observed {executed} (ran={ran}, skipped={skipped})",
            file=sys.stderr,
        )
        return 1
    return 0


def parallel_unittest(start_dir, pattern, parallel, min_tests, max_test_seconds):
    root = Path(start_dir)
    files = sorted(path for path in root.rglob(pattern) if path.is_file())
    if not files:
        print(
            f"suite-proof: FAIL - unittest discovery found no files under {root} matching {pattern}",
            file=sys.stderr,
        )
        return 1

    loader = unittest.TestLoader()
    discovered = 0
    for path in files:
        suite = loader.discover(start_dir=str(path.parent), pattern=path.name)
        discovered += suite.countTestCases()
    if discovered < min_tests:
        print(
            f"suite-proof: FAIL - discovered {discovered} unittest test(s), expected at least {min_tests}",
            file=sys.stderr,
        )
        return 1

    env = dict(os.environ)
    env["MIDDEN_TEST_MAX_SECONDS"] = str(max_test_seconds)
    env["PYTHONIOENCODING"] = "utf-8"
    started = time.monotonic()

    def run_file(path):
        command = [
            sys.executable,
            "-B",
            "-m",
            "unittest",
            "discover",
            "-s",
            str(path.parent),
            "-p",
            path.name,
            "-q",
        ]
        proc = subprocess.run(
            command,
            cwd=str(Path.cwd()),
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            encoding="utf-8",
            errors="replace",
        )
        return path, proc.returncode, proc.stdout

    failures = []
    with ThreadPoolExecutor(max_workers=parallel) as pool:
        futures = {pool.submit(run_file, path): path for path in files}
        for future in as_completed(futures):
            path, rc, output = future.result()
            if output:
                sys.stdout.write(output)
                if not output.endswith("\n"):
                    sys.stdout.write("\n")
            if rc != 0:
                failures.append(str(path))
    wall = time.monotonic() - started
    print(
        f"suite-proof: unittest workers={parallel} files={len(files)} "
        f"discovered={discovered} failures={len(failures)} "
        f"wall_seconds={wall:.3f} max_test_seconds={max_test_seconds:.1f} min={min_tests}",
        flush=True,
    )
    if failures:
        print(
            "suite-proof: FAIL - unittest file(s): " + ", ".join(failures),
            file=sys.stderr,
        )
        return 1
    return 0


def run_unittest(start_dir, pattern, verbosity, min_tests, parallel, max_test_seconds):
    if parallel > 1:
        return parallel_unittest(
            start_dir, pattern, parallel, min_tests, max_test_seconds
        )
    return timed_unittest(
        start_dir, pattern, verbosity, min_tests, max_test_seconds
    )


def main(argv=None):
    parser = argparse.ArgumentParser(description="Prove a test suite actually executed tests.")
    sub = parser.add_subparsers(dest="kind", required=True)

    go_p = sub.add_parser("go", help="Run go test -json and assert non-zero passing tests.")
    go_p.add_argument("--min", dest="min_tests", type=int, default=1)
    go_p.add_argument("go_args", nargs=argparse.REMAINDER)

    ut_p = sub.add_parser("unittest", help="Run unittest discovery and assert non-zero executed tests.")
    ut_p.add_argument("-s", "--start-directory", required=True)
    ut_p.add_argument("-p", "--pattern", default="test*.py")
    ut_p.add_argument("-v", "--verbose", action="store_true")
    ut_p.add_argument("-q", "--quiet", action="store_true")
    ut_p.add_argument("--min", dest="min_tests", type=int, default=1)
    ut_p.add_argument("-j", "--parallel", dest="parallel", type=int, default=1)
    # Installer and release suites spawn many stock-tool subprocesses and take
    # far longer than browser tests on macOS and Windows runners. The fast 15s
    # budget is passed explicitly by the web suite; everything else gets room.
    ut_p.add_argument("--max-test-seconds", dest="max_test_seconds", type=float, default=60.0)

    parsed = parser.parse_args(argv)
    if parsed.kind == "go":
        go_args = list(parsed.go_args)
        if go_args and go_args[0] == "--":
            go_args = go_args[1:]
        if not go_args:
            go_args = ["./..."]
        return run_go(go_args, parsed.min_tests)

    verbosity = 1
    if parsed.verbose:
        verbosity = 2
    elif parsed.quiet:
        verbosity = 0
    if parsed.parallel < 1 or parsed.parallel > 16:
        print("suite-proof: FAIL - unittest parallelism must be 1..16", file=sys.stderr)
        return 1
    if parsed.max_test_seconds < 1 or parsed.max_test_seconds > 300:
        print(
            "suite-proof: FAIL - max-test-seconds must be 1..300",
            file=sys.stderr,
        )
        return 1
    return run_unittest(
        parsed.start_directory,
        parsed.pattern,
        verbosity,
        parsed.min_tests,
        parsed.parallel,
        parsed.max_test_seconds,
    )


if __name__ == "__main__":
    raise SystemExit(main())
