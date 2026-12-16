"""Local final-stage drivers. Missing required evidence is blocked, not success."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import time
import uuid

from check_registry import Check
from local_check import ROOT, ProcessLease, prepare_output, result_evidence, source_state, stop_tree, process_options
from release_contract import TARGETS, parse_release_tsv, take_compa


class Driver:
    def __init__(self, output):
        self.output = Path(output)
        self.steps = []
        self.products = None
        self.product_manifest_sha256 = None
        self.cross_binaries = []

    def blocked(self, id, reason):
        self.steps.append(dict(id=id, status="blocked", reason=reason))

    def run(self, id, argv, cwd=ROOT, env=None, timeout=180):
        if not argv or not shutil.which(argv[0]):
            self.blocked(id, "Required executable is unavailable")
            return False
        log = self.output / (id + ".log")
        print("START: " + id, flush=True)
        start = time.monotonic()
        with log.open("xb") as stream:
            options = process_options()
            process = subprocess.Popen(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL, stdout=stream, stderr=stream, **options)
            lease = ProcessLease(process)
            try:
                code = process.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                stop_tree(process); code = 124
            finally:
                lease.close()
        self.steps.append(dict(id=id, status="pass" if code == 0 else "fail", exit_code=code,
                               seconds=round(time.monotonic() - start, 3), log=log.name))
        print(f"{self.steps[-1]['status'].upper()}: {id} ({self.steps[-1]['seconds']:g}s)", flush=True)
        return code == 0


def container_checkout(driver, source=ROOT):
    """Create a self-contained Git checkout that a Linux container can inspect."""
    expected = source_state(source)
    if expected["dirty"]:
        driver.blocked("linux-source-checkout", "Packaged Linux E2E requires a clean reviewed source checkout")
        return None
    checkout = driver.output / "container-source"
    if not driver.run("linux-source-checkout", ["git", "clone", "--no-hardlinks", str(source), str(checkout)], timeout=180):
        return None
    actual = source_state(checkout)
    if actual["dirty"] or actual["revision"] != expected["revision"]:
        driver.blocked("linux-source-checkout", "Container source checkout differs from the reviewed source commit")
        return None
    return checkout


def linux(driver, release=None):
    if not shutil.which("docker"):
        driver.blocked("linux", "Docker is required for Linux execution")
        return
    info = subprocess.run(["docker", "info", "--format", "{{.OSType}}/{{.Architecture}}"], capture_output=True, text=True, timeout=20)
    if info.returncode or not info.stdout.strip().startswith("linux/"):
        driver.blocked("linux", "A running Linux-container Docker engine is required")
        return
    arch = "arm64" if info.stdout.strip().split("/")[-1] in ("aarch64", "arm64") else "amd64"
    context = driver.output / "docker-inputs"
    for source, destination in ((ROOT / "go.mod", context / "core/go.mod"), (ROOT / "go.sum", context / "core/go.sum"),
                                (ROOT / "apps/midden-ui/go.mod", context / "app/go.mod"), (ROOT / "apps/midden-ui/go.sum", context / "app/go.sum"),
                                (ROOT / "tests/containers/Dockerfile", context / "Dockerfile")):
        destination.parent.mkdir(parents=True, exist_ok=True); shutil.copyfile(source, destination)
    kernel_dir = driver.output / "kernel"
    kernel_dir.mkdir()
    (driver.output / "downloads").mkdir()
    kernel = take_compa("linux/" + arch, driver.output / "downloads", kernel_dir)[0][0]
    kernel.chmod(0o755)
    extra_mounts=[]
    container_command=["python3","-B","/source/scripts/linux_checks.py"]
    container_source = ROOT
    if release:
        container_source = container_checkout(driver)
        if container_source is None:
            return
        spec=importlib.util.spec_from_file_location("midden_install_smoke",ROOT/"scripts/smoke-bootstrap.py")
        smoke=importlib.util.module_from_spec(spec);spec.loader.exec_module(smoke)
        offline=driver.output/"offline-products"
        smoke.local_distribution(Path(release),offline,"linux/"+arch)
        extra_mounts=["--mount",f"type=bind,source={Path(release).resolve()},target=/products,readonly",
                      "--mount",f"type=bind,source={offline},target=/offline-products,readonly"]
        container_command=["python3","-B","/source/scripts/linux_product_e2e.py","--commit",source_state(ROOT)["revision"]]
    name = "midden-check-" + uuid.uuid4().hex[:12]
    tag = "midden-local-check:" + name
    (driver.output/"docker-resources.json").write_text(json.dumps(dict(container=name,image=tag))+"\n",encoding="utf-8")
    try:
        if not driver.run("linux-image", ["docker", "build", "--tag", tag, str(context)], timeout=1200):
            return
        driver.run("linux-product-install" if release else "linux-suites", ["docker", "run", "--name", name, "--network", "none", "--read-only", "--tmpfs", "/tmp:exec",
            "--mount", f"type=bind,source={container_source},target=/source,readonly",
            "--mount", f"type=bind,source={driver.output},target=/evidence",
            "--mount", f"type=bind,source={kernel_dir},target=/kernel,readonly", *extra_mounts,tag,*container_command], timeout=2400)
    finally:
        subprocess.run(["docker", "rm", "-f", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        subprocess.run(["docker", "image", "rm", tag], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)


def record_browser_tests(driver, engine, filters):
    log = driver.output / ("browser-" + engine + ".log")
    count, problem = result_evidence(Check("browser-tests", engine="unittest", required_tests=tuple(filters)), log)
    driver.steps.append(dict(id="browser-test-evidence", status="blocked" if problem else "pass",
                             tests=count, reason=problem, log=log.name))


def browser_suite(driver,engine,mermaid_cli=None,filters=()):
    if len(filters) > 32 or any(not re.fullmatch(r"test_[A-Za-z0-9_]{1,190}", name) for name in filters):
        raise ValueError("Browser filters must name at most 32 exact test methods")
    if not shutil.which("docker"):
        driver.blocked("browser-"+engine,"Linux-container Docker is required for this official Playwright lane");return
    context=driver.output/"browser-inputs";context.mkdir()
    shutil.copyfile(ROOT/"tests/containers/browser.Dockerfile",context/"Dockerfile")
    name="midden-check-"+uuid.uuid4().hex[:12];tag="midden-local-check:"+name
    (driver.output/"docker-resources.json").write_text(json.dumps(dict(container=name,image=tag))+"\n",encoding="utf-8")
    extra=[]
    command=["python","-B","scripts/test_runner.py","discover","-s","apps/midden-ui/webtest","-v"]
    for test_name in filters:
        command += ["-k", test_name]
    if engine=="diagram":
        if not mermaid_cli or not Path(mermaid_cli).is_file():
            driver.blocked("diagram","Select an installed local Mermaid CLI JavaScript entry point");return
        script=Path(mermaid_cli).resolve()
        modules=next((ancestor for ancestor in script.parents if ancestor.name=="node_modules"),None)
        if modules is None:
            driver.blocked("diagram","Mermaid CLI must retain its installed node_modules dependency tree");return
        tools=modules.parent
        extra=["--mount",f"type=bind,source={tools},target=/mermaid-tools,readonly","--env","MIDDEN_TEST_MERMAID_CLI=/mermaid-tools/"+script.relative_to(tools).as_posix()]
        command=["python","-B","/source/scripts/diagram_checks.py"]
    try:
        if not driver.run("browser-image",["docker","build","--tag",tag,str(context)],timeout=900):return
        passed = driver.run("browser-"+engine,["docker","run","--name",name,"--network","none","--ipc","private","--shm-size","1g",
            "--env","MIDDEN_TEST_BROWSER_ENGINE="+engine,"--env","MIDDEN_CHECK_ARTIFACTS=/evidence/artifacts",
            "--env","MIDDEN_CHECK_TIMINGS=/evidence/timings.json",
            "--mount",f"type=bind,source={ROOT},target=/source,readonly","--mount",f"type=bind,source={driver.output},target=/evidence",
            *extra,tag,*command],timeout=900)
        if passed and engine != "diagram":
            record_browser_tests(driver, engine, filters)
    finally:
        subprocess.run(["docker","rm","-f",name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=30)
        subprocess.run(["docker","image","rm",tag],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=30)


def cross_builds(driver):
    for target in TARGETS:
        system,arch=target.split("/")
        folder=driver.output/target.replace("/","_");folder.mkdir()
        env=dict(os.environ,GOOS=system,GOARCH=arch,CGO_ENABLED="0",GOWORK="off")
        for product,cwd,package,name in (("core",ROOT,"./cmd/midden","midden"),("app",ROOT/"apps/midden-ui",".","midden-ui")):
            binary=folder/(name+(".exe" if system=="windows" else ""))
            if driver.run("build-"+product+"-"+target.replace("/","-"),["go","build","-mod=readonly","-trimpath","-o",str(binary),package],cwd=cwd,env=env,timeout=240):
                driver.cross_binaries.append(dict(target=target,product=product,path=str(binary.relative_to(driver.output)),
                    sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),scope="Cross-compilation only; not native execution or a packaged release"))


def products(driver, release=None, smoke=False):
    state = source_state(ROOT)
    if state["dirty"]:
        driver.blocked("reviewed-products", "Packaging requires the reviewed work to be committed. This driver does not create commits.")
        return None
    directory = Path(release).resolve() if release else driver.output / "products"
    if not release:
        if not driver.run("six-target-build", [sys.executable, "-B", str(ROOT / "scripts/build-release.py"), "--out", str(directory), "--targets", *TARGETS], timeout=1800):
            return None
    if not (directory / "build-manifest.json").is_file():
        driver.blocked("reviewed-products", "A complete locally built release directory is required")
        return None
    command = [sys.executable, "-B", str(ROOT / "scripts/verify-release.py"), "--directory", str(directory), "--commit", state["revision"]]
    if smoke: command.append("--smoke")
    if not driver.run("release-source-and-native", command, timeout=600):
        return None
    driver.products = str(directory)
    return directory


BUNDLE_OUTCOMES = {"investigation", "article", "short-form", "report", "teaching", "lessons",
                   "presentation", "long-form", "media", "multi-output"}
APP_INTERACTIONS = {"questions", "stop", "late-reply"}
LIVE_JOURNEYS = ({"bundle:" + name for name in BUNDLE_OUTCOMES} |
                 {"app:" + name for name in APP_INTERACTIONS} | {"app:free-investigation", "app:free-revision"})


def live_journey(case, trace):
    """Credit the observed entry point, never just the requested outcome."""
    outcome = case.get("outcome")
    checks = trace["checks"]
    if not isinstance(outcome, str) or trace.get("outcome") != outcome:
        return None
    if case["mode"] == "bundle":
        calls = trace["tool_calls"]
        if not all(isinstance(call, str) for call in calls) or any(
                re.search(r"midden_|^mcp[:_]|^midden(?:\.exe)? mcp\b", call, re.I) for call in calls):
            return None
        if (trace["host"] == "copilot" and trace.get("access") == "cli" and outcome in BUNDLE_OUTCOMES
                and checks.get("mcp_disabled") == "pass" and checks.get("core_cli") == "pass" and any(
                    re.fullmatch(r"midden(?:\.exe)? (?:brief|read|find|search|collect|replay|collection (?:read|search|verify|merge|select)|usage (?:summary|activity|outcome))", call, re.I)
                    for call in calls)):
            return "bundle:" + outcome
        return None
    if trace["host"] != "app" or trace.get("access") != "ui":
        return None
    if outcome in APP_INTERACTIONS and checks.get(outcome) == "pass":
        return "app:" + outcome
    if trace.get("provider_source") == "free" and checks.get("free_setup") == "pass":
        if outcome == "investigation" and case.get("delivery") == "answer":
            return "app:free-investigation"
        if outcome in BUNDLE_OUTCOMES - {"investigation"} and checks.get("revision") == "pass":
            return "app:free-revision"
    return None


def e2e(driver, release, live_evidence=None):
    directory = products(driver, release, smoke=True)
    if directory is None:
        return
    driver.run("three-mode-native-install", [sys.executable, "-B", str(ROOT / "scripts/smoke-bootstrap.py"), "--directory", str(directory)], timeout=1800)
    linux(driver,directory)
    driver.run("real-mcp-client", [sys.executable, "-B", "-m", "unittest", "discover", "-s", "tests/acceptance", "-p", "test_mcp.py", "-v"], timeout=240)
    driver.run("four-host-configuration", [sys.executable, "-B", "-m", "unittest", "discover", "-s", "tests/acceptance", "-p", "test_mcp_hosts.py", "-v"], timeout=360)
    accepted=False
    if live_evidence:
        file=Path(live_evidence)
        if file.is_file() and file.stat().st_size<=4<<20:
            proof=json.loads(file.read_text(encoding="utf-8"))
            accepted=(proof.get("schema")=="midden.driver/v1" and proof.get("stage")=="live" and proof.get("status")=="pass" and
                      proof.get("source")==source_state(ROOT) and
                      proof.get("product_manifest_sha256")==hashlib.sha256((directory/"manifest.tsv").read_bytes()).hexdigest() and
                      any(step.get("id") == "live-outcome-coverage" and step.get("status") == "pass" and
                          step.get("journeys") == sorted(LIVE_JOURNEYS) for step in proof.get("steps", [])) and
                      any(step.get("id") == "human-quality-and-media-review" and step.get("status") == "pass"
                          for step in proof.get("steps", [])))
    if accepted:
        driver.steps.append(dict(id="host-skill-and-studio-outcomes",status="pass",evidence=str(live_evidence),scope="Representative CLI, keyless App journeys and human review for the same products"))
    else:
        driver.blocked("host-skill-and-studio-outcomes", "A passing live report must cover the ordinary CLI, keyless App and human review for this source and product manifest; host configuration is separate evidence.")


def matches_live_products(manifest, mode, trace):
    target = trace.get("target")
    if target not in TARGETS:
        return False
    suffix = ".exe" if target.startswith("windows/") else ""
    files = manifest["files"]
    try:
        required = dict(files["bundle", "universal"])
        core = "midden" + suffix
        required[core] = files["core", target][core]
        if mode == "app":
            for name in ("midden-ui" + suffix, "app/compa-kernel" + suffix):
                required[name] = files["app", target][name]
    except KeyError:
        return False
    return trace.get("product_files") == required


def live(driver, profile, release=None):
    if profile is None:
        driver.blocked("live-profile", "Select an explicit live profile with model/host commands, budgets and expected artifacts")
        return
    profile = Path(profile)
    if not profile.is_file() or profile.is_symlink() or profile.stat().st_size > 64 << 10:
        raise ValueError("Live profile must be a regular JSON file of at most 64 KiB")
    config = json.loads(profile.read_text(encoding="utf-8"))
    if config.get("schema") != "midden.live-profile/v1" or not isinstance(config.get("cases"), list) or not 1 <= len(config["cases"]) <= 80:
        raise ValueError("Live profile needs schema midden.live-profile/v1 and 1..80 explicit cases")
    budget = config.get("max_wall_seconds", 600)
    if not isinstance(budget, int) or not 1 <= budget <= 3600:
        raise ValueError("Live wall-time budget must be 1..3600 seconds")
    for case in config["cases"]:
        if not isinstance(case, dict):
            raise ValueError("Live cases must be objects")
        argv=case.get("argv");timeout=case.get("timeout_seconds",120)
        if (not isinstance(argv,list) or not argv or len(argv)>100 or any(not isinstance(arg,str) or len(arg)>8192 or "\0" in arg for arg in argv) or
                not isinstance(timeout,int) or not 1<=timeout<=300 or case.get("mode") not in ("bundle","app")):
            raise ValueError("Each live case needs bounded argv/timeout and mode bundle or app")
        names = case.get("expected_artifacts", [])
        delivery = case.get("delivery", "files")
        if delivery == "answer":
            if case.get("outcome") != "investigation" or names != []:
                raise ValueError("Answer-only cases require an investigation without expected artifacts")
        elif delivery == "interaction":
            if case["mode"] != "app" or case.get("outcome") not in APP_INTERACTIONS or names != []:
                raise ValueError("Interaction cases require an App question, stop or late reply without artifacts")
        elif delivery != "files" or not isinstance(names, list) or not names or len(names)>100:
            raise ValueError("Each live case must declare 1..100 delivered artifact paths")
        for name in names:
            if not isinstance(name,str) or not name or Path(name).is_absolute() or ".." in Path(name).parts:
                raise ValueError("Expected live artifacts must be local relative paths")
        references=case.get("environment_files",{})
        if not isinstance(references,dict) or len(references)>20:
            raise ValueError("Live credential references must be a bounded object")
        for key,path in references.items():
            if not isinstance(key,str) or not key.replace("_","").isalnum() or not isinstance(path,str):
                raise ValueError("Invalid credential environment reference")
            file=Path(path)
            if not file.is_file() or file.stat().st_size>16<<10:
                raise ValueError("Credential reference is unavailable or oversized")
    manifest = None
    if release:
        raw = (Path(release) / "manifest.tsv").read_bytes()
        manifest = parse_release_tsv(raw.decode("utf-8"))
        source = source_state(ROOT)
        if source["dirty"] or manifest["commit"] != source["revision"]:
            driver.blocked("live-product-identity", "The selected products must match a clean source commit")
            return
        driver.product_manifest_sha256 = hashlib.sha256(raw).hexdigest()
    else:
        driver.blocked("live-product-identity", "Diagnostic runs without --release cannot qualify installed products")
    start = time.monotonic()
    covered = set()
    for index, case in enumerate(config["cases"]):
        id = f"live-{index+1}"
        timeout = case.get("timeout_seconds", 120)
        argv = case.get("argv")
        if (not isinstance(argv, list) or not argv or len(argv) > 100 or
                any(not isinstance(arg, str) or len(arg) > 8192 or "\0" in arg for arg in argv) or
                not isinstance(timeout, int) or not 1 <= timeout <= 300 or case.get("mode") not in ("bundle", "app")):
            raise ValueError("Each live case needs bounded argv/timeout and mode bundle or app")
        remaining = budget - (time.monotonic() - start)
        if remaining <= 0:
            driver.blocked(id, "Explicit live wall-time budget exhausted"); continue
        work = driver.output / id; work.mkdir()
        allowed = {"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "TMP", "TEMP", "COMSPEC", "LANG"}
        env = {key: value for key, value in os.environ.items() if key.upper() in allowed}
        home = Path(case.get("credential_home", work / "home"))
        env.update(HOME=str(home), USERPROFILE=str(home), NO_COLOR="1")
        for key, path in case.get("environment_files", {}).items():
            file = Path(path)
            if not file.is_file() or file.stat().st_size > 16 << 10:
                raise ValueError("Credential reference is unavailable or oversized")
            env[key] = file.read_text(encoding="utf-8").strip()
        args = [arg.replace("{work}", str(work)) for arg in argv]
        if not driver.run(id, args, cwd=work, env=env, timeout=min(timeout, remaining)):
            continue
        outputs = []
        for name in case.get("expected_artifacts", []):
            relative = Path(name)
            if relative.is_absolute() or ".." in relative.parts:
                raise ValueError("Expected live artifacts must be relative to their case workspace")
            file = work / relative
            if file.is_symlink() or not file.is_file() or file.stat().st_size == 0 or file.stat().st_size > 256 << 20:
                driver.steps.append(dict(id=id + "-artifact", status="fail", reason="Expected nonempty regular artifact is missing/oversized")); break
            outputs.append(dict(path=str(file.relative_to(driver.output)), sha256=hashlib.sha256(file.read_bytes()).hexdigest()))
        else:
            answer_only = case.get("delivery") == "answer"
            interaction = case.get("delivery") == "interaction"
            if not outputs and not (answer_only or interaction):
                driver.blocked(id + "-artifacts", "No delivered artifacts were specified; exit status alone does not prove creation")
                continue
            trace_file=work / "run-result.json"
            if trace_file.is_symlink() or not trace_file.is_file() or trace_file.stat().st_size>1<<20:
                driver.blocked(id+"-execution-trace","Host driver must retain bounded run-result.json proving model, skill read, tool calls and outcome")
                continue
            trace=json.loads(trace_file.read_text(encoding="utf-8"))
            if (not isinstance(trace, dict) or trace.get("schema")!="midden.host-run/v1" or trace.get("generation_kind")!="real" or trace.get("status")!="completed" or
                    not trace.get("host") or trace.get("host") != case.get("host") or trace.get("model") != case.get("model") or
                    not trace.get("model") or not trace.get("skill_read") or not isinstance(trace.get("tool_calls"),list) or not trace["tool_calls"]):
                driver.blocked(id+"-execution-trace","Host trace does not establish successful real-model skill/tool execution")
                continue
            if manifest is not None and not matches_live_products(manifest, case["mode"], trace):
                driver.blocked(id+"-products", "Measured Core, skill bundle or App files do not match the selected product manifest")
                continue
            checks=trace.get("checks",{})
            if not isinstance(checks,dict) or checks.get("citations")!="pass" or checks.get("share_safe")!="pass":
                driver.blocked(id+"-output-checks","The host must check source references and sharing independently")
                continue
            if interaction:
                if checks.get(case["outcome"]) != "pass" or checks.get("no_unrequested_files") != "pass":
                    driver.blocked(id+"-interaction", "Check the observed turn and confirm no unrequested deliverable")
                    continue
            elif answer_only:
                records = trace.get("record_ids")
                if (not isinstance(trace.get("answer"), str) or not trace["answer"].strip() or
                        not isinstance(records, list) or not records or
                        not all(isinstance(r, str) and r.strip() for r in records) or
                        checks.get("no_unrequested_files") != "pass"):
                    driver.blocked(id+"-answer", "Retain a grounded answer, exact record IDs and proof no deliverable was created")
                    continue
            elif checks.get("file_validity")!="pass" or checks.get("render") not in ("pass","not_applicable"):
                driver.blocked(id+"-output-checks","Host report must retain passing citation/sharing/file checks and actual render or an explicit inapplicable format")
                continue
            journey = live_journey(case, trace)
            if journey:
                covered.add(journey)
            suffix = "-interaction" if interaction else "-answer" if answer_only else "-artifacts"
            driver.steps.append(dict(id=id + suffix, status="pass", journey=journey,
                                     artifacts=outputs, model=trace["model"], host=trace["host"], mode=case["mode"],
                                     scope="Conversation evidence; not human acceptance" if not outputs else
                                     "File existence/hashes; citation/render/content quality requires the separate checks/review"))
    if LIVE_JOURNEYS - covered:
        driver.blocked("live-outcome-coverage", "Missing successful journeys: " + ", ".join(sorted(LIVE_JOURNEYS - covered)))
    else:
        driver.steps.append(dict(id="live-outcome-coverage", status="pass", journeys=sorted(covered)))
    review_path = config.get("human_review")
    if review_path:
        review_file = Path(review_path)
        if not review_file.is_file() or review_file.stat().st_size > 64 << 10:
            raise ValueError("Human review reference is unavailable or oversized")
        review = json.loads(review_file.read_text(encoding="utf-8"))
        expected = source_state(ROOT)
        required_review = {"faithfulness", "usefulness", "voice", "teaching", "media", "skill_generalisation"}
        checks = review.get("checks", {})
        if (review.get("schema") == "midden.human-review/v1" and review.get("reviewer") and
                review.get("source_fingerprint") == expected["fingerprint"] and
                all(checks.get(key) == "accepted" for key in required_review)):
            driver.steps.append(dict(id="human-quality-and-media-review", status="pass", evidence=str(review_file), scope="Operator-supplied human judgement, bound to the source fingerprint"))
        else:
            driver.blocked("human-quality-and-media-review", "Human review does not accept every required criterion for this source fingerprint")
    else:
        driver.blocked("human-quality-and-media-review", "Retain independent citation/share-safe/render checks and a person's recorded judgement; file/hash checks alone do not establish content quality")
    if manifest is not None and source != source_state(ROOT):
        driver.blocked("live-source-changed", "Source changed during live execution")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=("linux", "cross", "products", "e2e", "live","browser-firefox","browser-webkit","diagram"))
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--release", type=Path)
    parser.add_argument("--profile", type=Path)
    parser.add_argument("--live-evidence",type=Path)
    parser.add_argument("--mermaid-cli",type=Path)
    parser.add_argument("--test-filter",action="append",default=[],help="exact browser test method for a focused container check")
    args = parser.parse_args()
    output = prepare_output(args.out); driver = Driver(output)
    try:
        if args.test_filter and not args.stage.startswith("browser-"):
            raise ValueError("--test-filter belongs to a browser stage")
        if args.stage == "linux": linux(driver)
        elif args.stage=="diagram":browser_suite(driver,"diagram",args.mermaid_cli)
        elif args.stage.startswith("browser-"):browser_suite(driver,args.stage.split("-",1)[1],filters=args.test_filter)
        elif args.stage == "cross": cross_builds(driver)
        elif args.stage == "products": products(driver, args.release)
        elif args.stage == "e2e": e2e(driver, args.release,args.live_evidence)
        else: live(driver, args.profile, args.release)
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        driver.steps.append(dict(id="driver", status="fail", reason=str(error)))
    statuses = {step["status"] for step in driver.steps}
    status = "fail" if "fail" in statuses else "blocked" if statuses - {"pass"} or not statuses else "pass"
    report = dict(schema="midden.driver/v1", stage=args.stage, status=status, source=source_state(ROOT), steps=driver.steps)
    if driver.product_manifest_sha256:
        report["product_manifest_sha256"] = driver.product_manifest_sha256
    if driver.products:
        report["products_directory"] = driver.products
    if driver.cross_binaries:
        report["cross_binaries"] = driver.cross_binaries
    (output / "result.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(status.upper() + ": " + str(output / "result.json"))
    return 0 if status == "pass" else 2 if status == "blocked" else 1


if __name__ == "__main__":
    sys.exit(main())
