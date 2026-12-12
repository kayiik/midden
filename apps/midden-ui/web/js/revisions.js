import { el, button, field, errorBox, loading } from "/js/components.js";

export function revisionPanel(root, ctx) {
  let path = "", generation = 0, operation = 0, invalidateVisible = () => {};
  const selections = new Map();
  const stateFor = name => {
    if (!selections.has(name)) selections.set(name, { sources: "", receipt: null, compare: "", outdated: false, saved: null });
    return selections.get(name);
  };
  const content = el("div", { class: "revision-controls" });
  const details = el("details", { class: "revisions" }, el("summary", { text: "Revisions, receipts and sharing review" }), content);
  root.append(details);

  async function draw() {
    const id = ++generation, selected = path, state = stateFor(path);
    content.replaceChildren(loading("Reading revision controls…"));
    try {
      const data = await ctx.api("/api/core/collections");
      if (id !== generation) return;
      const sources = el("select", {}, el("option", { text: "No evidence pack selected", attrs: { value: "" } }),
        ...(data.collections || []).map(info => el("option", { text: info.path, attrs: { value: info.path } })));
      if ((data.collections || []).some(info => info.path === state.sources)) sources.value = state.sources;
      const known = ctx.files().map(file => file.path);
      if (state.receipt === null) state.receipt = [selected + ".receipt.json", selected.replace(/\.[^.\/]+$/, "") + ".receipt.json"].find(name => known.includes(name)) || "";
      const receipt = el("input", { attrs: { placeholder: "e.g. article.receipt.json", spellcheck: "false", value: state.receipt } });
      const versions = el("select", {}, el("option", { text: "Choose another editable file", attrs: { value: "" } }),
        ...ctx.files().filter(file => file.path !== selected && /\.(md|markdown|txt|json|ya?ml|html?|mmd|csv)$/i.test(file.path)).map(file => el("option", { text: file.path, attrs: { value: file.path } })));
      if (known.includes(state.compare)) versions.value = state.compare;
      const comparison = el("div"), message = el("div", { attrs: { "aria-live": "polite" } });
      const outdated = () => { operation++; state.outdated = true; comparison.replaceChildren(); message.replaceChildren(el("p", { class: "status-message", attrs: { role: "status" }, text: "Files or input selections changed. Previous check and comparison results are out of date; run them again." })); };
      invalidateVisible = outdated;
      if (state.outdated) outdated();
      sources.addEventListener("change", () => { state.sources = sources.value; outdated(); });
      receipt.addEventListener("input", () => { state.receipt = receipt.value; outdated(); });
      versions.addEventListener("change", () => { state.compare = versions.value; outdated(); });
      const current = ticket => id === generation && ticket === operation && path === selected;
      const act = async (control, work) => {
        const ticket = ++operation; control.disabled = true; message.replaceChildren(loading("Working…"));
        try { await work(ticket); } catch (reason) { if (current(ticket)) message.replaceChildren(errorBox(reason)); }
        finally { control.disabled = false; }
      };
      const snapshot = button("Save revision snapshot", { onClick: () => act(snapshot, async ticket => {
        const result = await ctx.api("/api/studio/snapshot", "POST", { path: selected, sources: sources.value });
        if (path !== selected) return;
        state.saved = result;
        if (result.receipt) state.receipt = result.receipt;
        if (current(ticket)) {
          message.replaceChildren(el("p", { attrs: { role: "status" }, text: `Saved ${result.snapshot}${result.receipt ? ` with ${result.receipt}` : "; no source receipt was requested"}.` }));
          await ctx.refreshFiles();
        } else {
          draw();
        }
      }) });
      const verify = button("Verify receipt", { onClick: () => act(verify, async ticket => {
        const checked = receipt.value.trim();
        if (!checked) throw new Error("Choose a saved receipt to verify.");
        const result = await ctx.api(`/api/core/receipt/verify?path=${encodeURIComponent(checked)}`);
        if (!current(ticket)) return;
        state.outdated = false;
        message.replaceChildren(el("p", { class: result.valid ? "status-message" : "error", attrs: { role: "status" }, text: result.valid
          ? `${checked}: artifact bytes and evidence pack verify. This does not establish factual truth or privacy.`
          : `${checked}: receipt does not verify; inspect changed artifact/source bytes before delivery.` }));
      }) });
      const share = button("Check before sharing", { onClick: () => act(share, async ticket => {
        const paths = [selected];
        if (receipt.value.trim()) paths.push(receipt.value.trim());
        if (sources.value) paths.push(sources.value);
        for (const name of [selected + ".replay.json", selected + ".video.json", selected + ".sources.md"]) if (known.includes(name)) paths.push(name);
        const result = await ctx.api("/api/core/share-safe", "POST", { paths });
        if (!current(ticket)) return;
        state.outdated = false;
        message.replaceChildren(el("p", { attrs: { role: "status" }, text: result.needs_review ? "Review findings or uninspected files remain. Original files were not changed." : "No configured pattern findings in the inspected scope. Visual/private-fact review is still needed." }));
        for (const finding of result.findings || []) message.append(el("p", { class: "quiet", text: `${finding.path}: ${finding.line}:${finding.column} · ${finding.category} · ${finding.fix || "Review and revise."}` }));
        for (const name of result.uninspected || []) message.append(el("p", { class: "quiet", text: `Not inspected: ${name}` }));
        if (result.next_offset !== undefined) message.append(el("p", { class: "quiet", text: "More findings exist; use the CLI report's paging before delivery." }));
      }) });
      const compare = button("Compare side by side", { onClick: () => act(compare, async ticket => {
        if (!versions.value) throw new Error("Choose a saved version or other editable file.");
        const names = [selected, versions.value];
        const values = await Promise.all(names.map(name => ctx.api(`/api/file?path=${encodeURIComponent(name)}`)));
        if (!current(ticket)) return;
        state.outdated = false; message.replaceChildren();
        comparison.replaceChildren(el("div", { class: "revision-grid" }, ...values.map((value, index) => el("section", {},
          el("h3", { text: names[index] }), el("p", { class: "quiet", text: `SHA-256: ${value.sha256}${value.content.length > 64000 ? " · display clipped to 64,000 characters" : ""}` }),
          el("pre", { text: value.content.slice(0, 64000), attrs: { tabindex: 0, "aria-label": `Source of ${names[index]}` } })))));
      }) });
      const saved = state.saved ? el("p", { class: "status-message" }, `Saved revision: ${state.saved.snapshot}. `,
        el("a", { text: "Inspect saved version", attrs: { href: `#/files/${encodeURIComponent(state.saved.snapshot)}` } })) : null;
      content.replaceChildren(el("p", { class: "quiet", text: "Save an editable snapshot before requesting changes. Source notes keep their original work-area base; choose the shared pack to attach a fresh receipt." }),
        field("Evidence pack for snapshot and sharing review", sources), el("div", { class: "row" }, snapshot), ...(saved ? [saved] : []), field("Saved receipt", receipt),
        el("div", { class: "row" }, verify, share), message, field("Compare with", versions), el("div", { class: "row" }, compare), comparison);
    } catch (reason) { if (id === generation) content.replaceChildren(errorBox(reason)); }
  }

  details.addEventListener("toggle", () => { if (details.open && path) draw(); });
  ctx.bus.on("files-changed", () => { if (path) { stateFor(path).outdated = true; invalidateVisible(); } });
  ctx.bus.on("workspace-changed", () => { generation++; operation++; selections.clear(); path = ""; content.replaceChildren(); });
  return { select(next) {
    const same = path === next; path = next; generation++; operation++; invalidateVisible = () => {};
    if (same) stateFor(path).outdated = true;
    content.replaceChildren(); if (details.open) draw();
  } };
}
