import { el, button, field, loading, errorBox, emptyState, toolLabel, compactDir } from "/js/components.js";

let root, ctx, repo, result, refresh, request = 0;

async function load() {
  const id = ++request;
  refresh.disabled = true; result.replaceChildren(loading("Reading project associations…"));
  try {
    const data = await ctx.api(`/api/studio/project?repo=${encodeURIComponent(repo.value.trim())}`);
    if (id !== request) return;
    if (!Array.isArray(data.sessions?.sessions) || !Array.isArray(data.collections) || !Array.isArray(data.outputs)) throw new Error("Midden returned an invalid project snapshot.");
    result.replaceChildren(el("p", { class: "quiet", text: data.basis }));
    if (data.partial) result.append(el("p", { class: "setup-notice", text: "This snapshot is bounded and partial. Widen inspection in Sessions/Sources before treating it as a complete project history.", attrs: { role: "note" } }));
    const sessions = el("section", { class: "studio-section" }, el("h2", { text: "Recorded sessions" }));
    if (!data.sessions.sessions.length) sessions.append(emptyState("No sessions in this repository scope", "Try another repository name or inspect Sessions directly."));
    else sessions.append(el("ul", { class: "plain-list" }, ...data.sessions.sessions.map(session => el("li", {},
      el("a", { text: session.title || session.id, attrs: { href: `#/sessions/${encodeURIComponent(session.tool)}/${encodeURIComponent(session.id)}` } }),
      el("span", { class: "quiet", text: ` · ${toolLabel(session.tool, ctx)} · ${compactDir(session.repo || session.dir) || "workspace not recorded"}`, attrs: { title: session.dir || session.repo || "" } })))));
    const collections = el("section", { class: "studio-section" }, el("h2", { text: "Source collections" }));
    if (!data.collections.length) collections.append(el("p", { class: "quiet", text: "No collection declares a source in this snapshot. Save selected evidence in Sources." }));
    else collections.append(el("ul", { class: "plain-list" }, ...data.collections.map(path => el("li", {}, el("a", { text: path, attrs: { href: `#/sources/${encodeURIComponent(path)}` } })))));
    const outputs = el("section", { class: "studio-section" }, el("h2", { text: "Deliverables, digests and lessons" }));
    if (!data.outputs.length) outputs.append(el("p", { class: "quiet" }, "No deliverables manifest links saved outputs to these sources. ",
      el("a", { text: "Open Files", attrs: { href: "#/files" } })));
    else outputs.append(el("ul", { class: "plain-list" }, ...data.outputs.map(output => el("li", {},
      el("a", { text: output.path, attrs: { href: `#/files/${encodeURIComponent(output.path)}` } }), el("span", { class: "quiet", text: ` · ${output.kind || "output"} · ${output.sources}` }),
      output.receipt ? el("a", { class: "source-link", text: "Inspect receipt", attrs: { href: `#/files/${encodeURIComponent(output.receipt)}` } }) : el("span", { class: "quiet", text: " · receipt not recorded" })))));
    result.append(sessions, collections, outputs);
  } catch (reason) { if (id === request) result.replaceChildren(errorBox(reason)); }
  finally { if (id === request) refresh.disabled = false; }
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    repo = el("input", { attrs: { type: "search", placeholder: "All repositories" } });
    refresh = button("Read project", { primary: true, type: "submit" }); result = el("div");
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Project work" }), el("p", { class: "sub", text: "Follow recorded sessions into their collections and saved deliverables. Associations are explicit source IDs and ordinary manifests." })),
      el("form", { class: "filters", on: { submit: event => { event.preventDefault(); load(); } } }, field("Repository contains", repo), refresh), result);
    ctx.bus.on("workspace-changed", () => { request++; if (!root.hidden) load(); });
  },
  show() { load(); }, hide() { request++; },
};
