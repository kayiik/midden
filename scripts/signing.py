"""Opt-in binary signing, with native signature verification before hashing.

Profiles contain command/path references, never secret values. Contract doubles
are not evidence of an actual signed release.
"""
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess

from local_check import ProcessLease, stop_tree, process_options


def load_profile(path, targets):
    path = Path(path)
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 64 << 10:
        raise ValueError("Signing profile must be a regular JSON file of at most 64 KiB")
    value = json.loads(path.read_text(encoding="utf-8"))
    if set(value) != {"schema", "targets"} or value["schema"] != "midden.signing/v1" or not isinstance(value["targets"], dict):
        raise ValueError("Unsupported signing profile")
    for target in targets:
        entry = value["targets"].get(target)
        if not isinstance(entry, dict) or set(entry) != {"identity", "sign"}:
            raise ValueError("Each selected target needs an identity and signer argv: " + target)
        args, identity = entry["sign"], entry["identity"]
        if (not isinstance(args, list) or not 1 <= len(args) <= 40 or
                any(not isinstance(arg, str) or not arg or len(arg) > 4096 or "\0" in arg for arg in args) or
                not any("{file}" in arg for arg in args) or not isinstance(identity, str) or
                not identity.strip() or len(identity) > 256 or any(c in identity for c in "\0\r\n")):
            raise ValueError("Invalid signer argv/identity for " + target)
    return value["targets"]


def run_tool(argv, log, env=None):
    """No shell, interactive stdin, inherited pipe or unbounded descendants."""
    log = Path(log)
    options = process_options()
    with log.open("xb") as output:
        process = subprocess.Popen(argv, stdin=subprocess.DEVNULL, stdout=output, stderr=output, env=env, **options)
        lease = ProcessLease(process)
        try:
            code = process.wait(timeout=120)
        except subprocess.TimeoutExpired:
            stop_tree(process)
            raise ValueError("Signing/verification exceeded 120 seconds; owned processes stopped")
        finally:
            lease.close()
    if code:
        raise ValueError("Signing/verification command failed; inspect its evidence log")
    if log.stat().st_size > 1 << 20:
        raise ValueError("Signing/verification log exceeds 1 MiB")
    return log.read_text(encoding="utf-8-sig", errors="replace")


def verify_native(binary, target, identity, evidence, run=run_tool):
    binary, evidence = Path(binary).resolve(), Path(evidence)
    system = platform.system()
    if target.startswith("windows/") and system == "Windows":
        shell = shutil.which("powershell") or shutil.which("pwsh")
        if not shell:
            raise ValueError("Authenticode verification requires PowerShell on Windows")
        script = ("$ErrorActionPreference='Stop'; "
                  "$s=Get-AuthenticodeSignature -LiteralPath $env:MIDDEN_SIGNATURE_FILE; "
                  "@{status=[string]$s.Status;identity=[string]$s.SignerCertificate.Thumbprint} | ConvertTo-Json -Compress")
        env = dict(os.environ, MIDDEN_SIGNATURE_FILE=str(binary))
        value = json.loads(run([shell, "-NoProfile", "-NonInteractive", "-Command", script], evidence / "verify.log", env))
        normal = lambda value: re.sub(r"\s", "", value).upper()
        if value.get("status") != "Valid" or normal(value.get("identity", "")) != normal(identity):
            raise ValueError("Authenticode signature is invalid or belongs to a different identity")
        return {"kind": "authenticode", "identity": identity, "verification": "native_valid"}
    if target.startswith("darwin/") and system == "Darwin":
        run(["codesign", "--verify", "--strict", "--verbose=2", str(binary)], evidence / "verify.log")
        details = run(["codesign", "-dv", "--verbose=4", str(binary)], evidence / "identity.log")
        match = re.search(r"(?m)^TeamIdentifier=(.+)$", details)
        if not match or match.group(1).strip() != identity:
            raise ValueError("Code signature belongs to a different team identity")
        return {"kind": "codesign", "identity": identity, "verification": "native_valid", "notarization": "not_checked"}
    raise ValueError("Native binary-signature verification needs a matching Windows/macOS machine; no signed claim was made")


def sign_binary(binary, target, entry, evidence, run=run_tool):
    binary, evidence = Path(binary).resolve(), Path(evidence)
    evidence.mkdir(parents=True, exist_ok=False)
    run([arg.replace("{file}", str(binary)) for arg in entry["sign"]], evidence / "sign.log")
    return verify_native(binary, target, entry["identity"], evidence, run)
