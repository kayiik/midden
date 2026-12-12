import { el, button, field } from "/js/components.js";

function normalizeQuote(text) {
  const codeSpans = [];
  let value = String(text || "")
    .replace(/`([^`\n]+)`/g, (match, code) => {
      const placeholder = `\u0000CODE${codeSpans.length}\u0000`;
      codeSpans.push(code);
      return placeholder;
    })
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/(^|[\n\s])#{1,6}\s+/g, "$1")
    .replace(/^[>\t ]+/gm, "")
    .replace(/(^|[^*])\*\*([^*\n]+)\*\*($|[^*])/g, "$1$2$3")
    .replace(/(^|[^*])\*([^*\n]+)\*($|[^*])/g, "$1$2$3")
    .replace(/(^|[\n\s([{])_([^_\n\s][^_\n]*[^_\n\s]|[^_\n\s])_($|[\n\s)\]}.,!?])/g, "$1$2$3")
    .replace(/~~([^~\n]+)~~/g, "$1")
    .replace(/`/g, "")
    .replace(/\s+/g, " ")
    .trim();
  for (let index = 0; index < codeSpans.length; index++) {
    value = value.replace(`\u0000CODE${index}\u0000`, codeSpans[index]);
  }
  if (!value) return "";
  const encoder = new TextEncoder();
  if (encoder.encode(value).length <= 280) return value;
  let bounded = "";
  for (const word of value.split(" ")) {
    const candidate = bounded ? `${bounded} ${word}` : word;
    if (encoder.encode(candidate).length > 280) break;
    bounded = candidate;
  }
  return bounded;
}

// Checks that a quote in a draft really appears in a collected source record.
export function quoteCheck(root, ctx) {
  const collection = el("select", { attrs: { "aria-label": "Collection" } }, el("option", { text: "Open to load collections", attrs: { value: "" } }));
  const record = el("input", { class: "mono", attrs: { placeholder: "Record id, e.g. claude:…:63@0-38", spellcheck: "false" } });
  const quote = el("textarea", { attrs: { rows: "2", placeholder: "The exact words you quote" } });
  const result = el("p", { attrs: { role: "status" } });
  const matches = el("div", { class: "quote-matches" });
  let loaded = false;
  async function loadCollections() {
    if (loaded) return;
    loaded = true;
    try {
      const data = await ctx.api("/api/core/collections");
      const items = data.collections || [];
      collection.replaceChildren(...(items.length ? items.map(info => el("option", { text: `${info.path} (${info.record_count})`, attrs: { value: info.path } })) :
        [el("option", { text: "No collections in this workspace", attrs: { value: "" } })]));
    } catch (reason) { loaded = false; result.textContent = reason.message; }
  }
  const check = button("Check", { primary: true, onClick: async () => {
    if (!collection.value || !record.value.trim() || !quote.value.trim()) { result.textContent = "Choose a collection, a record id and the quoted text."; return; }
    check.disabled = true; result.textContent = "Checking...";
    try {
      const match = await ctx.api("/api/core/collection/verify", "POST", { path: collection.value, record: record.value.trim(), quote: quote.value });
      result.replaceChildren(el("span", { class: match.matched ? "okt" : "warnt", text: match.matched ? "✓ Matched" : "✗ Not found in that record" }), " ",
        el("span", { class: "quiet", text: match.meaning || "Text correspondence only, not a truth check." }));
    } catch (reason) { result.textContent = reason.message; }
    finally { check.disabled = false; }
  } });
  const find = button("Find matching records", { onClick: async () => {
    if (!collection.value || !quote.value.trim()) {
      result.textContent = "Choose a collection and enter the quoted text.";
      return;
    }
    const normalized = normalizeQuote(quote.value);
    if (!normalized) {
      result.textContent = "Enter a readable quote phrase.";
      return;
    }
    find.disabled = true;
    result.textContent = "Searching matching records...";
    matches.replaceChildren();
    try {
      const data = await ctx.api("/api/core/collection/search", "POST", { path: collection.value, query: normalized, offset: 0, limit: 10 });
      const records = Array.isArray(data.records) ? data.records : Array.isArray(data.hits) ? data.hits : [];
      if (!records.length) {
        result.textContent = "No exact raw match; try a shorter phrase from the quote.";
        return;
      }
      result.textContent = `${records.length} matching record${records.length === 1 ? "" : "s"}`;
      matches.replaceChildren(...records.map(match => {
        const index = match.reference?.record_index;
        const role = match.role || match.kind || "record";
        const rawText = String(match.text || match.excerpt || "").replace(/\s+/g, " ").trim();
        let text = rawText;
        if (rawText.length > 160) {
          const cut = rawText.slice(0, 160);
          const space = cut.lastIndexOf(" ");
          text = `${space > 80 ? cut.slice(0, space) : cut}…`;
        }
        const label = `#${Number.isFinite(index) ? index : ""}${Number.isFinite(index) ? " " : ""}(${role}) — ${text}`;
        return button(label, { small: true, onClick: () => {
          record.value = match.id || "";
          result.textContent = match.id ? `Record selected: ${match.id}` : "Record selected";
        } });
      }));
    } catch (reason) {
      result.textContent = reason.message;
    } finally {
      find.disabled = false;
    }
  } });
  const details = el("details", { class: "card quote-check" }, el("summary", { text: "Check a quote against a source record" }),
    field("Collection", collection), field("Record", record), field("Quote", quote),
    el("div", { class: "row" }, check, find), result, matches);
  details.addEventListener("toggle", () => { if (details.open) loadCollections(); });
  ctx.bus.on("files-changed", () => { loaded = false; if (details.open) loadCollections(); });
  root.replaceChildren(details);
}
