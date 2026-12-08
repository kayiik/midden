"""Release inputs are reviewed Git objects, not everything in local folders."""
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import subprocess
import tarfile
import urllib.request
import zipfile


BUNDLE_SUFFIXES = {".md", ".py", ".mjs", ".json", ".yaml", ".yml", ".css", ".svg", ".png", ".lua"}
TARGETS = ("windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64")
PRODUCTS = ("core", "bundle", "app", "proxy")
INSTALLERS = ("install.ps1", "install.sh")
MANIFEST_FORMAT = "midden-release-v2"
HASH = re.compile(r"[0-9a-f]{64}")
COMMIT = re.compile(r"[0-9a-f]{40}(?:[0-9a-f]{24})?")
# Source folders under bundles/ and the skill folder each one becomes when installed.
SKILL_FOLDERS = {
    "investigation": "midden-investigation", "article": "midden-article",
    "presentation": "midden-presentation", "long-form": "midden-long-form",
    "short-form": "midden-short-form", "report": "midden-report",
    "lessons": "midden-lessons", "teaching": "midden-teaching",
    "media": "midden-media",
    "skill-builder": "midden-skill-builder",
    "flow-builder": "midden-flow-builder",
    "corpus-builder": "midden-corpus-builder",
    "midden-shared": "midden-shared",
}
# The app mode fetches Pandoc from its own release; Midden does not redistribute it.
PANDOC_VERSION = "3.12"
PANDOC_RELEASE = f"https://github.com/jgm/pandoc/releases/download/{PANDOC_VERSION}/"
_PANDOC_WINDOWS = ("pandoc-3.12-windows-x86_64.zip",
                   "2a77ebc2517d13e95056e76b1cd5b574cfe958ac61aa6058117d80c22ca19b79",
                   (("pandoc-3.12/pandoc.exe", "app/tools/pandoc.exe"),
                    ("pandoc-3.12/COPYING.rtf", "app/tools/COPYING.rtf"),
                    ("pandoc-3.12/COPYRIGHT.txt", "app/tools/COPYRIGHT.txt")))
PANDOC = {
    # Windows on Arm runs the x64 build; Pandoc publishes no Windows arm64 build.
    "windows/amd64": _PANDOC_WINDOWS,
    "windows/arm64": _PANDOC_WINDOWS,
    "linux/amd64": ("pandoc-3.12-linux-amd64.tar.gz",
                    "67d7d011fed8c8543306022b985b9b2499ab9b74818df91d8727c7e9ebc5ba06",
                    (("pandoc-3.12/bin/pandoc", "app/tools/pandoc"),)),
    "linux/arm64": ("pandoc-3.12-linux-arm64.tar.gz",
                    "6cefcf7100e23a99447c26f89d1ff5b253f3407fcef99a9e27ae06f3ed16cb82",
                    (("pandoc-3.12/bin/pandoc", "app/tools/pandoc"),)),
    "darwin/amd64": ("pandoc-3.12-x86_64-macOS.zip",
                     "18577f9460c3dc5d2651ad3bab37d513bc2034a5a777fbe18fa0a5acf2e936ea",
                     (("pandoc-3.12-x86_64/bin/pandoc", "app/tools/pandoc"),)),
    "darwin/arm64": ("pandoc-3.12-arm64-macOS.zip",
                     "f148ca09c9f36594db527a9fc988ad736290ce428f79594c50208cd1ec58b3c0",
                     (("pandoc-3.12-arm64/bin/pandoc", "app/tools/pandoc"),)),
}
PANDOC_NOTICE = (
    "\nFetched at installation, not distributed with Midden:\n"
    f"Pandoc {PANDOC_VERSION} \u2014 https://github.com/jgm/pandoc \u2014 GPL-2.0-or-later. "
    "The installer's app mode downloads it from Pandoc's own release, checks its SHA-256 "
    "and keeps it in app/tools for the app's agent.\n"
)
# The App ships compa-kernel unchanged from Compa's own release, checked against these digests:
# each archive's, as Compa's SHA256SUMS lists it, and each file Midden takes from it.
COMPA_VERSION = "0.0.3"
COMPA_RELEASE = f"https://github.com/kayiik/compa/releases/download/v{COMPA_VERSION}/"
COMPA_ARCHIVES = {
    "windows/amd64": ("compa_0.0.3_windows_amd64.zip", "411cd7a79b08e49c02035af3540ab64199af403c346c7600d49a7431f1bef5cb",
                      "11bb57b35d29559917046b803e838a3f9c95586a1baf8c659b1db57f8ce03baa"),
    "windows/arm64": ("compa_0.0.3_windows_arm64.zip", "ecbfb24c3a2020d3dafff31644c517601051df46aa59f76070caacfffd607797",
                      "4f00dd6e901636681a33937eb884194c7b28f26ec5af6f4c92cbac5d997ab401"),
    "linux/amd64": ("compa_0.0.3_linux_amd64.tar.gz", "10906f41c195fe55ae370eec2b7f12b5e18b4febfa5e677a4c9461b5ec34187b",
                    "4741cdee544d17288738fbe64f654bc3afdecd2fa1f126dfbe2e4b24d8bba75c"),
    "linux/arm64": ("compa_0.0.3_linux_arm64.tar.gz", "f133aba986fd2836e2f1eace189d0311cbbde35f1befeceb103c33f51c77879b",
                    "3081fcd038159f9e658a1dad6245e1ba4b9a1612707bea839d945e727155c727"),
    "darwin/amd64": ("compa_0.0.3_darwin_amd64.tar.gz", "ec04f5fdf314f05415a2b04c2c22cbc977f95e5614ede5b7853b579ad16ff27c",
                     "42ee9fbeb1c079a912b1327a9f3a992c86d948ff7d978509d4de2189366b741e"),
    "darwin/arm64": ("compa_0.0.3_darwin_arm64.tar.gz", "3b1164b139703ce514a9d23a544df644358b48e9d3565d72f05a63af5802b04e",
                     "7ac8b6d0f326fa1c55bb68bdc1fdc17775174bcb0e457a1116cf8a0d9d0335d5"),
}
COMPA_TEXTS = (("LICENSE", "app/compa/LICENSE", "4373e3ecad19c9f494f5faee7e02c4595e64344714e40eb21e34dbfba231a02f"),
               ("NOTICE", "app/compa/NOTICE", "65d2feac59096d8a88c46bc3e5417c42a3ff1664578926994ca4543ed09ca56f"))
COMPA_NOTICE = (
    "\nShipped unchanged from Compa's own release, with its LICENSE and NOTICE in app/compa:\n"
    "Compa \u2014 https://github.com/kayiik/compa \u2014 MIT License\n"
    f"app/compa-kernel is compa-kernel {COMPA_VERSION}. The licenses of the modules compiled into it are above.\n"
    "It links go.mau.fi/libsignal, which is licensed under the GPL-3.0, so compa-kernel is distributed under the GPL-3.0. "
    f"Its source is the v{COMPA_VERSION} tag of Compa's repository, with the modules above at the versions shown.\n"
)


def compa_members(target):
    """(member, destination, SHA-256) of each file the app takes from Compa's release for target."""
    suffix = ".exe" if target.startswith("windows/") else ""
    kernel = (f"compa-kernel{suffix}", f"app/compa-kernel{suffix}", COMPA_ARCHIVES[target][2])
    return (kernel, *COMPA_TEXTS)


def compa_archive(target, downloads):
    """Compa's release archive for target, fetched once into downloads and checked against its pin."""
    asset, expected, _ = COMPA_ARCHIVES[target]
    path = Path(downloads) / asset
    if not path.is_file():
        partial = Path(downloads) / (asset + ".part")
        with urllib.request.urlopen(COMPA_RELEASE + asset, timeout=120) as response, partial.open("wb") as out:
            for block in iter(lambda: response.read(1024 * 1024), b""):
                out.write(block)
        partial.replace(path)
    actual = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            actual.update(block)
    if actual.hexdigest() != expected:
        raise RuntimeError(f"{asset} differs from the pinned Compa release")
    return path


def take_compa(target, downloads, destination):
    """[(path, archive name)] of the files the app takes from Compa's release for target, each checked against its pin."""
    archive_path = compa_archive(target, downloads)
    destination = Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    taken = []
    with (zipfile.ZipFile(archive_path) if archive_path.suffix == ".zip" else tarfile.open(archive_path)) as archive:
        for member, name, expected in compa_members(target):
            if isinstance(archive, zipfile.ZipFile):
                data = archive.read(member)
            else:
                with archive.extractfile(member) as stream:
                    data = stream.read()
            if hashlib.sha256(data).hexdigest() != expected:
                raise RuntimeError(f"{member} in {archive_path.name} differs from its pin")
            path = destination / name.rsplit("/", 1)[-1]
            path.write_bytes(data)
            path.chmod(0o755 if name.startswith("app/compa-kernel") else 0o644)
            taken.append((path, name))
    return taken

# kayiik components (the team's own modules) are named in one line each; their texts are not reproduced.
KAYIIK_PREFIX = "github.com/kayiik/"
KAYIIK_NAMES = {"github.com/kayiik/compa": "Compa"}
LICENSE_SIGNATURES = (
    ("MIT License", ("Permission is hereby granted, free of charge, to any person obtaining a copy",
                     "The above copyright notice and this permission notice shall be included")),
    ("Apache License 2.0", ("Apache License", "Version 2.0, January 2004")),
)
# The only lines of shipped notices that may mention a kayiik component: its one-line entry.
KAYIIK_ENTRY = re.compile(r"[A-Za-z0-9._-]+ \u2014 https://github\.com/kayiik/[A-Za-z0-9._-]+ \u2014 (?:"
                           + "|".join(re.escape(name) for name, _ in LICENSE_SIGNATURES) + ")")


def release_version(value):
    if not isinstance(value, str) or len(value) > 64 or not re.fullmatch(
        r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?", value
    ):
        raise ValueError("Version must be a plain semantic version without a v prefix")
    if "-" in value:
        for identifier in value.split("-", 1)[1].split("."):
            if not identifier or (identifier.isdigit() and len(identifier) > 1 and identifier.startswith("0")):
                raise ValueError("Invalid prerelease identifier")
    return value


def safe_member(name):
    if not isinstance(name, str) or not re.fullmatch(r"[A-Za-z0-9._/-]+", name):
        raise ValueError("Archive paths must use portable ASCII names")
    path = PurePosixPath(name)
    if path.is_absolute() or str(path) != name or not path.parts:
        raise ValueError("Archive path is not canonical and relative")
    reserved = {"con", "prn", "aux", "nul"} | {f"{prefix}{i}" for prefix in ("com", "lpt") for i in range(1, 10)}
    for part in path.parts:
        if part in (".", "..") or part.endswith(".") or part.split(".", 1)[0].casefold() in reserved:
            raise ValueError("Unsafe portable archive path")
    return name


def archive_name(product, version, target):
    release_version(version)
    if product == "bundle":
        if target != "universal":
            raise ValueError("Bundle target must be universal")
        return f"midden-bundle_{version}.zip"
    if product not in ("core", "app", "proxy") or target not in TARGETS:
        raise ValueError("Unsupported release product or target")
    suffix = ".zip" if target.startswith("windows/") else ".tar.gz"
    return f"midden-{product}_{version}_{target.replace('/', '_')}{suffix}"


def validate_member_set(names):
    names = list(names)
    folded = {safe_member(name).casefold() for name in names}
    if len(folded) != len(names):
        raise ValueError("Duplicate or case-colliding archive members")
    for name in names:
        for parent in PurePosixPath(name).parents:
            if str(parent) != "." and str(parent).casefold() in folded:
                raise ValueError("An archive file conflicts with a parent directory")


def pandoc_records(targets):
    """The fetch/take records that pin Pandoc for each native target."""
    records = []
    for target in targets:
        asset, digest, members = PANDOC[target]
        records.append(("fetch", "pandoc", target, PANDOC_RELEASE + asset, digest))
        records.extend(("take", "pandoc", target, member, destination) for member, destination in members)
    return records


def release_tsv(version, commit, entries, pins=()):
    release_version(version)
    if not COMMIT.fullmatch(commit):
        raise ValueError("Invalid release source commit")
    lines = [f"format\t{MANIFEST_FORMAT}", f"version\t{version}", f"commit\t{commit}"]
    for product, target, archive, files in entries:
        lines.append("\t".join(("archive", product, target, archive)))
        for name, digest in sorted(files.items()):
            lines.append("\t".join(("file", product, target, name, digest)))
    lines.extend("\t".join(record) for record in pins)
    text = "\n".join(lines) + "\n"
    parse_release_tsv(text)
    return text


def parse_release_tsv(text):
    result = {"archives": {}, "files": {}, "fetch": {}, "take": {}}
    seen_archives = set()
    folded_files = {}
    for line in text.splitlines():
        parts = line.split("\t")
        if len(parts) == 2 and parts[0] in ("format", "version", "commit"):
            key, value = parts
            if key in result:
                raise ValueError("Duplicate manifest metadata")
            result[key] = value
        elif len(parts) == 4 and parts[0] == "archive":
            _, product, target, name = parts
            key = (product, target)
            if key in result["archives"] or name.casefold() in seen_archives:
                raise ValueError("Duplicate release archive")
            safe_member(name)
            if PurePosixPath(name).name != name:
                raise ValueError("Release archive must be a filename")
            result["archives"][key] = name
            result["files"][key] = {}
            folded_files[key] = set()
            seen_archives.add(name.casefold())
        elif len(parts) == 5 and parts[0] == "file":
            _, product, target, name, digest = parts
            key = (product, target)
            safe_member(name)
            if key not in result["archives"] or name.casefold() in folded_files[key] or not HASH.fullmatch(digest):
                raise ValueError("Unknown archive, duplicate member or invalid digest")
            result["files"][key][name] = digest
            folded_files[key].add(name.casefold())
        elif len(parts) == 5 and parts[0] == "fetch":
            _, tool, target, url, digest = parts
            if (tool != "pandoc" or target not in TARGETS or target in result["fetch"] or not HASH.fullmatch(digest)
                    or not url.startswith(PANDOC_RELEASE) or not re.fullmatch(r"[A-Za-z0-9._-]+", url[len(PANDOC_RELEASE):])):
                raise ValueError("Invalid pinned renderer download")
            result["fetch"][target] = (url, digest)
            result["take"][target] = {}
        elif len(parts) == 5 and parts[0] == "take":
            _, tool, target, member, destination = parts
            if (tool != "pandoc" or target not in result["fetch"] or member in result["take"][target]
                    or not destination.startswith("app/tools/")):
                raise ValueError("Invalid pinned renderer member")
            safe_member(member)
            safe_member(destination)
            result["take"][target][member] = destination
        else:
            raise ValueError("Invalid release manifest record")
    if result.get("format") != MANIFEST_FORMAT or not COMMIT.fullmatch(result.get("commit", "")):
        raise ValueError("Invalid manifest format or source commit")
    release_version(result.get("version"))
    if not result["archives"]:
        raise ValueError("No release archives")
    for key, name in result["archives"].items():
        if name != archive_name(key[0], result["version"], key[1]) or not result["files"][key]:
            raise ValueError("Archive identity or file inventory is invalid")
        validate_member_set(result["files"][key])
    for target, members in result["take"].items():
        if not members:
            raise ValueError("A pinned renderer download installs no files")
        validate_member_set(members.values())
    return result


def bundle_inputs(root, revision):
    """The reviewed skill files, named as they are installed: skills/midden-*/..."""
    root = Path(root).resolve()
    commit = subprocess.check_output(
        ["git", "-C", str(root), "rev-parse", "--verify", revision + "^{commit}"],
        text=True,
    ).strip()
    if not re.fullmatch(r"[0-9a-f]{40,64}", commit):
        raise RuntimeError("Release source revision did not resolve to a commit")
    raw = subprocess.check_output(
        ["git", "-C", str(root), "ls-tree", "-r", "-z", "--name-only", commit, "--", "LICENSE", "bundles"],
    )
    names = sorted(name.decode("utf-8") for name in raw.split(b"\0") if name)
    if "LICENSE" not in names:
        raise RuntimeError("Required distribution files are absent from the source commit")
    inputs = [(root / "LICENSE", "skills/midden-shared/LICENSE")]
    for name in names:
        if name == "LICENSE":
            continue
        path = PurePosixPath(name)
        if len(path.parts) < 3 or path.parts[1] not in SKILL_FOLDERS or path.suffix not in BUNDLE_SUFFIXES:
            raise RuntimeError(f"Unexpected tracked bundle file: {name}")
        installed = PurePosixPath("skills", SKILL_FOLDERS[path.parts[1]], *path.parts[2:]).as_posix()
        inputs.append((root.joinpath(*path.parts), installed))
    if {PurePosixPath(name).parts[1] for _, name in inputs} != set(SKILL_FOLDERS.values()):
        raise RuntimeError("The bundle must contain every Midden skill folder")
    return inputs


def verify_bundle_members(names, expected):
    names = list(names)
    if len(names) != len(set(names)) or set(names) != set(expected):
        raise RuntimeError("Bundle members differ from the exact reviewed source-commit inputs")


def app_inputs(root, revision):
    """The app's static files: its license and notice, under app/."""
    root = Path(root).resolve()
    inputs = []
    for source, name in (("LICENSE", "app/LICENSE"), ("NOTICE", "app/NOTICE")):
        subprocess.run(["git", "-C", str(root), "cat-file", "-e", f"{revision}:{source}"],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        inputs.append((root.joinpath(*PurePosixPath(source).parts), name))
    return inputs


def git_blob(root, revision, source):
    root = Path(root).absolute()
    relative = Path(source).absolute().relative_to(root).as_posix()
    safe_member(relative)
    entry = subprocess.check_output(["git", "-C", str(root), "ls-tree", revision, "--", relative]).rstrip(b"\n")
    if b"\t" not in entry:
        raise ValueError("Source file is absent from the claimed commit: " + relative)
    header, recorded = entry.split(b"\t", 1)
    mode, kind, oid = header.decode("ascii").split()
    if recorded.decode("utf-8") != relative or kind != "blob" or mode not in ("100644", "100755"):
        raise ValueError("Release source must be a regular tracked blob: " + relative)
    return subprocess.check_output(["git", "-C", str(root), "cat-file", "blob", oid]), mode == "100755"


def git_blob_bytes(root, revision, source):
    return git_blob(root, revision, source)[0]


def materialize_inputs(root, revision, files, destination):
    root = Path(root).absolute()
    result = []
    for source, name in files:
        raw, executable = git_blob(root, revision, source)
        relative = Path(source).absolute().relative_to(root)
        target = destination / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(raw)
        target.chmod(0o755 if executable else 0o644)
        result.append((target, name))
    return result


def dependency_notices(cwd, package, env, extra=()):
    """Collect license/notice texts only from the production dependency graph, plus extra modules."""
    return format_notices(dependency_modules(cwd, package, env) | set(extra))


def kernel_version_skew(app_modules, kernel_modules):
    """(module, the App's version, compa-kernel's) of each kayiik module both compile in at different versions.

    The App checks model connections by building them as compa-kernel does, so a connection the App
    checks behaves as the kernel's only while both compile the same versions of these modules.
    """
    kernel = {path: version for path, version, _ in kernel_modules if path.startswith(KAYIIK_PREFIX)}
    return sorted({(path, version, kernel[path]) for path, version, _ in app_modules
                   if path in kernel and kernel[path] != version})


def binary_modules(binary, env, workdir):
    """(module path, version, source directory) for each module a Go binary records in its build information.

    Each module's source is fetched with go mod download and must match the go.sum line the binary records,
    so the notices name exactly what was compiled in.
    """
    env = {key: value for key, value in env.items() if key != "GOFLAGS"}
    info = subprocess.check_output(["go", "version", "-m", str(binary)], env=env, text=True)
    deps = []
    for line in info.splitlines()[1:]:
        fields = line.strip().split("\t")
        if fields[0] == "dep" and len(fields) >= 3:
            deps.append((fields[1], fields[2], fields[3] if len(fields) > 3 else ""))
        elif fields[0] == "=>" and len(fields) >= 3 and deps:
            deps[-1] = (fields[1], fields[2], fields[3] if len(fields) > 3 else "")
    if not deps:
        raise RuntimeError(f"{Path(binary).name} records no compiled modules")
    output = subprocess.check_output(["go", "mod", "download", "-json", *[f"{path}@{version}" for path, version, _ in deps]],
                                     cwd=workdir, env=env, text=True)
    decoder, index, found = json.JSONDecoder(), 0, {}
    while True:
        while index < len(output) and output[index].isspace():
            index += 1
        if index >= len(output):
            break
        record, index = decoder.raw_decode(output, index)
        found[(record.get("Path"), record.get("Version"))] = record
    modules = set()
    for path, version, recorded in deps:
        record = found.get((path, version), {})
        if record.get("Error") or not record.get("Dir"):
            raise RuntimeError(f"Could not fetch the source of {path}@{version}: {record.get('Error', 'missing')}")
        if recorded and record.get("Sum") != recorded:
            raise RuntimeError(f"The source of {path}@{version} differs from what {Path(binary).name} records")
        modules.add((path, version, record["Dir"]))
    return modules


def dependency_modules(cwd, package, env):
    """(module path, version, source directory) for each compiled module, plus the Go standard library."""
    template = '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}'
    raw = subprocess.check_output(["go", "list", "-mod=readonly", "-deps", "-f", template, package],
                                  cwd=cwd, env=env, text=True)
    modules = set()
    for line in raw.splitlines():
        if line:
            path, version, directory = line.split("|", 2)
            if not directory:
                raise RuntimeError(f"Dependency has no reviewable source directory: {path}")
            modules.add((path, version, directory))
    go_root = subprocess.check_output(["go", "env", "GOROOT"], cwd=cwd, env=env, text=True).strip()
    go_version = subprocess.check_output(["go", "env", "GOVERSION"], cwd=cwd, env=env, text=True).strip()
    modules.add(("Go standard library", go_version, go_root))
    return modules


def notice_files(directory):
    return [p for p in Path(directory).iterdir()
            if p.is_file() and not p.is_symlink()
            and p.name.upper().startswith(("LICENSE", "COPYING", "NOTICE"))]


def license_name(text):
    """The standard license a license file grants, or None when unrecognised or ambiguous."""
    words = " ".join(text.split())
    names = [name for name, phrases in LICENSE_SIGNATURES if all(phrase in words for phrase in phrases)]
    return names[0] if len(names) == 1 else None


def kayiik_line(path, directory):
    """Name a kayiik component in one line: display name, repository and the license its files grant."""
    licenses = set()
    for candidate in notice_files(directory):
        if not candidate.name.upper().startswith("NOTICE"):
            name = license_name(candidate.read_text(encoding="utf-8", errors="replace"))
            if name is None:
                raise RuntimeError(f"Unrecognised license file {candidate.name} in kayiik component {path}")
            licenses.add(name)
    if len(licenses) != 1:
        raise RuntimeError(f"kayiik component {path} must declare exactly one recognised license")
    repository = "/".join(path.split("/")[:3])
    title = KAYIIK_NAMES.get(repository, repository.rsplit("/", 1)[-1])
    return f"{title} \u2014 https://{repository} \u2014 {licenses.pop()}\n"


def stray_kayiik_lines(text):
    """Lines of rendered notice bytes that mention a kayiik component outside its one-line entry."""
    return [line for line in text.decode("utf-8", errors="replace").splitlines()
            if "kayiik" in line.lower() and not KAYIIK_ENTRY.fullmatch(line)]


def format_notices(modules):
    """Render THIRD_PARTY_NOTICES.txt from (module path, version, source directory) entries.

    kayiik components are named in one line each without their license or notice texts;
    every other module keeps its complete license and notice files.
    """
    components, sections = [], []
    for path, version, directory in sorted(modules):
        if path.startswith(KAYIIK_PREFIX):
            components.append(kayiik_line(path, directory))
            continue
        candidates = notice_files(directory)
        if not candidates:
            if path == "github.com/kagisearch/kagi-openapi-golang" and version == "v0.0.0-20260526215348-96575e864d62":
                declaration = (Path(directory) / "api" / "openapi.yaml").read_text(encoding="utf-8")
                if not re.search(r"  license:\r?\n    name: Apache-2\.0\r?\n    url: https://www\.apache\.org/licenses/LICENSE-2\.0\.html", declaration):
                    raise RuntimeError("Pinned generated Kagi SDK license declaration changed")
                sections.append((
                    f"\n{'=' * 72}\n{path} {version}\n"
                    "The generated SDK declares Apache-2.0 in its shipped api/openapi.yaml.\n"
                    "It carries no standalone license file; the declared standard license follows.\n"
                    "Source: https://github.com/kagisearch/kagi-openapi-golang/blob/96575e864d62/api/openapi.yaml\n"
                ).encode("utf-8"))
                sections.append((Path(__file__).resolve().parents[1] / "licenses" / "Apache-2.0.txt").read_bytes())
                continue
            raise RuntimeError(f"No license/notice found for compiled dependency {path}@{version}")
        for notice in sorted(candidates):
            heading = f"\n{'=' * 72}\n{path} {version} / {notice.name}\n{'=' * 72}\n".encode("utf-8")
            sections.extend((heading, notice.read_bytes(), b"\n"))
    header = "Third-party licenses and attribution for this compiled artifact.\n"
    if components:
        header += "\n" + "".join(components)
    text = header.encode("utf-8") + b"".join(sections)
    stray = stray_kayiik_lines(text)
    if stray:
        # The lines themselves are not repeated: release logs are public.
        raise RuntimeError(f"Third-party notices mention kayiik components outside their one-line entries ({len(stray)} lines)")
    return text
