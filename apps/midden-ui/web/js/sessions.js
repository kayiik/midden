import { el, button, toolBadge, toolNames, toolLabel, compactDir, breakablePath, chip, formatBytes, formatDate, relativeTime, formatCount, emptyState, errorBox, loading, copyButton, pager } from "/js/components.js";

const RISK = 300 * 1048576;
let root, ctx, bannerSlot, resultsSlot, detailSlot;
let toolInput, daysInput, workspaceInput, allInput, queryInput, clearBtn;
const view = {
  filters: { tool: "", days: "7", workspace: "", all: false },
  query: "", offset: 0, prevOffsets: [], inventory: null, hits: null, selected: null, detail: null, request: 0,
};

function keyOf(session) { return `${session.tool}/${session.id}`; }

function banner() {
  const configured = ctx.status()?.model?.configured === true;
  if (configured) return null;
  return el("div", { class: "banner" }, el("span", { attrs: { "aria-hidden": "true" }, text: "ⓘ" }),
    el("span", {}, el("strong", { text: "No model connected. " }), "Browsing, reading and collecting work without a model."),
    el("span", { class: "spacer" }), el("a", { class: "button-link", text: "Connect a model", attrs: { href: "#/models" } }));
}

function rebuildToolOptions() {
  if (!toolInput) return;
  const selected = view.filters.tool || toolInput.value || "";
  const names = { ...toolNames };
  const harnesses = ctx.status()?.harnesses;
  if (harnesses && typeof harnesses === "object") Object.assign(names, harnesses);
  for (const tool of view.inventory?.stores_read || []) {
    if (!names[tool]) names[tool] = toolNames[tool] || tool;
  }
  const entries = Object.entries(names).sort((left, right) => left[1].localeCompare(right[1]));
  toolInput.replaceChildren(el("option", { text: "All tools", attrs: { value: "" } }),
    ...entries.map(([value, label]) => el("option", { text: label, attrs: { value } })));
  if (selected && names[selected]) {
    toolInput.value = selected;
  } else {
    view.filters.tool = "";
    toolInput.value = "";
  }
}

function filterForm() {
  toolInput = el("select", { attrs: { "aria-label": "Tool" } },
    el("option", { text: "All tools", attrs: { value: "" } }));
  rebuildToolOptions();
  daysInput = el("select", { attrs: { "aria-label": "Updated" } },
    el("option", { text: "Last 7 days", attrs: { value: "7" } }), el("option", { text: "Last 30 days", attrs: { value: "30" } }),
    el("option", { text: "Any time", attrs: { value: "0" } }));
  daysInput.value = view.filters.days;
  workspaceInput = el("input", { attrs: { type: "search", placeholder: "e.g. orbit", "aria-label": "Workspace contains", size: "12" } });
  workspaceInput.value = view.filters.workspace;
  workspaceInput.addEventListener("input", () => { view.filters.workspace = workspaceInput.value; });
  allInput = el("input", { attrs: { type: "checkbox" } }); allInput.checked = view.filters.all;
  const apply = () => {
    view.filters = { tool: toolInput.value, days: daysInput.value, workspace: workspaceInput.value.trim(), all: allInput.checked };
    view.offset = 0; view.prevOffsets = []; view.query = ""; view.hits = null; queryInput.value = ""; load();
  };
  [toolInput, daysInput, allInput].forEach(input => input.addEventListener("change", apply));
  const form = el("form", { class: "filters", on: { submit: event => { event.preventDefault(); apply(); } } },
    el("label", { class: "field" }, el("span", { text: "Tool" }), toolInput),
    el("label", { class: "field" }, el("span", { text: "Updated" }), daysInput),
    el("label", { class: "field" }, el("span", { text: "Workspace contains" }), workspaceInput),
    el("label", { class: "check" }, allInput, " Include automated"),
    button("Apply", { small: true, type: "submit" }));
  queryInput = el("input", { attrs: { type: "search", placeholder: "e.g. rollback", "aria-label": "Find text across sessions", size: "16" } });
  queryInput.value = view.query;
  queryInput.addEventListener("input", () => { view.query = queryInput.value; });
  clearBtn = button("Clear", { small: true, link: true, onClick: () => { view.query = ""; queryInput.value = ""; view.hits = null; load(); } });
  clearBtn.hidden = !view.query.trim();
  const find = el("form", { class: "filters find", on: { submit: event => {
    event.preventDefault();
    view.filters.workspace = workspaceInput.value.trim();
    view.query = queryInput.value.trim(); view.offset = 0;
    if (view.query) runFind(); else { view.hits = null; load(); }
  } } },
    el("label", { class: "field grow" }, el("span", { text: "Find text across sessions" }), queryInput),
    button("Find", { type: "submit" }),
    clearBtn);
  return [form, find, el("p", { class: "quiet", text: "Text find covers the configured harnesses. Results are ranked across the sessions scanned; scan limits are reported." })];
}

function sessionRows(sessions) {
  const rows = sessions.map(session => {
    const size = formatBytes(session.bytes) || (session.tool === "opencode" ? "on request" : "");
    const href = `#/sessions/${encodeURIComponent(session.tool)}/${encodeURIComponent(session.id)}`;
    const row = el("tr", { class: view.selected === keyOf(session) ? "sel" : "" },
      el("td", {}, toolBadge(session.tool, toolLabel(session.tool, ctx))),
      el("td", {}, el("a", { class: "session-link", text: session.title || "Untitled session", attrs: { href } }), session.live ? el("span", { class: "live", attrs: { title: "Live", "aria-label": "live" } }) : null),
      el("td", { class: "mono", text: compactDir(session.dir), attrs: { title: session.dir || "" } }),
      el("td", { text: relativeTime(session.updated), attrs: { title: formatDate(session.updated) } }),
      el("td", { class: "num", text: Number.isFinite(session.turns) ? String(session.turns) : "" }),
      el("td", { class: "num" }, el("span", { class: size === "on request" ? "quiet" : "", text: size }), session.bytes >= RISK ? el("span", { class: "flag", text: "watch" }) : null));
    const open = () => ctx.navigate(`#/sessions/${encodeURIComponent(session.tool)}/${encodeURIComponent(session.id)}`);
    row.addEventListener("click", event => { if (!event.target.closest("a")) open(); });
    return row;
  });
  return el("table", { class: "sessions" },
    el("thead", {}, el("tr", {}, ...["Tool", "Title", "Workspace", "Updated", "Turns", "Size"].map((label, index) => el("th", { class: index >= 4 ? "num" : "", text: label })))),
    el("tbody", {}, ...rows));
}

function results() {
  if (view.hits) {
    if (view.hits.error) return errorBox(view.hits.error);
    const hits = view.hits.hits || [];
    const box = el("div", { class: "hits" }, el("p", { class: "quiet", text: `${hits.length} ranked session${hits.length === 1 ? "" : "s"} matched “${view.query}”. Scanned ${view.hits.scanned}${view.hits.truncated ? ", read in part" : ""}${view.hits.skipped ? `; ${view.hits.skipped} not opened` : ""}${view.hits.omitted ? `; ${view.hits.omitted} additional matches omitted` : ""}.` }));
    if (!hits.length) box.append(emptyState("No matches", "Try other words or a wider time range."));
    for (const hit of hits) {
      const session = hit.session;
      box.append(el("button", { class: "hit", attrs: { type: "button" }, on: { click: () => ctx.navigate(`#/sessions/${encodeURIComponent(session.tool)}/${encodeURIComponent(session.id)}`) } },
        el("span", { class: "row" }, toolBadge(session.tool, toolLabel(session.tool, ctx)), el("strong", { text: session.title || "Untitled session" }), el("span", { class: "quiet", text: `${hit.matches} match${hit.matches === 1 ? "" : "es"} · ${relativeTime(session.updated)}` })),
        el("span", { class: "mono excerpt", text: hit.excerpt || "" })));
    }
    return box;
  }
  if (!view.inventory) return loading("Reading session stores...");
  const inventory = view.inventory;
  if (inventory.error) return errorBox(inventory.error);
  const stores = inventory.stores_read?.map(tool => toolLabel(tool, ctx)).join(", ");
  const scope = stores ? el("p", { class: "quiet", text: `Sources read: ${stores}` }) : null;
  const warnings = inventory.warnings?.length ?
    el("ul", { class: "warnings" }, ...inventory.warnings.map(text => el("li", { class: "quiet", text }))) : null;
  const hidden = !view.filters.all && inventory.excluded_noise > 0 ?
    el("p", { class: "quiet" }, `${inventory.excluded_noise} automated session${inventory.excluded_noise === 1 ? "" : "s"} hidden. `,
      button("Show them", { small: true, link: true, onClick: () => { view.filters.all = true; view.offset = 0; view.prevOffsets = []; load(); } })) : null;
  if (!inventory.sessions.length) return el("div", {}, scope, warnings, emptyState(
    inventory.partial ? "Some sessions could not be checked" : "No sessions in this range",
    "Check your sources, widen the time range or include automated sessions."), hidden);
  return el("div", {}, scope, sessionRows(inventory.sessions), hidden,
    pager({ offset: inventory.offset, shown: inventory.sessions.length, total: inventory.total, nextOffset: inventory.next_offset, label: "Sessions",
      onNext: () => { view.prevOffsets.push(view.offset); view.offset = inventory.next_offset; load(); },
      onPrevious: () => { view.offset = view.prevOffsets.length ? view.prevOffsets.pop() : Math.max(0, view.offset - 50); load(); } }),
    warnings);
}

function detailPanel() {
  const detail = view.detail;
  if (!detail) return el("aside", { class: "stack detail" }, emptyState("Pick a session", "Its facts, usage and a brief appear here. Nothing here needs a model."));
  if (detail.error) return el("aside", { class: "stack detail" }, errorBox(detail.error));
  const session = detail.session;
  if (!session) return el("aside", { class: "stack detail" }, loading("Loading session..."));
	  const facts = el("dl", { class: "facts" },
    el("dt", { text: "Tool" }), el("dd", { text: toolLabel(session.tool, ctx) }, session.live ? el("span", { class: "live" }) : null, session.live ? " live" : ""),
    el("dt", { text: "Writer version" }), el("dd", { text: session.version || "not recorded" }),
    el("dt", { text: "Session" }), el("dd", { class: "mono" }, session.id, " ", copyButton(session.id)),
    el("dt", { text: "Workspace" }), session.dir ? el("dd", { class: "mono path-wrap" }, breakablePath(session.dir), " ", copyButton(session.dir)) : el("dd", { class: "mono", text: "not recorded" }),
    session.repo ? el("dt", { text: "Repository" }) : null, session.repo ? el("dd", { class: "mono", text: session.repo }) : null,
    el("dt", { text: "Updated" }), el("dd", { text: `${formatDate(session.updated)} · started ${formatDate(session.created)}` }),
    el("dt", { text: "Turns" }), el("dd", { text: `${session.turns}${formatBytes(session.bytes) ? ` · transcript ${formatBytes(session.bytes)}` : ""}` }, session.bytes >= RISK ? el("span", { class: "flag", text: "watch" }) : null));
  const open = button("Open evidence", { primary: true, onClick: () => openEvidence(session, open) });
  const resume = button("Copy resume command", { onClick: () => copyResume(session, resume) });
  const ask = button("Ask the assistant about this session", { link: true, onClick: () => {
    const label = toolLabel(session.tool, ctx);
    if (ctx.assistant.addContext({ kind: "session", label: `${label}: ${session.title || session.id}`,
      tool: session.tool, id: session.id })) ctx.assistant.open();
  } });
  const usage = detail.usage;
  const usageCard = el("div", { class: "card" }, el("h2", { text: "Usage" }),
    usage === undefined ? loading("Measuring usage...") : usage?.error ? el("p", { class: "quiet", text: usage.error }) :
      el("div", { class: "kv" },
        el("div", {}, "Model", el("b", { text: usage.model || "not recorded" })),
        el("div", {}, "Input", el("b", { text: formatCount(usage.input_tokens) || "0" })),
        el("div", {}, "Output", el("b", { text: formatCount(usage.output_tokens) || "0" })),
        el("div", {}, "Cache read", el("b", { text: formatCount(usage.cache_read_tokens) || "0" })),
        el("div", {}, "Duration", el("b", { text: usage.duration_ms ? `${Math.round(usage.duration_ms / 60000)} min` : "not recorded" })),
        el("div", {}, "Cost", el("b", { text: Number.isFinite(usage.usd) ? `$${usage.usd.toFixed(2)}` : Number.isFinite(usage.aiu) ? `${usage.aiu} AIU` : "not recorded" }))));
  const brief = detail.brief;
  const briefCard = el("div", { class: "card" }, el("h2", { text: "Brief" }));
  if (brief === undefined) briefCard.append(loading("Reading the transcript..."));
  else if (brief?.error) briefCard.append(el("p", { class: "quiet", text: brief.error }));
  else {
    if (brief.goal) briefCard.append(el("p", { class: "sub", text: "Goal" }), el("p", { class: "quote", text: clip(brief.goal.text, 600) }));
    if (brief.last_assistant) briefCard.append(el("p", { class: "sub", text: "Last answer" }), el("p", { class: "quote", text: clip(brief.last_assistant.text, 600) }));
    if (brief.recent?.length) {
      const recent = el("details", {}, el("summary", { text: `${brief.recent.length} recent turns` }),
        ...brief.recent.map(turn => el("div", { class: "turn" }, el("strong", { text: turn.role === "user" ? "User" : "Assistant" }), el("p", { text: clip(turn.text, 400) }))));
      briefCard.append(recent);
    }
    if (!brief.goal && !brief.last_assistant) briefCard.append(el("p", { class: "quiet", text: "No readable turns." }));
  }
  return el("aside", { class: "stack detail" },
    el("div", { class: "card" }, el("h2", { text: session.title || "Untitled session" }), facts,
      session.version_warning ? el("p", { class: "setup-notice", text: session.version_warning, attrs: { role: "note" } }) : null,
      el("div", { class: "row" }, open, resume), ask, detail.message ? el("p", { class: "quiet", text: detail.message, attrs: { role: "status" } }) : null),
    usageCard, briefCard);
}

function clip(text, max) { const value = String(text || ""); return value.length > max ? `${value.slice(0, max)}…` : value; }

async function openEvidence(session, control) {
  control.disabled = true; control.textContent = "Opening...";
  try {
    const page = await ctx.api("/api/core/views", "POST", { tool: session.tool, session: session.id });
    ctx.navigate(`#/evidence/${encodeURIComponent(page.view_id)}`);
  } catch (reason) { view.detail.message = reason.message; render(); }
  finally { control.disabled = false; control.textContent = "Open evidence"; }
}

async function copyResume(session, control) {
  try {
    const data = await ctx.api(`/api/core/resume?id=${encodeURIComponent(session.id)}`);
    await navigator.clipboard.writeText(data.command);
    control.textContent = "Copied";
  } catch (reason) { view.detail.message = `Resume command unavailable: ${reason.message}`; render(); }
  setTimeout(() => { control.textContent = "Copy resume command"; }, 1500);
}

async function load() {
  const request = ++view.request;
  view.inventory = null; render();
  const params = new URLSearchParams({ limit: "50", offset: String(view.offset) });
  if (view.filters.tool) params.set("tool", view.filters.tool);
  if (view.filters.days !== "0") params.set("days", view.filters.days);
  if (view.filters.workspace.trim()) params.set("workspace", view.filters.workspace.trim());
  if (view.filters.all) params.set("all", "1");
  try {
    const inventory = await ctx.api(`/api/core/sessions?${params}`);
    if (request !== view.request) return;
    view.inventory = inventory;
  } catch (reason) {
    if (request !== view.request) return;
    view.inventory = { error: reason.message };
  }
  render();
}

async function runFind() {
  const request = ++view.request;
  view.hits = null; view.inventory = null; render();
  const params = new URLSearchParams({ q: view.query, limit: "15" });
  if (view.filters.tool) params.set("tool", view.filters.tool);
  if (view.filters.days !== "0") params.set("days", view.filters.days);
  if (view.filters.workspace.trim()) params.set("workspace", view.filters.workspace.trim());
  if (view.filters.all) params.set("all", "1");
  try {
    const hits = await ctx.api(`/api/core/find?${params}`);
    if (request !== view.request) return;
    view.hits = hits;
  } catch (reason) {
    if (request !== view.request) return;
    view.hits = { error: reason.message };
  }
  render();
}

async function select(tool, id) {
  const key = `${tool}/${id}`;
  if (view.selected === key && view.detail) { render(); return; }
  view.selected = key;
  const detail = view.detail = { session: null, usage: undefined, brief: undefined };
  render();
  const query = `tool=${encodeURIComponent(tool)}&id=${encodeURIComponent(id)}`;
  try { detail.session = await ctx.api(`/api/core/show?${query}`); }
  catch (reason) { detail.error = reason.message; }
  if (view.detail === detail) render();
  if (detail.error) return;
  ctx.api(`/api/core/usage?${query}`).then(data => { detail.usage = data; }, reason => { detail.usage = { error: `Usage not available: ${reason.message}` }; })
    .finally(() => { if (view.detail === detail) render(); });
  ctx.api(`/api/core/brief?${query}`).then(data => { detail.brief = data; }, reason => { detail.brief = { error: `Brief not available: ${reason.message}` }; })
    .finally(() => { if (view.detail === detail) render(); });
}

function render() {
  if (!root || !resultsSlot) return;
  rebuildToolOptions();
  const b = banner();
  bannerSlot.replaceChildren(...(b ? [b] : []));
  if (allInput) allInput.checked = view.filters.all;
  if (clearBtn) clearBtn.hidden = !view.query.trim();
  resultsSlot.replaceChildren(results());
  detailSlot.replaceChildren(detailPanel());
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    bannerSlot = el("div", {});
    resultsSlot = el("div", {});
    detailSlot = el("div", {});
    root.replaceChildren(bannerSlot,
      el("div", { class: "grid2" },
        el("div", {}, el("div", { class: "view-heading" }, el("h1", { text: "Sessions" }),
        el("p", { class: "sub", text: "Recorded work from configured harnesses on this computer. Read-only." })),
          ...filterForm(), resultsSlot),
        detailSlot));
    ctx.bus.on("status", () => { if (!root.hidden) render(); });
    ctx.bus.on("workspace-changed", () => { view.inventory = null; view.detail = null; view.selected = null; });
  },
  show(params) {
    if (!view.inventory && !view.hits) load(); else render();
    if (params.length >= 2) select(params[0], params[1]);
  },
  hide() {},
};
