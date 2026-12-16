"""The local check inventory: explicit selections, never guessed test names."""
from dataclasses import dataclass
import os
import sys


@dataclass(frozen=True)
class Check:
    id: str
    command: tuple[str, ...] = ()
    cwd: str = "."
    timeout: float = 180
    engine: str = "process"
    kernel: bool = False
    required_tests: tuple[str, ...] = ()
    blocked: str = ""
    video_toolkit: bool = False
    mermaid: bool = False
    browser: str = ""
    core: bool = False
    resource: str = ""


def go(id, packages, pattern="", cwd=".", kernel=False, required_tests=(), core=False):
    command = ("go", "test", "-json", "-count=1", "-timeout=600s")
    if pattern:
        command += ("-run", pattern)
    return Check(id, command + tuple(packages), cwd, 660, "go", kernel, required_tests, core=core)


def python(id, directory, pattern="test_*.py", timeout=300, core=False):
    return Check(id, (sys.executable, "-B", "-m", "unittest", "discover", "-s", directory,
                      "-p", pattern, "-v"), timeout=timeout, engine="unittest",browser="chromium" if directory=="apps/midden-ui/webtest" else "",core=core)


CHECKS = {
    "runner": python("runner", "tests/check"),
    "core-repair": go("core-repair",("./cmd/midden",),"TestOrdinaryCLIReadsAndCollectsWithoutModuleEnvelope"),
    "release-cold": python("release-cold","tests/release","test_cold_start.py"),
    "browser-repair-firefox": Check("browser-repair-firefox",(sys.executable,"-B","scripts/final_drivers.py","browser-firefox","--out","{work}",
        "--test-filter","test_acceptance_does_not_clear_a_newer_matching_session_draft",
        "--test-filter","test_a_conversation_is_deleted_only_when_confirmed_and_takes_its_draft",
        "--test-filter","test_model_keys_are_write_only_kept_for_retry_and_never_echoed",
        "--test-filter","test_microphone_refusal_and_reviewed_transcription_preserve_the_existing_draft"),timeout=300,engine="driver",resource="docker"),
    "browser-repair-webkit": Check("browser-repair-webkit",(sys.executable,"-B","scripts/final_drivers.py","browser-webkit","--out","{work}",
        "--test-filter","test_model_keys_are_write_only_kept_for_retry_and_never_echoed",
        "--test-filter","test_microphone_refusal_and_reviewed_transcription_preserve_the_existing_draft"),timeout=300,engine="driver",resource="docker"),
    "codex": go("codex", ("./internal/adapter", "./cmd/midden"), "Codex|Disposable|AdaptersDeclare"),
    "versions": go("versions", ("./internal/core", "./internal/adapter", "./internal/index", "./internal/material", "./cmd/midden"),
                   "Version|PeekCache|Reconcile|JSON|ExplicitEnvironmentRoots|Codex"),
    "codex-installer": Check("codex-installer", (sys.executable, "-B", "-m", "unittest", "discover", "-s", "tests/bootstrap",
                            "-p", "test_powershell.py" if os.name == "nt" else "test_unix.py",
                            "-k", "test_codex_alias_normalizes_one_installation", "-v"), timeout=180, engine="unittest"),
    "compatibility-web": python("compatibility-web", "apps/midden-ui/webtest", "test_compatibility.py"),
    "search": go("search", ("./internal/find", "./internal/adapter", "./cmd/midden"), "Search|Find|Ranking|Excerpt|ResultEncodes|BoundedScan|UnreadableTranscript"),
    "search-app": go("search-app", (".",), "TestSearchForwards", "apps/midden-ui",core=True),
    "search-web": python("search-web", "apps/midden-ui/webtest", "test_search.py"),
    "usage": go("usage", ("./internal/cost", "./internal/adapter", "./cmd/midden"), "Usage|Summary|Activity"),
    "mcp": go("mcp", ("./internal/mcp", "./cmd/midden"), "MCP|Reorder"),
    "host-config": go("host-config", ("./internal/hostconfig", "./cmd/midden"), "HostConfiguration|MCPConfig"),
    "mcp-hosts": Check("mcp-hosts", (sys.executable,"-B","-m","unittest","discover","-s","tests/acceptance","-p","test_mcp_hosts.py","-v"),timeout=360,engine="unittest",required_tests=(
        "test_codex_accepts_the_generated_stdio_configuration","test_claude_accepts_and_connects_the_generated_stdio_configuration",
        "test_copilot_accepts_the_generated_local_configuration","test_opencode_accepts_and_connects_the_generated_local_configuration"),core=True),
    "mcp-product": python("mcp-product", "tests/acceptance", "test_mcp.py", timeout=240,core=True),
    "mcp-kernel": go("mcp-kernel", (".",), "CoreMCP|TheAppUsesCoreMCP", "apps/midden-ui",True,("TestTheAppUsesCoreMCPTools",),core=True),
    "style": go("style", ("./internal/style", "./cmd/midden"), "Style"),
    "share-safe": go("share-safe", ("./internal/sharesafe", "./internal/redact", "./cmd/midden"), "Sharing|ShareSafe|Redact|Credential|Scan"),
    "receipts": go("receipts", ("./internal/material", "./cmd/midden"), "Receipt|CollectionIsPortable"),
    "replay": go("replay", ("./internal/replay", "./internal/assay", "./internal/adapter", "./internal/material", "./cmd/midden", "./internal/mcp"), "TestReplay(Order|Cast|Bounds|Unavailable|CLI|Tool|Mixed)|MCP|Reorder|Claude|ToolResult|SearchExposes"),
    "replay-render": go("replay-render", ("./internal/replay",), "TestReplayFFmpegDecodesGIFAndMP4", required_tests=("TestReplayFFmpegDecodesGIFAndMP4",)),
    "media": go("media", ("./internal/media", "./cmd/midden", "./internal/mcp"), "TestMedia(Plan|Pipeline|Video)|MCP|Reorder", required_tests=("TestMediaPipelineContractWithEncodedAssetsAndIsolatedEnvironment","TestMediaPipelineFailureNeverBecomesAFalseVideo")),
    "media-pipeline": Check("media-pipeline", ("go","test","-json","-count=1","-timeout=180s","-run","TestMediaRealToolkitIntegration","./internal/media"), timeout=210, engine="go",required_tests=("TestMediaRealToolkitIntegration",),video_toolkit=True),
    "diagram-render": Check("diagram-render",(sys.executable,"-B","scripts/final_drivers.py","diagram","--out","{work}"),timeout=1200,engine="driver",resource="docker"),
    "studio-core": go("studio-core", (".",), "TestStudio(Core|Media|Project)|CoreArgs|CoreEffect|PersonDoor|SearchForwards", "apps/midden-ui",required_tests=("TestStudioCoreContentJourneyUsesRealCoreAndPreservesVerdicts","TestStudioMediaUsesDeclaredSurfacesAndExistingCredentialTransport","TestStudioProjectAssociatesExplicitSourcesAndSnapshotKeepsIndependentBytes"),core=True),
    "studio-web": python("studio-web", "apps/midden-ui/webtest", "test_studio.py", timeout=300),
    "studio-review": python("studio-review", "apps/midden-ui/webtest", "test_studio_review.py", timeout=240),
    "studio-mobile": Check("studio-mobile", (sys.executable,"-B","-m","unittest","discover","-s","apps/midden-ui/webtest","-p","test_frontend.py","-k","test_mobile_navigation_keyboard","-v"),timeout=120,engine="unittest"),
    "studio-shell": python("studio-shell", "apps/midden-ui/webtest", "test_shell.py", timeout=180),
    "studio-drafts": Check("studio-drafts", (sys.executable,"-B","-m","unittest","discover","-s","apps/midden-ui/webtest","-p","test_assessment.py","-k","draft","-v"),timeout=240,engine="unittest"),
    "studio-regression": Check("studio-regression", (sys.executable,"-B","-m","unittest","discover","-s","apps/midden-ui/webtest","-p","test_frontend.py",
                              "-k","test_model_keys_are_write_only","-k","test_safe_text_sandbox_preview","-k","test_mobile_navigation_keyboard","-k","test_a_reply_the_assistant_gives_on_its_own","-k","test_markdown_files_preview","-v"),timeout=240,engine="unittest"),
    "scheduling": go("scheduling", (".",), "TestScheduledJobsUse|TestScheduledJobInvalid", "apps/midden-ui"),
    "scheduling-kernel": go("scheduling-kernel", (".",), "TestScheduledReportReaches", "apps/midden-ui",True,("TestScheduledReportReachesItsConversationAndWorkspaceThroughTheRealKernel",)),
    "creation-contracts": python("creation-contracts", "tests/bundles", "test_creation_contract.py"),
    "skill-inputs": python("skill-inputs", "tests/release", "test_tracked_inputs.py"),
    "outcome-installer": Check("outcome-installer", (sys.executable,"-B","-m","unittest","discover","-s","tests/bootstrap","-p","test_powershell.py","-k","new_outcome_skills","-v"),timeout=600,engine="unittest"),
    "questions": go("questions", (".",), "Question|Chat|Approval", "apps/midden-ui"),
    "kernel": go("kernel", (".",), "Kernel|Chat|Approval|Question", "apps/midden-ui", True,
                 ("TestTheAppDrivesTheRealKernel", "TestKernelVersionIsReadFromItsOutput")),
    "extensions": go("extensions", (".",), "Extension|ToolCheck|ModelCheck|ProviderErrors", "apps/midden-ui"),
    "core-suite": go("core-suite", ("./...",)),
    "core-vet": Check("core-vet", ("go", "vet", "./..."), timeout=180),
    "app-suite": go("app-suite", ("./...",), cwd="apps/midden-ui", kernel=True,
                    required_tests=("TestTheAppDrivesTheRealKernel", "TestKernelVersionIsReadFromItsOutput"),core=True),
    "app-vet": Check("app-vet", ("go", "vet", "./..."), "apps/midden-ui", 180),
    "release-suite": python("release-suite", "tests/release"),
    "signing": python("signing", "tests/release", "test_signing.py"),
    "package-managers": python("package-managers", "tests/release", "test_package_managers.py"),
    "windows-installer": python("windows-installer", "tests/bootstrap", "test_powershell.py", 1800),
    "skills-suite": python("skills-suite", "tests/bundles", timeout=600),
    "web-suite": python("web-suite", "apps/midden-ui/webtest", timeout=900),
    "web-firefox": Check("web-firefox",(sys.executable,"-B","scripts/final_drivers.py","browser-firefox","--out","{work}"),timeout=1900,engine="driver",resource="docker"),
    "web-webkit": Check("web-webkit",(sys.executable,"-B","scripts/final_drivers.py","browser-webkit","--out","{work}"),timeout=1900,engine="driver",resource="docker"),
    "questions-web": python("questions-web", "apps/midden-ui/webtest", "test_questions.py"),
    "extensions-web": python("extensions-web", "apps/midden-ui/webtest", "test_extension.py"),
    "linux-suite": Check("linux-suite",(sys.executable,"-B","scripts/final_drivers.py","linux","--out","{work}"),timeout=3900,engine="driver",resource="docker"),
    "release-products": Check("release-products",(sys.executable,"-B","scripts/final_drivers.py","products","--out","{work}"),timeout=2400,engine="driver"),
    "cross-builds": Check("cross-builds",(sys.executable,"-B","scripts/final_drivers.py","cross","--out","{work}"),timeout=3000,engine="driver"),
    "product-e2e": Check("product-e2e",(sys.executable,"-B","scripts/final_drivers.py","e2e","--out","{work}"),timeout=7200,engine="driver"),
    "live-content": Check("live-content",(sys.executable,"-B","scripts/final_drivers.py","live","--out","{work}"),timeout=3900,engine="driver"),
}

# Empty groups are deliberately incomplete. Implementing a feature registers
# its real checks here; selecting an unfinished feature never passes silently.
FEATURES = {
    "runner": ("runner",),
    "final-repairs": ("runner","core-repair","release-cold","web-firefox","web-webkit","diagram-render"),
    "codex-source": ("codex",),
    "codex-host": ("codex-installer",),
    "mcp-hosts": ("host-config", "mcp-hosts"),
    "kernel": ("kernel",),
    "questions": ("questions", "questions-web"),
    "extensions": ("extensions", "extensions-web"),
    "compatibility": ("versions", "compatibility-web"),
    "search": ("search", "search-app", "search-web"),
    "usage": ("usage",),
    "mcp": ("mcp", "mcp-product", "mcp-kernel", "host-config"),
    "style": ("style",),
    "share-safe": ("share-safe",),
    "multi-output": ("receipts","creation-contracts"),
    "short-form": ("creation-contracts","skill-inputs","outcome-installer"),
    "reports": ("creation-contracts",),
    "teaching": ("creation-contracts",),
    "lessons": ("creation-contracts",),
    "replay": ("replay", "replay-render", "mcp-product"),
    "video": ("media", "media-pipeline", "creation-contracts", "skill-inputs", "outcome-installer"),
    "images-diagrams": ("creation-contracts", "diagram-render"),
    "studio-core": ("studio-core",),
    "studio-review": ("studio-mobile", "studio-review"),
    "browser-matrix": ("web-firefox","web-webkit"),
    "container-repairs": ("web-firefox","diagram-render","linux-suite"),
    "studio": ("studio-core", "studio-web", "studio-regression", "studio-shell", "studio-drafts"),
    "voice": ("studio-core", "studio-web"),
    "scheduling": ("scheduling", "scheduling-kernel", "studio-web"),
    "distribution": ("signing", "package-managers"),
    "cross-builds": ("cross-builds",),
    "native-installers": ("windows-installer",),
    "reliability": ("runner","mcp-hosts","diagram-render"),
    "harness": ("runner", "app-suite", "app-vet", "release-suite", "web-suite", "mcp-product",
                "mcp-hosts", "codex-installer", "browser-repair-firefox", "browser-repair-webkit"),
}

SUITES = ("runner", "core-suite", "core-vet", "app-suite", "app-vet", "release-suite",
          "skills-suite", "web-suite", "mcp-product")
MATRIX = ("windows-installer", "linux-suite", "web-firefox", "web-webkit", "mcp-hosts",
          "media-pipeline", "diagram-render", "cross-builds")


def selection(stage, feature=None, live=False):
    if stage == "feature":
        if feature not in FEATURES:
            raise ValueError("Unknown feature; choose one of: " + ", ".join(FEATURES))
        ids = FEATURES[feature]
        if not ids:
            return [Check(feature, blocked="This feature's implementation and checks are not registered yet")]
    elif stage == "suites":
        ids = SUITES
    elif stage == "matrix":
        ids = MATRIX
    elif stage == "e2e":
        ids = ("product-e2e",)
    elif stage == "live":
        ids = ("live-content",)
    elif stage == "full":
        pending = [name for name, checks in FEATURES.items() if not checks]
        if pending:
            return [Check("roadmap-coverage", blocked="Unimplemented feature checks: " + ", ".join(pending))]
        ids = (*SUITES, *MATRIX, "release-products", *(("live-content",) if live else ()), "product-e2e")
    else:
        raise ValueError("Unknown stage: " + stage)
    return [CHECKS[id] for id in dict.fromkeys(ids)]
