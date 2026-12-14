# Testing

What each kind of test is for, what stands in for the parts Midden doesn't
own, and when the slow runs are needed. The commands are in
[Development and releases](development.md#test).

The [offline build acceptance plan](testing-plan.md) specifies the full
roadmap's feature cases, Core/Bundle/App and distinct host setup checks, current
coverage gaps, live rounds and required evidence. It is a specification of
checks to build, not a statement that all of them already pass.

## What Midden owns

Midden owns:

- reading recorded sessions, and the output of the `midden` commands (Core);
- the skills' files (the Bundle);
- how the App presents its harness, and how a person works with it there;
- the installers and the releases.

It borrows the rest: the harness and its model (Compa in the App; Copilot
CLI, Claude Code, OpenCode or Codex CLI with the Bundle), Pandoc, the
harnesses' session formats and the browser. Tests prove what Midden owns.
Borrowed parts are replaced by stand-ins that follow their published
contracts.

The harness drives the assistant's model. The App lists providers, checks
tool calling and invokes explicitly selected declared speech/transcription
services for its voice controls; Core itself remains model-free.

## Three kinds of tests

| Kind | Proves | Runs | Budget |
|---|---|---|---|
| Correctness | Each unit does what its code says. | Affected units during feature work; all in the final full-suite stage. | Milliseconds a test. |
| Integration and regression | Midden's parts work together and with each dependency's contract, and what worked keeps working. | Relevant contracts, callers and regression cases during feature work; all in the final full-suite stage. | Seconds a test. |
| Acceptance | Each promise holds as a person meets it, on a built product, in a browser or a terminal. | Selected boundary scenarios when needed during implementation; the full E2E matrix and explicitly enabled live round at the completed-candidate check. | Seconds a deterministic scenario; live cases have explicit budgets. |

The [execution cadence](testing-plan.md#execution-cadence-focused-first-full-at-the-end)
separates feature checks, full suites, full E2E and live acceptance. Add the
cases alongside each feature, run the focused selection while developing,
then run the full inventory on the assembled local build.

## The promises are the acceptance spec

Every claim in the README, on the website and in these docs has acceptance
checks. So does everything the harness can show or ask through the App:
streamed replies, conversations over several turns, tool activity,
approvals, questions, errors, and files it sends. A claim without a check is
untested.

## Stand-ins

A stand-in is safe only while it matches the real thing, so each one is
checked against the real dependency. Fake what is slow, costly or
unpredictable; keep what is local and predictable real.

| Dependency | In tests | Checked against the real one |
|---|---|---|
| The model | A scripted OpenAI-compatible server. | Only in live rounds: Midden doesn't depend on what a model says. |
| Compa | The pinned `compa-kernel` itself, with a scripted model. A fake kernel only for states a model can't cause, such as a crash. | Affected integration paths during feature work; required in the final full-suite and E2E stages. |
| Session formats | Synthetic sessions in the format of each supported harness version. | When support for a version is added. |
| Pandoc | Pandoc itself; the rendering tests need 3.1 or later. | The rendering tests with the pinned version, when `PANDOC_VERSION` changes. |
| The browser | Chromium through Playwright. | Selected Chromium cases during feature work; Chromium, Firefox and WebKit in the final local E2E stage. |

## Supported harness versions

Each release states which versions of Copilot CLI, Claude Code, OpenCode and
Codex CLI it supports, as it pins Compa and Pandoc.

- The tests run over synthetic sessions in the format of every supported
  version.
- A newer version is untested until its changes are read and support is
  added, keeping older versions or not.
- Someone on an unsupported version installs the Midden release that
  supports theirs, with `-Version` or `--version`.
- A person's history holds sessions written by several versions, so support
  is stated for the versions that wrote the sessions, and the range says
  where it stops.
- Where a transcript records the version that wrote it, Core says when a
  session comes from a version outside the range.

## When to run what

The active build programme validates locally. During implementation, select
checks by the feature and its affected dependencies. Run the full suites and
full E2E matrix at the end through the planned local runner. Broaden or
repeat checks when changed contracts, failures or unresolved concerns justify
it, rather than rerunning unrelated passing suites after every feature.

| Change | Focused implementation check | Final acceptance coverage |
|---|---|---|
| `COMPA_VERSION` | Changed contracts and the affected conversation/model paths against the real pinned kernel with a scripted model. | Full App E2E and live conversation/model-setup coverage. |
| `PANDOC_VERSION` | Affected rendering cases with the pinned Pandoc. | Full rendered-output checks and the affected live skill outcomes. |
| Support for a harness version | Synthetic format fixtures and affected reader/index/cache regressions. | Full source/host matrix and native usage checks. |
| A skill's text | That skill's source, citation, output/checking contracts and a selected host scenario when needed. | Representative CLI execution, affected App journeys and live content-quality review. |
| The App's chat or model code | Relevant Go, real-kernel and selected Chromium regression cases. | Full conversation, recovery, browser and host E2E matrix. |
| Shared CLI/MCP JSON or data contracts | Producers and affected consumers, error paths and schema regressions. | Full Core/MCP/App and Bundle journeys. |

## Live rounds

A live round runs the real harness and a real model through the completed
build's promises. Automation drives it and checks what can be measured: the
response format, the tool calls, which skill was read, the files made and
whether they are valid, quotes that pass the quote check, tokens and time. A
person judges the quality of what was made from the run's report, and
records the claims checked, the evidence, the result and the fixes needed.

## Local runner

```text
python -B scripts/check-local.py list
python -B scripts/check-local.py feature replay --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py feature mcp --check mcp-kernel --kernel PINNED_KERNEL --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py suites --kernel PINNED_KERNEL --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py matrix --kernel PINNED_KERNEL --video-toolkit LOCAL_TOOLKIT --mermaid-cli LOCAL_CLI_JS --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py full --kernel PINNED_KERNEL --video-toolkit LOCAL_TOOLKIT --mermaid-cli LOCAL_CLI_JS --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py e2e --release REVIEWED_PRODUCTS --out NEW_EXTERNAL_REPORT
python -B scripts/check-local.py live --profile EXPLICIT_PROFILE --out NEW_EXTERNAL_REPORT
```

Use a Playwright **1.63.0** Python environment and its matching Chromium,
Firefox and WebKit engines for final suites; the runner blocks missing pins
or engines. `PLAYWRIGHT_BROWSERS_PATH` can select a private browser cache.
Feature iteration remains Chromium-only. The final Firefox/WebKit and Mermaid
lanes use the official pinned Linux Playwright container through local Docker;
native Windows Chromium remains its own lane. All evidence directories must be
new/empty, absolute and outside the checkout. Reports retain logs, source
HEAD plus dirty-byte fingerprint, durations, tool versions and capability inputs.

`--check` selects a registered feature subset. Zero selected tests or skipped
required cases remain incomplete. `--reuse-report PRIOR_REPORT.json` can
carry forward passing non-live checks only when source fingerprint, toolchain
and dependency bindings match exactly and the evidence still exists; failed
or changed-source checks are never upgraded. This also supports a long final
run interrupted by an outer terminal deadline. Zero selected tests or skipped
required kernel/host/renderer tests cannot pass. Final drivers retain child
reports with pass/fail/blocked reasons. Linux/Docker uses a read-only source
mount, disposable profile, pinned Linux kernel and no test-container network;
image/dependency preparation can download.

`suites` is the native development suite: Core/App tests and vet, runner/release
and skill checks, Chromium and the independent MCP client. `matrix` retains the
complete installer lifecycle, actual four-host setup, Linux suites, Firefox,
WebKit, media/diagram integration and six-target cross-builds. Feature checks
remain the shortest iteration path; `codex-host` uses a focused installation
alias smoke case, while the full two-shell upgrade/project/removal contract
stays in the matrix.

`full` collects both inventories, six-target cross-compilation, reviewed products,
E2E and an explicitly provided live profile. Dirty source blocks packaging;
the runner never creates a commit. It also retains unexecuted native-platform
and live/human gaps. See [distribution preparation](distribution.md) for
signing, package definitions and the external live/quality contracts.

## Speed and reliability

- Independent local checks support `--jobs 1..4`, with one worker by default.
  Opt into concurrency when CPU/memory headroom permits; Docker-backed checks
  share one resource slot so browser/Linux containers do not compete.
  Each owns its environment, logs and descendant processes; cancellation stops
  running workers. Packaging, live and E2E keep their required order. Go may
  also run package tests concurrently; Python cases within one worker are serial.
- Core consumers share one source-bound, SHA-256-checked test executable per
  runner invocation. Its build time has its own report row. Standalone test
  commands retain their self-building fallback; a bad supplied binding fails.
- Browser classes share one browser per engine/process, with a fresh browser
  context and mock server for each case. The fixture server uses a short poll
  interval so shutdown does not add a half-second idle wait to every test.
- Unit checks use fixed synthetic data. Real-kernel scheduling/cancellation
  contracts necessarily observe runtime delivery and retain bounded deadlines.
- Reports distinguish wall time, individual tests, class/module fixtures and
  Go test-process event windows. Reused checks show their original execution
  duration rather than an unexplained zero. Millisecond unit tests and slow
  installer/platform scenarios should not be presented as the same kind of run.
- Every wait has a deadline. A test that times out stops its processes and
  keeps its evidence.
- Nothing waits for a person. A harness prompt that can't be switched off is
  reported to the harness's maker and worked around in the test runner,
  never in Midden.
- One browser while iterating; Chromium, Firefox and WebKit in the final
  local E2E stage.

## UI checks

Start from measurable published rules: WCAG 2.2 AA (contrast, target size,
visible focus, keyboard use, reflow), no clipped or overflowing text at
common viewport sizes, consistent alignment and spacing, and no layout
shift. The thresholds live in one place and are tuned to the design over
time. Screenshots are compared with approved ones, and a person approves a
changed one.

## Where Midden is today

- Correctness and integration: the suites above run in CI. The App's tests
  run the pinned kernel with a scripted model.
- Acceptance: the web tests drive the page with Playwright against a mock
  server, in Chromium for development and all three engines in the final
  matrix. They do not yet prove the complete built-product journeys
  ([#4](https://github.com/kayiik/midden/issues/4)).
- Harness versions: stated in [Supported versions](core.md#supported-versions),
  backed by real-session checks and partial synthetic format coverage,
  including the Codex rollout fixtures. The full version matrix and warnings
  when a session comes from an untested version are unfinished
  ([#1](https://github.com/kayiik/midden/issues/1)).
- A live extension diagnostic exists for provider listings and model-check
  outcomes. It does not prove successful content generation.
- The [acceptance plan](testing-plan.md) covers the remaining built-product
  and Bundle-host journeys, live content/media rounds and UI measurements.
