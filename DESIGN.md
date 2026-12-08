---
name: Midden
description: A paper-and-green workspace for recorded evidence and ordinary editable files.
colors:
  green: "#265c49"
  green-hover: "#194632"
  green-soft: "#e6efe9"
  positive-line: "#b9d3c5"
  paper: "#fffefa"
  white: "#fff"
  rail: "#fbfbf6"
  soft: "#f4f6f1"
  ink: "#1f2a24"
  muted: "#5d6b63"
  line: "#dfe3dc"
  field-line: "#b9c7bb"
  row-line: "#eef0ea"
  hover: "#eaf0e8"
  hover-line: "#a2b2a4"
  amber: "#b7791f"
  warn-bg: "#fdf3dc"
  warn-ink: "#7a5512"
  warn-line: "#ecd39b"
  error-bg: "#fff0e9"
  error-ink: "#8a3526"
  error-line: "#e5b9a9"
typography:
  route-heading:
    fontFamily: "Georgia, serif"
    fontSize: "1.5rem"
    fontWeight: 400
    lineHeight: 1.3
  section-heading:
    fontFamily: '"Segoe UI", system-ui, sans-serif'
    fontSize: "1rem"
    fontWeight: 650
    lineHeight: 1.5
  body:
    fontFamily: '"Segoe UI", system-ui, sans-serif'
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.5
  studio-label:
    fontFamily: '"Segoe UI", system-ui, sans-serif'
    fontSize: ".9rem"
    fontWeight: 600
    lineHeight: 1.5
  supporting:
    fontFamily: '"Segoe UI", system-ui, sans-serif'
    fontSize: ".88rem"
    fontWeight: 400
    lineHeight: 1.5
  metadata:
    fontFamily: '"Segoe UI", system-ui, sans-serif'
    fontSize: ".82rem"
    fontWeight: 400
    lineHeight: 1.5
  code:
    fontFamily: 'ui-monospace, "Cascadia Code", Consolas, monospace'
    fontSize: ".86rem"
    fontWeight: 400
    lineHeight: 1.6
rounded:
  inline: "5px"
  preview: "7px"
  field: "8px"
  button: "9px"
  card: "10px"
  question: "12px"
  dialog: "14px"
  pill: "999px"
spacing:
  "4": "4px"
  "6": "6px"
  "8": "8px"
  "10": "10px"
  "12": "12px"
  "14": "14px"
  "16": "16px"
  "18": "18px"
  "22": "22px"
  "24": "24px"
components:
  button-primary:
    backgroundColor: "{colors.green}"
    textColor: "{colors.white}"
    rounded: "{rounded.button}"
    padding: "8px 14px"
  button-primary-hover:
    backgroundColor: "{colors.green-hover}"
  button-default:
    backgroundColor: "{colors.white}"
    rounded: "{rounded.button}"
    padding: "8px 14px"
  button-default-hover:
    backgroundColor: "{colors.hover}"
  button-compact:
    padding: "3px 10px"
  button-link:
    backgroundColor: "transparent"
    textColor: "{colors.green}"
    rounded: "{rounded.button}"
    padding: "3px 6px"
  button-link-hover:
    backgroundColor: "{colors.green-soft}"
  button-danger:
    textColor: "#923b2d"
  studio-input:
    backgroundColor: "{colors.white}"
    textColor: "{colors.muted}"
    rounded: "{rounded.field}"
    padding: "8px 10px"
  nav-item:
    textColor: "{colors.ink}"
    rounded: "{rounded.field}"
    padding: "9px 12px"
  nav-current:
    backgroundColor: "{colors.green-soft}"
    textColor: "{colors.green}"
  chip:
    backgroundColor: "{colors.white}"
    textColor: "{colors.ink}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  chip-ok:
    backgroundColor: "{colors.green-soft}"
    textColor: "{colors.green}"
  chip-warn:
    backgroundColor: "{colors.warn-bg}"
    textColor: "{colors.warn-ink}"
  card:
    backgroundColor: "{colors.white}"
    textColor: "{colors.ink}"
    rounded: "{rounded.card}"
    padding: "14px"
  dialog:
    backgroundColor: "{colors.paper}"
    textColor: "{colors.ink}"
    rounded: "{rounded.dialog}"
    padding: "22px"
  comparison-source:
    typography: "{typography.code}"
    padding: "12px"
---

# Design System: Midden

## Overview

**Creative North Star: "Ordinary-file workspace"**

Midden's incumbent interface is a quiet paper-and-green workspace: recorded evidence, editable outputs and their provenance carry the emphasis. Warm paper, dark green actions, serif route headings and a local system body stack give the application a practical, familiar character. This is an established-system extension; the existing identity remains the authority.

The shell is compact and the work area is predominantly flat. Labelled native controls, direct file links, light dividers and readable lists and tables provide structure. Space opens around a short form or an artifact rather than around decorative imagery. Preserve the ordinary-file model and the existing flat vanilla-JavaScript modules and Go service structure when extending the interface.

**Key Characteristics:**
- Paper surfaces with a restrained green interaction vocabulary.
- Serif orientation headings paired with system text and monospace evidence.
- Native, explicitly labelled controls and visible keyboard focus.
- Flat sections, local scrolling and inspectable ordinary files.

### Authority and evidence boundary

This record is extracted from `apps/midden-ui/web/style.css`, `index.html`, `app.js` and `web/js/{components,studio,outcomes,project,usage,capabilities,jobs,revisions}.js`. `PRODUCT.md` supplies durable constraints; `.impeccable/surfaces/apps-midden-ui-web-index-html.md` retains route strategy and the confirmed extension direction. The App baseline in `apps/midden-ui/go.mod` is Go 1.26.9 with Compa v0.0.3.

Visual evidence inspected comprises twelve current captures: Create/studio, Project, Usage, Capabilities, Jobs and revision comparison at desktop (1440 × 960) and mobile (390 × 844), plus incumbent desktop and mobile-chat references. `apps/midden-ui/webtest/test_studio_review.py` identifies the synthetic fixtures and capture procedure. Comparison captures intentionally show an internally scrolled work area. These captures are review evidence, not shipping assets; this extension added no shipping rasters.

The supplied fresh finish disposition is **ship within the seven App-studio fixes**: conversation context isolation and sending-conversation acknowledgement handling; stale file-check invalidation; route scroll/focus; local voice feedback; stable job-control focus including delivery links; accessible usage overflow; and wrapped fingerprints. The handoff reports passing functional studio-web/shell/draft tests, real Core/service/snapshot tests and real-kernel scheduled report delivery. This documentation pass does not rerun those tests. That evidence does not establish full roadmap readiness or live-generation acceptance.

### Known drift excluded from the system

The prior, single manual detector pass reported tiny Conversation/old-skill eyebrows, inherited undersized footer text (reported at 11.52px), an advisory stripe and thick quote/blockquote borders. These remain inherited drift: they are neither repaired here nor exported as reusable typography or decorative patterns. The paper palette, structural dividers and genuine amber focus outline remain incumbent system features.

## Colors

The palette combines warm near-whites and green-grey text with dark green interaction and distinct functional warning/error colours. The frontmatter owns exact primitive values; names below explain their use.

### Primary

- **Workspace Green** (`green`): primary actions, links, the brand wordmark, current navigation and positive text.
- **Pressed-depth Green** (`green-hover`): the existing primary-button hover fill; it is a state colour, not a new accent.
- **Soft Green** (`green-soft`): current navigation, attached-context chips, positive chips and feedback backgrounds.
- **Positive Border** (`positive-line`): the light green edge used by positive chips and banners.

### Secondary

These are functional states, not additional decorative palettes.

- **Focus Amber** (`amber`): the visible keyboard outline.
- **Warning Paper / Ink / Line** (`warn-bg`, `warn-ink`, `warn-line`): warning chips and related caution states.
- **Error Paper / Ink / Line** (`error-bg`, `error-ink`, `error-line`): inline errors and setup feedback. Destructive buttons retain their own incumbent rust text and border treatment.

### Neutral

- **Paper** (`paper`): the application, top bar, footer and dialog canvas.
- **White** (`white`): controls, cards and file-preview containers.
- **Rail Paper** (`rail`): the navigation background.
- **Soft Surface** (`soft`): muted grouping, context previews and navigation hover.
- **Green-black Ink** (`ink`) and **Muted Green-grey** (`muted`): primary content and supporting labels or metadata.
- **Divider / Field / Row Lines** (`line`, `field-line`, `row-line`): light structural separation, control edges and table/list rules.
- **Hover Wash / Edge** (`hover`, `hover-line`): default-button hover and the inherited scrollbar colour.

**The State in Words Rule.** Pair state colour with a label or nearby explanation; green alone never establishes successful generation, execution or verification.

The sidecar's eight-step OKLCH tonal ramps are generated swatch-panel aids. They are not additional implemented UI tokens or approved substitutes for the frontmatter colours.

## Typography

**Route-heading font:** Georgia, with the generic serif fallback. **Body font:** Segoe UI, then system-ui and sans-serif. **Evidence/code font:** ui-monospace, then Cascadia Code, Consolas and monospace. These are local stacks; the App does not depend on a downloaded webfont.

The root is (15px / 1.5). The hierarchy uses explicit sizes rather than a mathematical ratio:

| Role | Frontmatter token | Application |
| --- | --- | --- |
| Route heading | `route-heading` | Regular serif page orientation, with natural wrapping. |
| Section heading | `section-heading` | Semibold system text for working sections. |
| Body | `body` | Ordinary prose and base control text; controls may inherit their surrounding field size. |
| Studio label | `studio-label` | Visible semibold labels above studio inputs. |
| Supporting text | `supporting` | Route descriptions beneath the heading. |
| Metadata | `metadata` | Muted supporting facts and helper text. |
| Code | `code` | Plain source, receipts and comparison content. |

The assistant's conversation title is an incumbent operational exception: semibold system text (1.1rem / 1.3), reduced to (1rem) at the narrow breakpoint. Its welcome heading is serif and fluid (`clamp(2rem, 3vw, 2.9rem)`). Conversation prose uses a more open line height (1.7); file Markdown uses (1.65). Do not promote the inherited tiny eyebrows or footer sizing into the reusable type ramp.

**The Serif for Orientation Rule.** Keep serif route headings and system-text working sections; retain the existing conversation-title exception rather than making every heading a display treatment.

## Layout

- **Viewport shell:** the body fills the viewport using the dynamic viewport height fallback. The top bar and footer remain outside the scrollable main work area. Desktop navigation occupies a fixed rail (190px); the content track is `minmax(0, 1fr)`.
- **Working insets:** the desktop top bar uses (10px 18px), main uses (18px 22px), and common cards use (14px). Rows commonly gap by (8px), stacks by (12px), and paired studio fields or comparisons by (16px). The extracted spacing values are an incumbent vocabulary, not a strict eight-point grid.
- **Readable working widths:** studio forms and reports stop at (72ch). Revision field controls stop at (64ch). Ordinary sections can span the available work area; do not place every section in a card.
- **Secondary columns:** shared split views use a flexible content column and a support column (360px); files use a file rail (300px). Assistant conversations use a separate internal rail (250px).
- **At or below 1200px:** the shared support column becomes (300px), and the assistant rail becomes (215px).
- **At or below 960px:** the main rail becomes a horizontal, locally scrollable navigation row. The top bar wraps, main padding becomes (12px), split views and paired fields become one column, and comparisons stack. Assistant conversation navigation moves above the chat; the old skill list is hidden. Native input/select text becomes (16px).
- **Contained overflow:** general studio tables retain a minimum width (640px); the usage table retains (900px). Their labelled, keyboard-focusable containers scroll independently. A narrow-screen usage hint explains how to reach the remaining columns. The page itself stays within the viewport.
- **Artifact inspection:** ordinary previews and comparison source panes have bounded heights (52dvh), expanded previews use (72dvh), and long paths and fingerprints wrap. Local scrolling is intentional, including the supplied comparison captures.

Changing routes resets main scroll when the route name changes, brings the current navigation item into view and transfers focus to main without another scroll. A deliberate handoff to the assistant focuses the enabled composer instead. Preserve these behaviours when adding a route.

## Elevation & Depth

Ordinary work surfaces are flat: paper/white/soft tonal layers, whitespace and light rules distinguish regions. Buttons change fill and border colour on hover; they do not lift. Selected source collections use a soft selection ring, not an ambient card shadow.

The existing modal exception is a broad dialog shadow (`0 22px 80px #152b3033`) with a dim backdrop (`#1c2c2a80`). The selected-collection ring is (`0 0 0 2px var(--green-soft)`). Exact shadow and motion extensions live in `.impeccable/design.json` because they do not fit the frontmatter component-property schema.

**The Flat at Rest Rule.** Separate ordinary surfaces with tone, whitespace and one-pixel rules; reserve the existing modal shadow for dialogs.

Motion is limited to button background/border transitions (.12s), enabled only under `prefers-reduced-motion: no-preference`. No motion is required to understand an operation or state.

## Shapes

Edges are gently rounded and functional. Fields, navigation items and banners use the field radius (8px); ordinary buttons use (9px); cards, file panes and preview containers use (10px). Preview/code-related surfaces also carry the smaller incumbent radii (5px and 7px). Question cards use (12px), dialogs use (14px), and chips/workspace pills use the full pill radius (999px).

Most boundaries are one-pixel strokes. Comparison source panes remain simple rectangular bordered blocks; not every rectangle must acquire a rounded card treatment. The person's chat message retains its asymmetric (12px 12px 3px 12px) bubble, while assistant replies sit directly on paper. Decorative quotation stripes recorded in the drift note are not a pattern for new containers.

## Components

### Buttons

Plain-language, native buttons carry the action hierarchy. Standard buttons have a minimum height (44px), light borders and the button radius. Primary buttons use green with white text; ordinary secondary buttons remain white; link buttons use green text on a transparent surface. The danger treatment uses rust text and an understated rust border.

Hover follows the frontmatter variants; focus uses the global amber outline (3px with a 2px offset). Disabled controls retain the incumbent opacity (.55) and disabled cursor. Compact buttons use a smaller minimum height (32px) and type (.85rem); they are an existing dense-control variant, not evidence that every control has a 44px target. Only background and border colour transition.

### Native fields

Visible labels sit above native inputs, selects and vertically resizable textareas. The shared field builder supplies an explicit accessible name and associates helper text through `aria-describedby`. Studio fields have a gap (6px), and studio input/select controls have a minimum height (44px); general inherited fields use (38px). Keep actual editable values distinct from placeholder hints.

Textareas keep their native editing behaviour; the assistant composer uses Enter for a newline and Ctrl/Cmd + Enter to send. Preparing an outcome saves a draft in a fresh conversation for review before sending.

### Navigation

The desktop rail and narrow horizontal row use ordinary links. The current route has a soft-green background, green text, semibold weight and `aria-current="page"`. Hover is a soft neutral wash. Keep all destinations available through local horizontal scrolling at the narrow breakpoint and keep the selected destination in view.

### Chips, cards and sections

Chips are compact bordered pills: neutral by default, soft green for positive/attached context, warning paper for caution. They carry readable state text. Workspace/model pills may truncate; file identity and comparison fingerprints must remain inspectable.

Cards are white, lightly bordered and flat, with the card radius and inset. Many studio sections are intentionally unboxed and separated by a top rule, spacing and a section heading. Empty states use a dashed light border and an actionable explanation. Preserve both forms rather than forcing a universal card grid.

### Feedback and dialogs

Loading and result messages appear near the action using status text; errors use the existing inline error surface and `role="alert"`. Voice transcription and speech have separate local polite-live status regions. A visible acknowledgement must describe what happened, including a missing model, empty transcript, stopped recording or ready audio.

File expansion and shared modals use native `dialog`, a named heading and an explicit close control. Preserve its viewport-bounded size, scrollable contents, backdrop and modal-only shadow. Artifact imagery and native media players display the user's saved work; review fixtures are not illustration assets.

### Tables and ordinary-file inspection

Use real tables for project/model/usage associations and job rows. Keep textual headings, light horizontal rules, right-aligned numeric values and tabular usage numerals. Retain explicit “Not recorded”, recorded zero, undated and partial states. Wider tables use named focusable scroll regions; narrowing the viewport does not remove usage columns.

Files remain ordinary workspace paths with read-only previews, source/download actions, receipts and revision controls. Comparisons show each filename, a wrapping SHA-256 fingerprint and focusable plain source panes, side by side on desktop and stacked when narrow. Source text is not executed by comparison. Changed files, evidence packs, receipts or comparison selections invalidate previous results visibly and discard stale comparisons.

### Conversation, voice and job interaction continuity

Drafts and selected context belong to a conversation within its workspace. Preparing a fresh conversation preserves the outgoing draft/context. A send acknowledgement clears only the context actually sent for that sending conversation; switching conversations while it completes must not erase the new conversation's context or draft.

Voice controls distinguish declared capability, connection readiness and actual request results. Reviewed transcription is appended to the draft; it is not automatically sent. Generated audio uses a labelled native player and a save link, with status located beside that operation.

Job forms retain labelled native schedule/delivery controls and an explicit save action. Refreshing job rows restores keyboard focus by job/action identity, including the delivery-conversation link; when the focused action disappears, focus falls back to Refresh jobs. Polling does not replace a focused delivery select. “Queued” is an acknowledgement, not a claim of delivered output.

## Do's and Don'ts

### Do:

- Do extend the paper/green palette, Georgia route headings and local system body stack.
- Do use labelled native controls, visible focus and nearby textual status.
- Do keep workspace paths, receipts, missing values and partial evidence readable.
- Do preserve per-conversation drafts and context through preparation, sending and navigation.
- Do contain wide tables in named, keyboard-focusable scroll regions and wrap long fingerprints.
- Do keep new UI in the existing flat JavaScript modules and Go service structure.

### Don't:

- Don't replace the incumbent interface with a new visual identity during an extension.
- Don't use colour alone to imply readiness, successful execution or verification.
- Don't turn missing usage into zero, or treat recorded usage as hours worked.
- Don't keep a check or comparison looking current after its files or inputs change.
- Don't reuse the inherited tiny eyebrows, undersized footer, advisory stripe or thick quotation borders as design-system patterns.
- Don't turn synthetic captures, declared capabilities or the scoped ship verdict into whole-product or live-generation acceptance.
