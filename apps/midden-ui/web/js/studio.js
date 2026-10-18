import { el, button, field, errorBox } from "/js/components.js";
import { OUTCOMES, collectionContext } from "/js/outcomes.js";

let root, ctx, outcome, sources, brief, destination, format, action, report, replayFields;
let collections = [], busy = false, request = 0;

function update() {
  const replay = outcome.value === "replay";
  replayFields.hidden = !replay;
  action.textContent = busy ? (replay ? "Exporting replay…" : "Preparing conversation…") : replay ? "Export replay" : "Prepare conversation";
  action.disabled = busy || !sources.value || !ctx.status()?.csrfToken || (!replay && !ctx.status()?.model?.configured);
}

async function load() {
  const id = ++request, selected = sources.value;
  report.replaceChildren(el("p", { class: "quiet", text: "Reading source collections…", attrs: { role: "status" } }));
  try {
    const data = await ctx.api("/api/core/collections");
    if (id !== request) return;
    if (!Array.isArray(data.collections)) throw new Error("Midden returned an invalid collection list.");
    collections = data.collections;
    sources.replaceChildren(el("option", { text: collections.length ? "Choose a source collection" : "Collect source records first", attrs: { value: "" } }),
      ...collections.map(info => el("option", { text: `${info.path} · ${info.record_count} records`, attrs: { value: info.path } })));
    if (collections.some(info => info.path === selected)) sources.value = selected;
    report.replaceChildren(...(collections.length ? [] : [el("p", { class: "quiet", text: "Open sessions, choose evidence and save a source collection. Come back here to use it for several outcomes." })]));
  } catch (reason) { if (id === request) report.replaceChildren(errorBox(reason)); }
  update();
}

async function start(event) {
  event.preventDefault();
  if (action.disabled) return;
  const selected = collections.find(info => info.path === sources.value), choice = OUTCOMES.find(item => item.id === outcome.value);
  busy = true; update(); report.replaceChildren();
  try {
    if (choice.id === "replay") {
      const result = await ctx.api("/api/core/replay", "POST", { collection: selected.path, out: destination.value.trim() });
      report.append(el("p", { attrs: { role: "status" }, text: `Saved ${result.records_replayed} records. ${result.partial ? "Selection is partial. " : ""}Timing and source references are in ${result.metadata}.` }),
        el("a", { text: "Inspect replay and metadata", attrs: { href: `#/files/${encodeURIComponent(result.path)}` } }));
      ctx.bus.emit("files-changed");
    } else {
      const prompt = `${choice.prompt}${brief.value.trim() ? `\n\nAudience, scope and delivery details:\n${brief.value.trim()}` : ""}\n\nLoad the active style, reuse this collection, save ordinary editable files and receipts, and run the final share-safe check on outputs and evidence.`;
      await ctx.assistant.prepare(prompt, collectionContext(selected), choice.label);
    }
  } catch (reason) { report.replaceChildren(errorBox(reason)); }
  finally { busy = false; update(); }
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    outcome = el("select", {}, ...OUTCOMES.map(item => el("option", { text: item.label, attrs: { value: item.id } })));
    sources = el("select"); brief = el("textarea", { attrs: { rows: 4, placeholder: "Audience, project, period, length or what should change…" } });
    format = el("select", {}, ...["cast", "gif", "mp4"].map(value => el("option", { text: value === "cast" ? "Asciinema recording" : value.toUpperCase(), attrs: { value } })));
    destination = el("input", { attrs: { value: "replay.cast", spellcheck: "false" } });
    format.addEventListener("change", () => { destination.value = destination.value.replace(/\.[^.\/]+$/, "") + "." + format.value; });
    replayFields = el("div", { class: "studio-fields" }, field("Replay format", format, "GIF/MP4 require local FFmpeg and a font."), field("New output in the workspace", destination, "Existing files are never overwritten."));
    action = button("Prepare conversation", { primary: true, type: "submit", disabled: true });
    report = el("div", { class: "studio-report", attrs: { "aria-live": "polite" } });
    outcome.addEventListener("change", update); sources.addEventListener("change", update);
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Create from your recorded work" }), el("p", { class: "sub", text: "Choose an outcome and the evidence it starts from. Refine the result in a fresh conversation; inspect and revise the saved files." })),
      el("form", { class: "studio-form", on: { submit: start } }, field("What would you like to make?", outcome), field("Source collection", sources),
        el("div", { class: "row" }, el("a", { text: "Browse sessions", attrs: { href: "#/sessions" } }), el("a", { text: "Inspect collections", attrs: { href: "#/sources" } }), button("Refresh collections", { small: true, onClick: load })),
        field("Audience, scope and delivery details", brief), replayFields,
        el("p", { class: "quiet", text: "Preparation saves a draft for you to review before sending. Replay export works without a model. Other outcomes use your connected assistant and its available tools." }),
        el("div", { class: "row" }, action, el("a", { text: "Models and connections", attrs: { href: "#/models" } }))), report);
    ctx.bus.on("status", update);
    ctx.bus.on("workspace-changed", () => { collections = []; sources.replaceChildren(); request++; if (!root.hidden) load(); });
    ctx.bus.on("files-changed", () => { if (!root.hidden && !busy) load(); });
  },
  show() { load(); },
  hide() {},
};
