"""Entry point for Midden's local, focused-first test runner."""
import sys

sys.dont_write_bytecode = True
from local_check import main


if __name__ == "__main__":
    raise SystemExit(main())
