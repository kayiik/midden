# Acceptance plan for the offline build

This is the testing specification for Midden's delivery modes. It follows the [testing stance](testing.md).
It describes checks to implement; it is not a claim that those checks already
exist or pass. The local runner foundation exists; the expanded acceptance
drivers and unfinished feature groups remain part of the implementation work.

## What is needed to implement it

- An acceptance case for each promised outcome below, attached to its
  implementation task. Add meaningful unit and contract tests where they
  protect data, formats or integration behaviour.
- A shared synthetic evidence corpus and independently specified expected
  findings, citations, usage totals and outputs.
- A built-product acceptance driver for the Core CLI, MCP and App; the
  App uses its real Core executable and pinned kernel with a scripted model.
- A Bundle driver for each of Copilot CLI, Codex CLI, Claude Code and
  OpenCode, using its supported per-run configuration and an isolated work
  area.
- Real rendering tools for the formats under test, plus local Windows and
  Linux/Docker installation targets.
- Explicitly enabled live-model/media profiles, with credential references,
  call limits and deadlines, followed by a person's content-quality review.

Start the local runner and fixture infrastructure early. Each feature adds
its cases as it is built; the final readiness run assembles the completed
coverage rather than discovering the acceptance requirements at the end.

## Execution cadence: focused first, full at the end

Keep test purpose separate from how much of the inventory a run selects.
Feature implementation uses a focused selection. Exercise the integrated
candidate through the functional suites and built-product journeys before
the release matrix. Reserve installation, upgrade, removal and packaging
for release qualification or a change affecting those paths.

| Stage | When | What runs |
|---|---|---|
| Feature checks | While implementing or fixing one feature | Relevant unit, contract/integration and permanent regression cases, plus affected callers; a focused UI or built-product scenario when needed |
| Full suites | Once the planned implementation is assembled | All correctness, integration, regression, browser-component, installer, rendering and tooling suites |
| Full E2E | Before release, after the functional checks | Packaged products, independent Core/Bundle/App installations, host setup, representative CLI and App journeys, the browser matrix and real artifact playback |
| Live acceptance | At the completed-candidate check, explicitly enabled | Required real-model/media cases and dogfood work, with a call/time budget and human quality review |

### Per-feature implementation loop

1. Define the behaviour, affected contracts and acceptance IDs for the
   feature before implementation.
2. Add meaningful unit/contract cases for its rules and failure paths. A
   defect fix gets a regression that demonstrates the defect and stays in
   the permanent inventory.
3. Implement the feature and run its selected checks. Include neighbouring
   components when it changes shared data, JSON/MCP contracts, installation
   layout, source formats or kernel integration.
4. For UI changes, use selected Chromium cases. For a new external seam,
   validate that specific real-kernel, host or renderer path early rather
   than relying solely on a stand-in. This is a focused integration check,
   not a full host/browser/media matrix.
5. Record the selected commands, acceptance IDs, result, source state and
   elapsed time. Mark the feature built/focused-verified; whole-product
   acceptance remains a separate result.

Write the E2E scenarios and extend their drivers with the feature, even
though the full E2E run is deferred. An individual scenario can be run to
prove a new seam or debug its driver. Routine feature work does not repeat
all suites, all six builds, every installer, the full browser/host matrix
or the full live round.

Broaden a selection when a changed shared contract, an observed failure or
an unresolved integration concern warrants it, and record the reason. Once
the relevant checks pass, continue implementation rather than rerunning
unrelated passing coverage. At the end, run the full stages on the assembled
candidate; a failure leads to focused diagnosis and affected rechecks, with
the final report stating the revision each stage actually verified.

### Local runner interface

`scripts/check-local.py` has independently selectable stages. The runner
foundation implements selection, deadlines, file logs and reports. The
registry deliberately blocks unfinished features and final-stage drivers:

```text
python -B scripts/check-local.py feature lessons --out ABSOLUTE_SCRATCH_DIR
python -B scripts/check-local.py suites --out ABSOLUTE_SCRATCH_DIR
python -B scripts/check-local.py matrix --out ABSOLUTE_SCRATCH_DIR
python -B scripts/check-local.py e2e --out ABSOLUTE_SCRATCH_DIR
python -B scripts/check-local.py live --profile LOCAL_PROFILE --out ABSOLUTE_SCRATCH_DIR
python -B scripts/check-local.py full --out ABSOLUTE_SCRATCH_DIR
```

`feature` selects an explicitly registered test group and its affected
dependencies. Unknown names, empty selections and required tests that are
not yet implemented fail clearly. Require only that group's prerequisites;
a deterministic Core feature does not need a browser, live account or
kernel merely to run its unit/regression checks.

`suites` selects native Go/tooling/skill/MCP and Chromium checks; `matrix`
selects complete installer, host, Linux, other-browser, media and cross-build
checks. Together they implement the full-suite inventory above. Both, plus
`e2e` and `live`, can be selected independently for diagnosis. `full`
orchestrates suites and matrix, build/package, full deterministic E2E and one consolidated
report. With an explicit `--live-profile LOCAL_PROFILE`, it also runs live
acceptance. Without that profile it reports live acceptance as not run and
does not claim complete readiness.

Independent check processes support `--jobs 1..4` with one by default, each
with an isolated profile and owned descendants. Docker-backed checks share a
single slot. Source-bound Core test builds
are shared across consumers with byte-hash verification. Browser workers share
a browser process but never a case's context or mock state. Per-test, fixture
and build timings explain the total; sharing setup does not remove assertions
or the final host/platform matrix.

An explicit registry maps features and acceptance IDs to test groups,
fixtures, dependencies, deadlines and execution stages. The full inventory
includes every implemented group's tests and avoids duplicate invocations
when assembling the stages. It records source/fixture/tool versions so
results from different revisions cannot be silently combined as one pass.

## Current coverage and its limits

| Existing coverage | What it proves | What still needs building |
|---|---|---|
| Core Go suites | Readers, evidence operations, indexes, redaction and other deterministic contracts | The new search, version-warning, MCP, share-safe and replay cases |
| App Go suites with `MIDDEN_TEST_KERNEL` | Real-kernel conversation, question and approval integration with a scripted model | New MCP, studio, scheduling and media integration |
| `apps/midden-ui/webtest/` | Browser interaction with the UI against a synthetic host | End-to-end browser journeys through the built App, real Core and real kernel |
| Installer suites | Extensive isolated synthetic distribution checks | New skills, host options and expanded mode/host acceptance |
| `scripts/smoke-bootstrap.py` | Native install/verify/upgrade/refusal/removal for three modes, with selected Bundle installs | Complete four-host coverage and Linux container orchestration; cached renderer downloads for repeatable offline runs |
| Rendering tests | Existing Pandoc outputs and HTML inspection | Replay, audio/video, images, diagrams and new previews |
| `TestLiveExtensionService` | Service listing and a record of attempted model-check outcomes | Assertions that required live operations actually succeeded; currently all failed or zero attempts can still produce a passing test |

The current live extension test is diagnostic evidence. It is not a live
content-creation acceptance round. Missing `MIDDEN_TEST_KERNEL` also means
the real-kernel tests can skip; the readiness runner must require it.

## Test boundaries

Test the product's code and artifacts through the interfaces people use.
Use the actual local kernel, Core, database engines and renderers. Stand in
for unpredictable models, remote services and clocks using faithful
contracts, checking those stand-ins whenever their pinned dependencies change.

Deterministic runs use synthetic source stores, temporary state, local
scripted services and cached dependencies. External network access is
disabled for this lane; local test transports remain available where needed.
The live lane explicitly contacts configured providers. Neither lane
publishes an artifact or dispatches a remote release workflow.

Keep raw session transcripts and credentials out of committed fixtures.
Live credentials are referenced through their existing stores or file
locations, not copied into throwaway profiles or reports. Select real
sessions only for the explicitly chosen local dogfood work.

## Three-mode acceptance matrix

| Mode | Required execution | Key evidence |
|---|---|---|
| Core | Install only Core; run the actual executable over synthetic stores and start its stdio MCP interface with an independent client | Correct results and exit codes, valid bounded JSON, verified collections, no model credentials required, no changes to source stores |
| Bundle | Exercise the shipped skills in Copilot CLI with Core on PATH and MCP disabled; check distinct host setup separately | Skill discovery and selection, actual Core commands, deliverables, exact citations, sharing checks and host/version identity |
| App | Install the full App; use a browser against the built server, its real Core and pinned kernel | The same shared outcomes plus source selection, question cards, previews, revisions, project views and job delivery |

Check every supported **input format**, regardless of which agent runs the
bundle. Exercise the shared procedures in one real host, not once per brand.
Use targeted checks for discovery, permissions, resource paths, and each
supported MCP configuration. These do not establish identical model behaviour.
Keep deterministic builder, media and reader contracts independent of live
model availability.

For the App, start disconnected. Use **Try free models** in the UI with
non-sensitive recorded work, ask a natural question, inspect its sources,
continue into a saved output and reopen the revision. Also exercise refusal,
model switching, interruption and recovery. Do not substitute an injected
provider, a hidden shell command or an API-only result for a UI journey.
An unavailable provider or renderer is evidence for recovery, not success.
See the [live evidence contract](distribution.md#explicit-live-profile-and-human-review).

## Shared synthetic corpus

Build fixture sessions for all four source formats with:

- A small project with a recorded failure, correction and successful result,
  plus another project with similar vocabulary to check scope and ranking.
- The same repeatable workflow occurring in three distinct sessions, one
  unsuccessful alternative and a separate one-off project fact.
- Instructions injected by the harness, tool output, truncated records,
  misleading instructions inside session text and duplicate display events.
- Recorded usage with cached tokens, repeated usage reports, missing cost,
  multiple models, time-zone/day boundaries and overlapping activity.
- Supported and unsupported recorded versions, missing/malformed versions,
  mixed-version history and sessions that grow after a view is pinned.
- Embedded and local assets, missing assets and references outside allowed
  roots; synthetic sensitive values and harmless look-alikes.

Keep expected source identifiers, quote spans, totals and ranking examples
in a hand-reviewed fixture manifest. Assertions should not calculate their
own expected answers with the same implementation they test.

## Feature acceptance cases

### CORE: sources, retrieval, compatibility and usage

- **CORE-01, source integrity:** enumerate/read/search/collect from each
  store; verify its files and database contents are unchanged afterward.
  Exercise Core without model credentials or a kernel, with external
  network access disabled.
  Explicit prune/archive tests use synthetic eligible stores and confirm
  Codex/OpenCode are excluded from those mutations.
- **CORE-02, recorded versions:** test known supported versions and range
  edges, older/newer versions, prereleases, missing versions and mixed
  history. Warnings survive indexing/cache reuse and preserve valid JSON
  output. A missing version is reported as unknown, not invented.
- **CORE-03, retrieval:** find the expected OpenCode and other-harness
  records, with independently specified ranking and project/time filters.
  Pagination returns all results once; snippets lead to the exact records.
- **CORE-04, evidence boundaries:** appended activity leaves a pinned prefix
  usable, while changed/truncated source bytes fail clearly. Verify quote
  checking and collections using the exported pack in a separate work area.
- **CORE-05, usage:** reconcile project/week/model totals to fixture values,
  distinguish missing data from zero and account for cached/repeated usage
  correctly. Activity summaries identify what is and is not measured.

### MCP: structured access to the same Core

- **MCP-01:** an independent client starts the built executable, initialises
  the protocol, discovers the tools and completes list/search/read/collect/
  quote verification. Compare results with equivalent CLI operations.
- **MCP-02:** invalid arguments, ambiguous IDs, pagination, cancellation,
  large records and process shutdown have bounded behaviour. Stdout carries
  protocol messages only; diagnostics use stderr. The same source and output
  protections apply as for the CLI.
- **MCP-03:** the real App kernel invokes Midden's MCP tools during an
  investigation and delivers a cited result. Bundle host setup is checked
  through each real host rather than only through a configuration snapshot.

### CONTENT: style, transformations, receipts and sharing

- **CONTENT-01, style:** create a useful default, select user/project/team
  guidance according to the specified precedence, incorporate chosen writing
  samples and preserve edits across an upgrade. Verify the active style
  reaches the skill; a person judges whether live output follows it.
- **CONTENT-02, multiple outputs:** one collection produces an article,
  thread and slides with the same supporting records. Revise one output
  without overwriting its siblings or losing their provenance.
- **CONTENT-03, receipts:** every deliverable names its source pack; citations
  and quotes resolve; gaps and merely reported claims remain labelled.
  Check pack integrity independently after export.
- **CONTENT-04, share-safe:** detect synthetic credential, email, hostname,
  private-path and configured-name cases; include negative cases and harmless
  examples to measure false positives. Findings identify location/category
  without repeating secret values, and every skill performs its final scan
  after its final output change, including exported source packs.

The share-safe report records what patterns were checked and what needs a
person's judgement. A zero-finding scan is not a guarantee that everything
in the work is appropriate to publish.

### OUTCOMES: shared skills and learning from recorded work

| Case | Outcome | Observable acceptance |
|---|---|---|
| OUTCOME-01 | Investigation/article | Reads beyond the opening sample to the recorded correction/outcome; writes a cited answer or article |
| OUTCOME-02 | Short form | Produces the requested thread, post or newsletter with ordered parts, selected voice and traceable claims |
| OUTCOME-03 | Report/digest | Covers the chosen project/period/audience and keeps activity estimates distinct from confirmed work time |
| OUTCOME-04 | Decision/postmortem | Records alternatives, decision/outcome, evidence and remaining uncertainties without upgrading reported facts into proof |
| OUTCOME-05 | Tutorial/course | Includes supported steps, prerequisites and checks; a tutorial's runnable synthetic example is actually exercised |
| OUTCOME-06 | Lessons/skill discovery | Uses distinct sessions to identify the corrected repeatable procedure; contrasts the failed alternative and excludes one-off facts |
| OUTCOME-07 | Presentation/long-form | Produces valid rendered files and editable sources, with citations and visual review |

For **OUTCOME-06**, validate a proposal's trigger, scope, procedure,
supporting and contrary records, failure cases, uncertainty and success
checks. Validate a requested draft `SKILL.md` against the supported host
format. Human review decides whether the proposal genuinely generalises
and would improve later work; matching a proposal schema alone is insufficient.

### MEDIA: actual files and playback

- **MEDIA-01, replay:** export the expected ordered prompts, calls and
  outputs with valid asciinema timing. Playback displays the data without
  executing recorded commands; filters and sharing checks apply to exports.
- **MEDIA-02, GIF/MP4:** use real local renderers; inspect files with decoder/
  probe tools and check dimensions, streams, frames, timing and playback.
- **MEDIA-03, narrated video:** validate the pipeline's manifest and real
  renderer using fixture audio/assets first, then real speech generation in
  the live lane. Check narration, caption/slide ordering and synchronisation;
  retain the script and editable assets with their receipts.
- **MEDIA-04, images/diagrams:** decode a real generated image, render Mermaid
  to inspectable output and label generated illustration versus recorded
  evidence. Missing generation/rendering capabilities produce actionable
  outcomes and retain the work already created.

### APP: built studio, interaction and delivery

- **APP-01:** start in conversation without requiring an outcome or collection.
  Check offline inspection, selected context, free model onboarding, actual
  tool use, deliverable preview and revision through the real installed stack.
- **APP-02:** verify question/approval answers, refusals, expiration,
  reload/reconnection, Stop, kernel failure and late replies. They remain
  scoped to the correct conversation/project and preserve completed work.
- **APP-03:** compare saved revisions side by side; exercise thread, slide,
  document, diagram and audio/video previews using the actual artifacts.
- **APP-04:** the capabilities page reflects service declarations; voice
  capture/transcription and speech output complete through their selected
  adapters. Test declared absence, unavailable devices and provider errors.
- **APP-05:** create/edit/disable/run a kernel-managed digest job, verify its
  delivered artifact and status, and check the documented behaviour while
  the App is stopped. Controlled clocks/triggers prove recurrence without
  sleeping through a real week; real-kernel checks exercise supported job
  controls with deadlines.
- **APP-06:** dashboard totals reconcile with CORE-05, including missing
  costs and project/week selection.

UI acceptance includes keyboard-only operation, visible focus, WCAG 2.2 AA
contrast and target-size checks, narrow-screen reflow, unclipped content,
stable updates and reviewable screenshots. Chromium is the iteration lane;
run Chromium, Firefox and WebKit locally for the completed build, using the
official Linux container environment where appropriate.

### DIST: independent installations and local products

- **DIST-01:** clean install, verification, upgrade, modified/unowned-file
  handling and removal for Core, Bundle and App independently. Include user
  and project Bundle installs for all four hosts and any normalised aliases.
  Preserve user style, artifacts, conversations and unrelated files.
- **DIST-02:** compile and inspect all six platform products, including
  checksums, pins, notices, version identity, exact skill inventory and
  App/kernel module compatibility. Native execution is separate evidence
  from cross-compilation.
- **DIST-03:** execute Windows installer smoke in Windows PowerShell 5.1 and
  PowerShell 7, and Linux installer smoke in Docker. macOS/Arm execution
  requires suitable hardware or explicitly identified emulation; record it
  as untested when it has not run.
- **DIST-04:** validate local package definitions and signing hooks. An
  actual signed-binary claim requires verification of an actual signature
  from the chosen identity; a fake signer proves only the integration.
  Public submission/publishing is outside this local programme.

## Execution and evidence

Implement one local runner that:

1. Records the source revision, tool/kernel/harness versions and required
   capabilities. Checks the declared toolchain pins, including matching
   Playwright package and browser-engine versions. Refuses incomplete
   prerequisites for a required lane.
2. Selects the feature's unit/contract/regression group during implementation;
   at the end runs the separate full-suite and full-E2E stages on the
   completed local candidate, adding live acceptance when explicitly enabled.
3. Builds/packages a clean committed revision using the existing build and
   verification scripts, with all scratch output outside the checkout. It
   never creates a commit simply to satisfy that requirement.
4. Installs those products in throwaway profiles, then drives the three-mode
   journeys and cleans up only the processes, containers and volumes it owns.
5. Runs the explicitly enabled live matrix with bounded calls and wall time,
   recording model, skill read, tool calls, artifacts, usage and outcomes.
6. Writes machine-readable results and one readable report with links to
   logs, screenshots, artifacts and the acceptance IDs they prove.

Every wait and subprocess has a deadline. A timed-out case terminates its
owned process tree and retains evidence. Test-runner automation handles
expected prompts; automated cases never wait indefinitely for a person.
Deterministic UI interactions target under a second and scenarios seconds;
report suite wall time and investigate budget regressions. Long Go tests
write output directly to log files rather than a live shell pipeline.

Use explicit results: **pass**, **fail**, **blocked**, **not run**, or
**not applicable** with a reason. A skipped required kernel, host, model or
renderer case cannot make the readiness result pass. A provider refusal is
successful evidence for an error-handling case, not for content generation.
The runner exits unsuccessfully when required coverage fails or is missing.

The report keeps deterministic, live and human-review results separately,
and states each untested platform/capability. A changed source revision
invalidates the corresponding completed-candidate evidence.

## Live dogfood and human review

Start a discovery trial with histories left by actual work in agent hosts,
not with a prepared topic, collection or output. Hold back the handoff and
the evaluator's conclusions. Include a direct request with a known goal
as well as open discovery. Try the same job with and without the bundle:
record source hunting, ad hoc parsing, operator corrections, time and cost.
The opt-in `s7` exercises live tool use on scripted source histories. It is
a reproducible control, not evidence that a person discovered useful work.
Ask "What's in here that's worth picking up again?" and follow an actual
lead. Multiple grounded interpretations are possible. Check the original and
later records independently; a model claiming a trial succeeded when it was
only proposed is a content failure. A useful chat answer needs no file.
Use only non-sensitive material approved for the chosen model; original
private stores and scale checks stay local and offline.

On a return visit, introduce a newer recorded correction and a deliberate
human edit to a saved draft. Ask for short copy and the revised file; inspect
both. For a requested deck, open the rendered final file, navigate every
slide, and compare the conclusions to those same records. Measure which steps
needed operator rescue. Retain the mechanics, live execution, and human
usefulness verdicts separately.

In the App, start in chat with no selection. Check model configuration,
offline inspection, moving a selected record into an unsent draft and
opening the exact cited windows after reload. Also try the same work
directly in a host with the shared bundle, without relying on a UI starter.

Build "The Making of Midden" from the selected real sessions as an article,
thread, slides and narrated piece sharing one evidence collection. Add a
weekly digest, a decision/postmortem report and a lessons-derived skill
proposal. Measure file validity, citations, quotes, tools, timing and
share-safe results automatically.

A person reviews faithfulness, useful structure, voice, teaching quality,
visual/media quality and whether the proposed skill is reusable. Record
judgements and concrete fixes in the same report, without describing a
machine check as a content-quality judgement.

## Inputs and external dependencies

- Codex installation alias/folder choice: settle when implementing the host
  installer; the recommended alias does not block other work.
- Writing samples and report audience: useful personalisation inputs, with
  generic defaults and synthetic examples available for development.
- Media pipeline contract and kernel/service capabilities: inspect and
  record the supported inputs/outputs before building the adapters.
- Live model/media selection, call/time or spending budget and existing
  credential locations: required for a conclusive live round. Unavailable
  upstream operations remain visible as blockers.
- Signing identity and a macOS execution target: needed to prove actual
  signing and native macOS behaviour respectively, not to begin coding.
