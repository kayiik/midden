"""Run the actual Mermaid/decoder boundary in the official browser container."""
import os
from pathlib import Path
import subprocess
import sys

from playwright.sync_api import sync_playwright


def main():
    with sync_playwright() as playwright:
        browser=playwright.chromium.executable_path
    cache=Path(browser).parents[2]
    shells=sorted(cache.glob("chromium_headless_shell-*/chrome-headless-shell-linux64/chrome-headless-shell"))
    if shells:browser=str(shells[-1])
    env=dict(os.environ,MIDDEN_TEST_BROWSER=browser,MIDDEN_CHECK_ARTIFACTS="/evidence/artifacts")
    result=subprocess.run([sys.executable,"-B","-m","unittest","discover","-s","tests/bundles","-p","test_media_render.py","-v"],
        cwd="/source",env=env,stdin=subprocess.DEVNULL,timeout=240)
    return result.returncode


if __name__=="__main__":
    sys.exit(main())
