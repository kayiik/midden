"""Prepare Core package-manager definitions from actual checked release bytes.

This writes local definitions only. Bundle/App retain the independent installer;
submission, signatures and native manager execution are separate evidence.
"""
import argparse
import hashlib
import json
from pathlib import Path
from urllib.parse import urlsplit

from local_check import ROOT, prepare_output
from release_contract import archive_name, parse_release_tsv


def checked_release(directory):
    directory = Path(directory).resolve()
    manifest = parse_release_tsv((directory / "manifest.tsv").read_text(encoding="utf-8"))
    checksums = {}
    for line in (directory / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        value, name = line.split("  ", 1)
        if (len(value) != 64 or any(c not in "0123456789abcdef" for c in value) or
                Path(name).name != name or name in checksums):
            raise ValueError("Invalid or duplicate package source checksum")
        checksums[name] = value
    for target in {target for product, target in manifest["archives"] if product == "core"}:
        name = manifest["archives"]["core", target]
        source = directory / name
        if source.is_symlink() or not source.is_file() or source.stat().st_size > 256 << 20:
            raise ValueError("Core package input must be a bounded regular archive")
        digest = hashlib.sha256()
        with source.open("rb") as stream:
            for block in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(block)
        if checksums.get(name) != digest.hexdigest():
            raise ValueError("Core package archive failed its checksum: " + name)
    return manifest, checksums


def generate(directory, output, managers=("winget", "scoop", "homebrew"), base_url=None):
    manifest, hashes = checked_release(directory)
    version = manifest["version"]
    base_url = base_url or f"https://github.com/kayiik/midden/releases/download/v{version}/"
    parsed = urlsplit(base_url)
    if parsed.scheme != "https" or not parsed.netloc or parsed.username or parsed.password or parsed.query or parsed.fragment or not base_url.endswith("/") or any(c.isspace() or ord(c)<32 for c in base_url):
        raise ValueError("Package download base must be a credential-free HTTPS directory URL")
    if not managers or len(managers) != len(set(managers)) or set(managers) - {"winget", "scoop", "homebrew"}:
        raise ValueError("Select winget, scoop and/or homebrew once each")

    def artifact(target):
        name = archive_name("core", version, target)
        if manifest["archives"].get(("core", target)) != name or name not in hashes:
            raise ValueError("Required Core target is missing for package definitions: " + target)
        return base_url + name, hashes[name]

    files = {}
    if "winget" in managers:
        installers = []
        for target, arch in (("windows/amd64", "x64"), ("windows/arm64", "arm64")):
            url, digest = artifact(target)
            installers += [f"  - Architecture: {arch}", f"    InstallerUrl: {url}", f"    InstallerSha256: {digest.upper()}"]
        files["winget/kayiik.MiddenCore.yaml"] = "\n".join([
            "PackageIdentifier: kayiik.MiddenCore", "PackageVersion: " + json.dumps(version), "PackageLocale: en-US",
            "Publisher: kayiik", "PackageName: Midden Core", "License: MIT", "ShortDescription: Deterministic tools for recorded AI sessions",
            "PackageUrl: https://github.com/kayiik/midden", "InstallerType: zip", "NestedInstallerType: portable",
            "NestedInstallerFiles:", "  - RelativeFilePath: midden.exe", "    PortableCommandAlias: midden", "Installers:", *installers,
            "ManifestType: singleton", "ManifestVersion: 1.10.0", ""])
    if "scoop" in managers:
        architecture = {}
        for target, arch in (("windows/amd64", "64bit"), ("windows/arm64", "arm64")):
            url, digest = artifact(target); architecture[arch] = dict(url=url, hash=digest)
        files["scoop/midden-core.json"] = json.dumps(dict(version=version, description="Deterministic tools for recorded AI sessions",
            homepage="https://github.com/kayiik/midden", license="MIT", architecture=architecture, bin="midden.exe"), indent=2) + "\n"
    if "homebrew" in managers:
        lines = ["class MiddenCore < Formula", '  desc "Deterministic tools for recorded AI sessions"',
                 '  homepage "https://github.com/kayiik/midden"', "  version " + json.dumps(version), '  license "MIT"']
        for system, block in (("darwin", "macos"), ("linux", "linux")):
            lines.append("  on_" + block + " do")
            for arch, ruby in (("amd64", "intel"), ("arm64", "arm")):
                url, digest = artifact(system + "/" + arch)
                lines += ["    on_" + ruby + " do", "      url " + json.dumps(url), "      sha256 " + json.dumps(digest), "    end"]
            lines.append("  end")
        lines += ["  def install", '    bin.install "midden"', "  end", "  test do", '    assert_match version.to_s, shell_output("#{bin}/midden version")', "  end", "end", ""]
        files["homebrew/midden-core.rb"] = "\n".join(lines)
    plan = dict(schema="midden.package-plan/v1", version=version, source_commit=manifest["commit"], product="core", managers=list(managers),
                definitions=list(files), source_checks="Core archive hashes checked against SHA256SUMS; source/installer/native execution verified separately",
                delivery_modes="Core definitions only; Bundle and App remain independently available through Midden installers", publishing="not requested or performed")
    output = Path(output)
    if output.resolve() == Path(directory).resolve() or Path(directory).resolve() in output.resolve().parents:
        raise ValueError("Package definitions must be outside the verified release directory")
    output = prepare_output(output, ROOT)
    for relative, text in files.items():
        path = output / relative; path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("x", encoding="utf-8", newline="\n") as stream:
            stream.write(text)
    with (output / "package-plan.json").open("x", encoding="utf-8", newline="\n") as stream:
        stream.write(json.dumps(plan, indent=2) + "\n")
    return plan


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--managers", nargs="+", choices=("winget", "scoop", "homebrew"), default=["winget", "scoop", "homebrew"])
    parser.add_argument("--base-url")
    args = parser.parse_args()
    print(json.dumps(generate(args.directory, args.out, args.managers, args.base_url), indent=2))


if __name__ == "__main__":
    main()
