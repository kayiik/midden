# Shared media contracts

## Replay

`midden replay --collection sources --out replay.cast --json` exports
asciinema v2 without requiring asciinema/agg. `--view` or exact
`--tool`/`--session` selects another retained source. `--record` selects exact
retained windows. `.gif` and `.mp4` use local FFmpeg plus a monospace font
(`--font` when necessary); GIF/MP4 are 1376×768 at 20 fps.

Retain `OUTPUT.replay.json`, the bounded-selection warnings and source IDs.
Recorded positive gaps are clamped to 200 ms–2 s; missing/reversed timestamps
and continued pages use 200 ms, with a final one-second hold. Playback shows
recorded commands without executing them. Long records are paginated. Core
refuses existing files, source-store writes and over-budget selections.

## Narrated video

The authoring host supplies real speech and rendered slide clips. Author a
portable `video.json` next to those assets, with this minimal shape:

```json
{
  "schema": "midden.narrated-video/v1",
  "sources": "sources",
  "audio": "narration.wav",
  "slides": [{
    "id": "opening", "video": "assets/opening.mp4",
    "in_seconds": 0, "out_seconds": 4,
    "script": "The source reports a correction.",
    "notes": "Explain the evidence and remaining uncertainty.",
    "records": ["EXACT_RETAINED_RECORD_ID"]
  }]
}
```

Paths are project-relative and stay within this directory, including resolved
links. Use a verified collection and 1–16 supporting record IDs per slide.
Keep 1–32 video segments and at most ten minutes. A still image is not a
timed segment; render it to video first. Narration must cover the timeline
within 100 ms. Audio/video files are checked with local `ffprobe`.

```text
midden video plan video.json --out request.json --video-out final.mp4 --json
midden video render video.json --pipeline TOOLKIT_EXECUTABLE --out final.mp4 --json
```

The selected executable must implement `tools describe video_compose` and
`tools run video_compose --input REQUEST.json`. Description is an `ok:true`
envelope whose `result` explicitly declares `network:false`,
`may_charge:false`, `external_write:true`, plus request/result schemas.
The run request is `operation:"compose"`, `edit_decisions.render_runtime:
"ffmpeg"`, ordered `cuts` with `id`, local `source`, `in_seconds`,
`out_seconds`, `audio_path`, `output_path` and `timeout_seconds:110`.
Response is one JSON `ok/result/error/warnings/execution` envelope.

The adapter stages bounded local files privately, invokes argv without a
shell and validates the returned **1920×1080, 30fps, H.264/AAC** file before
copying it to a new destination. It does not configure providers, install
dependencies or generate speech. Keep `OUTPUT.video.json`, editable assets
and the final receipt. Script text, actual spoken words and visual quality
still need review.

## Image and diagram requirements

Image creation requires a declared image-generation tool; record its model
and saved file. Decode and inspect the image, and distinguish generated
illustration from recorded evidence. Missing tools retain the brief/prompt
and report a capability gap.

Mermaid needs an available local renderer (for example a locally installed
Mermaid CLI) or a declared host renderer. Keep `.mmd` plus `.svg`/`.png` and
source notes. Use strict security, no embedded HTML/executable links and a
font covering the text; verify parsing, readable layout and assumptions.
The `templates/mermaid.json` config in the media skill sets strict security
and disables HTML labels. The adjacent `render_diagram.mjs` adapter uses the
installed Mermaid CLI package's public rendering API:

```text
node RENDERER_ADAPTER --input diagram.mmd --out diagram.svg --config MERMAID_CONFIG_JSON --mermaid-cli MERMAID_CLI_JS --browser LOCAL_BROWSER
```

`LOCAL_BROWSER` names an already-installed Chromium executable. Resolve the
adapter/config beside the installed media skill; keep rendering local and
use a fresh output path. The adapter has deadlines and exclusive output.
Its fixture-browser switch is for disposable synthetic container checks.
Core does not fetch renderers or remote assets. Platform availability is
what the actual renderer check proves, not a cross-compilation claim.

Apply [creation.md](creation.md) last: receipts first, then `midden share-safe`
on final text/sidecars/evidence, plus visual and listening review for binary
media that the scanner cannot inspect.
