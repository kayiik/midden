# Shared creation workflow

Use this with every Midden skill, in the existing CLI harness and in the
App. Core stays model-free; your harness supplies interpretation, writing
and available generation tools. Prefer the corresponding Midden MCP tools
when offered, otherwise use Core's documented CLI with the host's shell.

An exploration is not an implicit request to create a file. Continue from the
person's latest intent, even if it differs from a starter or has no named
skill. Apply the delivery steps below only to work they actually requested.

## Voice and scope

Read `midden style show --json` before writing. It chooses an explicitly
selected style, `midden-style.md` in this work area, user-level
`~/.midden/style.md` (or the chosen state folder), then a useful default.
The person's explicit request wins over defaults. Preserve their edits.
`midden style init` creates a new editable work-area file; `--user` creates
the user-level version. Neither overwrites an existing file.

Use named writing samples or a team guide when supplied. Infer a proposed
voice from those examples, explain the choices and preserve source facts;
do not treat session transcripts as samples of the person's preferred prose.

## One investigation, several outputs

Inspect existing work and its collections first. Keep one shared `sources`
collection for the supporting and contrary records. A request for several
formats reuses that collection rather than repeating discovery or inventing
a different account for each format. Follow [sources.md](sources.md).

Keep each output independently editable and revise the requested file.
Before changing a delivered revision, retain its editable/rendered files
under a named `versions/` folder and create a receipt for that saved copy
against the shared pack. Then revise the working output. This keeps older
bytes inspectable rather than expecting an old checksum to match a new draft.
Store a small `deliverables.json` next to a multi-output set:

```json
{
  "schema": "midden.deliverables/v1",
  "sources": "sources",
  "outputs": [
    {"path": "article.md", "kind": "article", "receipt": "article.receipt.json"},
    {"path": "thread.md", "kind": "thread", "receipt": "thread.receipt.json"}
  ]
}
```

Only list files that actually exist. Paths are relative to this manifest.
Update it as requested outputs change; preserve sibling outputs and human
edits. State incomplete outputs instead of listing planned files as delivered.

On a return visit, reopen the actual current file (including the person's
edits), its source notes, and relevant original and newer session records.
A past AI summary is not a second witness. If a correction exists only in
another host's private chat, don't assume access: ask for the correction
or an explicitly saved note. Record the correction separately from raw
evidence when requested. Name any sibling outputs affected; don't silently
rewrite them. If no file is wanted, explain what changed in the conversation.
After a requested revision, compare the saved result with the previous
text and the requested change. If only the evidence or receipt changed,
say so. Do not describe unchanged prose as revised.
Check explicit word, item and slide limits against the actual result before
handing it back. If the limit applies to a card or paste-ready copy, keep
the evidence in separate notes rather than lengthening the copy.

When changing formats, recheck consequential claims against their records:
a request to verify something must not become "verified" in a shorter
version. Preserve the editable work, put trace details in accessible source
notes, and keep only decision-relevant caveats in the audience's copy.

## Receipts and sources appendices

Each output carries a Sources section linking the shared collection and the
exact supporting record notes. For media/binary artifacts, save a neighbouring
`ARTIFACT.sources.md` with those pointers and the inspected scope. Sources
appendices and receipts are separate from raw evidence.
When a verified collection travels with the work, point to its relative path
and the exact supporting records. Leave hashes and view metadata in the
machine-written records and receipts. Re-typing those values in your notes
can create a broken reference even when the receipt itself is valid.

After final artifact edits and rendering, create a receipt with the shared
pack, using a new sidecar path:

```text
midden receipt article.md --sources sources --out article.receipt.json --json
midden receipt verify article.receipt.json --json
```

A receipt verifies artifact bytes and collection integrity, not the truth
of claims, valid quotations or privacy. Check quotes through collection
verification too. After a revision, use a fresh name such as
`article.r2.receipt.json` and identify it as current. Do not delete the old
receipt to get around a no-overwrite refusal. If you cannot complete the
new check, say that the previous receipt does not verify the revised file.
Keep the artifact, sidecar and referenced evidence pack together on delivery.
Reopen the saved bytes before handing them over. Check for broken headings,
stray model/tool delimiters, and content spliced onto the wrong paragraph.
Fix the affected draft and recheck; do not globally strip text that might be
intentional. When asked for short copy to paste, provide the copy inline
as well as the requested saved file. For a longer artifact give its usable
local reference and what is checked, not a transcript of the build.

## Last step: share-safe check

After every final write, render, receipt and manifest update, run:

```text
midden share-safe article.md article.receipt.json sources --json
```

Use the actual output paths, appendices and shared evidence pack. The report
contains location, category and suggested fixes, never candidate values.
Exit status 1 with JSON is a review verdict, not an empty result. Page with
`--offset` if `next_offset` is present. Resolve credential/private-detail
findings by revising the output or refining its selected evidence, then
recheck. Keep original session stores and existing collections intact.

The person can configure `midden-share-safe.json` in this work area or
`share-safe.json` in their state folder. It holds `private_names` and explicit
`allowed_hosts`, `allowed_emails`, `allowed_paths` for intended public examples.
Never add an allow entry merely to make a failing check pass; credentials
cannot be allowed through these lists.

An `embedded_media` finding calls for visual review, not credential removal.
Only after inspecting the image may the person acknowledge that exact data
URI by adding its `image_uri_sha256` to `reviewed_image_uri_sha256` in the
policy. Do not approve images on the person's behalf.

Uninspected binary media, inaccessible files or scan limits remain explicit
review gaps. Report them; a pattern check is not an all-purpose clearance.
Reopen delivered files and report the final check result and remaining gaps.
For a chat-only answer with an explicit no-files boundary, honour it and
state that the file-based publication check did not run.
