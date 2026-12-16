import { el, button, field, errorBox, loading } from "/js/components.js";

let root, ctx, listing, transcriptionStatus, speechStatus, transcriber, speaker, voice, transcript, speechText, recorderButton, upload, addTranscript, synth, audio, download;
let models = [], stream = null, recorder = null, recording = false, busy = false, controller = null, timer = null, audioURL = "", request = 0, capture = 0;
const SURFACES = { chat_completions: "Chat", responses: "Responses", messages: "Messages", audio_transcriptions: "Transcription", audio_speech: "Speech", images: "Images", videos: "Video" };

function choices(select, surface) {
  const selected = select.value;
  const available = models.filter(model => model.ready && model.surfaces.includes(surface));
  select.replaceChildren(el("option", { text: available.length ? "Choose a model" : "No ready declared model", attrs: { value: "" } }),
    ...available.map(model => el("option", { text: `${model.label} · ${model.target}`, attrs: { value: model.target } })));
  if (available.some(model => model.target === selected)) select.value = selected;
}

function controls() {
  recorderButton.disabled = busy || (!recording && !transcriber.value);
  recorderButton.textContent = recording ? "Stop recording and transcribe" : "Record a request";
  upload.disabled = busy || recording || !transcriber.value;
  addTranscript.disabled = !transcript.value.trim();
  synth.disabled = busy || recording || !speaker.value || !speechText.value.trim();
}

async function load() {
  const id = ++request; listing.replaceChildren(loading("Reading saved capability declarations…"));
  try {
    const data = await ctx.api("/api/capabilities");
    if (id !== request) return;
    if (!Array.isArray(data.models)) throw new Error("Midden returned an invalid capability list.");
    models = data.models;
    const rawBasis = String(data.basis || "Declarations are not successful generation checks.").trim();
    const basisText = rawBasis ? rawBasis[0].toUpperCase() + rawBasis.slice(1) + (/[.!?]$/.test(rawBasis) ? "" : ".") : "";
    listing.replaceChildren(el("p", { class: "quiet cap-basis", text: basisText }));
    if (!models.length) listing.append(el("p", { text: "No model capabilities are recorded. Connect a service and refresh its catalog in Models." }));
    else listing.append(el("div", { class: "table-scroll", attrs: { tabindex: 0, "aria-label": "Declared model capabilities" } },
      el("table", {}, el("thead", {}, el("tr", {}, ...["Model / target", "Declared operations", "Connection"].map(text => el("th", { text })))),
        el("tbody", {}, ...models.map(model => el("tr", {},
          el("td", {}, el("strong", { text: model.label }), el("div", { class: "mono", text: model.target })),
          el("td", { text: model.surfaces.length ? model.surfaces.map(surface => SURFACES[surface] || surface).join(", ") : "Not declared" }),
          el("td", { text: model.ready ? "Ready to request" : "Disabled or sign-in needed" })))))));
    choices(transcriber, "audio_transcriptions"); choices(speaker, "audio_speech"); controls();
  } catch (reason) { if (id === request) listing.replaceChildren(errorBox(reason)); }
}

async function mediaRequest(path, body, contentType) {
  if (!ctx.status()?.csrfToken) throw new Error("Midden is still loading. Retry when connected.");
  controller = new AbortController();
  const response = await fetch(path, { method: "POST", headers: { "X-Midden-CSRF": ctx.status().csrfToken, "Content-Type": contentType },
    body, credentials: "same-origin", signal: AbortSignal.any([controller.signal, AbortSignal.timeout(65000)]) });
  if (!response.ok) { const problem = await response.json(); throw new Error(problem.error || `Media request failed (${response.status}).`); }
  return response;
}

async function transcribe(blob) {
  if (!blob.size || blob.size > 8 * 1048576) { transcriptionStatus.replaceChildren(errorBox("Recording must be nonempty and at most 8 MiB. Make a shorter recording.")); return; }
  busy = true; controls(); transcriptionStatus.replaceChildren(loading("Transcribing your recording…"));
  try {
    const response = await mediaRequest(`/api/media/transcribe?target=${encodeURIComponent(transcriber.value)}`, blob, blob.type || "audio/webm");
    const result = await response.json();
    if (root.hidden) return;
    transcript.value = result.text || "";
    transcriptionStatus.replaceChildren(el("p", { attrs: { role: "status" }, text: transcript.value.trim() ? "Review the transcription before adding it to your request. Nothing has been sent to the assistant." : "No speech was recognised. Try again or type your request." }));
  } catch (reason) { if (!root.hidden) transcriptionStatus.replaceChildren(errorBox(reason)); }
  finally { busy = false; controller = null; controls(); }
}

async function record() {
  if (recording) { recorder.stop(); return; }
  if (!navigator.mediaDevices?.getUserMedia || !window.MediaRecorder) { transcriptionStatus.replaceChildren(errorBox("Recording is unavailable in this browser. Upload a supported audio file or type your request.")); return; }
  const chunks = []; let bytes = 0; const id = ++capture;
  try {
    const ownedStream = await navigator.mediaDevices.getUserMedia({ audio: true });
    if (root.hidden || id !== capture) { ownedStream.getTracks().forEach(track => track.stop()); return; }
    stream = ownedStream;
    const mimeType = ["audio/webm;codecs=opus", "audio/ogg;codecs=opus"].find(type => MediaRecorder.isTypeSupported(type));
    if (!mimeType) throw new Error("This browser cannot record WebM/Ogg audio. Upload a supported file instead.");
    recorder = new MediaRecorder(stream, { mimeType }); recording = true; controls();
    recorder.ondataavailable = event => { if (id === capture && event.data.size) { chunks.push(event.data); bytes += event.data.size; if (bytes > 8 * 1048576 && recorder?.state === "recording") recorder.stop(); } };
    recorder.onstop = () => { if (id !== capture) return; const type = recorder.mimeType.split(";")[0]; recording = false; stopDevices(); controls(); if (!root.hidden) transcribe(new Blob(chunks, { type })); };
    recorder.onerror = () => { if (id !== capture) return; recording = false; stopDevices(); controls(); transcriptionStatus.replaceChildren(errorBox("Recording failed. Check microphone access or upload an audio file.")); };
    recorder.start(1000); timer = setTimeout(() => { if (recorder?.state === "recording") recorder.stop(); }, 120000);
    transcriptionStatus.replaceChildren(el("p", { attrs: { role: "status" }, text: "Recording. Stop when your request is ready (two-minute maximum)." }));
  } catch (reason) { if (id !== capture) return; recording = false; stopDevices(); controls(); transcriptionStatus.replaceChildren(errorBox(`Microphone unavailable: ${reason.message}`)); }
}

function stopDevices() { clearTimeout(timer); timer = null; stream?.getTracks().forEach(track => track.stop()); stream = null; }

async function speak() {
  if (synth.disabled) return;
  busy = true; controls(); speechStatus.replaceChildren(loading("Generating speech…"));
  try {
    const response = await mediaRequest("/api/media/speech", JSON.stringify({ target: speaker.value, text: speechText.value, voice: voice.value.trim() }), "application/json");
    const blob = await response.blob();
    if (root.hidden) return;
    if (audioURL) URL.revokeObjectURL(audioURL);
    audioURL = URL.createObjectURL(blob); audio.src = audioURL; audio.hidden = false;
    download.href = audioURL; download.download = `reading.${blob.type.includes("wav") ? "wav" : blob.type.includes("ogg") ? "ogg" : "mp3"}`; download.hidden = false;
    speechStatus.replaceChildren(el("p", { attrs: { role: "status" }, text: "Audio is ready. Use the player to listen and check the reading." }));
  } catch (reason) { if (!root.hidden) speechStatus.replaceChildren(errorBox(reason)); }
  finally { busy = false; controller = null; controls(); }
}

export default {
  mount(element, context) {
    root = element; ctx = context; listing = el("div");
    transcriptionStatus = el("div", { attrs: { "aria-live": "polite", "aria-label": "Transcription status" } });
    speechStatus = el("div", { attrs: { "aria-live": "polite", "aria-label": "Speech status" } });
    transcriber = el("select"); speaker = el("select"); voice = el("input", { attrs: { placeholder: "Service default or voice ID" } });
    transcript = el("textarea", { attrs: { rows: 3 } }); speechText = el("textarea", { attrs: { rows: 3, maxlength: 8000 } });
    recorderButton = button("Record a request", { onClick: record, disabled: true });
    upload = el("input", { attrs: { type: "file", accept: "audio/wav,audio/webm,audio/ogg,audio/mpeg,audio/mp4", disabled: true } });
    upload.addEventListener("change", () => { const file = upload.files[0]; if (file) transcribe(file); });
    addTranscript = button("Add transcription to request", { disabled: true, onClick: () => { if (transcript.value.trim()) { ctx.assistant.appendDraft(transcript.value.trim()); ctx.assistant.open(); } } });
    synth = button("Generate reading", { primary: true, disabled: true, onClick: speak });
    audio = el("audio", { attrs: { controls: true, hidden: true, "aria-label": "Generated reading" } });
    download = el("a", { text: "Save audio", attrs: { hidden: true } });
    [transcriber, speaker, voice, transcript, speechText].forEach(input => input.addEventListener("input", controls));
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Capabilities and voice" }), el("p", { class: "sub", text: "Operations the connected services explicitly declare. Audio/image inputs alone do not mean speech or image generation." })),
      el("div", { class: "row" }, button("Refresh declarations", { onClick: load }), el("a", { text: "Manage connections", attrs: { href: "#/models" } })), listing,
      el("div", { class: "cap-grid" },
        el("section", { class: "studio-section studio-form" }, el("h2", { text: "Speak a request" }), field("Transcription model", transcriber), el("div", { class: "row" }, recorderButton), field("Or upload recorded audio", upload), transcriptionStatus,
          field("Review transcription", transcript), el("div", { class: "row" }, addTranscript)),
        el("section", { class: "studio-section studio-form" }, el("h2", { text: "Listen to a reply or reading" }), field("Speech model", speaker), field("Voice", voice), field("Text to read", speechText),
          el("div", { class: "row" }, button("Use latest reply", { onClick: () => { speechText.value = ctx.assistant.latestReply().slice(0, 8000); controls(); } }), synth), speechStatus, audio, download)));
    ctx.bus.on("workspace-changed", () => { capture++; controller?.abort(); if (recorder?.state === "recording") recorder.stop(); recording = false; stopDevices(); models = []; transcript.value = ""; speechText.value = ""; if (!root.hidden) load(); });
  },
  show() { load(); },
  hide() { request++; capture++; controller?.abort(); if (recorder?.state === "recording") recorder.stop(); recording = false; stopDevices(); audio.pause(); },
};
