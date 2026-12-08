"""Build the reviewed core, bundle and app release files: one product per file."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile
import zipfile

sys.dont_write_bytecode = True
from release_contract import (COMPA_NOTICE, INSTALLERS, PANDOC_NOTICE, PRODUCTS, TARGETS, app_inputs, archive_name,
                              binary_modules, bundle_inputs, dependency_modules, dependency_notices, format_notices,
                              git_blob_bytes, kernel_version_skew, materialize_inputs, pandoc_records, release_tsv,
                               release_version, take_compa, validate_member_set)
from signing import load_profile, sign_binary


ROOT = Path(__file__).resolve().parent.parent
APP = ROOT / "apps" / "midden-ui"


def run(*args):
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def version():
    text = (ROOT / "internal" / "core" / "identity.go").read_text(encoding="utf-8")
    match = re.search(r'\bVersion\s*=\s*"([^"]+)"', text)
    if not match:
        raise RuntimeError("Core development version is not declared")
    return release_version(match.group(1))


def digest(path):
    result = hashlib.sha256()
    with Path(path).open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def write_archive(path, files):
    if any(source.is_symlink() or not source.is_file() or
           getattr(source.lstat(), "st_file_attributes", 0) & 0x400 for source, _ in files):
        raise RuntimeError("Archive inputs must be ordinary files, not links")
    names = [name for _, name in files]
    try:
        validate_member_set(names)
    except ValueError as error:
        raise RuntimeError(str(error)) from error
    if path.suffix == ".zip":
        with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as archive:
            for source, name in files:
                archive.write(source, name)
    else:
        with tarfile.open(path, "w:gz") as archive:
            for source, name in files:
                archive.add(source, arcname=name, recursive=False)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--downloads", type=Path, help="Folder that keeps Compa's release archives between builds")
    parser.add_argument("--targets", nargs="+", choices=TARGETS, default=list(TARGETS))
    parser.add_argument("--version", help="Release SemVer, injected into both independently built binaries")
    parser.add_argument("--signing-profile", type=Path, help="explicit local signer argv and expected native identity")
    parser.add_argument("--signing-evidence", type=Path, help="new external directory for retained signature logs")
    args = parser.parse_args()
    release = release_version(args.version) if args.version else version()
    if len(set(args.targets)) != len(args.targets):
        raise SystemExit("Duplicate target")
    if run("git", "status", "--porcelain"):
        raise SystemExit("Packaging requires a clean checkout")
    commit = run("git", "rev-parse", "HEAD")
    if bool(args.signing_profile) != bool(args.signing_evidence):
        raise SystemExit("Signing requires both --signing-profile and --signing-evidence")
    signing = load_profile(args.signing_profile, args.targets) if args.signing_profile else None
    signature_checks = {}
    if signing:
        evidence = args.signing_evidence.resolve()
        if not args.signing_evidence.is_absolute() or evidence == ROOT or ROOT in evidence.parents or evidence == args.out.resolve() or args.out.resolve() in evidence.parents:
            raise SystemExit("Signing evidence must be absolute and outside checkout/release products")
        if evidence.exists() and any(evidence.iterdir()):
            raise SystemExit("Signing evidence directory must be empty")
        evidence.mkdir(parents=True, exist_ok=True)
    if not args.out.is_absolute() or args.out.resolve() == ROOT or ROOT in args.out.resolve().parents:
        raise SystemExit("--out must be absolute and outside the checkout")
    args.out.mkdir(parents=True, exist_ok=True)
    if any(args.out.iterdir()):
        raise SystemExit("Output directory must be empty")
    bundle_files = bundle_inputs(ROOT, commit)
    static_app_files = app_inputs(ROOT, commit)
    for name in INSTALLERS:
        run("git", "cat-file", "-e", f"{commit}:{name}")
    archives, entries = [], []
    core_digests, app_digests, proxy_digests = {}, {}, {}
    with tempfile.TemporaryDirectory(prefix="midden-release-") as temporary:
        temporary = Path(temporary)
        bundle_files = materialize_inputs(ROOT, commit, bundle_files, temporary / "source")
        static_app_files = materialize_inputs(ROOT, commit, static_app_files, temporary / "source")
        static_core_files = materialize_inputs(ROOT, commit, [(ROOT / "LICENSE", "LICENSE")], temporary / "source")
        static_proxy_files = materialize_inputs(ROOT, commit, [(ROOT / "LICENSE", "proxy/LICENSE")], temporary / "source")
        downloads = args.downloads.resolve() if args.downloads else temporary / "downloads"
        downloads.mkdir(parents=True, exist_ok=True)
        (temporary / "modules").mkdir()

        def archive_product(product, target, files):
            name = archive_name(product, release, target)
            write_archive(args.out / name, files)
            entries.append((product, target, name, {relative: digest(source) for source, relative in files}))
            archives.append(name)

        for target in args.targets:
            system, arch = target.split("/")
            suffix = ".exe" if system == "windows" else ""
            core = temporary / ("midden" + suffix)
            app = temporary / ("midden-ui" + suffix)
            proxy = temporary / ("midden-proxy" + suffix)
            env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0", GOWORK="off")
            for cwd, binary, package, symbol in (
                (ROOT, core, "./cmd/midden", "github.com/kayiik/midden/internal/core.Version"),
                (APP, app, ".", "main.version"),
                (ROOT, proxy, "./cmd/midden-proxy", "main.version"),
            ):
                subprocess.run(["go", "build", "-mod=readonly", "-trimpath",
                                f"-ldflags=-s -w -X {symbol}={release}", "-o", str(binary), package],
                               cwd=cwd, env=env, check=True)
                binary.chmod(0o755)
                if signing:
                    signature_checks.setdefault(target, {})[binary.name] = sign_binary(binary, target, signing[target],
                        args.signing_evidence / target.replace("/", "_") / binary.name)
            core_digests[target], app_digests[target], proxy_digests[target] = digest(core), digest(app), digest(proxy)
            core_notice = temporary / "core-notices.txt"
            core_notice.write_bytes(dependency_notices(ROOT, "./cmd/midden", env))
            archive_product("core", target, [
                (core, core.name), *static_core_files, (core_notice, "THIRD_PARTY_NOTICES.txt"),
            ])
            proxy_notice = temporary / "proxy-notices.txt"
            proxy_notice.write_bytes(
                dependency_notices(ROOT, "./cmd/midden-proxy", env)
                or b"No third-party Go modules are compiled into midden-proxy (Go standard library only).\n"
            )
            archive_product("proxy", target, [
                (proxy, proxy.name), *static_proxy_files, (proxy_notice, "proxy/THIRD_PARTY_NOTICES.txt"),
            ])
            compa = take_compa(target, downloads, temporary / "compa" / target.replace("/", "_"))
            kernel_modules = binary_modules(compa[0][0], env, temporary / "modules")
            app_modules = dependency_modules(APP, ".", env)
            skew = kernel_version_skew(app_modules, kernel_modules)
            if skew:
                raise SystemExit("The App and compa-kernel must compile the same versions of: " + ", ".join(
                    f"{path} (the App {mine}, compa-kernel {theirs})" for path, mine, theirs in skew))
            app_notice = temporary / "app-notices.txt"
            app_notice.write_bytes(format_notices(app_modules | set(kernel_modules)) +
                                   COMPA_NOTICE.encode("utf-8") + PANDOC_NOTICE.encode("utf-8"))
            archive_product("app", target, [
                (app, app.name), *static_app_files, *compa, (app_notice, "app/THIRD_PARTY_NOTICES.txt"),
            ])
        archive_product("bundle", "universal", bundle_files)
    for name in INSTALLERS:
        (args.out / name).write_bytes(git_blob_bytes(ROOT, commit, ROOT / name))
    manifest = {
        "version": release, "commit": commit, "go": run("go", "version"),
        "targets": args.targets, "products": list(PRODUCTS),
        "core_binaries": core_digests, "app_binaries": app_digests, "proxy_binaries": proxy_digests,
        "archives": archives, "installers": list(INSTALLERS),
    }
    if signing:
        manifest["signature_checks"] = signature_checks
    (args.out / "build-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8", newline="\n")
    (args.out / "manifest.tsv").write_text(
        release_tsv(release, commit, entries, pandoc_records(args.targets)), encoding="utf-8", newline="\n")
    names = archives + list(INSTALLERS) + ["build-manifest.json", "manifest.tsv"]
    (args.out / "SHA256SUMS").write_text(
        "".join(digest(args.out / name) + "  " + name + "\n" for name in sorted(names)), encoding="utf-8", newline="\n")
    if run("git", "status", "--porcelain"):
        raise SystemExit("Source tree changed while packaging; these artifacts must not be published")
    print(f"Built Midden {release}: core, bundle and app for {', '.join(args.targets)}")


if __name__ == "__main__":
    main()
