# Local narrated-video integration contract

This contract is recorded before the adapter. Core prepares evidence-linked
local assets; a configured deterministic video toolkit composes them. Speech,
illustrations and slide authoring belong to the host/kernel's declared tools.
Core neither generates speech nor contacts providers.

## Input document: `midden.narrated-video/v1`

All file paths are portable, project-relative paths below the manifest's
directory. Sources must be a verified Midden collection; every slide names
supporting retained record IDs. Unknown fields, missing references, remote
paths, directory escapes, non-finite/bad timings and over-budget assets fail.
The script and notes stay editable with the original assets.

```json
{
  "schema": "midden.narrated-video/v1",
  "sources": "sources",
  "audio": "narration.wav",
  "slides": [{
    "id": "opening",
    "video": "assets/opening.mp4",
    "in_seconds": 0,
    "out_seconds": 4,
    "script": "The recorded correction changed the approach.",
    "notes": "Explain the reported outcome; it was not independently reproduced.",
    "records": ["EXACT_RETAINED_RECORD_ID"]
  }]
}
```

Slides here are **rendered local video segments**, not image files that a
renderer might accidentally treat as one-frame clips. The host creates them
from the editable slide sources first. Up to 32 segments and ten minutes;
assets are bounded and copied into private staging before execution. Probe
segment durations and video streams, require narration covering the selected
timeline within 100 ms, and check that final output actually contains audio
and video with the expected duration. Missing speech leaves an explicit
incomplete piece, not a silent-video claim.

## Toolkit boundary

The operator explicitly supplies the executable; no provider-specific
executable name, URL, credentials or repository dependency is compiled in.
The protocol uses argv with no shell:

1. `EXECUTABLE tools describe video_compose` returns an `ok:true` envelope
   whose `result` explicitly declares `network:false`, `may_charge:false`,
   `external_write:true`, with request and result schemas.
2. `EXECUTABLE tools run video_compose --input REQUEST.json` consumes:

   ```json
   {
     "operation": "compose",
     "edit_decisions": {
       "render_runtime": "ffmpeg",
       "cuts": [{"id":"opening","source":"STAGED_LOCAL_VIDEO","in_seconds":0,"out_seconds":4}]
     },
     "audio_path": "STAGED_LOCAL_AUDIO",
     "output_path": "PRIVATE_STAGING/output.mp4",
     "timeout_seconds": 110
   }
   ```

3. stdout is one bounded JSON envelope: `ok`, optional `error` (code/message),
   `warnings`, `execution` and `result.output`. Exit status 0 alone is not
   success. Execution must retain the declared local/no-charge boundary.
4. This adapter profile normalises to **1920×1080, 30 fps, H.264/AAC**.
   Probe that profile rather than inferring it from the filename. Only after
   successful output checks is the new final file copied out exclusively.

Request/output schema and local FFmpeg composition were inspected in the
configured toolkit's implementation. The adapter targets this narrow
protocol, not the toolkit's model-backed tools or a general command runner.
Contract doubles check request and failure handling; a separately enabled
real-toolkit test is required to prove that integration. Fixture tones prove
audio transport and synchronisation, not real speech quality.

Keep the manifest, editable slides/script/notes, narration, final video,
source notes and receipt together. Run the final sharing review on text and
evidence; listen to the narration and inspect frames separately. Live speech
and human content review remain distinct acceptance requirements.
