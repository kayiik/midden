#!/usr/bin/env python3
"""Run a Go or Python unittest suite and fail if zero tests actually ran."""
import argparse
import json
import subprocess
import sys
import unittest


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


def run_unittest(start_dir, pattern, verbosity, min_tests):
    loader = unittest.TestLoader()
    suite = loader.discover(start_dir=start_dir, pattern=pattern)
    runner = unittest.TextTestRunner(verbosity=verbosity)
    result = runner.run(suite)
    ran = result.testsRun
    skipped = len(result.skipped)
    executed = ran - skipped
    print(
        f"suite-proof: unittest ran={ran} executed={executed} skipped={skipped} "
        f"failures={len(result.failures)} errors={len(result.errors)} min={min_tests}",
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
    return run_unittest(parsed.start_directory, parsed.pattern, verbosity, parsed.min_tests)


if __name__ == "__main__":
    raise SystemExit(main())
