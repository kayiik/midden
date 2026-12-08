"""Installed Linux Core/Bundle/App checks with network disabled by Docker."""
import argparse
import os
from pathlib import Path
import subprocess
import sys


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--commit",required=True)
    args=parser.parse_args()
    env=dict(os.environ,HOME="/tmp/midden-e2e-home",GOWORK="off",PYTHONDONTWRITEBYTECODE="1",GIT_OPTIONAL_LOCKS="0",
             GIT_CONFIG_COUNT="1",GIT_CONFIG_KEY_0="safe.directory",GIT_CONFIG_VALUE_0="/source",
             MIDDEN_HOME="/tmp/midden-core-state",MIDDEN_CLAUDE_ROOT="/tmp/no-source/claude",MIDDEN_COPILOT_ROOT="/tmp/no-source/copilot",
             MIDDEN_CODEX_ROOT="/tmp/no-source/codex",MIDDEN_OPENCODE_DB="/tmp/no-source/opencode.db")
    commands=[("linux-release-native",["python3","-B","/source/scripts/verify-release.py","--directory","/products","--commit",args.commit,"--smoke"]),
              ("linux-three-mode-install",["python3","-B","/source/scripts/smoke-bootstrap.py","--directory","/products","--distribution-dir","/offline-products"])]
    for name,command in commands:
        with (Path("/evidence")/(name+".log")).open("wb") as log:
            result=subprocess.run(command,cwd="/source",env=env,stdin=subprocess.DEVNULL,stdout=log,stderr=log,timeout=1800)
        if result.returncode:
            print("FAIL: "+name,flush=True);return 1
        print("PASS: "+name,flush=True)
    return 0


if __name__=="__main__":
    sys.exit(main())
