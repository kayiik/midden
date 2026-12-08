"""Standard unittest discovery with per-test and shared-fixture timing evidence."""
import sys
sys.dont_write_bytecode = True

import json
import os
from pathlib import Path
import time
import unittest


class TimedResult(unittest.TextTestResult):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.timings = []
        self.started = {}
        self.statuses = {}

    def startTest(self, test):
        self.started[test] = time.monotonic()
        super().startTest(test)

    def addSuccess(self, test):
        self.statuses[test] = "pass"
        super().addSuccess(test)

    def addFailure(self, test, err):
        self.statuses[test] = "fail"
        super().addFailure(test, err)

    def addError(self, test, err):
        self.statuses[test] = "fail"
        super().addError(test, err)

    def addSkip(self, test, reason):
        self.statuses[test] = "skip"
        super().addSkip(test, reason)

    def addExpectedFailure(self, test, err):
        self.statuses[test] = "expected failure"
        super().addExpectedFailure(test, err)

    def addUnexpectedSuccess(self, test):
        self.statuses[test] = "unexpected success"
        super().addUnexpectedSuccess(test)

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self.statuses[test] = "fail"
        super().addSubTest(test, subtest, err)

    def stopTest(self, test):
        started = self.started.pop(test)
        self.timings.append(dict(test=test.id(), status=self.statuses.pop(test, "fail"),
                                 seconds=round(time.monotonic() - started, 6)))
        super().stopTest(test)


class TimedRunner(unittest.TextTestRunner):
    resultclass = TimedResult

    def run(self, tests):
        started = time.monotonic()
        try:
            result = super().run(tests)
        finally:
            fixture = sys.modules.get("browser_fixture")
            if fixture is not None:
                fixture.session.close()
        seconds = time.monotonic() - started
        individual = sum(item["seconds"] for item in result.timings)
        report = dict(schema="midden.test-timings/v1", wall_seconds=round(seconds, 6),
                      outside_test_seconds=round(max(0, seconds - individual), 6),
                      tests=result.timings)
        if fixture is not None:
            report["browser_fixture"] = fixture.session.timings
        path = os.environ.get("MIDDEN_CHECK_TIMINGS")
        if path:
            with Path(path).open("x", encoding="utf-8") as stream:
                json.dump(report, stream, indent=2)
                stream.write("\n")
        self.stream.writeln(f"Shared fixtures/runner outside individual tests: {report['outside_test_seconds']:.3f}s")
        for item in sorted(result.timings, key=lambda row: -row["seconds"])[:5]:
            self.stream.writeln(f"  {item['seconds']:.3f}s {item['test']} [{item['status']}]")
        return result


if __name__ == "__main__":
    program = unittest.main(module=None, testRunner=TimedRunner, exit=False)
    raise SystemExit(not program.result.wasSuccessful())
