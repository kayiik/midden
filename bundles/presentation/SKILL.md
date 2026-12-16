---
name: midden-presentation
description: Use when an operator wants a talk, slide deck, briefing, presentation revision, or a specifically requested PDF or PowerPoint presentation from existing work or evidence.
---

# Deliver a presentation the audience can use

Deliver editable source and the requested artifact; default to self-contained
HTML. Discovery-only requests use investigation.

Read the shared [source guide](../midden-shared/sources.md) and
[dependency guide](../midden-shared/dependencies.md).

## Shape the talk around intent

Use the requested audience, duration, purpose, and format. Inspect existing
decks, notes, and collections; revise the agreed files.

Ground claims in core reads, including later outcomes and reversals. Map factual
slides to supporting records, not just an
illustration. Collect exact claim, outcome/context, and asset record IDs together
with `--assets`. Reuse existing collections; collect/merge additions into new
outputs rather than deleting `sources`. Source notes retain full identifiers
or explicit collection pointers. An inspected success report remains reported.
Keep notes separate from raw evidence, and open assets before selecting them.
Distinguish an explanation the agent corrected from a change to the product
itself. Do not turn "we misunderstood it" into "it used to work that way".

Use one point per slide, readable text, accessible local visuals, and notes for
detail. When turning a prior finding into a slide, compare its strongest
statement to the original record. Do not turn a proposed or requested check
into a confirmed result. Put full technical locators in the source notes.
Keep those notes in a companion file, not in an improvised slide CSS class:
an ordinary Markdown block appears on screen. When space is tight, move
supporting detail to the notes rather than shrinking the audience's type.

## Render the actual slides

Author `slides.md` with one level-one heading per slide. Title metadata names the
browser document; the defaults add no automatic cover. Write an opening slide
explicitly when wanted, optionally using `{.title}` styling, and count it in the
requested total. Use reviewed local media and system fonts.

Replace `PRESENTATION_DEFAULTS` with the quoted absolute path to
[templates/html.yaml](templates/html.yaml). Run Pandoc directly. For example,
from the workspace with the editable source in `talk`:

```text
pandoc --defaults PRESENTATION_DEFAULTS --resource-path=talk talk/slides.md --output talk/slides.html
```

Use this shipped rendering path instead of writing a new slide runtime for
each talk. Use workspace-relative input, output and resource paths. If the
host denies rendering, do not retry through another shell or substitute
handwritten HTML. Retain the editable source and report what remains.
Actually navigate the final deck from first slide to last. If
the renderer or viewer is unavailable, give the editable draft and say
which part is unfinished; a file named `slides.html` is not that proof.

Use the [HTML inspector](../midden-shared/html-inspection.md) with its scoped
Playwright interpreter. Set `--expected-slides` from the request. For a five-slide
brief, replace `INSPECTOR` with the helper's absolute path and run:

```text
python INSPECTOR slides.html --mode slides --expected-slides 5 --out inspection
```

The inspector counts every rendered slide and fails a mismatch while retaining
the screenshots and report. Without Python Playwright, take one screenshot per
slide with a browser alone, as the inspection guide shows, and count them.

**Open every screenshot with an image-viewing tool.** Check readability,
clipping, visuals, citations, and the conclusion. HTML/CSS/report text alone is
not visual inspection; label layout unchecked when images cannot be viewed.
After edits, rerender the same target and capture/view a fresh set.

For requested PDF, use an available browser print capability and inspect every
page, count, clipping, and links. For requested PowerPoint, use a `pptx` writer
and inspect layout, media, count, and requested editability in a compatible
viewer or converter. An extension or ZIP signature alone is not verification.

## Deliver a workspace bundle

The chosen working-project/workspace directory holds these delivery slots:

| Slot | Artifact |
|---|---|
| Editable source | `slides.md` and any useful notes |
| Requested format | The rendered HTML, PDF, or PowerPoint file |
| Factual support | Durable source collection or complete pointers, mapped to factual slides |
| Inspection | Report, rendered screenshots, and the scope actually viewed or still unchecked |

Reopen final files there and return their paths. Session temp is scratch, not the
sole final home. Label incomplete scope or unavailable format checks. Publication
remains separate from local delivery.

Follow the shared [creation workflow](../midden-shared/creation.md): load the
active style, reuse the collection for other requested formats, include
source notes and receipts for editable/rendered outputs, and run
`midden share-safe` after the last render and file update.
