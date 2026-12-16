"""Run local checks with bounded process trees, file logs and honest results."""
import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime, timezone
import hashlib
from functools import lru_cache
import json
import os
import platform
import sys
from pathlib import Path
import re
import shutil
import signal
import subprocess
import threading
import time

from check_registry import Check, FEATURES, selection

ROOT = Path(__file__).resolve().parents[1]


def process_options():
    # The child must not execute/spawn before its Windows job is assigned.
    return {"creationflags":subprocess.CREATE_NEW_PROCESS_GROUP|0x4} if os.name=="nt" else {"start_new_session":True}


class ProcessLease:
    """Own descendants even if the command exits before one of its helpers.

    Windows children start suspended, enter the job, then resume; this closes
    the spawn-before-assignment race as well as PID-based cleanup. On Unix
    every command has its own process group, which is cleaned up on exit.
    """
    def __init__(self, process):
        self.process, self.handle = process, None
        if os.name != "nt":
            return
        import ctypes
        from ctypes import wintypes

        class BasicLimits(ctypes.Structure):
            _fields_ = [("process_time", ctypes.c_int64), ("job_time", ctypes.c_int64),
                        ("flags", wintypes.DWORD), ("minimum", ctypes.c_size_t),
                        ("maximum", ctypes.c_size_t), ("active", wintypes.DWORD),
                        ("affinity", ctypes.c_size_t), ("priority", wintypes.DWORD),
                        ("scheduling", wintypes.DWORD)]

        class IOCounts(ctypes.Structure):
            _fields_ = [(name, ctypes.c_uint64) for name in ("reads", "writes", "other", "read_bytes", "write_bytes", "other_bytes")]

        class Limits(ctypes.Structure):
            _fields_ = [("basic", BasicLimits), ("io", IOCounts),
                        ("process_memory", ctypes.c_size_t), ("job_memory", ctypes.c_size_t),
                        ("peak_process_memory", ctypes.c_size_t), ("peak_job_memory", ctypes.c_size_t)]

        self.api = ctypes.WinDLL("kernel32", use_last_error=True)
        self.api.CreateJobObjectW.argtypes = [ctypes.c_void_p, wintypes.LPCWSTR]
        self.api.CreateJobObjectW.restype = wintypes.HANDLE
        self.api.SetInformationJobObject.argtypes = [wintypes.HANDLE, ctypes.c_int, ctypes.c_void_p, wintypes.DWORD]
        self.api.AssignProcessToJobObject.argtypes = [wintypes.HANDLE, wintypes.HANDLE]
        self.api.TerminateJobObject.argtypes=[wintypes.HANDLE,wintypes.UINT]
        self.api.QueryInformationJobObject.argtypes=[wintypes.HANDLE,ctypes.c_int,ctypes.c_void_p,wintypes.DWORD,ctypes.c_void_p]
        self.api.CloseHandle.argtypes = [wintypes.HANDLE]
        handle = self.api.CreateJobObjectW(None, None)
        if not handle:
            process.kill();process.wait(timeout=5)
            raise ctypes.WinError(ctypes.get_last_error())
        limits = Limits()
        limits.basic.flags = 0x2000  # JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
        if (not self.api.SetInformationJobObject(handle, 9, ctypes.byref(limits), ctypes.sizeof(limits)) or
                not self.api.AssignProcessToJobObject(handle, int(process._handle))):
            error = ctypes.get_last_error()
            self.api.CloseHandle(handle)
            process.kill();process.wait(timeout=5)
            raise ctypes.WinError(error)
        self.handle = handle
        try:
            self._resume_windows_child(ctypes,wintypes)
        except BaseException:
            self.close()
            process.wait(timeout=5)
            raise

    def _resume_windows_child(self,ctypes,wintypes):
        class ThreadEntry(ctypes.Structure):
            _fields_=[("size",wintypes.DWORD),("usage",wintypes.DWORD),("id",wintypes.DWORD),("owner",wintypes.DWORD),
                      ("priority",ctypes.c_long),("delta",ctypes.c_long),("flags",wintypes.DWORD)]
        self.api.CreateToolhelp32Snapshot.argtypes=[wintypes.DWORD,wintypes.DWORD]
        self.api.CreateToolhelp32Snapshot.restype=wintypes.HANDLE
        self.api.Thread32First.argtypes=[wintypes.HANDLE,ctypes.POINTER(ThreadEntry)]
        self.api.Thread32Next.argtypes=[wintypes.HANDLE,ctypes.POINTER(ThreadEntry)]
        self.api.OpenThread.argtypes=[wintypes.DWORD,wintypes.BOOL,wintypes.DWORD]
        self.api.OpenThread.restype=wintypes.HANDLE
        self.api.ResumeThread.argtypes=[wintypes.HANDLE]
        self.api.ResumeThread.restype=wintypes.DWORD
        snapshot=self.api.CreateToolhelp32Snapshot(0x4,0)
        if snapshot==ctypes.c_void_p(-1).value:
            raise ctypes.WinError(ctypes.get_last_error())
        resumed=False
        try:
            entry=ThreadEntry();entry.size=ctypes.sizeof(entry)
            found=self.api.Thread32First(snapshot,ctypes.byref(entry))
            while found:
                if entry.owner==self.process.pid:
                    thread=self.api.OpenThread(0x2,False,entry.id)
                    if thread:
                        try:
                            previous=self.api.ResumeThread(thread)
                            resumed=resumed or previous not in (0,0xffffffff)
                        finally:self.api.CloseHandle(thread)
                found=self.api.Thread32Next(snapshot,ctypes.byref(entry))
        finally:self.api.CloseHandle(snapshot)
        if not resumed:
            raise RuntimeError("Owned Windows command was not created suspended")

    def close(self):
        if self.handle is not None:
            import ctypes
            from ctypes import wintypes
            class Accounting(ctypes.Structure):
                _fields_=[("user",ctypes.c_int64),("kernel",ctypes.c_int64),("period_user",ctypes.c_int64),("period_kernel",ctypes.c_int64),
                          ("faults",wintypes.DWORD),("total",wintypes.DWORD),("active",wintypes.DWORD),("terminated",wintypes.DWORD)]
            self.api.TerminateJobObject(self.handle,0)
            deadline=time.monotonic()+3
            while time.monotonic()<deadline:
                info=Accounting()
                if not self.api.QueryInformationJobObject(self.handle,1,ctypes.byref(info),ctypes.sizeof(info),None) or not info.active:
                    break
                time.sleep(0.01)
            self.api.CloseHandle(self.handle)
            self.handle = None
        elif os.name != "nt":
            try:
                os.killpg(self.process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass


def source_state(root):
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=root, timeout=30)
    revision = git("rev-parse", "HEAD").decode().strip()
    status = git("status", "--porcelain").decode("utf-8", "replace")
    # Human verdicts reference this value alone. A clean diff is identical
    # for every clean commit, so include the revision before any local edits.
    fingerprint = hashlib.sha256(revision.encode("ascii") + b"\0")
    fingerprint.update(git("diff", "HEAD", "--binary"))
    # A focused run may exercise uncommitted new code. Include its bytes in
    # the fingerprint so HEAD alone never misrepresents the tested source.
    names = git("ls-files", "--others", "--exclude-standard", "-z").split(b"\0")
    for raw in sorted(name for name in names if name):
        path = root / raw.decode("utf-8")
        fingerprint.update(raw + b"\0")
        if path.is_file() and not path.is_symlink():
            fingerprint.update(hashlib.sha256(path.read_bytes()).digest())
    return {"revision": revision, "dirty": bool(status), "fingerprint": fingerprint.hexdigest()}


def toolchain_snapshot():
    tools={"python":sys.version.split()[0],"python_executable":sys.executable,"platform":platform.system(),"architecture":platform.machine()}
    for name,argv in (("go",["go","version"]),("docker",["docker","version","--format","{{.Server.Version}}"]),
                      ("pandoc",["pandoc","--version"]),("ffmpeg",["ffmpeg","-version"])):
        if not shutil.which(argv[0]):
            tools[name]="unavailable";continue
        try:
            result=subprocess.run(argv,capture_output=True,text=True,timeout=15)
            lines=result.stdout.splitlines()
            tools[name]=lines[0][:240] if result.returncode==0 and lines else "unavailable"
        except (OSError,subprocess.SubprocessError):
            tools[name]="unavailable"
    try:
        from importlib.metadata import version
        tools["playwright"]=version("playwright")
    except Exception:
        tools["playwright"]="unavailable"
    try:
        result=subprocess.run(["go","env","GOVERSION"],cwd=ROOT/"apps/midden-ui",env=dict(os.environ,GOWORK="off"),capture_output=True,text=True,timeout=20)
        tools["app_go"]=result.stdout.strip() if result.returncode==0 else "unavailable"
    except (OSError,subprocess.SubprocessError):
        tools["app_go"]="unavailable"
    return tools


def capability_bindings(kernel,video_toolkit,mermaid_cli):
    result={}
    for name,value in (("kernel",kernel),("video_toolkit",video_toolkit),("mermaid_cli",mermaid_cli)):
        if value and value.is_file():
            result[name]={"path":str(value.resolve()),"sha256":hashlib.sha256(value.read_bytes()).hexdigest()}
    return result


def reusable_checks(paths,source,tools,bindings):
    reusable={}
    for path in paths:
        if not path.is_file() or path.is_symlink() or path.stat().st_size>4<<20:
            raise ValueError("Reuse needs an existing bounded local report")
        prior=json.loads(path.read_text(encoding="utf-8"))
        if prior.get("schema")!="midden-local-check-v1" or prior.get("source")!=source or prior.get("toolchain")!=tools or prior.get("capability_bindings")!=bindings:
            raise ValueError("Reuse report must match the exact source fingerprint, toolchain and dependency bindings")
        for item in prior.get("checks",[]):
            if item.get("status")=="pass" and item.get("id") not in ("release-products","product-e2e","live-content","test-core-build"):
                original=dict(item)
                if original.get("log"):
                    log=(path.parent/original["log"]).resolve()
                    if not log.is_file():raise ValueError("Reuse evidence log is missing")
                    original["log"]=str(log)
                if original.get("evidence"):
                    evidence=(path.parent/original["evidence"]).resolve()
                    if not evidence.is_file():raise ValueError("Reuse driver evidence is missing")
                    original["evidence"]=str(evidence)
                if original.get("timing_evidence"):
                    timings=(path.parent/original["timing_evidence"]).resolve()
                    if not timings.is_file():raise ValueError("Reuse timing evidence is missing")
                    original["timing_evidence"]=str(timings)
                original.update(reused_from=str(path.resolve()),original_seconds=original.get("original_seconds",original.get("seconds",0)),seconds=0)
                reusable[item["id"]]=original
    return reusable


def prepare_output(path, root=ROOT):
    if not path.is_absolute():
        raise ValueError("--out must be absolute and outside the checkout")
    target, root = path.resolve(), root.resolve()
    if target == root or root in target.parents:
        raise ValueError("--out must be outside the checkout")
    if target.exists():
        if not target.is_dir():
            raise ValueError("--out must be a directory")
        if any(target.iterdir()):
            raise ValueError("--out must be empty; previous evidence is never overwritten")
    target.mkdir(parents=True, exist_ok=True)
    return target


def stop_tree(process):
    if os.name == "nt":
        subprocess.run(["taskkill", "/PID", str(process.pid), "/T", "/F"],
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=20)
    else:
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    try:
        process.wait(timeout=10)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait(timeout=10)


def cleanup_driver_resources(work):
    path=work/"docker-resources.json"
    if not path.is_file() or path.is_symlink() or path.stat().st_size>4096 or not shutil.which("docker"):
        return
    try:
        value=json.loads(path.read_text(encoding="utf-8"))
        name=value.get("container","");image=value.get("image","")
        if not re.fullmatch(r"midden-check-[0-9a-f]{12}",name) or image!="midden-local-check:"+name:
            return
        for command in (["docker","rm","-f",name],["docker","image","rm",image]):
            subprocess.run(command,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=30)
    except (OSError,ValueError,subprocess.SubprocessError):
        return


def result_evidence(check, log):
    """A successful command with zero selected tests is not verification."""
    count, completed, skipped = 0, set(), set()
    if check.engine == "go":
        with log.open(encoding="utf-8", errors="replace") as stream:
            for line in stream:
                try:
                    event = json.loads(line)
                except ValueError:
                    continue
                test = event.get("Test")
                if test and event.get("Action") == "run":
                    count += 1
                if test and event.get("Action") == "pass":
                    completed.add(test)
                if test and event.get("Action") == "skip":
                    skipped.add(test)
        missing = set(check.required_tests) - completed
        if missing:
            return count, "Required tests did not pass: " + ", ".join(sorted(missing))
        if count and not completed:
            return count, "No selected tests passed; selected tests were skipped"
    elif check.engine == "unittest":
        text = log.read_text(encoding="utf-8", errors="replace")
        runs = re.findall(r"Ran (\d+) tests? in", text)
        count = sum(int(n) for n in runs)
        skipped_count = sum(int(n) for n in re.findall(r"OK \(skipped=(\d+)\)", text))
        if count and skipped_count >= count:
            return count, "No selected tests passed; selected tests were skipped"
        passed = set(re.findall(r"^(test_[A-Za-z0-9_]+) \(.+\) \.\.\. ok$", text, re.M))
        missing = set(check.required_tests) - passed
        if missing:
            return count, "Required tests did not pass: " + ", ".join(sorted(missing))
    if check.engine in ("go", "unittest") and count == 0:
        return count, "The selection ran no tests"
    return count, ""


def check_env(work, kernel=None, video_toolkit=None, mermaid_cli=None, browser=None, browser_engine=None, core_artifact=None):
    # An ordinary local test must never accidentally activate a live test
    # because the parent terminal has a live profile selected.
    env = {key: value for key, value in os.environ.items()
           if not key.upper().startswith(("MIDDEN_", "COMPA_"))}
    env.update(PYTHONDONTWRITEBYTECODE="1", GOWORK="off", NO_COLOR="1",
                MIDDEN_CHECK_ARTIFACTS=str(work / "artifacts"),
                MIDDEN_CHECK_TIMINGS=str(work / "timings.json"),
               MIDDEN_HOME=str(work / "state"),
               MIDDEN_CLAUDE_ROOT=str(work / "sources" / "claude"),
               MIDDEN_COPILOT_ROOT=str(work / "sources" / "copilot"),
               MIDDEN_OPENCODE_DB=str(work / "sources" / "opencode.db"),
               MIDDEN_CODEX_ROOT=str(work / "sources" / "codex"))
    if kernel:
        env["MIDDEN_TEST_KERNEL"] = str(kernel)
    if video_toolkit:
        env["MIDDEN_TEST_VIDEO_TOOLKIT"] = str(video_toolkit)
    if mermaid_cli:
        env["MIDDEN_TEST_MERMAID_CLI"] = str(mermaid_cli)
    if browser:
        env["MIDDEN_TEST_BROWSER"] = str(browser)
    if browser_engine:
        env["MIDDEN_TEST_BROWSER_ENGINE"] = browser_engine
    if core_artifact:
        env.update(MIDDEN_TEST_CORE=core_artifact["path"], MIDDEN_TEST_CORE_SHA256=core_artifact["sha256"])
    return env


@lru_cache(maxsize=12)
def browser_prerequisite(python, engine, browser_path):
    script = ("import json; from pathlib import Path; from importlib.metadata import version; "
              "from playwright.sync_api import sync_playwright; p=sync_playwright().start(); "
              f"path=getattr(p,{engine!r}).executable_path; "
              "print(json.dumps(dict(version=version('playwright'),path=path,exists=Path(path).is_file()))); p.stop()")
    try:
        result = subprocess.run([python, "-c", script], capture_output=True, text=True, timeout=20)
        info = json.loads(result.stdout) if result.returncode == 0 else {}
    except (OSError, ValueError, subprocess.SubprocessError):
        info = {}
    if info.get("version") != "1.63.0":
        return "Web checks require the documented Playwright 1.63.0 interpreter; use an isolated pinned environment"
    if not info.get("exists"):
        return "Required matching browser engine is not installed: " + engine
    return ""


def attach_timings(check, work, log, output, result):
    path = work / "timings.json"
    if check.engine == "go" and log.stat().st_size <= 16 << 20:
        tests, packages, stamps = [], [], []
        with log.open(encoding="utf-8", errors="replace") as stream:
            for line in stream:
                try:
                    event = json.loads(line)
                    if event.get("Time"):
                        stamps.append(datetime.fromisoformat(event["Time"]))
                except (ValueError, TypeError):
                    continue
                if event.get("Action") not in ("pass", "fail", "skip"):
                    continue
                item = dict(test=event.get("Test", event.get("Package", "")),
                            status=event["Action"], seconds=event.get("Elapsed", 0))
                if "Test" not in event:
                    packages.append(item)
                elif "/" not in event["Test"]:
                    tests.append(item)
        timings = dict(schema="midden.test-timings/v1", tests=tests, packages=packages,
                       event_window_seconds=round((max(stamps) - min(stamps)).total_seconds(), 6) if stamps else 0)
        path.write_text(json.dumps(timings, indent=2) + "\n", encoding="utf-8")
    if path.is_file() and not path.is_symlink() and path.stat().st_size <= 4 << 20:
        try:
            timings = json.loads(path.read_text(encoding="utf-8"))
            if timings.get("schema") != "midden.test-timings/v1":
                raise ValueError("unknown timings schema")
            result["timing_evidence"] = str(path.relative_to(output))
            result["slowest_tests"] = sorted(timings["tests"], key=lambda row: -row["seconds"])[:5]
            for key in ("outside_test_seconds", "event_window_seconds"):
                if key in timings:
                    result[key] = timings[key]
        except (OSError, ValueError, KeyError, TypeError):
            result["timing_warning"] = "Timing detail is unreadable; command/test verdict is retained"


def build_test_core(output, root=ROOT, cancelled=None):
    binary = output / "test-core-build-work" / ("midden.exe" if os.name == "nt" else "midden")
    check = Check("test-core-build", ("go", "build", "-mod=readonly", "-trimpath", "-o", str(binary), "./cmd/midden"), timeout=180)
    print("START: test-core-build", flush=True)
    result = run_check(check, output, root=root, cancelled=cancelled)
    result["fixture"] = True
    artifact = None
    if result["status"] == "pass":
        if binary.is_symlink() or not binary.is_file() or binary.stat().st_size > 256 << 20:
            result.update(status="fail", reason="Test build returned no bounded regular Core executable")
        else:
            artifact = dict(path=str(binary), sha256=hashlib.sha256(binary.read_bytes()).hexdigest())
            result["artifact"] = artifact
    return result, artifact


def run_parallel(checks, run, completed, jobs, cancelled):
    """Each worker owns its process tree. Interrupts stop running workers too."""
    executor = ThreadPoolExecutor(max_workers=jobs)
    locks = {check.resource: threading.Lock() for check in checks if check.resource}
    futures = {}
    def invoke(check):
        lock = locks.get(check.resource)
        if lock is not None:
            while not lock.acquire(timeout=0.1):
                if cancelled.is_set():
                    return dict(id=check.id, status="blocked", tests=0, seconds=0,
                                reason="Interrupted while waiting for a shared test resource")
        try:
            return run(check)
        finally:
            if lock is not None:
                lock.release()
    try:
        futures = {executor.submit(invoke, check): check for check in checks}
        for future in as_completed(futures):
            completed(futures[future], future.result())
    except BaseException:
        cancelled.set()
        for future in futures:
            future.cancel()
        raise
    finally:
        executor.shutdown(wait=True, cancel_futures=True)


def run_check(check, output, root=ROOT, kernel=None, video_toolkit=None, mermaid_cli=None, browser=None, release=None, live_profile=None, live_evidence=None, core_artifact=None, cancelled=None):
    result = {"id": check.id, "status": "blocked", "seconds": 0.0, "tests": 0}
    if cancelled is not None and cancelled.is_set():
        return dict(result, reason="Interrupted before this check started")
    if check.blocked:
        return dict(result, reason=check.blocked)
    if check.kernel and (kernel is None or not kernel.is_file()):
        return dict(result, reason="This group requires --kernel pointing to the pinned compa-kernel")
    if check.video_toolkit and (video_toolkit is None or not video_toolkit.is_file()):
        return dict(result, reason="This group requires --video-toolkit pointing to a local toolkit implementing the media contract")
    if check.mermaid and (mermaid_cli is None or not mermaid_cli.is_file() or browser is None or not browser.is_file()):
        return dict(result, reason="This group requires --mermaid-cli SCRIPT.js and --browser EXECUTABLE for a real local render")
    if check.browser:
        problem = browser_prerequisite(check.command[0], check.browser, os.environ.get("PLAYWRIGHT_BROWSERS_PATH", ""))
        if problem:
            return dict(result, reason=problem)
    if not check.command or shutil.which(check.command[0]) is None:
        return dict(result, reason="Required executable is unavailable: " + (check.command[0] if check.command else "unspecified"))
    log = output / (check.id + ".log")
    work = output / (check.id + "-work")
    work.mkdir()
    command = [arg.replace("{work}", str(work)) for arg in check.command]
    if check.engine == "unittest" and command[1:4] == ["-B", "-m", "unittest"]:
        command = [command[0], "-B", str(root / "scripts/test_runner.py"), *command[4:]]
    if check.engine == "driver":
        if check.id=="diagram-render" and mermaid_cli:
            command += ["--mermaid-cli",str(mermaid_cli)]
        if release and check.id in ("release-products", "live-content", "product-e2e"):
            command += ["--release", str(release)]
        if live_profile and check.id == "live-content":
            command += ["--profile", str(live_profile)]
        if live_evidence and check.id=="product-e2e":
            command += ["--live-evidence",str(live_evidence)]
    result.update(command=command, cwd=check.cwd, log=log.name)
    if core_artifact and check.core:
        result["core_artifact"] = core_artifact
    start = time.monotonic()
    with log.open("wb") as stream:
        options = process_options()
        process = subprocess.Popen(command, cwd=root / check.cwd, env=check_env(work, kernel, video_toolkit if check.video_toolkit else None, mermaid_cli if check.mermaid else None, browser if check.mermaid else None, check.browser, core_artifact if check.core else None),
                                   stdin=subprocess.DEVNULL, stdout=stream, stderr=stream, **options)
        try:
            lease = ProcessLease(process)
        except BaseException:
            stop_tree(process)
            raise
        try:
            deadline = start + check.timeout
            while True:
                if cancelled is not None and cancelled.is_set():
                    stop_tree(process)
                    result.update(status="fail", reason="Interrupted; process tree stopped")
                    break
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise subprocess.TimeoutExpired(command, check.timeout)
                try:
                    code = process.wait(timeout=min(remaining, 0.1))
                    break
                except subprocess.TimeoutExpired:
                    continue
            if "reason" not in result:
                result.update(status="pass" if code == 0 else "blocked" if check.engine=="driver" and code==2 else "fail", exit_code=code)
        except subprocess.TimeoutExpired:
            stop_tree(process)
            result.update(status="fail", reason=f"Timed out after {check.timeout:g} seconds; process tree stopped")
        except BaseException:
            stop_tree(process)
            raise
        finally:
            lease.close()
            if check.engine=="driver":
                cleanup_driver_resources(work)
    result["seconds"] = round(time.monotonic() - start, 3)
    if check.engine == "driver" and "exit_code" in result:
        path = work / "result.json"
        try:
            nested = json.loads(path.read_text(encoding="utf-8"))
            if nested.get("status") not in ("pass", "fail", "blocked"):
                raise ValueError("invalid driver result")
            if {"pass": 0, "fail": 1, "blocked": 2}[nested["status"]] != result["exit_code"]:
                raise ValueError("driver exit code and evidence disagree")
            result.update(status=nested["status"], evidence=str(path.relative_to(output)))
            result["tests"] = sum(step.get("tests", 0) for step in nested.get("steps", []))
            reasons=[step.get("reason","") for step in nested.get("steps",[]) if step.get("status")!="pass" and step.get("reason")]
            if reasons:
                result["reason"]="; ".join(reasons)[:2000]
            if nested.get("products_directory"):
                result["products_directory"] = nested["products_directory"]
        except (OSError, ValueError):
            result.update(status="fail", reason="Final-stage driver returned no valid evidence report")
    if result["status"] == "pass":
        count, problem = result_evidence(check, log)
        if check.engine in ("go", "unittest"):
            result["tests"] = count
        if problem:
            result.update(status="blocked", reason=problem)
    attach_timings(check, work, log, output, result)
    return result


def write_report(output, report):
    (output / "report.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    lines = ["# Midden local check", "", f"Stage: **{report['stage']}**; result: **{report['status']}**.",
             f"Source: `{report['source']['revision']}`; dirty: `{report['source']['dirty']}`.",
             f"Input fingerprint: `{report['source']['fingerprint']}`.", "",
             f"Parallel check workers: {report.get('jobs', 1)}. Reused rows retain their original execution time.", "",
             "| Check | Result | Tests | Seconds | Evidence |", "|---|---|---:|---:|---|"]
    for item in report["checks"]:
        evidence = f"[{item['log']}]({item['log']})" if item.get("log") else ""
        if item.get("evidence"):
            evidence += f" [result]({item['evidence']})"
        if item.get("timing_evidence"):
            evidence += f" [timings]({item['timing_evidence']})"
        seconds = f"reused ({item.get('original_seconds', 0):g}s originally)" if item.get("reused_from") else f"{item['seconds']:g}"
        lines.append(f"| {item['id']} | {item['status']} | {item['tests']} | {seconds} | {evidence} |")
    for item in report["checks"]:
        if item.get("reason"):
            lines.append(f"\n{item['id']}: {item['reason']}\n")
        if item.get("slowest_tests") and not item.get("reused_from"):
            lines += [f"\n### {item['id']}: slowest individual tests\n"]
            lines += [f"- {row['seconds']:g}s — `{row['test']}` ({row['status']})" for row in item["slowest_tests"]]
            if "outside_test_seconds" in item:
                lines.append(f"\nShared class/module fixtures and runner: {item['outside_test_seconds']:g}s outside individual tests.")
            if "event_window_seconds" in item:
                lines.append(f"\nGo test-process event window: {item['event_window_seconds']:g}s. The outer check also includes build/startup work.")
    lines += ["", "## Scope", "", report["scope"], ""]
    (output / "report.md").write_text("\n".join(lines), encoding="utf-8")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=("list", "feature", "suites", "matrix", "e2e", "live", "full"))
    parser.add_argument("feature", nargs="?")
    parser.add_argument("--out", type=Path)
    parser.add_argument("--kernel", type=Path)
    parser.add_argument("--video-toolkit", type=Path, help="explicit local toolkit for real narrated-video integration")
    parser.add_argument("--mermaid-cli", type=Path, help="installed Mermaid CLI's JavaScript entry point")
    parser.add_argument("--browser", type=Path, help="installed browser for local diagram rendering")
    parser.add_argument("--release", type=Path, help="existing reviewed local product directory for live qualification or final E2E")
    parser.add_argument("--live-evidence",type=Path,help="passing source-bound live result for installed outcome E2E")
    parser.add_argument("--profile", type=Path)
    parser.add_argument("--live-profile", type=Path)
    parser.add_argument("--check", action="append", default=[], help="run a named subset of a feature's registered checks")
    parser.add_argument("--reuse-report",type=Path,action="append",default=[],help="reuse only passing checks with identical source/toolchain/dependency fingerprints")
    parser.add_argument("--jobs", type=int, choices=range(1, 5), default=1,
                        help="independent check processes (default 1; opt in to 2..4 on an idle machine)")
    args = parser.parse_args(argv)
    if args.stage == "list":
        for name, checks in FEATURES.items():
            print(name + ": " + (", ".join(checks) if checks else "not implemented"))
        return 0
    if (args.stage == "feature") != (args.feature is not None):
        parser.error("feature requires exactly one feature name; other stages take none")
    if args.out is None:
        parser.error("--out is required")
    if args.profile and args.stage != "live" or args.live_profile and args.stage != "full":
        parser.error("--profile belongs to live; --live-profile belongs to full")
    try:
        checks = selection(args.stage, args.feature, bool(args.live_profile))
        if args.check:
            if args.stage != "feature":
                raise ValueError("--check selects focused feature checks only")
            unknown = set(args.check) - {check.id for check in checks}
            if unknown:
                raise ValueError("Unknown check for this feature: " + ", ".join(sorted(unknown)))
            checks = [check for check in checks if check.id in args.check]
        output = prepare_output(args.out)
    except ValueError as error:
        parser.error(str(error))
    source = source_state(ROOT)
    report = {"schema": "midden-local-check-v1", "stage": args.stage, "feature": args.feature,
               "started_at": datetime.now(timezone.utc).isoformat(), "source": source, "checks": [],
               "status": "running", "jobs": args.jobs,
               "scope": "Focused verification only; whole-product acceptance is separate."}
    report["toolchain"]=toolchain_snapshot()
    report["capability_bindings"]=capability_bindings(args.kernel,args.video_toolkit,args.mermaid_cli)
    report["capability_inputs"]={"kernel":bool(args.kernel),"local_video_toolkit":bool(args.video_toolkit),"mermaid":bool(args.mermaid_cli),"reviewed_products":bool(args.release),"explicit_live_profile":bool(args.profile or args.live_profile)}
    if args.check:
        report["scope"] += " Selected feature subset: " + ", ".join(args.check) + "."
    if args.stage != "feature":
        report["scope"] = "Local validation stage only; required E2E, live and human-review evidence is recorded separately."
    if args.stage == "suites":
        report["scope"] += " Native suites and Chromium only; installer/host/platform/cross-build coverage belongs to matrix or full."
    cancelled = threading.Event()
    write_report(output, report)
    try:
        reusable=reusable_checks(args.reuse_report,source,report["toolchain"],report["capability_bindings"])
        release = args.release
        live_evidence=args.live_evidence
        results = {}
        fixtures = []
        core_artifact = None

        def completed(check, item):
            results[check.id] = item
            report["checks"] = fixtures + [results[entry.id] for entry in checks if entry.id in results]
            duration = f"reused; originally {item.get('original_seconds', 0):g}s" if item.get("reused_from") else f"{item['seconds']:g}s"
            print(f"{item['status'].upper()}: {item['id']} ({duration})", flush=True)
            write_report(output, report)

        needs_core = any(check.core and check.id not in reusable for check in checks)
        if needs_core:
            fixture, core_artifact = build_test_core(output, cancelled=cancelled)
            fixtures.append(fixture)
            report["checks"] = list(fixtures)
            print(f"{fixture['status'].upper()}: {fixture['id']} ({fixture['seconds']:g}s)", flush=True)
            write_report(output, report)

        def run(check):
            if check.core and core_artifact is None:
                return dict(id=check.id, status="blocked", tests=0, seconds=0,
                            reason="The shared Core test build did not complete")
            print("START: " + check.id, flush=True)
            return run_check(check, output, kernel=args.kernel, video_toolkit=args.video_toolkit,
                             mermaid_cli=args.mermaid_cli, browser=args.browser, release=release,
                             live_profile=args.profile if args.stage == "live" else args.live_profile,
                             live_evidence=live_evidence, core_artifact=core_artifact, cancelled=cancelled)

        dependent = {"release-products", "live-content", "product-e2e"}
        independent = []
        for check in checks:
            if check.id in reusable:
                completed(check, reusable[check.id])
            elif check.id not in dependent:
                independent.append(check)
        run_parallel(independent, run, completed, args.jobs, cancelled)
        for check in checks:
            if check.id not in dependent:
                continue
            item = run(check)
            if item.get("products_directory") and item["status"]=="pass":
                release = Path(item["products_directory"])
            if check.id=="live-content" and item["status"]=="pass" and item.get("evidence"):
                live_evidence=output/item["evidence"]
            completed(check, item)
        if core_artifact and hashlib.sha256(Path(core_artifact["path"]).read_bytes()).hexdigest() != core_artifact["sha256"]:
            report["checks"].append(dict(id="test-core-integrity", status="fail", tests=0, seconds=0,
                                         reason="A check changed the shared test Core executable"))
        if args.stage == "full" and not args.live_profile:
            report["checks"].append({"id": "live-acceptance", "status": "not run", "tests": 0,
                                       "seconds": 0, "reason": "No explicit --live-profile; readiness is incomplete"})
        if args.stage=="full":
            report["native_platform_scope"]="This machine and any reported Linux container only; cross-built macOS/Arm artifacts are not native execution evidence"
            report["checks"].append({"id":"additional-native-platforms","status":"not run","tests":0,"seconds":0,
                "reason":"macOS and non-native Arm execution require suitable hardware/emulation or separately authorised CI; no such execution was inferred"})
        after = source_state(ROOT)
        if after != source:
            report["checks"].append({"id": "source-integrity", "status": "fail", "tests": 0,
                                      "seconds": 0, "reason": "Source inputs changed while checks ran"})
        statuses = {item["status"] for item in report["checks"]}
        report["status"] = "fail" if "fail" in statuses else "blocked" if statuses - {"pass"} else "pass"
    except (OSError,ValueError, subprocess.SubprocessError) as error:
        report["status"] = "fail"
        report["checks"].append({"id": "runner", "status": "fail", "tests": 0, "seconds": 0,
                                  "reason": f"Runner failed: {type(error).__name__}: {error}"})
    except KeyboardInterrupt:
        report["status"] = "fail"
        report["scope"] += " Interrupted by the operator."
    finally:
        report["finished_at"] = datetime.now(timezone.utc).isoformat()
        write_report(output, report)
    print("Report: " + str(output / "report.md"))
    return 0 if report["status"] == "pass" else 1
