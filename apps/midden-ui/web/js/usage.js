import { el, button, field, errorBox, loading, emptyState, toolLabel, compactDir } from "/js/components.js";

let root, ctx, repo, days, results, refresh;
let request = 0, offset = 0;
const amount = value => Number.isFinite(value) ? value.toLocaleString(undefined, { maximumFractionDigits: 4 }) : "Not recorded";

async function load(next = 0) {
  const id = ++request; offset = next; refresh.disabled = true;
  results.replaceChildren(loading("Reading recorded calls…"));
  try {
    const query = new URLSearchParams({ days: days.value, limit: "30", offset: String(offset) });
    if (repo.value.trim()) query.set("repo", repo.value.trim());
    const data = await ctx.api(`/api/core/usage-summary?${query}`);
    if (id !== request) return;
    if (!Array.isArray(data.rows)) throw new Error("Midden returned invalid usage rows.");
    results.replaceChildren(el("p", { class: "quiet", text: `${data.sessions_scanned} sessions scanned; ${data.sessions_without_usage} without recorded calls${data.partial ? "; result is partial" : ""}. Weeks start Monday in UTC. Undated calls remain undated.` }));
    if (!data.rows.length) { results.append(emptyState("No recorded calls in this scope", "Widen the period or repository filter. Missing usage is not recorded zero.")); return; }
    const table = el("table", { class: "usage-table" }, el("caption", { class: "sr-only", text: "Recorded usage grouped by project, UTC week, model and harness" }),
      el("thead", {}, el("tr", {}, ...["Project / week", "Model / harness", "Calls", "Input / output", "USD recorded", "AIU recorded", "Unpriced calls"].map((text, index) => el("th", { class: index >= 2 ? "num" : "", text })))),
      el("tbody", {}, ...data.rows.map(row => el("tr", {},
        el("td", {}, el("strong", { text: compactDir(row.project) || "Project not recorded", attrs: { title: row.project || "" } }), el("div", { class: "quiet", text: row.week })),
        el("td", {}, row.model, el("div", { class: "quiet", text: toolLabel(row.tool, ctx) })),
        el("td", { class: "num", text: amount(row.calls) }), el("td", { class: "num", text: `${amount(row.input_tokens)} / ${amount(row.output_tokens)}` }),
        el("td", { class: "num", text: amount(row.usd) }), el("td", { class: "num", text: amount(row.aiu) }), el("td", { class: "num", text: amount(row.calls_without_cost) })))));
    results.append(el("p", { class: "table-hint quiet", text: "Scroll the table horizontally to read recorded costs and unpriced calls." }),
      el("div", { class: "table-scroll", attrs: { tabindex: 0, "aria-label": "Recorded usage groups; scroll horizontally for all columns" } }, table), el("div", { class: "row" },
      button("Previous groups", { small: true, disabled: offset === 0, onClick: () => load(Math.max(0, offset - 30)) }),
      el("span", { class: "quiet", text: `Groups ${offset + 1}–${offset + data.rows.length} of ${data.total}` }),
      button("More groups", { small: true, disabled: data.next_offset === undefined, onClick: () => load(data.next_offset) })));
  } catch (reason) { if (id === request) results.replaceChildren(errorBox(reason)); }
  finally { if (id === request) refresh.disabled = false; }
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    repo = el("input", { attrs: { type: "search", placeholder: "All repositories" } });
    days = el("select", {}, ...[["7", "Last 7 days"], ["30", "Last 30 days"], ["0", "All dates"]].map(([value, text]) => el("option", { text, attrs: { value } })));
    refresh = button("Read usage", { primary: true, type: "submit" }); results = el("div");
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Recorded usage" }), el("p", { class: "sub", text: "Actual call timestamps, recorded tokens and costs. Credits and dollars stay separate; these are not hours worked." })),
      el("form", { class: "filters", on: { submit: event => { event.preventDefault(); load(); } } }, field("Repository contains", repo), field("Call period", days), refresh), results);
    ctx.bus.on("workspace-changed", () => { request++; if (!root.hidden) load(); });
  },
  show() { load(); }, hide() { request++; },
};
