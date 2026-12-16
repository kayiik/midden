---
name: midden-report
description: Use for daily or weekly digests, standups, status or client reports, release notes, decision records, postmortems, handoffs or activity-based timesheet drafts from recorded sessions.
---

# Report what the records actually establish

Read the shared [sources](../midden-shared/sources.md) and
[creation workflow](../midden-shared/creation.md). Load the person's style;
identify the audience, project/time scope and expected format. Default to
an editable Markdown report, using available renderers for requested formats.

Inventory and search all chosen harnesses within that scope. Read later
results, corrections and contradictory records before assigning an outcome.
Collect the support once and keep observations separate from interpretation.

- Digest/standup/status: group meaningful completed work, work in progress,
  blockers, decisions and next steps. Attribute reported successes as reported.
- Client report: explain impact and unresolved questions in the reader's
  vocabulary; remove unnecessary internal names and implementation detail.
- Release notes: distinguish implementation, validation, release and deployment;
  a local change or passing check does not prove publication.
- Decision record: context, real alternatives, decision, evidence, trade-offs
  and conditions for revisiting it.
- Postmortem: cited timeline, observed effects, contributing conditions,
  corrections and testable follow-ups. Avoid an invented root cause or blame.
- Handoff: current state, exact useful evidence, unfinished work, constraints
  and the next concrete action.
- Timesheet draft: recorded activity and uncertainty. A session's open span
  is not hours worked; overlapping sessions are not additive labour time.

Use `midden usage summary --json` when recorded usage matters. Respect its
call-time/UTC-week basis, scan limits, undated bucket and missing costs;
never turn a missing cost into zero or convert credits to dollars by guessing.
For a timesheet/activity draft, `midden usage activity --json` groups actual
recorded call timestamps with an explicit gap threshold and source-session
pointers. Treat each observed span as a recorded signal, not uninterrupted
attention or labour; undated calls cannot be assigned a working period.

The same digest can be scheduled through the harness/kernel's declared job
capability when requested. Set the actual project, period, output and delivery
target. Verify the job exists and state its runtime requirements; writing a
schedule description alone is not configuring a job.

For a short update intended to be pasted, return the actual text in the
conversation. If also asked to update a file, reopen the saved version and
deliver the same copy; a path alone is not the update.

Save, reopen and check the requested report, source notes and rendering.
For a saved report, verify each quoted passage against its collected record
with `midden collection verify PACK --record ID --quote WORDS --json` or
`midden_quote_check`. If you change the wording or punctuation, paraphrase
without quotation marks. A receipt cannot do this check.
Create its receipt and run `midden share-safe` on final deliverables and the
shared pack last. Return paths, evidence coverage and unresolved gaps.
