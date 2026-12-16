# Replays and media

## Evidence replay

Core exports selected recorded prompts, tool calls and outputs. Playback
displays recorded commands; it never executes them or calls a model.

```text
midden replay --collection sources --out work.cast --json
midden replay --view VIEW_ID --record RECORD_ID --out excerpt.cast --json
midden replay --tool codex --session SESSION_ID --out session.cast --json
midden replay --collection sources --out work.gif --json
midden replay --collection sources --out work.mp4 --json
```

Choose one collection, pinned view or exact tool/session. Collections are
verified before use. Views retain their original bounded source selection;
opening a session samples at most 120 records by default (`--limit 1..200`),
with tool records included and 2,000 characters per source window
(`--chars 80..8192`). Use focused views/collections to choose other windows.
`--record` selects exact retained IDs. Omitted or clipped material is marked
`partial`; a replay is not a claim of complete session inspection.

All formats also save `OUTPUT.replay.json`: selected record IDs, source
digests, collection digest or view ID, source warnings and timing rules.
Asciinema embeds this metadata in its header. Keep the sidecar with GIF/MP4;
use a normal artifact receipt to bind delivered bytes to the evidence pack.
Neither output nor sidecar may already exist or live inside a source store
or the selected evidence pack.

Timing is deliberately normalised: preserve record order, clamp recorded
positive gaps to 200 ms–2 s, and use 200 ms for missing/reversed timestamps
and continued pages. Hold the last frame for one second. A collection's
order is its canonical recorded-time order, not recovered terminal input.
Long records become continued pages instead of silently losing their first
lines. Exports are bounded to 2 MiB of text and 600 screens; narrow the
selection if these limits are reached. GIF/MP4 rendering has a tighter
200-screen limit; a longer selection can still be exported as a cast.

Original terminal control/clipboard sequences are removed and recognisable
credentials filtered. This does not remove all private facts. Run
`midden share-safe` on the cast, metadata, appendices and exported evidence
after the final write; GIF/MP4 still need visual review because the text
scanner does not inspect binary frames.

## Local tools

| Output | Requirements | Locally verified platforms |
|---|---|---|
| `.cast` | Core only; an asciinema v2-compatible player for playback | Export is platform-independent; player playback is a separate check |
| `.gif` | FFmpeg with `drawtext`, `palettegen` and `paletteuse`; a local monospace font | Execution evidence is recorded by the local renderer checks |
| `.mp4` | FFmpeg with `drawtext` and `libx264`; a local monospace font | Execution evidence is recorded by the local renderer checks |

GIF/MP4 use a 1376×768 canvas at 20 fps; timing is quantised to frames.
Core uses a local system monospace font when found. `--font PATH.ttf`
selects one explicitly; use a font covering the selected text's glyphs.
No fonts, renderers or remote assets are fetched. Missing tools/fonts and
rendering errors retain the input evidence and report an actionable error.
Asciinema/agg are not required for Core's exports or FFmpeg rendering.

The focused `replay` group includes real GIF/MP4 decoding, dimensions,
frame progression and timing, plus CLI/MCP/source-immutability regressions.
`ffprobe` is a test prerequisite, not needed by the export command.

## Narrated pieces, illustrations and diagrams

The shared `midden-media` skill authors editable slides, script and speaker
notes, obtains speech/images only through declared host/kernel tools, and
keeps generated illustrations distinct from recorded assets. Mermaid sources
retain citations and labelled assumptions, and need a real local/host render.

`midden video plan VIDEO.json --out request.json --video-out final.mp4`
validates an evidence-linked `midden.narrated-video/v1` manifest and writes a
local composition request; a plan does not claim that clips/audio are valid.
`midden video render VIDEO.json --pipeline EXECUTABLE --out final.mp4`
stages and probes the media, invokes the selected local toolkit and verifies
its actual narrated output. See the [pipeline contract](media-pipeline.md)
for exact inputs, effects, bounds and output profile. Both keep
`OUTPUT.video.json`; normal artifact receipts bind final bytes to the pack.

Missing declared speech/image capability retains the authoring work and is
an explicit unavailable path. Local fixture tones/images prove rendering
contracts; successful real generation and content quality are separate live
and human acceptance evidence.

The local diagram boundary check uses the installed Mermaid CLI package's
public `renderMermaid` API through the shipped bounded adapter, with strict
config, Node 22.13+ and Chromium. Its final lane runs in the official pinned
Linux Playwright container. It renders SVG/PNG, checks labels and absence of
executable/HTML nodes, and decodes the PNG with FFmpeg. Renderer dependencies
are development/host prerequisites; Core does not fetch or bundle them.
