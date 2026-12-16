import { el, button, field, errorBox, loading } from "/js/components.js";

let root, ctx, name, conversation, message, kind, seconds, expression, zone, at, save, cancel, listing, status, notice, refreshJobs;
let editing = "", busy = false, request = 0, poll = null, deliveryKey = "";
const date = value => Number.isFinite(value) ? new Date(value).toLocaleString() : "Not recorded";

function jobButton(job, action, label, options) {
  const control = button(label, options); control.dataset.jobId = job.id; control.dataset.jobAction = action; return control;
}

function restoreAction(focus) {
  if (!focus) return;
  const next = [...listing.querySelectorAll("[data-job-action]")].find(control => control.dataset.jobId === focus.id && control.dataset.jobAction === focus.action);
  (next || refreshJobs).focus({ preventScroll: true });
}

function reset() {
  editing = ""; name.value = ""; message.value = ""; kind.value = "cron"; expression.value = "0 9 * * 1-5";
  seconds.value = "86400"; at.value = ""; save.textContent = "Save scheduled job"; cancel.hidden = true;
  kind.dispatchEvent(new Event("change"));
}

function edit(job) {
  editing = job.id; name.value = job.name; message.value = job.payload.message;
  conversation.value = job.payload.to.replace(/^web:/, ""); kind.value = job.schedule.kind;
  seconds.value = String((job.schedule.everyMs || 86400000) / 1000); expression.value = job.schedule.expr || ""; zone.value = job.schedule.tz || "UTC";
  if (job.schedule.atMs) { const local = new Date(job.schedule.atMs - new Date(job.schedule.atMs).getTimezoneOffset() * 60000); at.value = local.toISOString().slice(0, 16); }
  save.textContent = "Save job changes"; cancel.hidden = false; name.focus();
  kind.dispatchEvent(new Event("change"));
}

async function act(work) {
  if (busy) return;
  busy = true; save.disabled = true; status.replaceChildren(loading("Updating kernel schedule…"));
  try { const result = await work(); status.replaceChildren(el("p", { attrs: { role: "status" }, text: result?.action === "run" ? "A one-time run is queued in the kernel. Check this conversation and the saved files for delivery." : "Kernel schedule updated." })); await load(); }
  catch (reason) { status.replaceChildren(errorBox(reason)); }
  finally { busy = false; save.disabled = false; }
}

async function load() {
  const id = ++request;
  try {
    const data = await ctx.api("/api/jobs");
    if (id !== request) return;
    if (!Array.isArray(data.jobs)) throw new Error("Midden returned an invalid job list.");
    notice.textContent = `${data.notice} Kernel: ${data.kernel_state}.`;
    notice.className = data.kernel_state === "ready" ? "info-notice" : "setup-notice";
    const selected = conversation.value, conversations = ctx.conversations();
    const key = JSON.stringify(conversations.map(item => [item.id, item.title]));
    if (key !== deliveryKey && document.activeElement !== conversation) {
      conversation.replaceChildren(el("option", { text: "Choose a conversation for delivery", attrs: { value: "" } }),
        ...conversations.map(item => el("option", { text: item.title || item.id, attrs: { value: item.id } })));
      if (conversations.some(item => item.id === selected)) conversation.value = selected;
      deliveryKey = key;
    }
    const focused = document.activeElement;
    const focus = listing.contains(focused) && focused?.dataset.jobAction ? { id: focused.dataset.jobId, action: focused.dataset.jobAction } : null;
    listing.replaceChildren();
    if (!data.jobs.length) { listing.append(el("p", { class: "quiet", text: "No scheduled jobs belong to these conversations. A saved job uses the current assistant and model when the kernel runs it." })); restoreAction(focus); return; }
    listing.append(el("div", { class: "table-scroll", attrs: { tabindex: 0, "aria-label": "Kernel-managed report jobs" } }, el("table", {},
      el("thead", {}, el("tr", {}, ...["Job / schedule", "State / runs", "Delivery", "Actions"].map(text => el("th", { text })))),
      el("tbody", {}, ...data.jobs.map(job => {
        const schedule = job.schedule.kind === "every" ? `Every ${job.schedule.everyMs / 1000} seconds` : job.schedule.kind === "cron" ? `${job.schedule.expr} · ${job.schedule.tz || "local time"}` : date(job.schedule.atMs);
        const recipient = job.payload.to.replace(/^web:/, "");
        return el("tr", {},
          el("td", {}, el("strong", { text: job.name }), el("div", { class: "quiet", text: schedule })),
          el("td", {}, `${job.enabled ? "Enabled" : "Disabled"} · ${job.state.lastStatus || "Not run"}`, el("div", { class: "quiet", text: `Next: ${date(job.state.nextRunAtMs)} · Last: ${date(job.state.lastRunAtMs)}` }), job.state.lastError ? errorBox(job.state.lastError) : null),
          el("td", {}, el("a", { text: "Open conversation", dataset: { jobId: job.id, jobAction: "delivery" }, attrs: { href: `#/assistant/${encodeURIComponent(recipient)}` } })),
          el("td", {}, el("div", { class: "row" },
            jobButton(job, "edit", "Edit", { small: true, onClick: () => edit(job) }),
            jobButton(job, "enabled", job.enabled ? "Disable" : "Enable", { small: true, onClick: () => act(() => ctx.api(`/api/jobs/${encodeURIComponent(job.id)}/enabled`, "POST", { enabled: !job.enabled })) }),
            jobButton(job, "run", "Queue run now", { small: true, disabled: data.kernel_state !== "ready", onClick: () => act(() => ctx.api(`/api/jobs/${encodeURIComponent(job.id)}/run`, "POST", {})) }),
            jobButton(job, "remove", "Remove job", { small: true, onClick: () => act(() => ctx.api(`/api/jobs/${encodeURIComponent(job.id)}`, "DELETE")) }))));
      })))));
    restoreAction(focus);
  } catch (reason) { if (id === request) listing.replaceChildren(errorBox(reason)); }
}

export default {
  mount(element, context) {
    root = element; ctx = context;
    name = el("input", { attrs: { maxlength: 120, required: true } }); conversation = el("select", { attrs: { required: true } });
    message = el("textarea", { attrs: { rows: 4, maxlength: 12000, required: true, placeholder: "Use the report skill to write a weekly digest for this project. Name the source collection, output path and audience; retain citations, receipts and the final sharing review." } });
    kind = el("select", {}, el("option", { text: "Cron expression", attrs: { value: "cron" } }), el("option", { text: "Repeat interval", attrs: { value: "every" } }), el("option", { text: "One-time date", attrs: { value: "at" } }));
    seconds = el("input", { attrs: { type: "number", min: 60, max: 31622400, step: 60, value: 86400 } });
    expression = el("input", { attrs: { value: "0 9 * * 1-5", maxlength: 100, spellcheck: "false" } });
    zone = el("input", { attrs: { value: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC", maxlength: 100 } });
    at = el("input", { attrs: { type: "datetime-local" } });
    notice = el("p", { class: "info-notice", attrs: { role: "note" } }); listing = el("div"); status = el("div", { attrs: { "aria-live": "polite" } });
    save = button("Save scheduled job", { primary: true, type: "submit" }); cancel = button("Cancel editing", { onClick: reset }); cancel.hidden = true;
    refreshJobs = button("Refresh jobs", { small: true, onClick: load });
    const timed = el("div", { class: "studio-fields" }, field("Cron expression", expression, "Five fields, for example 0 9 * * 1-5."), field("Time zone", zone, "An IANA name, for example UTC or Europe/Prague."));
    const repeated = field("Repeat every (seconds)", seconds, "At least 60 seconds. Each job can invoke the configured model.");
    const once = field("Run once at", at, "Your browser's local date/time; the saved schedule uses an absolute instant.");
    const choose = () => { timed.hidden = kind.value !== "cron"; repeated.hidden = kind.value !== "every"; once.hidden = kind.value !== "at"; };
    kind.addEventListener("change", choose); choose();
    root.append(el("div", { class: "view-heading" }, el("h1", { text: "Scheduled reports" }), el("p", { class: "sub", text: "Kernel-managed digests and reports, delivered to the selected conversation and ordinary workspace files." })), notice,
      el("div", { class: "jobs-grid" },
        el("div", {},
          el("form", { class: "studio-form", on: { submit: event => { event.preventDefault(); act(async () => {
            const body = { conversation: conversation.value, name: name.value.trim(), message: message.value.trim(), kind: kind.value };
            if (kind.value === "every") body.everySeconds = Number(seconds.value);
            else if (kind.value === "cron") { body.expression = expression.value.trim(); body.timeZone = zone.value.trim(); }
            else { if (!at.value) throw new Error("Choose a one-time date/time."); body.at = new Date(at.value).toISOString(); }
            const result = await ctx.api(editing ? `/api/jobs/${encodeURIComponent(editing)}` : "/api/jobs", editing ? "PUT" : "POST", body);
            reset(); choose(); return result;
          }); } } }, field("Job name", name), field("Delivery conversation", conversation), field("Report request and selected sources", message), field("Schedule type", kind), timed, repeated, once,
            el("div", { class: "row" }, save, cancel)), status),
        el("section", { class: "studio-section jobs-saved" }, el("div", { class: "row" }, el("h2", { text: "Saved jobs" }), refreshJobs), listing)));
    ctx.bus.on("jobs-changed", () => { if (!root.hidden && !busy) load(); });
    ctx.bus.on("workspace-changed", () => { request++; deliveryKey = ""; reset(); listing.replaceChildren(); if (!root.hidden) load(); });
  },
  show() { load(); clearInterval(poll); poll = setInterval(load, 15000); },
  hide() { request++; clearInterval(poll); poll = null; },
};
