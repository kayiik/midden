"""Standalone local battle-test runner for Midden built products."""
import sys

sys.dont_write_bytecode = True

PASS = "PASS"
PRODUCT_FAIL = "PRODUCT_FAIL"
HARNESS_FAIL = "HARNESS_FAIL"
EXTERNAL_FAIL = "EXTERNAL_FAIL"
SKIPPED_BLOCKED = "SKIPPED_BLOCKED"

ALL_STATUSES = (PASS, PRODUCT_FAIL, HARNESS_FAIL, EXTERNAL_FAIL, SKIPPED_BLOCKED)


class BattleError(Exception):
    """Base error carrying an explicit battle fault classification."""

    status = HARNESS_FAIL

    def __init__(self, message, *, detail=None):
        super().__init__(message)
        self.detail = detail or {}


class ProductFailure(BattleError):
    status = PRODUCT_FAIL


class HarnessFailure(BattleError):
    status = HARNESS_FAIL


class ExternalFailure(BattleError):
    status = EXTERNAL_FAIL


class BlockedScenario(BattleError):
    status = SKIPPED_BLOCKED
