"""Fetch the exact pinned Pandoc into a new external local tool directory."""
import argparse
import hashlib
from pathlib import Path
import platform
import sys
import tarfile
import tempfile
import urllib.request
import zipfile

sys.dont_write_bytecode=True
from local_check import prepare_output
from release_contract import PANDOC, PANDOC_RELEASE, TARGETS


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--target",choices=TARGETS)
    args=parser.parse_args()
    target=args.target or {"Windows":"windows","Linux":"linux","Darwin":"darwin"}[platform.system()]+"/"+("arm64" if platform.machine().lower() in ("aarch64","arm64") else "amd64")
    name,expected,members=PANDOC[target]
    with tempfile.TemporaryDirectory(prefix="midden-pandoc-") as temporary:
        archive=Path(temporary)/name
        with urllib.request.urlopen(PANDOC_RELEASE+name,timeout=120) as response,archive.open("wb") as output:
            total=0
            while block:=response.read(1024*1024):
                total+=len(block)
                if total>256<<20:raise ValueError("Pinned renderer archive exceeds 256 MiB")
                output.write(block)
        if hashlib.sha256(archive.read_bytes()).hexdigest()!=expected:raise ValueError("Pinned Pandoc archive checksum mismatch")
        payload=[]
        if name.endswith(".zip"):
            with zipfile.ZipFile(archive) as source:
                for member,destination in members:payload.append((destination.rsplit("/",1)[-1],source.read(member)))
        else:
            with tarfile.open(archive) as source:
                for member,destination in members:
                    with source.extractfile(member) as stream:payload.append((destination.rsplit("/",1)[-1],stream.read()))
        output=prepare_output(args.out)
        for relative,data in payload:
            path=output/relative
            with path.open("xb") as stream:stream.write(data)
            path.chmod(0o755 if relative in ("pandoc","pandoc.exe") else 0o644)
            print(path)


if __name__=="__main__":
    main()
