import { el, button, field, errorBox } from "/js/components.js";
import { OUTCOMES, collectionContext } from "/js/outcomes.js";

let root, ctx, outcome, sources, brief, briefField, destination, format, action, report, replayFields, deterministicFields, prepNote, modelsLink, viewSub;
let budget, privacy, skillName, intentPath, corpusSeed, deterministicOut;
let budgetField, privacyField, skillField, intentField, seedField;
let collections = [], busy = false, request = 0;
let coldStart, actionReason, pendingOutcome = "", pendingCollection = "";
let initialCollectionLoad = true, explicitCollection = false;

const DEFAULT_BUNDLE_OUTS = {
  "context-pack": "context-pack.json",
  "skill-bundle": "skill-bundle",
  "flow-bundle": "flow-bundle",
  "corpus": "corpus-export",
};
const DEFAULT_OUT_SET = new Set(Object.values(DEFAULT_BUNDLE_OUTS));

function update() {
  const kind = outcome.value;
  const replay = kind === "replay";
  const deterministic = kind in DEFAULT_BUNDLE_OUTS;
  const offline = replay || deterministic;
  replayFields.hidden = !replay;
  deterministicFields.hidden = !deterministic;
  briefField.hidden = offline;
  modelsLink.hidden = offline;
  if (viewSub) viewSub.textContent = offline
    ? "Run deterministic local exports directly from your collected evidence — no model required."
    : "Choose an outcome and the evidence it starts from. Refine the result in a fresh conversation; inspect and revise the saved files.";
  prepNote.textContent = offline
    ? "Runs locally without a model and writes ordinary files to your workspace."
    : "Preparation saves a draft for you to review before sending. Replay export and local bundles work without a model. Other outcomes use your connected assistant and its available tools.";
  if (deterministic) {
    budgetField.hidden = kind !== "context-pack";
    privacyField.hidden = kind !== "context-pack" && kind !== "corpus";
    skillField.hidden = kind !== "skill-bundle";
    intentField.hidden = kind !== "flow-bundle";
    seedField.hidden = kind !== "corpus";
    if (!deterministicOut.value.trim() || DEFAULT_OUT_SET.has(deterministicOut.value.trim())) {
      deterministicOut.value = DEFAULT_BUNDLE_OUTS[kind];
    }
  }
  action.textContent = busy ? (replay ? "Exporting replay…" : deterministic ? "Building bundle…" : "Preparing conversation…") : replay ? "Export replay" : deterministic ? "Build local bundle" : "Prepare conversation";
  action.disabled = busy || !sources.value || !ctx.status()?.csrfToken || (!replay && !deterministic && !ctx.status()?.model?.configured);
  const modelReason = !busy && !replay && !deterministic && !ctx.status()?.model?.configured;
  actionReason.hidden = !modelReason;
  actionReason.textContent = modelReason ? "Connect a model to prepare a conversation, or choose a local bundle / replay." : "";
}

async function load() {
  const id = ++request, selected = sources.value, previousCount = collections.length;
  report.replaceChildren(el("p", { class: "quiet", text: "Reading source collections…", attrs: { role: "status" } }));
  coldStart.replaceChildren();
  try {
    const data = await ctx.api("/api/core/collections");
    if (id !== request) return;
    if (!Array.isArray(data.collections)) throw new Error("Midden returned an invalid collection list.");
    collections = data.collections;
    sources.replaceChildren(el("option", { text: collections.length ? "Choose a source collection" : "Collect source records first", attrs: { value: "" } }),
      ...collections.map(info => el("option", { text: `${info.path} · ${info.record_count} records`, attrs: { value: info.path } })));
    if (pendingOutcome) {
      if (OUTCOMES.some(item => item.id === pendingOutcome)) outcome.value = pendingOutcome;
      pendingOutcome = "";
    }
    if (pendingCollection) {
      if (collections.some(info => info.path === pendingCollection)) sources.value = pendingCollection;
      pendingCollection = "";
    } else if (collections.some(info => info.path === selected) && (explicitCollection || selected)) {
      sources.value = selected;
    } else if (!explicitCollection && collections.length === 1 && (initialCollectionLoad || previousCount === 0)) {
      sources.value = collections[0].path;
    }
    if (!collections.length) {
      sources.value = "";
      coldStart.hidden = false;
      coldStart.replaceChildren(
        el("strong", { text: "Before you create" }),
        el("ol", {},
          el("li", {}, el("a", { text: "Browse Sessions", attrs: { href: "#/sessions" } })),
          el("li", { text: "Collect Evidence" }),
          el("li", { text: "Create" })),
        el("p", { class: "quiet", text: "Replay and local bundles work offline. Model-assisted outcomes require a connected model." }));
    } else {
      coldStart.hidden = true;
    }
    initialCollectionLoad = false;
    report.replaceChildren();
  } catch (reason) { if (id === request) report.replaceChildren(errorBox(reason)); }
  update();
}

async function start(event) {
  event.preventDefault();
  if (action.disabled) return;
  const selected = collections.find(info => info.path === sources.value), choice = OUTCOMES.find(item => item.id === outcome.value);
  busy = true; update(); report.replaceChildren();
  try {
    if (choice.id === "context-pack") {
      const result = await ctx.api("/api/core/context/pack", "POST", {
        collection: selected.path,
        out: deterministicOut.value.trim(),
        budget: Number(budget.value),
        privacy: privacy.value,
      });
      report.append(el("p", { attrs: { role: "status" }, text: `Context pack selected ${result.records_selected} records within ${result.estimated_tokens}/${result.token_budget} estimated tokens. ${result.privacy_excluded} records were excluded by privacy.` }),
        el("a", { text: "Inspect context pack", attrs: { href: `#/files/${encodeURIComponent(deterministicOut.value.trim())}` } }));
      ctx.bus.emit("files-changed");
    } else if (choice.id === "skill-bundle") {
      const result = await ctx.api("/api/core/skill/bundle", "POST", {
        collection: selected.path,
        skill: skillName.value.trim(),
        out: deterministicOut.value.trim(),
      });
      report.append(el("p", { attrs: { role: "status" }, text: `Built skill bundle ${result.repeat_key}.` }),
        el("a", { text: "Inspect bundle", attrs: { href: `#/files/${encodeURIComponent(deterministicOut.value.trim())}` } }));
      ctx.bus.emit("files-changed");
    } else if (choice.id === "flow-bundle") {
      const result = await ctx.api("/api/core/flow/bundle", "POST", {
        collection: selected.path,
        intent: intentPath.value.trim(),
        out: deterministicOut.value.trim(),
      });
      report.append(el("p", { attrs: { role: "status" }, text: `Built flow bundle ${result.repeat_key}.` }),
        el("a", { text: "Inspect flow bundle", attrs: { href: `#/files/${encodeURIComponent(deterministicOut.value.trim())}` } }));
      ctx.bus.emit("files-changed");
    } else if (choice.id === "corpus") {
      const result = await ctx.api("/api/core/corpus/export", "POST", {
        collection: selected.path,
        out: deterministicOut.value.trim(),
        privacy: privacy.value,
        seed: Number(corpusSeed.value),
      });
      report.append(el("p", { attrs: { role: "status" }, text: `Built deterministic corpus ${result.repeat_key}; consent remains pending.` }),
        el("a", { text: "Inspect corpus", attrs: { href: `#/files/${encodeURIComponent(deterministicOut.value.trim())}` } }));
      ctx.bus.emit("files-changed");
    } else if (choice.id === "replay") {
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
    replayFields = el("div", { class: "studio-fields" }, field("Replay format", format, "GIF/MP4 require local FFmpeg and a font."), field("Replay output in the workspace", destination, "Existing files are never overwritten."));
    budget = el("input", { attrs: { type: "number", min: "1", max: "1048576", value: "4000" } });
    privacy = el("select", {}, ...["private", "team", "public"].map(value => el("option", { text: value[0].toUpperCase() + value.slice(1), attrs: { value } })));
    skillName = el("input", { attrs: { value: "midden-skill-builder", spellcheck: "false" } });
    intentPath = el("input", { attrs: { value: "intent.json", spellcheck: "false" } });
    corpusSeed = el("input", { attrs: { type: "number", value: "42" } });
    deterministicOut = el("input", { attrs: { value: "context-pack.json", spellcheck: "false" } });
    budgetField = field("Estimated token budget", budget, "A private pack excludes records with redaction findings before selection.");
    privacyField = field("Privacy tier", privacy, "Public, team and private determine the bundle policy.");
    skillField = field("Skill folder", skillName, "For skill bundles: e.g. midden-skill-builder, midden-flow-builder, midden-corpus-builder, short-form, report or teaching.");
    intentField = field("Flow intent file", intentPath, "For flow bundles: a Midden flow-intent JSON file in this workspace.");
    seedField = field("Corpus seed", corpusSeed, "The same seed and records produce the same splits.");
    const outField = field("Bundle output in the workspace", deterministicOut, "Existing files and directories are never overwritten.");
    outField.classList.add("span-full");
    deterministicFields = el("div", { class: "studio-fields" },
      budgetField, privacyField, skillField, intentField, seedField, outField);
    action = button("Prepare conversation", { primary: true, type: "submit", disabled: true });
    actionReason = el("span", { class: "action-reason quiet", attrs: { role: "status" } });
    actionReason.hidden = true;
    coldStart = el("div", { class: "cold-start", attrs: { "aria-live": "polite" } });
    coldStart.hidden = true;
    report = el("div", { class: "studio-report", attrs: { "aria-live": "polite" } });
    briefField = field("Audience, scope and delivery details", brief);
    prepNote = el("p", { class: "quiet", text: "Preparation saves a draft for you to review before sending. Replay export and local bundles work without a model. Other outcomes use your connected assistant and its available tools." });
    modelsLink = el("a", { text: "Models and connections", attrs: { href: "#/models" } });
    viewSub = el("p", { class: "sub", text: "Choose an outcome and the evidence it starts from. Refine the result in a fresh conversation; inspect and revise the saved files." });
    outcome.addEventListener("change", () => { update(); });
    sources.addEventListener("change", () => { explicitCollection = true; update(); });
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Create from your recorded work" }), viewSub),
      coldStart,
      el("form", { class: "studio-form", on: { submit: start } }, field("What would you like to make?", outcome), field("Source collection", sources),
        el("div", { class: "row" }, el("a", { text: "Browse sessions", attrs: { href: "#/sessions" } }), el("a", { text: "Inspect collections", attrs: { href: "#/sources" } }), button("Refresh collections", { small: true, onClick: load })),
        briefField, replayFields, deterministicFields, prepNote,
        el("div", { class: "row" }, action, actionReason, modelsLink)), report);
    ctx.bus.on("status", update);
    ctx.bus.on("workspace-changed", () => { collections = []; sources.replaceChildren(); explicitCollection = false; request++; if (!root.hidden) load(); });
    ctx.bus.on("files-changed", () => { if (!root.hidden && !busy) load(); });
  },
  show(params = []) {
    pendingOutcome = params.length >= 1 ? params[0] : "";
    pendingCollection = params.length >= 2 ? params[1] : "";
    if (!pendingOutcome && !pendingCollection) initialCollectionLoad = true;
    load();
  },
  hide() {},
};
