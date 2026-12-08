# Next release — full offline build plan

## Goal and working mode

Build the full Midden roadmap locally: keep sessions useful, find and cite
what happened, turn it into content, and learn reusable practices from it.
The audiences are individuals, developers and teams; content creation comes
first. The distinguishing feature is receipts: outputs from a person's own
recorded work, with evidence they can check, across the harnesses they use.

All features below belong to this build programme. The numbered phases are
implementation order, not separate releases. No target release version is
assigned by this plan.

**Active scope is local building and verification.** Keep work on local
branches and local staging. Publishing, production installation, remote
workflow dispatch, merges into main, tagging and package-manager submission
require a separate instruction. Development can use downloaded dependencies;
real-model rounds are explicitly enabled local checks that contact the
configured providers. Core's own session and evidence work stays offline.

The earlier five-item checklist captured only part of this programme. This
plan restores the larger roadmap, including lessons and skill discovery,
MCP, multi-output creation, teaching, usage insight, media and the studio.

## Three delivery modes remain first-class

Midden keeps all three independently usable installation modes:

| Mode | What ships | How it is used |
|---|---|---|
| `core` | The standalone `midden` CLI | Deterministic session discovery, search, evidence, usage, checks and replay export from a terminal, scripts or an MCP host. Core stays model-free and offline. |
| `bundle` | Core plus Midden's skills installed for the chosen agentic CLI | The person's existing harness runs the skills, uses Core for evidence and supplies its own models and available media tools. |
| `app` | Core, the same skills, the web UI and Compa's kernel | A full local application with its own assistant and connected providers, plus the studio's browsing, dashboards and previews. |

Core works independently of the App, browser and kernel. The Bundle works
inside the existing harness independently of the App. The App reuses Core's
deterministic operations and the Bundle's skill workflows.

Every new work package specifies its Core operations, shared skill workflow
and App presentation where applicable. Model-assisted outcomes, including
lessons and skill proposals, use the same skills in the Bundle and the App,
with required host capabilities stated explicitly. The studio's visual
interfaces present the underlying commands and workflows. MCP is another
interface to Core within these modes.

## Current implementation checkpoint

Released baseline: 0.0.4 on main. Local staging is already ahead of main.
The current content branch is ahead of local staging.

| Work | State | Local evidence |
|---|---|---|
| Compa 0.0.3 archive/kernel/text pins | Built and locally checked; in local staging | `9593f36` |
| Questions as chat cards, answers and cancellation sent back | Built and locally checked with the real kernel; in local staging | `4cf7d44` |
| Model changes respect Compa's instance lock | Built and locally checked; in local staging | `998e668` |
| Connected extension providers and sign-in controls listed on each Models visit | Built and locally checked; in local staging | `16404e0` |
| Tool-calling check shaped like kernel turns, with clearer failures | Built and locally checked; in local staging | `71387d6` |
| Codex CLI session reading, evidence, assets, usage and resume | Built and locally checked; on content, not yet merged into local staging | `0ae1c8c` |
| Version metadata/index/cache notices and Codex host alias | Implemented with focused reader/browser/installer contracts; uncommitted | compatibility / codex-host reports |
| Four-store ranking/paging, recorded usage and observed activity | Implemented with focused Core/API contracts; uncommitted | search / usage / activity reports |
| Core stdio MCP and managed App server | Implemented; independent client, real kernel and four actual host configuration checks | MCP reports; host setup is separate from model/skill execution |
| Style, sharing review, shared receipts and nine skill workflows | Implemented with focused source/install/integrity contracts | content/outcome reports; live quality remains open |
| Replay, local GIF/MP4, narrated-video adapter and Mermaid | Actual local renderer/toolkit/decoder checks; uncommitted | replay / video / diagram reports; fixture tones are not speech generation |
| Studio, project, previews/revisions, usage, capabilities, voice and jobs | Core/service contracts, real-kernel scheduled delivery and browser regressions; scoped finish fixes reviewed | studio/scheduling reports; whole-product E2E remains open |
| Signing/package definitions and final drivers | Local contracts implemented; final assembled-candidate checks pending | actual signatures require identities/native machines |

Implementation checkboxes below mean code plus focused local contracts, not
completion of the separate full E2E/live/human acceptance promises. The large
working tree is uncommitted; packaging cannot claim these bytes came from HEAD.

Collections, citations, quote checking, credential redaction, the original
four skills and session-maintenance commands already exist. The work below
extends them and makes their use consistent across the new outcomes.

Pins at this checkpoint: Compa 0.0.3 and Pandoc 3.12. The App's llmgw-core
must match the version compiled into its kernel; the local packaging build
checks shared module versions. A pin change includes contract review and
real-kernel checks.

## Architectural decisions

- **Four source harnesses and skill hosts:** Copilot CLI, Codex CLI,
  Claude Code and OpenCode. MCP also lets other compatible hosts use
  Midden's evidence tools.
- **Core stays model-free and offline:** discovery, text search, evidence,
  usage aggregation, checks and replay export are deterministic operations.
  `midden mcp` starts with stdio transport, preserving that boundary.
- **Skills and the App do interpretation and creation:** lessons, proposed
  skills, writing, visual design and media generation use the current
  harness's capabilities or Compa's configured providers.
- **Services remain generic:** show capabilities the kernel and a connected
  service declare. Keep provider-specific authentication, model routing and
  generation behaviour with those dependencies.
- **Ordinary local files:** outputs, style guidance, sources and revision
  metadata remain inspectable outside the App. Start with small manifests
  and reuse existing collections and kernel functions.
- **Evidence survives transformation:** every output links back to its
  source records. Session claims remain reported claims unless independently
  checked.

## Testing through every phase

The [acceptance plan](docs/testing-plan.md) specifies the three-mode and
four-host matrix, named feature cases, existing gaps, live checks and the
evidence required to mark a promise complete. Build the local runner and
shared fixtures early; each phase contributes its acceptance checks as it
is implemented. During a feature, run its focused unit, contract/integration
and regression checks plus affected callers. Add E2E scenarios with the
feature; exercise selected boundary scenarios when needed. At the end, the
runner executes separate full-suite and full-E2E stages on the completed
candidate, plus explicitly enabled live acceptance, and collects one report.
Required skipped/blocked checks remain incomplete.

The local harness separates native `suites` from the installer/host/platform
`matrix`; `full` includes both plus the packaged/live gates. Named feature checks
are for iteration. Shared verified Core/browser fixtures, bounded check workers
and per-test/setup timing reduce repeated work without dropping final coverage.

## 1. Complete source and host compatibility

- [x] Add Codex CLI as a session source.
- [x] Complete Codex skills installation in both installers, including
  project installs, upgrades, verification and removal.
- [ ] Verify the installed skills are discoverable by all four chosen hosts.
- [x] Record agent versions through discovery, the index and cached reads;
  warn when a session was written by an untested version (#1).
- [ ] Keep the tested-version declarations and synthetic format fixtures in
  step with what each reader actually supports.
- [x] Protect every source store from output writes; keep Codex rollouts
  read-only alongside OpenCode's database.

**Codex installation decision selected and implemented:** Codex 0.162 reads
`~/.agents/skills` and project `.agents/skills`; `~/.codex/skills` is a
deprecated fallback. `codex` is an alias of `agents`, normalised to one
installation/receipt in both installers; upgrades/removal use the same alias.

**Complete when:** a person can use sessions from all four sources and run
the Bundle in each host, with accurate compatibility notices and isolated
installer checks.

## 2. Strengthen Core retrieval and usage data

- [x] Add text search for OpenCode's stored session messages and parts.
- [ ] Rank cross-session results deterministically, with useful snippets
  and links to the matching evidence records.
- [ ] Make scope, pagination, clipping and source-version warnings consistent
  across listing, search and record reads.
- [x] Aggregate recorded usage by project, period, model and harness for the
  App's dashboard. Distinguish missing usage/cost data from zero.
- [x] Expose recorded model-call activity intervals for digests; a session's wall-clock
  span is not a measurement of hours worked.

**Complete when:** all four stores are searchable through the same interface,
and project/week summaries reconcile with their underlying recorded usage.

## 3. Expose Core as MCP tools

- [x] Implement `midden mcp` over stdio: list sessions, search sessions,
  read evidence, collect sources and verify quotes.
- [x] Preserve Core's exact-source identifiers, bounded output, read-only
  stores and destination protections in the MCP contracts.
- [x] Document and check host setup for the four chosen harnesses.
- [x] Connect the App assistant to the same tools through the kernel's MCP
  support, so evidence work uses structured inputs and results directly.

**Complete when:** the App assistant and an external MCP host can perform
the same cited investigation and collection workflow through the tools.

## 4. Build the shared content foundation

- [x] Create an editable default style file: voice, audience, tone,
  terminology, examples and words to prefer or avoid. Preserve edits on
  upgrade.
- [ ] Let a skill develop style guidance from selected writing samples or
  use a team's existing style guide. A useful default works before samples
  are supplied.
- [ ] Add **one source, many outputs**: reuse one investigation/collection
  for several deliverables, keeping shared evidence and format-specific
  revisions together.
- [x] Add a deterministic **share-safe Core command** for credentials,
  emails, hostnames, private paths and names the person configures. Report
  locations and reasons with actionable fixes, without echoing secret values.
- [x] Make every skill run the check after its last output change and before
  delivery, including scans of exported evidence packs.
- [ ] Give each deliverable a consistent sources appendix and checkable
  evidence pack, including marked gaps, redactions and unverified claims.
- [x] Apply the shared foundation to the existing investigation, article,
  presentation and long-form skills.

**Complete when:** the same source collection produces several outputs in
the chosen voice, with traceable citations and a final share-safe report.

## 5. Add creation, discovery and learning outcomes

- [ ] **Short form:** threads, LinkedIn posts, newsletters, release summaries,
  README sections and static-site-ready posts.
- [ ] **Reports:** status and client reports, release notes, handoffs,
  decision records and cited incident/postmortem write-ups.
- [ ] **Digests:** daily/weekly summaries, standup notes and activity-based
  timesheet drafts. Make the workflow usable interactively and as a scheduled
  job.
- [ ] **Teaching:** step-by-step tutorials with commands and checks, plus
  course outlines spanning several sessions. Build on the article skill's
  existing tutorial support.
- [ ] **Lessons and skill discovery:** identify repeated workflows,
  corrections, reversals and unproductive loops across selected sessions.
  Produce cited proposals for reusable skills and improvements to
  `AGENTS.md`/`CLAUDE.md`.
- [ ] A skill proposal describes its trigger, scope, procedure, evidence,
  failure cases and how to check success; it distinguishes a reusable
  practice from a one-off project fact and can become a draft `SKILL.md`.
- [x] Wire new skill folders through the release contract, both installers,
  the App and the installer/skill checks.

**Complete when:** a person can request each outcome from recorded work, and
repeated-session analysis yields a useful, evidence-backed skill or rule
proposal. All outcomes follow the same style, receipts and share-safe steps.

## 6. Add media and visual outputs

- [x] **Session replay:** Core exports selected prompts, tool calls and
  outputs as an asciinema recording, using recorded timing where available
  and explicitly described fallback timing otherwise. Playback displays the
  recorded commands; it does not execute them.
- [x] Render replay recordings to GIF and MP4 through local rendering tools.
- [ ] **Narrated video:** create slides, script and speaker notes; obtain
  speech from a supported harness/kernel service; pass the assets to the
  deterministic video pipeline. Record the integration's input/output
  contract before implementing its adapter.
- [ ] **Images:** covers and illustrations through a host or kernel service
  that declares image generation, keeping generated work distinct from
  original session evidence.
- [ ] **Diagrams:** Mermaid timelines and architecture diagrams grounded in
  the selected records, with assumptions labelled.
- [x] Record media-tool requirements and per-platform availability alongside
  the existing rendering dependencies.

**Complete when:** a collection can produce a playable replay, GIF/MP4,
narrated piece, illustration and diagram through the supported local and
provider paths, with understandable unavailable-capability errors.

## 7. Make the App a studio

- [x] **Outcome-first start:** choose article, thread, report/digest,
  tutorial, slides, lessons/skill proposal, replay or video; select sources;
  refine the result in chat.
- [x] **Project view:** a repository's sessions, source collections,
  deliverables, digests and lessons in one place.
- [ ] **Previews:** thread/newsletter preview, slide player, diagram
  rendering, audio/video players and accessible document previews.
- [x] **Revisions:** keep editable versions and compare outputs side by side,
  preserving their source links and the latest check results.
- [x] **Capabilities page:** display the chat, speech, image and video
  capabilities declared by the connected kernel services.
- [ ] **Voice input/output:** transcription into a request and spoken
  replies/readings through available services.
- [x] **Usage dashboard:** project/week/model summaries from Core's recorded
  usage data, with missing data clearly identified.
- [x] **Scheduled jobs:** configure recurring digests/reports through the
  kernel's scheduler, show run status and link delivered results into their
  project and conversation while the App runs.
- [x] Display the kernel's choice questions and send answers back.

**Complete when:** a person can move from outcome and sources to preview,
revision, checked evidence and a saved deliverable through the App, including
a scheduled digest and the available media/voice paths.

## 8. Prepare distribution and prove the whole build locally

- [ ] Add signing hooks and signature verification for supported platforms;
  record which signing identities are needed for actual signed artifacts.
- [ ] Prepare winget, Scoop and Homebrew package definitions and validate
  their install, upgrade and removal behaviour against local products.
- [ ] Improve Windows browser-test speed/reliability (#4); report wall time,
  bound waits and preserve failure evidence.
- [ ] Build one local readiness-check entry point that runs the Core, App
  with real kernel, MCP, web, release tooling, installer and skill/rendering
  checks, including the new content and media contracts.
- [ ] Prove all three delivery modes independently: a Core-only install,
  a Bundle install exercised in each of the four hosts, and the full App.
  Check the shared content workflows in both the Bundle and the App.
- [ ] Build all six platform targets. Run install/upgrade/verify/uninstall
  smoke checks on Windows and Linux in Docker, using disposable profiles.
  Record macOS execution checks as requiring a macOS machine or a later
  explicitly authorised CI run.
- [ ] Run a bounded, explicitly enabled live round with real models: each
  skill, multi-output creation, lessons/skill proposals, media capabilities,
  questions/approvals, Stop and replies delivered later.
- [ ] Produce one report tied to the source revision: results, durations,
  artifacts, measurable content checks, human quality review and anything
  blocked or not exercised.

**Final live dogfood on the completed build:** make "The Making of Midden"
from these sessions as an article, thread, slides and narrated piece using
common evidence. Also produce a weekly digest, a decision or postmortem
report, and a lessons-derived skill proposal. Check citations, rendered
outputs and share-safe findings; have a person judge the content. Focused
examples can inform individual features without repeating this full round.

**Complete when:** the local report demonstrates the implemented promises,
and dependencies or platform gaps are explicitly accounted for. Completion
of this plan does not itself authorise a release.

## Dependencies and decisions to resolve along the way

- Codex alias is selected; actual skill/model execution across all four hosts
  remains separate from the completed native configuration/discovery checks.
- Writing samples and a team report audience can refine defaults when
  supplied; they do not prevent building the default workflows.
- The local video composition contract is inspected/documented and its actual
  renderer adapter checked. Live speech/image/video generation still needs a
  working selected service, bounded profile and human review.
- Commit authorisation is required before packaging the current work as a
  reviewed source revision. The readiness driver never creates a commit.
- Some extension-backed models reject fields the kernel sends, including
  stream options and token/temperature settings. Raising upstream issues or
  testing the untried local gateway workaround remains an operator decision.
- Actual code signing and public package distribution need signing identities
  and a separate publishing instruction. Local preparation remains in scope.

## Local working conventions and later release boundary

- Work on feature branches and merge completed slices into local staging
  with `--no-ff`; retain the evidence for each slice.
- Use the requested commit identity when commits are explicitly requested.
  Fetch before a later authorised push; other sessions share the remotes.
- Long Go tests write output to files outside the checkout; tests and builds
  keep tracked inputs unchanged. Never print secrets.
- If a release is requested after the local build is accepted: use one CI
  dry run, then the agreed main merge and annotated tag flow. That is a
  separate action from the offline programme above.
