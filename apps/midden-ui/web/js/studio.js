import { el, button, field, errorBox } from "/js/components.js";
import { OUTCOMES, collectionContext } from "/js/outcomes.js";

let root, ctx, outcome, sources, brief, briefField, destination, format, action, report, replayFields, deterministicFields, prepNote, modelsLink, viewSub;
let budget, privacy, skillName, intentPath, corpusSeed, deterministicOut;
let budgetField, privacyField, skillField, intentField, seedField;
let collections = [], busy = false, request = 0;
let coldStart, actionReason, pendingOutcome = "", pendingCollection = "";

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
  const choice = OUTCOMES.find(item => item.id === kind);
  replayFields.hidden = !replay;
  deterministicFields.hidden = !deterministic;
  briefField.hidden = offline;
  modelsLink.hidden = offline;
  if (viewSub) viewSub.textContent = offline
    ? "Export files locally from a saved collection. No model is needed."
    : "Ask about what your past sessions contain, or choose something you already want to make.";
  prepNote.textContent = offline
    ? "Runs locally without a model and writes ordinary files to your workspace."
    : "Prepare a draft in a new conversation. Nothing is sent until you review it and choose Send.";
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
  action.disabled = busy || !choice || !ctx.status()?.csrfToken ||
    (offline && !sources.value) || (sources.value && !collections.some(info => info.path === sources.value)) ||
    (!offline && !ctx.status()?.model?.configured);
  const modelReason = !busy && !offline && !ctx.status()?.model?.configured;
  actionReason.hidden = !modelReason;
  actionReason.textContent = modelReason ? "Connect a model to prepare a conversation, or choose a local bundle / replay." : "";
}

async function load() {
  const id = ++request, selected = sources.value;
  report.replaceChildren(el("p", { class: "quiet", text: "Reading source collections…", attrs: { role: "status" } }));
  try {
    const data = await ctx.api("/api/core/collections");
    if (id !== request) return;
    if (!Array.isArray(data.collections)) throw new Error("Midden returned an invalid collection list.");
    collections = data.collections;
    sources.replaceChildren(el("option", { text: "No collection selected", attrs: { value: "" } }),
      ...collections.map(info => el("option", { text: `${info.path} · ${info.record_count} records`, attrs: { value: info.path } })));
    if (pendingOutcome) {
      if (OUTCOMES.some(item => item.id === pendingOutcome)) outcome.value = pendingOutcome;
      pendingOutcome = "";
    }
    const wanted = pendingCollection || selected;
    pendingCollection = "";
    if (wanted && !collections.some(info => info.path === wanted)) {
      sources.append(el("option", { text: `Unavailable: ${wanted}. Choose a different scope.`, attrs: { value: wanted, disabled: true } }));
    }
    sources.value = wanted;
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
      const briefText = brief.value.trim();
      const starter = !selected && choice.discovery ? "What's in here that's worth picking up again?" : choice.prompt;
      const scope = !selected && !choice.discovery ? "I haven't selected a collection. Start from the sessions relevant to this request." : "";
      const prompt = [starter, scope, briefText].filter(Boolean).join("\n\n");
      const title = selected ? choice.label : `New ${choice.label} reviewed draft`;
      await ctx.assistant.prepare(prompt, selected ? collectionContext(selected) : null, title);
    }
  } catch (reason) { report.replaceChildren(errorBox(reason)); }
  finally { busy = false; update(); }
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    outcome = el("select", {}, el("option", { text: "Choose what to make", attrs: { value: "" } }),
      ...OUTCOMES.map(item => el("option", { text: item.label, attrs: { value: item.id } })));
    sources = el("select", {}, el("option", { text: "No source collection chosen", attrs: { value: "" } }));
    brief = el("textarea", { attrs: { rows: 4, placeholder: "Audience, project, period, length or what should change…" } });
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
    coldStart = el("div", { class: "cold-start" },
      el("strong", { text: "Start with your sessions" }),
      el("p", { text: "You don't need a topic or a collection. Follow a lead in conversation, or look through the records yourself." }),
      el("div", { class: "row" },
        button("Ask about previous agent sessions", { onClick: () => {
          ctx.assistant.prefill("What's in here that's worth picking up again?");
          ctx.assistant.open();
        } }),
        el("a", { class: "button-link", text: "Browse Sessions offline", attrs: { href: "#/sessions" } })));
    report = el("div", { class: "studio-report", attrs: { "aria-live": "polite" } });
    briefField = field("Audience, scope and delivery details", brief);
    prepNote = el("p", { class: "quiet", text: "Preparation creates an explicitly new reviewed draft; it never sends automatically. Replay and local bundles run offline. Model-assisted drafts use your connected assistant." });
    modelsLink = el("a", { text: "Models and connections", attrs: { href: "#/models" } });
    viewSub = el("p", { class: "sub", text: "Choose an outcome and the evidence it starts from. Refine the result in a fresh conversation; inspect and revise the saved files." });
    outcome.addEventListener("change", () => { update(); });
    sources.addEventListener("change", update);
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Create from your recorded work" }), viewSub),
      coldStart,
      el("form", { class: "studio-form", on: { submit: start } }, field("What would you like to make?", outcome), field("Source collection", sources),
        el("div", { class: "row" }, el("a", { text: "Browse sessions", attrs: { href: "#/sessions" } }), el("a", { text: "Inspect collections", attrs: { href: "#/sources" } }), button("Refresh collections", { small: true, onClick: load })),
        briefField, replayFields, deterministicFields, prepNote,
        el("div", { class: "row" }, action, actionReason, modelsLink)), report);
    ctx.bus.on("status", update);
    ctx.bus.on("workspace-changed", () => { collections = []; sources.replaceChildren(); request++; if (!root.hidden) load(); });
    ctx.bus.on("files-changed", () => { if (!root.hidden && !busy) load(); });
  },
  show(params = []) {
    pendingOutcome = params.length >= 1 ? params[0] : "";
    pendingCollection = params.length >= 2 ? params[1] : "";
    load();
  },
  hide() {},
};
