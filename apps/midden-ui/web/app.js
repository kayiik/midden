import sessionsView from "/js/sessions.js";
import evidenceView from "/js/evidence.js";
import sourcesView from "/js/sources.js";
import modelsView from "/js/models.js";
import studioView from "/js/studio.js";
import projectView from "/js/project.js";
import usageView from "/js/usage.js";
import capabilitiesView from "/js/capabilities.js";
import jobsView from "/js/jobs.js";
import { revisionPanel } from "/js/revisions.js";
import { quoteCheck } from "/js/quote.js";
import { markdown, renderMarkdown } from "/js/markdown.js";
import { button, dialog, recordRow } from "/js/components.js";

const $ = id => document.getElementById(id);
const ROUTES = ["studio", "project", "usage", "capabilities", "jobs", "sessions", "evidence", "sources", "files", "assistant", "models"];
const NAV = { evidence: "sessions" };
const views = { studio: studioView, project: projectView, usage: usageView, capabilities: capabilitiesView, jobs: jobsView,
  sessions: sessionsView, evidence: evidenceView, sources: sourcesView, models: modelsView };
const route = { name: "", params: [] };
const listeners = new Map();
const bus = {
  on(name, fn) { if (!listeners.has(name)) listeners.set(name, new Set()); listeners.get(name).add(fn); return () => listeners.get(name).delete(fn); },
  emit(name, data) { for (const fn of listeners.get(name) || []) { try { fn(data); } catch (reason) { console.error(reason); } } },
};
const state = { csrf: "", current: null, sessions: [], files: [], cache: new Map(), active: null, turnTimer: null,
  completed: new Set(), seq: 0, revision: 0, connected: false, sending: false, creating: false,
  canceling: false, interrupted: false, source: null, selectedFile: null, selectedDigest: "", selectedByteDigest: "", fileRequest: 0, filesRequest: 0, statusRequest: 0,
  workspaceId: "", scope: 0, booting: true, selectionMade: false, modelConfigured: false, modelSetupError: "", drafts: new Map(), visiblePermission: null,
  questionInView: null, status: null, context: [], contexts: new Map(), contextOpen: false, focusComposer: false, stopped: false, fileSource: false, fileFilter: "" };
const entry = (id = state.current) => {
  if (!state.cache.has(id)) state.cache.set(id, { messages: [], outcomes: [], activity: [], questions: [], live: null, loaded: false, loading: false, request: 0 });
  return state.cache.get(id);
};
function node(tag, className = "", text = "") {
  const element = document.createElement(tag);
  element.className = className;
  element.textContent = text;
  if (className === "error") element.setAttribute("role", "alert");
  return element;
}
function error(message, target = "notice") {
  $(target === "notice" ? "noticeText" : target).textContent = message instanceof Error ? message.message : String(message);
  $(target).hidden = false;
  if (target === "filesError" && $("previewDialog").open) error(message, "previewError");
}
const clearError = target => { $(target).hidden = true; if (target === "filesError") $("previewError").hidden = true; };
const run = (action, target = "notice") => action().catch(reason => error(reason, target));
const list = (data, key) => {
  if (!Array.isArray(data?.[key])) throw new Error(`Midden returned an invalid ${key} list.`);
  return data[key];
};
function draft(id = state.current, workspace = state.workspaceId) {
  const key = `midden:draft:v1:${encodeURIComponent(workspace)}:${id === null ? "new" : `session:${encodeURIComponent(id)}`}`;
  if (!state.drafts.has(key)) {
    const record = { key, text: "", dirty: false, loadFailed: false, issue: "" };
    try {
      if (!workspace) throw new Error("Workspace identity unavailable");
      record.text = localStorage.getItem(key) || "";
    } catch (reason) { record.loadFailed = true; record.issue = reason.name; }
    state.drafts.set(key, record);
  }
  return state.drafts.get(key);
}
function persistDraft(record) {
  try {
    if (record.loadFailed) throw new Error("Draft storage could not be read");
    if (record.clearValue !== undefined) {
      const stored = localStorage.getItem(record.key);
      if (stored === record.clearValue) localStorage.removeItem(record.key);
      else if (stored) record.text = stored;
      delete record.clearValue;
    } else if (record.text) localStorage.setItem(record.key, record.text);
    else localStorage.removeItem(record.key);
    record.dirty = false; record.issue = "";
  } catch (reason) { record.dirty = true; record.issue = reason.name; }
  renderDraftStatus();
}
function setDraft(record, text) {
  record.text = text; record.dirty = true; delete record.clearValue;
  persistDraft(record);
}
function clearMatchingDraft(record, text) {
  if (record.text !== text) return;
  record.text = ""; record.clearValue = text; record.dirty = true;
  persistDraft(record);
}
function renderDraftStatus() {
  if (!state.workspaceId) return;
  const current = draft(), issue = [...state.drafts.values()].find(record => record.issue || record.dirty);
  $("draftState").hidden = !current.text && !issue;
  $("draftStatus").textContent = issue ? `Draft not saved (${issue.issue || "storage unavailable"}). Keep this tab open and retry.` : "Draft saved on this device.";
  $("draftStatus").classList.toggle("storage-error", !!issue);
  $("retryDrafts").hidden = !issue;
}
function retryDrafts() {
  for (const record of state.drafts.values()) {
    if (!record.dirty && !record.issue) continue;
    if (record.loadFailed) {
      try {
        const stored = localStorage.getItem(record.key);
        if (record.dirty && record.text && stored && stored !== record.text) {
          record.issue = "another draft is saved; copy this text before reloading"; continue;
        }
        if (!record.dirty) record.text = stored || "";
        record.loadFailed = false;
      } catch (reason) { record.issue = reason.name; continue; }
    }
    persistDraft(record);
  }
  $("message").value = draft().text; controls();
}
function bindWorkspace(id) {
  if (state.workspaceId === id) return false;
  const rebinding = !!state.workspaceId;
  state.scope++; state.workspaceId = id; state.booting = true; state.selectionMade = false;
  state.source?.close(); state.source = null; state.connected = false; state.interrupted = false;
  state.current = null; state.cache = new Map(); state.sessions = []; state.files = [];
  state.active = null; state.completed.clear(); state.seq = 0; state.revision++;
  state.sending = false; state.creating = false; state.canceling = false; state.visiblePermission = null; state.questionInView = null;
  state.focusComposer = false;
  state.fileRequest++; state.filesRequest++; state.selectedFile = null; state.selectedDigest = ""; state.selectedByteDigest = "";
  state.contexts.clear(); state.context = savedContext(null); state.contextOpen = false; renderContext();
  $("previewDialog").close(); $("fileFrame").removeAttribute("src");
  $("filePreview").hidden = true; $("fileEmpty").hidden = false; clearError("notice");
  $("message").value = draft(null).text;
  if (rebinding) bus.emit("workspace-changed", id);
  return true;
}
async function request(path, method = "GET", body, signal, timeoutMs = 30000) {
  if (method !== "GET" && !state.csrf) throw new Error("Midden has not supplied a CSRF token. Reload Midden before trying again.");
  const headers = method === "GET" ? {} : { "X-Midden-CSRF": state.csrf };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const timeout = AbortSignal.timeout(Number.isFinite(timeoutMs) && timeoutMs > 0 ? timeoutMs : 30000);
  const response = await fetch(path, { method, headers, credentials: "same-origin", cache: "no-store",
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout });
  if (!response.ok) {
    let failure;
    try { failure = await response.json(); } catch { throw new Error(`HTTP ${response.status}: Midden returned a non-JSON error.`); }
    throw new Error(typeof failure.error === "string" ? failure.error : `HTTP ${response.status}: request failed.`);
  }
  return response;
}
async function api(path, method = "GET", body, signal, timeoutMs) {
  const response = await request(path, method, body, signal, timeoutMs);
  if (response.status === 204) return null;
  try { return await response.json(); } catch { throw new Error(`Invalid JSON response from ${path}.`); }
}
const date = value => value && Number.isFinite(Date.parse(value)) ? new Date(value).toLocaleString() : "Date not reported";
const size = value => Number.isFinite(value) ? (value < 1024 ? `${value} B` : value < 1048576 ? `${(value / 1024).toFixed(1)} KB` : `${(value / 1048576).toFixed(1)} MB`) : "Size not reported";
const args = value => typeof value === "string" ? value : JSON.stringify(value ?? {}, null, 2);
const pending = item => item.activity.filter(event => event.type === "permission" && !event.result);
// The assistant's questions that still wait for the person's answer.
const asking = item => item.questions.filter(card => !card.result);
function active(raw, sessionId) {
  const turnId = typeof raw === "string" ? raw : raw?.turnId || raw?.id;
  if (!turnId || state.completed.has(turnId)) return null;
  const startedAt = state.active?.turnId === turnId && Number.isFinite(state.active.startedAt) ? state.active.startedAt : Date.now();
  return { turnId, sessionId: raw?.sessionId || sessionId, startedAt };
}
function syncTurnTimer() {
  if (state.active && !state.stopped) {
    if (!state.turnTimer) state.turnTimer = setInterval(() => {
      if (!state.active || state.stopped) { syncTurnTimer(); return; }
      controls();
    }, 1000);
  } else if (state.turnTimer) {
    clearInterval(state.turnTimer);
    state.turnTimer = null;
  }
}
function workingLabel(item) {
  const elapsed = state.active?.startedAt ? Math.floor((Date.now() - state.active.startedAt) / 1000) : 0;
  if (elapsed < 3) return "Working...";
  const tools = item.activity.filter(event => event.type === "tool").length;
  return tools ? `Working... (${elapsed}s · ${tools} tool ${tools === 1 ? "step" : "steps"})` : `Working... (${elapsed}s)`;
}
function controls() {
  const item = entry();
  syncTurnTimer();
  $("message").disabled = !state.csrf || state.booting || state.creating || (!!state.current && !item.loaded);
  $("message").readOnly = state.sending;
  $("send").disabled = $("message").disabled || !state.modelConfigured || !state.connected || state.sending || item.loading || !!item.error || !!state.active || !$("message").value.trim();
  $("newSession").disabled = !state.csrf || state.booting || !state.modelConfigured || state.creating || state.sending;
  $("stop").hidden = !state.active;
  $("stop").disabled = state.canceling || !state.csrf;
  $("turnStatus").textContent = state.active ? (state.canceling ? "Stopping..." : asking(entry(state.active.sessionId)).length ? "Your answer needed" :
    pending(entry(state.active.sessionId)).length ? "Permission needed" :
    state.active.sessionId && state.active.sessionId !== state.current ? "Running in another conversation" : workingLabel(item)) :
    state.booting ? "Loading workspace..." : state.creating ? "Creating conversation..." : state.sending ? "Starting turn..." : item.loading ? "Loading conversation..." : item.error ? "Conversation unavailable" : state.modelSetupError ? "Model setup needed" : !state.modelConfigured ? "Set up model to send" :
    item.outcomes.at(-1)?.status === "failed" ? "Last turn failed" : state.csrf ? "Ready" : "Midden not loaded";
  if (state.interrupted) $("turnStatus").textContent = state.source?.readyState === EventSource.CLOSED ? "Live updates stopped. Reload Midden to reconnect." :
    `Live updates interrupted. ${state.active ? "Stop is available." : "Reconnecting..."}`;
  $("activeSession").hidden = !state.active?.sessionId || state.active.sessionId === state.current;
  $("deleteSession").hidden = !state.current || state.active?.sessionId === state.current;
  $("deleteSession").disabled = !state.csrf || state.booting || state.sending || item.loading;
  $("quitApp").disabled = !state.csrf;
  $("setupModel").hidden = !state.csrf || state.modelConfigured;
  document.body.classList.toggle("has-permissions", pending(item).length > 0);
  document.body.classList.toggle("has-questions", asking(item).length > 0);
  for (const card of item.questions) updateQuestionCard(card);
  renderDraftStatus();
}
function renderModel(model) {
  state.modelSetupError = typeof model.setupError === "string" ? model.setupError.trim() : "";
  if (!state.modelSetupError && model.freeCheck && model.freeCheck !== "tested") {
    const reason = model.freeCheck === "failed" ? "failed its tool check" : "needs a tool check";
    state.modelSetupError = `${model.defaultModel} ${reason}. Open Models to check it or choose another model. Your draft stays here.`;
  }
  state.modelConfigured = model.configured === true && !state.modelSetupError;
  const chip = $("modelChip");
  chip.textContent = state.modelConfigured ? (model.summary || model.defaultModel || "Model selected") :
    state.modelSetupError ? "Model setup needed" : "No model connected";
  chip.title = state.modelConfigured ? `Model: ${chip.textContent}` : "Connect a model in Models";
  chip.classList.toggle("ok", state.modelConfigured);
  chip.classList.toggle("warn", !state.modelConfigured);
  $("modelSetupError").textContent = state.modelSetupError;
  $("modelSetupNotice").hidden = !state.modelSetupError;
}
async function loadStatus() {
  const version = ++state.statusRequest, revision = state.revision;
  const data = await api("/api/status");
  if (version !== state.statusRequest) return;
  if (typeof data?.csrfToken !== "string" || !data.csrfToken || !data.model || typeof data.workspaceId !== "string" || !data.workspaceId) throw new Error("Incomplete status from Midden. A stable workspace ID, model status and CSRF token are required.");
  const skills = list(data, "skills");
  const changed = bindWorkspace(data.workspaceId);
  if (state.csrf && state.csrf !== data.csrfToken) { state.seq = 0; state.completed.clear(); }
  state.csrf = data.csrfToken;
  const workspace = String(data.workspace || "");
  const workspaceText = /[\\/]/.test(workspace)
    ? `…/${workspace.split(/[\\/]+/).filter(Boolean).slice(-3).join("/")}`
    : workspace;
  $("workspace").textContent = workspaceText;
  $("workspace").title = data.workspace;
  const coreVersion = String(data.coreVersion || "").replace(/^midden\s+/i, "");
  $("versions").textContent = `Midden ${data.uiVersion || "(version not reported)"} · powered by ${data.kernelName || "Compa"} ${data.kernelVersion || ""} · core ${coreVersion || "not reported"}`;
  $("appNotice").textContent = typeof data.notice === "string" ? data.notice : "";
  $("appNotice").hidden = !$("appNotice").textContent;
  renderModel(data.model);
  data.model.configured = state.modelConfigured;
  state.status = data;
  $("skills").replaceChildren(...skills.map(skill => {
    const li = node("li"); li.append(node("strong", "", skill.name), node("p", "quiet", skill.description)); return li;
  }));
  if (!skills.length) $("skills").append(node("li", "quiet", "No skills reported by Midden."));
  if (changed || revision === state.revision) {
    const next = active(data.activeTurn, state.active?.sessionId);
    if (next?.turnId !== state.active?.turnId) state.canceling = false;
    state.active = next;
    for (const item of state.cache.values()) {
      pending(item).filter(event => event.turnId !== next?.turnId).forEach(event => { event.result = "No longer pending"; });
      asking(item).filter(card => card.turnId !== next?.turnId).forEach(card => { card.result = QUESTION_OUTCOMES.ended; });
    }
    renderActivity(); renderQuestions(); renderSessions();
  }
  controls();
  bus.emit("status", data);
  return changed;
}
function renderSessions() {
  const focused = document.activeElement?.dataset.session;
  $("sessionCount").textContent = state.sessions.length ? String(state.sessions.length) : "";
  $("sessionList").replaceChildren(...state.sessions.map(session => {
    const button = node("button"); button.type = "button"; button.dataset.session = session.id; button.setAttribute("aria-current", String(session.id === state.current));
    const needs = pending(entry(session.id)).length, asked = asking(entry(session.id)).length;
    button.append(node("strong", "", session.title || "Untitled conversation"),
      node("small", "", asked ? "Midden asks you a question" : needs ? `${needs} permission decision${needs === 1 ? "" : "s"} needed` : date(session.updated)));
    button.addEventListener("click", () => run(async () => { await choose(session.id); if (state.current === session.id) $("message").focus(); }));
    return button;
  }));
  if (!state.sessions.length) $("sessionList").append(node("p", "quiet", "Your first message starts a conversation."));
  if (focused) [...$("sessionList").children].find(button => button.dataset.session === focused)?.focus({ preventScroll: true });
  $("sessionTitle").textContent = state.sessions.find(session => session.id === state.current)?.title || "New conversation";
  $("sessionTitle").title = $("sessionTitle").textContent;
}
async function loadSessions() {
  const scope = state.scope;
  $("refreshSessions").disabled = true;
  try {
    const sessions = list(await api("/api/sessions"), "sessions");
    if (scope !== state.scope) return;
    state.sessions = sessions; renderSessions();
  }
  catch (reason) {
    if (scope !== state.scope) return;
    if (!state.sessions.length) $("sessionList").replaceChildren(node("p", "quiet", "Conversations unavailable. Refresh to retry."));
    throw reason;
  } finally { if (scope === state.scope) $("refreshSessions").disabled = false; }
}
function message(role, content, at, contextRefs) {
  return messageView(role, content, at, contextRefs);
}
function messageView(role, content, at, contextRefs) {
  const article = node("article", `message ${role === "user" ? "user" : "assistant"}`);
  const header = node("header");
  header.append(node("strong", "", role === "user" ? "You" : role === "assistant" ? "Midden" : role), node("span", "", at ? date(at) : ""));
  // The person's words show as typed; the assistant's replies are formatted.
  article.append(header, role === "user" ? node("pre", "", content) : markdown(content));
  if (role === "user" && Array.isArray(contextRefs) && contextRefs.length) {
    const box = node("aside", "message-context");
    box.append(node("strong", "", "Context selected for this turn"));
    box.append(node("ul", "", ""));
    const list = box.querySelector("ul");
    for (const ref of contextRefs) {
      const chip = ref.kind === "session" ? { kind: "session", tool: ref.tool, id: ref.id } :
        ref.kind === "record" ? { kind: "record", view: ref.view, record: ref.record } :
        ref.kind === "collection" ? { kind: "collection", path: ref.path, digest: ref.digest } :
        ref.kind === "file" ? { kind: "file", path: ref.path, digest: ref.digest } : null;
      if (chip) list.append(node("li", "", contextDisplay(chip).replace(/^-\s*/, "")));
    }
    article.append(box);
  }
  return article;
}
const nearBottom = () => $("chatScroll").scrollHeight - $("chatScroll").scrollTop - $("chatScroll").clientHeight < 90;
const scrollBottom = () => { $("chatScroll").scrollTop = $("chatScroll").scrollHeight; };
function renderLive() {
  const item = entry(), live = item.live, last = item.messages.at(-1), pinned = nearBottom();
  let element = $("liveMessage");
  if (!live?.text || (last?.role === "assistant" && last.content === live.text)) { element?.remove(); return; }
  if (!element) {
    element = message("assistant", "", ""); element.id = "liveMessage";
    // The reply belongs to the latest turn, so it goes before that turn's status.
    let status = null;
    for (let last = $("messages").lastElementChild; last?.classList.contains("turn-outcome"); last = last.previousElementSibling) status = last;
    $("messages").insertBefore(element, status);
  }
  renderMarkdown(live.text, element.querySelector(".md"));
  $("welcome").hidden = true;
  if (pinned) scrollBottom();
}
function outcomeNote(outcome, request) {
  const note = node("aside", "turn-outcome"); note.setAttribute("role", "note");
  note.dataset.status = outcome.status;
  note.append(node("strong", "", `Turn status: ${outcome.status[0].toUpperCase()}${outcome.status.slice(1)}`), node("small", "", date(outcome.at)));
  if (outcome.status === "failed" && request?.role === "user") {
    const detail = outcome.error || "";
    const hint = /HTTP 413|PAYLOAD_TOO_LARGE/i.test(detail) ? "This request was too large for the provider. Try another model or a smaller selection." :
      /HTTP 429|quota_exceeded/i.test(detail) ? "The provider is busy or out of quota. Wait or choose another model." :
      /tool call|support tools/i.test(detail) ? "This model could not use tools. Check another model in Models." :
      "Review any work already done before trying again.";
    const restore = button("Restore draft", { small: true, onClick: () => {
      if (state.sending || state.creating || state.active) { error("Wait for the current turn to finish."); return; }
      let stored;
      try { stored = localStorage.getItem(draft().key); }
      catch { error("Cannot check for a newer saved draft. Copy the original request manually."); return; }
      if (stored || $("message").value || draft().text || state.context.length) {
        error("Your current draft or selection is still here. Clear it before restoring another request."); return;
      }
      if (request.context?.length && !addContext(request.context)) return;
      ctx.assistant.prefill(request.content);
      $("message").focus();
    } });
    const models = node("a", "", "Change model");
    models.href = "#/models";
    const actions = node("div", "row");
    actions.append(restore, models);
    note.append(node("p", "", hint + " Restoring the request does not send it."), actions);
    if (detail) note.append(node("p", "quiet", detail));
  } else if (outcome.error) note.append(node("p", "", outcome.error));
  return note;
}
function resultButton(turnId, index, label) {
  const session = state.current, scope = state.scope;
  const control = node("button", "compact", label);
  control.type = "button";
  control.addEventListener("click", () => run(async () => {
    const current = await api(`/api/sessions/${encodeURIComponent(session)}/result?turn=${encodeURIComponent(turnId)}&index=${index}`);
    if (state.current !== session || state.scope !== scope || route.name !== "assistant") return;
    if (current.kind === "record" && current.path) {
      const modal = dialog(`Record from ${current.path}`);
      modal.body.append(recordRow(current.entry));
      modal.actions.append(button("Open collection", { onClick: () => {
        modal.close(); ctx.navigate(`#/sources/${encodeURIComponent(current.path)}`);
      } }), button("Close", { onClick: () => modal.close() }));
      modal.open();
      return;
    }
    if (current.kind === "record") ctx.navigate(`#/evidence/${encodeURIComponent(current.view)}/${encodeURIComponent(current.record)}`);
    if (current.kind === "file") ctx.navigate(`#/files/${encodeURIComponent(current.path)}/${encodeURIComponent(current.digest)}`);
    if (current.kind === "collection") ctx.navigate(`#/sources/${encodeURIComponent(current.path)}`);
  }));
  return control;
}
function resultLinks(outcome, known) {
  const box = node("aside", "row result-links");
  box.setAttribute("aria-label", "Results from this turn");
  const records = outcome.references.filter(ref => ref.kind === "record");
  const group = records.length > 1 ? node("details", "record-results") : box;
  if (group !== box) {
    group.append(node("summary", "", `Records read (${records.length})`));
    box.append(group);
  }
  for (const [index, ref] of outcome.references.entries()) {
    // Keep original server indexes, but only offer the last edit to each file in this turn.
    if (ref.kind === "file" && outcome.references.findLastIndex(r => r.kind === "file" && r.path === ref.path) !== index) continue;
    const label = { record: `Open record ${ref.record}`, file: `Open file: ${ref.path}`, collection: `Open collection: ${ref.path}` }[ref.kind];
    if (!label) continue;
    const control = resultButton(outcome.turnId, index, label);
    if (ref.kind !== "record") { box.append(control); continue; }
    control.dataset.record = ref.record;
    control.title = ref.record;
    if (group === box) control.textContent = "Open record";
    group.append(control);
    // A search and a read can show the same window. Different source
    // versions with the same record ID must not silently replace each other.
    const prior = known.get(ref.record);
    const sameSource = prior && (ref.digest && prior.digest ? prior.digest === ref.digest : ref.view && prior.view === ref.view);
    known.set(ref.record, known.has(ref.record) && !sameSource ? null :
      { view: ref.view, digest: ref.digest, turn: outcome.turnId, index });
  }
  if (outcome.resultsClipped) box.append(node("small", "quiet", "Some results are not shown. Open Sessions to inspect more."));
  return box;
}
function linkCitations(reply, known) {
  if (!reply || !known.size) return;
  const labels = new Map();
  function citation(id) {
    const result = known.get(id);
    if (!labels.has(result)) labels.set(result, `Source ${labels.size + 1}`);
    const control = resultButton(result.turn, result.index, labels.get(result));
    control.title = id;
    control.classList.add("link", "citation");
    control.setAttribute("aria-label", `Open record ${id}`);
    return control;
  }
  // Models return plain or bracketed IDs as well as inline code. Match
  // complete tokens only, never substrings of other IDs, links or examples.
  const walker = document.createTreeWalker(reply.querySelector(".md"), NodeFilter.SHOW_TEXT);
  const texts = [];
  while (walker.nextNode()) {
    if (!walker.currentNode.parentElement.closest("pre, a")) texts.push(walker.currentNode);
  }
  for (const text of texts) {
    const code = text.parentElement.closest("code");
    if (code) {
      if (known.get(code.textContent)) code.replaceWith(citation(code.textContent));
      continue;
    }
    const parts = [];
    let start = 0;
    for (const match of text.data.matchAll(/(?:^|(?<=[\s[(]))[^\s,()[\]]{1,256}:\d+@\d+-\d+(?=$|[\s,\])!?;]|[.:](?:\s|$))/g)) {
      const id = match[0];
      if (!known.get(id)) continue;
      parts.push(text.data.slice(start, match.index), citation(id));
      start = match.index + id.length;
    }
    if (parts.length) text.replaceWith(...parts, text.data.slice(start));
  }
}
function renderChat() {
  const item = entry(), pinned = nearBottom(), hasMessages = !!item.messages.length || !!item.live?.text;
  // A turn's status is Midden's: it follows the turn's replies, before the
  // person's next message.
  const notes = new Map();
  const replies = new Map();
  const known = new Map();
  const messages = item.messages.map(m => message(m.role, m.content, m.at, m.context));
  item.messages.forEach((m, index) => { if (m.role === "assistant" && m.turnId) replies.set(m.turnId, index + 1); });
  for (const outcome of item.outcomes) {
    let at = replies.get(outcome.turnId) ?? outcome.messageIndex + 1;
    if (!replies.has(outcome.turnId) && !outcome.references?.length) {
      while (at < item.messages.length && item.messages[at].role !== "user") at++;
    }
    const additions = [];
    if (outcome.status !== "completed") additions.push(outcomeNote(outcome, item.messages[outcome.messageIndex]));
    if (outcome.references?.length) additions.push(resultLinks(outcome, known));
    linkCitations(messages[replies.get(outcome.turnId) - 1], known);
    notes.set(at, [...(notes.get(at) || []), ...additions]);
  }
  $("messages").replaceChildren(...messages.flatMap((element, index) => [...(notes.get(index) || []), element]),
    ...(notes.get(item.messages.length) || []));
  const uncoveredError = item.turnError && !item.outcomes.some(outcome => outcome.turnId === item.turnError.turnId);
  $("sessionError").hidden = !uncoveredError;
  $("sessionError").textContent = uncoveredError ? `Turn error: ${item.turnError.text}` : "";
  $("welcome").hidden = hasMessages || item.loading || !!item.error;
  $("sessionLoading").hidden = item.loaded || (!item.loading && !item.error);
  $("sessionLoading").textContent = item.error || "Loading conversation...";
  renderLive();
  renderQuestions();
  if (!hasMessages) $("chatScroll").scrollTop = 0;
  else if (pinned) scrollBottom();
  controls();
}
async function loadSession(id) {
  const item = entry(id), version = ++item.request, revision = state.revision, scope = state.scope;
  item.loading = true; item.error = "";
  if (id === state.current) renderChat();
  try {
    const data = await api(`/api/sessions/${encodeURIComponent(id)}`);
    if (version !== item.request || scope !== state.scope) return;
    const messages = list(data, "messages"), outcomes = data.outcomes === undefined ? [] : list(data, "outcomes");
    if (outcomes.some(outcome => !["running", "completed", "failed", "cancelled", "interrupted"].includes(outcome.status) ||
        !Number.isInteger(outcome.messageIndex) || messages[outcome.messageIndex]?.role !== "user" || !outcome.turnId)) throw new Error("Midden returned an invalid turn outcome.");
    item.messages = messages; item.outcomes = outcomes; item.loaded = true;
    // The event stream can replay an older reply before history arrives.
    // Keep a partial answer only while it belongs to the latest unfinished turn.
    const streamed = item.live && outcomes.find(o => o.turnId === item.live.turnId);
    if (streamed && (streamed.status === "completed" || streamed !== outcomes.at(-1))) item.live = null;
    outcomes.filter(outcome => outcome.status !== "running").forEach(outcome => state.completed.add(outcome.turnId));
    if (state.active && state.completed.has(state.active.turnId)) { state.active = null; state.canceling = false; }
    if (data.activeTurn && revision === state.revision) state.active = active(data.activeTurn, id);
    // Questions Midden reports waiting join those the page has; a question
    // asked while this request ran is not lost. A card goes once its turn has
    // ended, since the turn's reply keeps what was asked and answered.
    for (const raw of data.questions === undefined ? [] : list(data, "questions")) {
      if (!item.questions.some(card => card.questionId === raw?.questionId)) item.questions.push(questionCard(raw, id));
    }
    item.questions = item.questions.filter(card => !state.completed.has(card.turnId) && (!card.result || card.turnId === state.active?.turnId));
  } catch (reason) {
    if (scope !== state.scope) return;
    if (version === item.request) item.error = reason.message;
    throw reason;
  } finally {
    if (version === item.request) item.loading = false;
    if (scope === state.scope && id === state.current) {
      state.visiblePermission = null; renderChat(); renderActivity();
    }
  }
}
async function choose(id, load = true) {
  state.current = id; state.selectionMade = true; state.visiblePermission = null;
  state.context = savedContext(id); state.contextOpen = false; renderContext();
  if (route.name === "assistant") history.replaceState(null, "", id === null ? "#/assistant" : `#/assistant/${encodeURIComponent(id)}`);
  $("message").value = draft(id).text;
  renderSessions(); renderChat(); renderActivity();
  if (load && id !== null) await loadSession(id);
}
async function createSession(title = "") {
  const scope = state.scope;
  const data = await api("/api/sessions", "POST", title ? { title } : {});
  if (scope !== state.scope) return null;
  if (!data?.id) throw new Error("Midden did not return a conversation ID.");
  if (!state.sessions.some(session => session.id === data.id)) state.sessions.unshift(data);
  entry(data.id).loaded = true;
  return data.id;
}
async function newSession() {
  if ($("newSession").disabled) return;
  const scope = state.scope;
  state.creating = true; controls(); clearError("notice");
  try { const id = await createSession(); if (scope === state.scope) await choose(id, false); }
  finally { if (scope === state.scope) { state.creating = false; controls(); } }
  if (scope === state.scope) $("message").focus();
}
// forgetSession drops a deleted conversation from the page, with its draft.
async function forgetSession(id) {
  state.sessions = state.sessions.filter(session => session.id !== id);
  state.cache.delete(id);
  rememberContext(id, []); state.contexts.delete(id);
  const record = draft(id); setDraft(record, ""); state.drafts.delete(record.key);
  if (state.current === id) await choose(state.sessions[0]?.id ?? null);
  else renderSessions();
}
async function deleteSession() {
  const id = state.current;
  if (!id || $("deleteSession").disabled) return;
  const title = state.sessions.find(session => session.id === id)?.title || "this conversation";
  if (!confirm(`Delete “${title}”? Its messages are removed from Midden, including the assistant's own record of them. Files it made stay in your files.`)) return;
  clearError("notice");
  await api(`/api/sessions/${encodeURIComponent(id)}`, "DELETE");
  await forgetSession(id);
  $("announcement").textContent = "Conversation deleted.";
}
async function quitApp() {
  if ($("quitApp").disabled) return;
  const running = state.active ? " The running turn will be stopped; files it already wrote stay." : "";
  if (!confirm(`Quit Midden?${running} To use it again, start it from its Start entry or run midden-ui.`)) return;
  await api("/api/quit", "POST", {});
  state.stopped = true;
  state.source?.close(); state.source = null;
  if ($("previewDialog").open) $("previewDialog").close();
  document.body.dataset.stopped = "true";
  $("stopped").hidden = false;
}
function contextBlock() {
  if (!state.context.length) return "";
  return ["Context selected in Midden:", ...state.context.map(contextDisplay)].join("\n");
}
function normalizeCollectionDigest(value) {
  const text = String(value || "").trim().toLowerCase();
  if (!text) return "";
  if (/^sha256:[0-9a-f]{64}$/.test(text)) return text;
  return /^[0-9a-f]{64}$/.test(text) ? `sha256:${text}` : text;
}
function normalizeFileDigest(value) {
  const text = String(value || "").trim().toLowerCase();
  return text.replace(/^sha256:/, "");
}
function contextDisplay(chip) {
  switch (chip.kind) {
    case "session":
      return chip.tool && chip.id ? `- Session: ${chip.tool} / ${chip.id}` : "- Session";
    case "record":
      return `- Pinned record: view ${chip.view || "unknown"}, record ${chip.record || "unknown"}`;
    case "collection":
      return `- Collection: ${chip.path || "unknown"} · ${normalizeCollectionDigest(chip.digest) || "digest unavailable"}`;
    case "file":
      return `- Workspace file: ${chip.path || "unknown"} · ${normalizeFileDigest(chip.digest) || "digest unavailable"}`;
    default:
      return "";
  }
}
function contextRef(chip) {
  const { kind, tool, id, view, record, path, digest } = chip || {};
  const valid = (...fields) => fields.every(v => typeof v === "string" && v.length > 0);
  if (kind === "session" && valid(tool, id)) return { kind, tool, id };
  if (kind === "record" && valid(view, record)) return { kind, view, record };
  if (kind === "collection" && valid(path) && /^sha256:[0-9a-f]{64}$/.test(normalizeCollectionDigest(digest)))
    return { kind, path, digest: normalizeCollectionDigest(digest) };
  if (kind === "file" && valid(path) && /^[0-9a-f]{64}$/.test(normalizeFileDigest(digest)))
    return { kind, path, digest: normalizeFileDigest(digest) };
  return null;
}
const contextKey = id => `midden:turn-context:v1:${encodeURIComponent(state.workspaceId)}:${id === null ? "new" : `session:${encodeURIComponent(id)}`}`;
function savedContext(id) {
  if (state.contexts.has(id)) return state.contexts.get(id);
  let chips = [];
  try {
    const raw = sessionStorage.getItem(contextKey(id));
    if (raw && raw.length <= 16384) {
      const refs = JSON.parse(raw);
      if (Array.isArray(refs) && refs.length <= 16) chips = refs.map(contextRef).filter(Boolean);
    }
  } catch { /* The in-memory selection still works when storage is disabled. */ }
  state.contexts.set(id, chips);
  return chips;
}
function rememberContext(id, chips) {
  state.contexts.set(id, chips);
  try {
    if (chips.length) sessionStorage.setItem(contextKey(id), JSON.stringify(chips.map(contextRef)));
    else sessionStorage.removeItem(contextKey(id));
  } catch { error("The selection could not be saved in this tab. Check it before sending after a reload."); }
}
function renderContext() {
  const chips = $("contextChips");
  chips.replaceChildren(...state.context.map((chip, index) => {
    const element = node("span", "chip ok"), remove = node("button", "chip-remove", "✕");
    const label = chip.label || chip.path || contextDisplay(chip).replace(/^-\s*/, "");
    element.append(node("span", "", label));
    remove.type = "button"; remove.setAttribute("aria-label", `Remove ${label} from the next message`);
    remove.addEventListener("click", () => { state.context.splice(index, 1); rememberContext(state.current, state.context); renderContext(); $("message").focus(); });
    element.append(remove);
    return element;
  }));
  $("contextTray").hidden = !state.context.length;
  $("contextPreview").textContent = contextBlock();
  $("contextPreview").hidden = !state.contextOpen || !state.context.length;
  $("contextPreviewToggle").setAttribute("aria-expanded", String(state.contextOpen && !!state.context.length));
}
function addContext(selection) {
  if (!selection) return true;
  const next = new Map(state.context.map(chip => [JSON.stringify(contextRef(chip)), chip]));
  for (const chip of Array.isArray(selection) ? selection : [selection]) {
    const ref = contextRef(chip);
    if (!ref) { error("This selection has no usable reference. Refresh it before attaching it."); return false; }
    next.set(JSON.stringify(ref), { ...ref, label: chip.label });
  }
  if (next.size > 16 || new TextEncoder().encode(`[${[...next.keys()].join(",")}]`).length > 16384) {
    error("Select fewer records for this message, or save them together in a collection."); return false;
  }
  state.context = [...next.values()]; rememberContext(state.current, state.context); renderContext(); return true;
}
async function send() {
  if ($("send").disabled) return;
  const typed = $("message").value, sentContext = [...state.context], sentRefs = sentContext.map(contextRef), scope = state.scope, workspace = state.workspaceId;
  const expectedModel = state.status.model.defaultModel;
  if (sentRefs.some(ref => !ref)) {
    throw new Error("A selected context reference is incomplete or stale. Remove it or reselect the source before sending.");
  }
  const sourceDraft = state.current === null ? draft(null, workspace) : null;
  state.sending = true; controls(); clearError("notice");
  try {
    let id = state.current;
    if (!id && sentRefs.length) {
      // Validate and claim the first turn atomically, so stale evidence
      // leaves the unassigned draft in place without creating an empty chat.
      const ack = await api("/api/sessions/new/turn", "POST", { message: typed, context: sentRefs, expectedModel });
      if (!ack?.sessionId || !ack.turnId) throw new Error("Missing turn acknowledgement. Reload before retrying.");
      clearMatchingDraft(sourceDraft, typed);
      if (scope !== state.scope) return;
      rememberContext(null, savedContext(null).filter(chip => !sentContext.includes(chip)));
      if (!state.completed.has(ack.turnId)) { state.active = active(ack.turnId, ack.sessionId); state.revision++; }
      if (state.current === null) await choose(ack.sessionId, false);
      await Promise.all([loadSessions(), loadSession(ack.sessionId)]);
      return;
    }
    if (!id) {
      id = await createSession();
      if (scope !== state.scope) return;
      const moved = draft(id, workspace); setDraft(moved, typed);
      if (!moved.dirty) clearMatchingDraft(draft(null, workspace), typed);
      rememberContext(id, sentContext);
      rememberContext(null, savedContext(null).filter(chip => !sentContext.includes(chip)));
      if (state.current === null) await choose(id, false);
    }
    const item = entry(id), before = item.messages.length, savedDraft = draft(id, workspace);
    const body = { message: typed, expectedModel };
    if (sentRefs.length) body.context = sentRefs;
    const data = await api(`/api/sessions/${encodeURIComponent(id)}/turn`, "POST", body);
    if (!data?.turnId) throw new Error("Midden did not return a turn ID. Reload before retrying to avoid a duplicate turn.");
    clearMatchingDraft(savedDraft, typed);
    if (sourceDraft) clearMatchingDraft(sourceDraft, typed);
    if (scope !== state.scope) return;
    if (sentRefs.length) {
      const remaining = savedContext(id).filter(chip => !sentContext.includes(chip));
      rememberContext(id, remaining);
      if (state.current === id) { state.context = remaining; state.contextOpen = false; renderContext(); }
    }
    // SSE may finish the turn and refresh history before the HTTP acknowledgement.
    if (!item.messages.slice(before).some(record => record.role === "user" && record.content === typed)) {
      item.messages.push({ role: "user", content: typed, context: sentRefs.length ? sentRefs : undefined });
    }
    if (item.live?.turnId !== data.turnId) item.live = null;
    if (!state.completed.has(data.turnId)) { state.active = active(data.turnId, id); state.revision++; }
    if (state.current === id) { $("message").value = savedDraft.text; renderChat(); scrollBottom(); $("message").focus(); }
    run(() => loadSession(id));
  } finally { if (scope === state.scope) { state.sending = false; controls(); } }
}
function toolSummary(event) {
  const tool = event.tool || "Tool", status = event.status || event.phase || "activity";
  if (tool !== "midden" || !Array.isArray(event.arguments?.args)) return `${tool} - ${status}`;
  return `midden ${event.arguments.args.slice(0, 2).join(" ")} - ${status}${event.effect ? ` (${event.effect})` : ""}`;
}
function toolResult(event) {
  const holder = node("div", "tool-result");
  let data = null;
  if (event.tool === "midden" && typeof event.result === "string") { try { data = JSON.parse(event.result); } catch { data = null; } }
  if (data && Array.isArray(data.sessions)) {
    holder.append(node("p", "quiet", `${data.sessions.length} session${data.sessions.length === 1 ? "" : "s"} listed`));
    const ul = node("ul", "result-list");
    data.sessions.slice(0, 8).forEach(session => { ul.append(node("li", "", `${session.tool} · ${session.title || "Untitled"} · ${date(session.updated)}`)); });
    holder.append(ul);
    const open = node("button", "compact", "Open in Sessions"); open.type = "button";
    open.addEventListener("click", () => { location.hash = "#/sessions"; });
    holder.append(open);
  } else if (data && Array.isArray(data.records)) {
    holder.append(node("p", "quiet", `${data.records.length} record${data.records.length === 1 ? "" : "s"}${data.matched_records !== undefined ? ` of ${data.matched_records} matched` : ""}`));
    const ul = node("ul", "result-list");
    data.records.slice(0, 6).forEach(record => { ul.append(node("li", "", `#${record.reference?.record_index ?? "?"} ${record.role || record.kind || ""}: ${String(record.text || "").slice(0, 200)}`)); });
    holder.append(ul);
    if (data.view_id) {
      const open = node("button", "compact", "Open in Evidence"); open.type = "button";
      open.addEventListener("click", () => { location.hash = `#/evidence/${encodeURIComponent(data.view_id)}`; });
      holder.append(open);
    }
  } else if (data && typeof data.path === "string" && Number.isFinite(data.record_count)) {
    holder.append(node("p", "quiet", `Collection ${data.path}: ${data.record_count} records`));
    const open = node("button", "compact", "Open in Sources"); open.type = "button";
    open.addEventListener("click", () => { location.hash = "#/sources"; });
    holder.append(open);
  } else if (event.result) {
    holder.append(node("pre", "", event.result));
  }
  if (event.resultTruncated) holder.append(node("p", "quiet", "Result shortened for display."));
  return holder;
}
function permissionTarget(event) {
  const a = event.arguments;
  if (!a || typeof a !== "object") return "";
  for (const key of ["path", "file", "command", "out", "url"]) {
    if (typeof a[key] === "string" && a[key].trim()) {
      const value = a[key].trim();
      return value.length > 80 ? `${value.slice(0, 77)}…` : value;
    }
  }
  return "";
}
function renderActivity() {
  const item = entry(), outstanding = pending(item);
  const focused = document.activeElement?.dataset.activityFocus;
  const urgent = node("div", "pending-permissions"), previous = node("details", "activity-history");
  const historySummary = node("summary", "", `Previous activity (${item.activity.length - outstanding.length})`);
  historySummary.dataset.activityFocus = "history";
  previous.open = !!item.historyOpen;
  previous.addEventListener("toggle", () => { if (previous.isConnected) item.historyOpen = previous.open; });
  previous.append(historySummary);
  $("activity").hidden = !item.activity.length;
  if (outstanding.length) $("activity").open = true;
  $("activitySummary").textContent = `Tool activity (${item.activity.length})${pending(item).length ? " - permission needed" : ""}`;
  for (const event of item.activity) {
    if (event.type === "error") { previous.append(node("p", "error", event.error || event.text || "Turn failed.")); continue; }
    if (event.type !== "permission") {
      const details = node("details", "tool"), summary = node("summary", "", toolSummary(event));
      summary.dataset.activityFocus = JSON.stringify(["tool", event.seq]);
      details.open = !!event.open;
      details.addEventListener("toggle", () => { if (details.isConnected) event.open = details.open; });
      details.append(summary, node("pre", "", args(event.arguments)));
      if (event.result || event.text) details.append(event.result ? toolResult(event) : node("pre", "", event.text));
      previous.append(details); continue;
    }
    const card = node("section", "permission"), actions = node("div", "permission-actions");
    card.dataset.permissionId = event.permissionId;
    card.setAttribute("aria-label", `Permission for ${event.tool}`);
    const inspect = node("details", "permission-arguments"), inspectSummary = node("summary", "", "Inspect arguments");
    inspectSummary.dataset.activityFocus = JSON.stringify([event.permissionId, "arguments"]);
    inspect.open = !!event.argumentsOpen;
    inspect.append(inspectSummary, node("pre", "", args(event.arguments)));
    inspect.addEventListener("toggle", () => { if (inspect.isConnected) event.argumentsOpen = inspect.open; });
    const targetSummary = permissionTarget(event);
    card.append(node("strong", "", `${event.tool} requests permission`),
      ...(targetSummary ? [node("p", "mono quiet permission-target", targetSummary)] : []), inspect);
    for (const allow of [true, false]) {
      const button = node("button", allow ? "primary" : "", allow ? "Allow" : "Deny");
      button.dataset.activityFocus = JSON.stringify([event.permissionId, allow]);
      button.type = "button"; button.disabled = !!event.result || !!event.busy;
      button.addEventListener("click", () => run(() => decide(event, allow)));
      actions.append(button);
    }
    const status = node("p", "", event.result || (event.busy ? "Sending decision..." : "Only this action will be authorized."));
    status.setAttribute("role", "status"); actions.append(status); card.append(actions);
    if (event.error) card.append(node("p", "error", event.error));
    (event.result ? previous : urgent).append(card);
  }
  previous.hidden = previous.children.length === 1;
  $("activityList").replaceChildren(urgent, previous);
  if (focused) {
    const restored = [...$("activityList").querySelectorAll("[data-activity-focus]")].find(element => element.dataset.activityFocus === focused);
    if (restored && !restored.disabled) restored.focus({ preventScroll: true });
  }
  controls();
  const first = outstanding[0]?.permissionId, sessionId = state.current;
  if (!first) { state.visiblePermission = null; return; }
  if (document.activeElement === $("message")) $("message").blur();
  requestAnimationFrame(() => {
    if (state.current !== sessionId || !item.loaded || item.loading || !$("chatScroll").clientHeight || !urgent.isConnected) return;
    const focusedCard = document.activeElement?.closest(".pending-permissions .permission");
    if (previous.contains(document.activeElement) || (state.visiblePermission === first && !focusedCard)) return;
    scrollBottom();
    state.visiblePermission = first;
  });
}
async function decide(event, allow) {
  if (event.busy || event.result) return;
  event.busy = true; event.error = ""; renderActivity();
  try {
    await api(`/api/permissions/${encodeURIComponent(event.permissionId)}`, "POST", { allow });
    event.result = allow ? "Allowed" : "Denied";
  } catch (reason) { event.error = reason.message; }
  finally {
    event.busy = false; renderActivity(); renderSessions(); controls();
    if (event.sessionId === state.current) ($("activityList").querySelector("button:not(:disabled)") || $("message")).focus();
  }
}
// Questions the assistant asks with choices. A card is built once and then
// updated, so what the person chose and typed survives every render.
const QUESTION_OUTCOMES = { answered: "Answered.", cancelled: "You cancelled the question.",
  expired: "Not answered in time; the assistant went on without it.", ended: "No longer waiting: the turn ended." };
function questionCard(raw, sessionId) {
  if (typeof raw?.questionId !== "string" || !raw.questionId || !Array.isArray(raw.questions) || !raw.questions.length ||
      raw.questions.some(question => typeof question?.question !== "string" || !Array.isArray(question.options))) {
    throw new Error("Midden returned an invalid question.");
  }
  return { questionId: raw.questionId, turnId: raw.turnId, sessionId, expiresAt: raw.expiresAt || "", questions: raw.questions,
    drafts: raw.questions.map(() => ({ selected: [], text: "" })), busy: false, error: "", result: "", element: null, parts: null };
}
const answered = card => card.drafts.every(draft => draft.selected.length || draft.text.trim());
function questionElement(card) {
  const prefix = `question-${card.questionId.replace(/[^A-Za-z0-9_-]/g, "")}`;
  const section = node("section", "question-card"), header = node("header"), form = node("form");
  section.setAttribute("aria-labelledby", `${prefix}-title`);
  const title = node("strong", "", card.questions.length === 1 ? "Midden asks" : `Midden asks ${card.questions.length} questions`);
  title.id = `${prefix}-title`;
  const until = Date.parse(card.expiresAt), waiting = node("small", "", Number.isFinite(until) ?
    `Waiting for your answer until ${new Date(until).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}` : "Waiting for your answer");
  header.append(title, waiting);
  card.questions.forEach((question, index) => {
    const fieldset = node("fieldset"), legend = node("legend"), draft = card.drafts[index];
    if (question.header) legend.append(node("span", "question-header", question.header));
    legend.append(document.createTextNode(question.question));
    if (question.multiple) legend.append(node("span", "quiet", " (choose any)"));
    fieldset.append(legend);
    question.options.forEach((option, number) => {
      const label = node("label", "question-option"), input = node("input"), text = node("span"), heading = node("span", "question-option-title");
      input.type = question.multiple ? "checkbox" : "radio"; input.name = `${prefix}-${index}`; input.value = String(option.label);
      heading.append(node("strong", "", String(option.label)));
      if (option.recommended) heading.append(node("span", "recommended", "Recommended"));
      text.append(heading);
      if (option.description) { const describe = node("small", "", option.description); describe.id = `${prefix}-${index}-${number}`; text.append(describe); input.setAttribute("aria-describedby", describe.id); }
      input.addEventListener("click", () => {
        if (question.multiple) draft.selected = input.checked ? [...new Set([...draft.selected, input.value])] : draft.selected.filter(value => value !== input.value);
        // A second click on the chosen option clears it, for an answer in one's own words.
        else if (draft.selected[0] === input.value) { input.checked = false; draft.selected = []; }
        else draft.selected = [input.value];
        card.error = ""; updateQuestionCard(card);
      });
      label.append(input, text); fieldset.append(label);
    });
    const own = node("label", "question-own", question.options.length ? "Or in your own words" : "Your answer"), words = node("textarea");
    words.rows = 2; words.maxLength = 2000;
    words.addEventListener("input", () => { draft.text = words.value; card.error = ""; updateQuestionCard(card); });
    own.append(words); fieldset.append(own); form.append(fieldset);
  });
  const actions = node("div", "question-actions"), send = node("button", "primary", "Send answer"), cancel = node("button", "", "Cancel question");
  const status = node("p", "quiet"), failure = node("p", "error");
  send.type = "submit"; cancel.type = "button"; status.setAttribute("role", "status"); failure.hidden = true;
  cancel.addEventListener("click", () => run(() => answerQuestion(card, true)));
  form.addEventListener("submit", event => { event.preventDefault(); run(() => answerQuestion(card, false)); });
  actions.append(send, cancel, status); form.append(actions);
  section.append(header, form, failure);
  card.parts = { form, send, cancel, status, failure, waiting, until: waiting.textContent };
  return section;
}
function updateQuestionCard(card) {
  const parts = card.parts;
  if (!parts) return;
  const done = !!card.result, locked = done || card.busy;
  for (const control of parts.form.querySelectorAll("input, textarea")) control.disabled = locked;
  parts.send.disabled = locked || !answered(card) || !state.csrf;
  parts.cancel.disabled = locked || !state.csrf;
  parts.send.hidden = parts.cancel.hidden = parts.status.hidden = done;
  parts.waiting.textContent = card.result || parts.until;
  parts.status.textContent = card.result || (card.busy ? "Sending your answer..." : answered(card) ? "Ready to send." :
    `Choose an option or write your own answer${card.questions.length > 1 ? " for each question" : ""}.`);
  parts.failure.textContent = card.error; parts.failure.hidden = !card.error;
  card.element.dataset.state = done ? "done" : "waiting";
}
function renderQuestions() {
  const item = entry(), container = $("questions");
  const cards = item.questions.map(card => { card.element ||= questionElement(card); updateQuestionCard(card); return card.element; });
  // Cards already shown stay in place, so focus and typing aren't disturbed.
  if (cards.length !== container.children.length || cards.some((element, index) => container.children[index] !== element)) container.replaceChildren(...cards);
  container.hidden = !cards.length;
  const shown = state.questionInView && item.questions.find(card => card.questionId === state.questionInView);
  if (shown?.element && item.loaded && $("chatScroll").clientHeight) {
    state.questionInView = null;
    if (document.activeElement === $("message")) $("message").blur();
    requestAnimationFrame(() => { if (shown.element.isConnected) scrollBottom(); });
  }
}
async function answerQuestion(card, cancel) {
  if (card.busy || card.result || (!cancel && !answered(card))) return;
  card.busy = true; card.error = ""; updateQuestionCard(card);
  try {
    const answers = card.drafts.map(draft => {
      const answer = {};
      if (draft.selected.length) answer.selected = draft.selected;
      if (draft.text.trim()) answer.text = draft.text.trim();
      return answer;
    });
    await api(`/api/questions/${encodeURIComponent(card.questionId)}`, "POST", cancel ? { cancel: true } : { answers });
    card.result ||= cancel ? QUESTION_OUTCOMES.cancelled : "Answer sent. Midden goes on with it.";
    $("announcement").textContent = cancel ? "Question cancelled." : "Answer sent.";
  } catch (reason) { card.error = reason.message; }
  finally {
    card.busy = false; updateQuestionCard(card); renderSessions(); controls();
    if (card.sessionId === state.current) {
      if (!card.error) $("message").focus();
      else (card.parts.send.disabled ? card.parts.form.querySelector("input, textarea") : card.parts.send)?.focus();
    }
  }
}
async function stop() {
  if (!state.active || state.canceling) return;
  const turnId = state.active.turnId;
  state.canceling = true; controls(); clearError("notice");
  try { await api("/api/cancel", "POST", { turnId }); }
  catch (reason) { state.canceling = false; controls(); throw reason; }
}
function receive(event) {
  if (!Number.isFinite(event.seq) || typeof event.type !== "string") throw new Error("Malformed live event. Reload Midden to resynchronize.");
  if (event.seq <= state.seq) return;
  state.seq = event.seq;
  if (event.type === "status") { run(async () => { if (await loadStatus()) await refreshWorkspace(); }); return; }
  if (event.type === "files_changed") { run(loadFiles, "filesError"); bus.emit("files-changed"); return; }
  if (event.type === "jobs_changed") { bus.emit("jobs-changed"); return; }
  if (event.type === "turn_results") {
    if (event.sessionId === state.current) run(() => loadSession(event.sessionId));
    return;
  }
  if (event.type === "conversations_changed") {
    run(async () => {
      await loadSessions();
      if (state.current && !state.sessions.some(session => session.id === state.current)) await forgetSession(state.current);
    });
    return;
  }
  if (event.type === "reply") {
    // A reply the assistant gave on its own, such as a scheduled task's.
    run(() => loadSession(event.sessionId)); run(loadSessions); run(loadFiles, "filesError"); bus.emit("jobs-changed"); bus.emit("files-changed");
    if (event.sessionId === state.current) $("announcement").textContent = "New reply from Midden.";
    return;
  }
  if (state.completed.has(event.turnId) && !["permission_result", "question_result"].includes(event.type)) return;
  if (!event.sessionId || !event.turnId) {
    if (event.type === "error") { error(event.error || event.text || "Midden error."); return; }
    throw new Error("Live turn event is missing its conversation or turn ID.");
  }
  const item = entry(event.sessionId);
  const otherTurn = state.active && state.active.turnId !== event.turnId;
  // Historical replays must not replace the active turn Midden reported.
  if (otherTurn && ["delta", "message", "permission", "question"].includes(event.type)) return;
  if (!otherTurn && ["delta", "message", "tool", "permission", "question"].includes(event.type)) {
    if (item.live && item.live.turnId !== event.turnId) { item.live = null; if (event.sessionId === state.current) renderLive(); }
    state.active = active(event.turnId, event.sessionId); state.revision++;
  }
  if (event.type === "delta" || event.type === "message") {
    if (typeof event.text !== "string") throw new Error("Live message is missing its text.");
    item.live = { turnId: event.turnId, text: event.text };
    if (event.sessionId === state.current) renderLive();
    if (event.type === "message") $("announcement").textContent = "Assistant response received.";
  } else if (event.type === "tool") {
    const earlier = event.callId && event.status !== "pending" ? item.activity.find(record => record.type === "tool" && record.callId === event.callId && record.status === "pending") : null;
    if (earlier) Object.assign(earlier, event); else item.activity.push(event);
  } else if (event.type === "permission") {
    if (!event.permissionId) throw new Error("Permission event is missing its ID.");
    if (!item.activity.some(record => record.permissionId === event.permissionId)) item.activity.push(event);
    if (event.sessionId === state.current) $("activity").open = true;
    $("announcement").textContent = "A tool needs your permission.";
  } else if (event.type === "permission_result") {
    const permission = item.activity.find(record => record.permissionId === event.permissionId);
    if (permission) permission.result = event.allow === true ? "Allowed" : event.allow === false ? "Denied" : "Decision recorded";
  } else if (event.type === "question") {
    if (!item.questions.some(card => card.questionId === event.questionId)) item.questions.push(questionCard(event, event.sessionId));
    if (event.sessionId === state.current) state.questionInView = event.questionId;
    $("announcement").textContent = "Midden asks you a question.";
  } else if (event.type === "question_result") {
    const card = item.questions.find(record => record.questionId === event.questionId);
    if (card) { card.result = QUESTION_OUTCOMES[event.status] || "No longer waiting."; card.busy = false; }
    if (card && event.sessionId === state.current && event.status !== "answered") $("announcement").textContent = `Midden's question: ${card.result}`;
  } else if (event.type === "turn_done" || event.type === "error") {
    state.completed.add(event.turnId);
    if (state.active?.turnId === event.turnId) { state.revision++; state.active = null; state.canceling = false; }
    pending(item).filter(record => record.turnId === event.turnId).forEach(record => { record.result = "No longer pending"; });
    // The turn's reply keeps what its questions asked and how they were
    // answered; its cards go when the reply loads.
    asking(item).filter(card => card.turnId === event.turnId).forEach(card => { card.result = QUESTION_OUTCOMES.ended; });
    if (event.type === "error") {
      item.activity.push(event);
      item.turnError = { turnId: event.turnId, text: event.error || event.text || "Turn failed." };
    }
    if (event.sessionId === state.current) $("announcement").textContent = event.type === "error" ? "Turn failed." : "Turn finished.";
    run(() => loadSession(event.sessionId)); run(loadSessions); run(loadFiles, "filesError");
  }
  if (!["delta", "message"].includes(event.type) && event.sessionId === state.current) { renderActivity(); renderQuestions(); }
  if (!["delta", "message", "tool"].includes(event.type)) renderSessions();
  controls();
}
function connect() {
  if (state.stopped || (state.source && state.source.readyState !== EventSource.CLOSED)) return;
  state.source?.close();
  const source = state.source = new EventSource("/api/events"), scope = state.scope;
  let opened = false;
  source.onopen = () => {
    if (scope !== state.scope) return;
    state.connected = true; state.interrupted = false; $("connection").textContent = "Live updates connected"; $("connection").classList.add("connected"); controls();
    if (opened) run(refresh);
    opened = true;
  };
  source.onerror = () => {
    if (scope !== state.scope) return;
    state.connected = false; state.interrupted = true; $("connection").textContent = "Live updates interrupted. Reconnecting; Stop is still available.";
    if (source.readyState === EventSource.CLOSED) {
      $("connection").textContent = "Live event stream closed. Reload Midden to reconnect.";
      error($("connection").textContent);
    }
    $("connection").classList.remove("connected"); controls();
  };
  source.onmessage = message => {
    if (scope !== state.scope) return;
    try { receive(JSON.parse(message.data)); } catch (reason) { error(`Live update error: ${reason.message}`); }
  };
}
function renderFiles() {
  const filter = $("fileFilter");
  if (filter) filter.value = state.fileFilter;
  const query = state.fileFilter.trim().toLowerCase();
  const shown = state.files.filter(file => !query || file.path.toLowerCase().includes(query));
  $("fileCount").textContent = query ? `${shown.length} of ${state.files.length}` : String(state.files.length);
  $("fileList").replaceChildren(...shown.map(file => {
    const li = node("li"), button = node("button"); button.type = "button";
    button.setAttribute("aria-current", String(file.path === state.selectedFile));
    button.append(node("strong", "", file.path), node("small", "", `${size(file.size)} - ${file.kind || "file"}`));
    button.addEventListener("click", () => run(() => selectFile(file.path), "filesError")); li.append(button); return li;
  }));
  if (!shown.length) $("fileList").append(node("li", "quiet", query ? "No files match the filter." : "No workspace files yet."));
}
function clearMedia(element) {
  element.querySelectorAll("audio, video").forEach(player => { player.pause(); player.removeAttribute("src"); player.load(); });
  element.replaceChildren();
}
function resolveFileTarget(target) {
  if (!target) return null;
  if (state.files.some(file => file.path === target)) return { file: target, filter: null };
  const prefix = `${target.replace(/\/+$/, "")}/`;
  const entries = state.files.filter(file => file.path.startsWith(prefix));
  if (!entries.length) return null;
  const preferred = ["manifest.json", "SKILL.md", "flow.json", "README.md"]
    .map(name => `${prefix}${name}`)
    .find(candidate => entries.some(file => file.path === candidate));
  return { file: preferred || entries[0].path, filter: prefix };
}
async function openFileTarget(target, digest = "") {
  const match = resolveFileTarget(target);
  if (digest && (!/^[0-9a-f]{64}$/.test(digest) || match?.file !== target)) {
    state.fileRequest++; state.selectedFile = null; state.selectedDigest = ""; state.selectedByteDigest = "";
    $("filePreview").hidden = true; $("fileEmpty").hidden = false;
    throw new Error("The referenced file version is unavailable. Select a current file separately.");
  }
  if (!match) return false;
  if (match.filter && state.fileFilter !== match.filter) { state.fileFilter = match.filter; renderFiles(); }
  if (match.file !== state.selectedFile || digest !== state.selectedDigest) await selectFile(match.file, digest);
  return true;
}
async function loadFiles() {
  const version = ++state.filesRequest, scope = state.scope;
  $("refreshFiles").disabled = true; clearError("filesError");
  try {
    const files = list(await api("/api/files"), "files");
    if (version !== state.filesRequest) return;
    state.files = files; renderFiles();
    if (route.name === "files" && route.params[0] && (route.params[0] !== state.selectedFile || (route.params[1] || "") !== state.selectedDigest) &&
        await openFileTarget(route.params[0], route.params[1])) return;
    const pinnedDigest = route.name === "files" ? (route.params[1] || "") : "";
    if (state.selectedFile && files.some(file => file.path === state.selectedFile)) await selectFile(state.selectedFile, pinnedDigest);
    else if (state.selectedFile) {
      state.selectedFile = null; state.selectedDigest = ""; state.selectedByteDigest = ""; state.fileRequest++; $("filePreview").hidden = true; $("fileEmpty").hidden = false;
      $("previewDialog").close();
      $("fileFrame").removeAttribute("src"); throw new Error("The selected file is no longer listed in the workspace.");
    }
  } catch (reason) {
    if (scope !== state.scope) return;
    if (!state.files.length) $("fileList").replaceChildren(node("li", "quiet", "Files unavailable. Refresh to retry."));
    throw reason;
  } finally { if (version === state.filesRequest) $("refreshFiles").disabled = false; }
}
function fileQuery(path, digest) {
  return `path=${encodeURIComponent(path)}${digest ? `&sha256=${encodeURIComponent(digest)}` : ""}`;
}
async function selectFile(path, digest = "") {
  const version = ++state.fileRequest;
  state.selectedFile = path; state.selectedDigest = digest; state.selectedByteDigest = ""; renderFiles(); clearError("filesError");
  if (route.name === "files") {
    route.params = digest ? [path, digest] : [path];
    history.replaceState(null, "", `#/files/${route.params.map(encodeURIComponent).join("/")}`);
  }
  $("fileEmpty").hidden = true; $("filePreview").hidden = false;
  $("fileName").textContent = path; $("fileContent").hidden = false; $("fileContent").textContent = "Loading file...";
  $("fileMarkdown").hidden = true; $("fileMarkdown").replaceChildren(); $("toggleSource").hidden = true;
  $("fileFrame").hidden = true; $("fileFrame").removeAttribute("src"); $("fileHash").textContent = "";
  clearMedia($("fileMedia")); $("fileMedia").hidden = true;
  revisions.select(path);
  $("expandPreview").disabled = true; $("previewHint").textContent = "";
  const file = state.files.find(record => record.path === path);
  $("fileMeta").textContent = `${size(file?.size)} - ${date(file?.modified)}`;
  try {
    const image = /\.(png|jpe?g|gif|webp|svg)$/i.test(path), video = /\.(mp4|webm|mov)$/i.test(path), audio = /\.(mp3|wav|ogg|m4a|flac|opus)$/i.test(path), pdf = /\.pdf$/i.test(path);
    if (image || video || audio || pdf) {
      const element = node(image ? "img" : video ? "video" : audio ? "audio" : "iframe");
      element.src = `/preview?${fileQuery(path, digest)}`;
      if (image) element.alt = `Artifact preview: ${path}`;
      else if (video || audio) { element.controls = true; element.preload = "metadata"; element.setAttribute("aria-label", path); }
      else { element.title = `Document preview: ${path}`; element.setAttribute("sandbox", "allow-scripts"); element.referrerPolicy = "no-referrer"; }
      element.addEventListener("error", () => { if (version === state.fileRequest) error("This browser could not decode the artifact. Download it and inspect it in a compatible viewer.", "filesError"); });
      $("fileMedia").append(element); $("fileMedia").hidden = false; $("fileContent").hidden = true;
      $("fileHash").textContent = "Use the artifact's saved receipt to check its bytes and sources.";
      $("previewHint").textContent = pdf ? "Browser document viewer. Download if this browser cannot preview the document." : "Local artifact playback. Inspect the actual frames/audio; a saved filename is not proof of correctness.";
      $("expandPreview").disabled = false;
      if ($("previewDialog").open) updateExpandedPreview();
      return;
    }
    const data = await api(`/api/file?${fileQuery(path, digest)}`);
    if (version !== state.fileRequest) return;
    if (typeof data?.content !== "string") throw new Error("Midden did not return text content. You can still download this file.");
    if (/^[0-9a-f]{64}$/.test(normalizeFileDigest(data.sha256))) state.selectedByteDigest = normalizeFileDigest(data.sha256);
    $("fileContent").textContent = data.content; $("fileHash").textContent = data.sha256 || "Fingerprint not reported";
    const html = /\.html?$/i.test(path) || file?.kind === "html", formatted = !html && /\.(md|markdown)$/i.test(path);
    if (html) {
      const url = `/preview?${fileQuery(path, digest)}`;
      // Check for errors before letting an isolated frame render the artifact.
      await (await request(url)).arrayBuffer();
      if (version !== state.fileRequest) return;
      $("fileFrame").src = url; $("fileFrame").hidden = false; $("fileContent").hidden = true;
    } else if (formatted) {
      renderMarkdown(data.content, $("fileMarkdown")); $("toggleSource").hidden = false; showSource();
    }
    $("previewHint").textContent = html ? "Sandboxed HTML. Inline scripts enabled; network blocked." :
      formatted ? "Formatted Markdown. Nothing is executed; links open in a new tab." : "Plain text preview. Nothing is executed.";
    $("expandPreview").disabled = false;
    if ($("previewDialog").open) updateExpandedPreview();
  } catch (reason) {
    if (version === state.fileRequest) {
      $("fileContent").textContent = digest ? "This version is unavailable. Select the file in the list to inspect its current contents." :
        "Preview unavailable. The original file can still be downloaded.";
      error(reason, "filesError");
      $("fileContent").hidden = false; $("fileMarkdown").hidden = true; $("toggleSource").hidden = true;
      if ($("previewDialog").open) updateExpandedPreview();
    }
  }
}
// showSource shows a Markdown file formatted, or its source when asked.
function showSource() {
  $("fileMarkdown").hidden = state.fileSource; $("fileContent").hidden = !state.fileSource;
  $("toggleSource").setAttribute("aria-pressed", String(state.fileSource));
}
async function download() {
  const path = state.selectedFile;
  if (!path) return;
  $("downloadFile").disabled = true; clearError("filesError");
  try {
    const blob = await (await request(`/download?${fileQuery(path, state.selectedDigest)}`)).blob();
    const url = URL.createObjectURL(blob), anchor = node("a");
    anchor.href = url; anchor.download = path.split(/[\\/]/).pop(); anchor.click();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
  } finally { $("downloadFile").disabled = false; }
}
function updateExpandedPreview() {
  $("previewTitle").textContent = state.selectedFile;
  $("expandedText").textContent = $("fileContent").textContent; $("expandedText").hidden = $("fileContent").hidden;
  $("expandedMarkdown").replaceChildren(...$("fileMarkdown").cloneNode(true).childNodes); $("expandedMarkdown").hidden = $("fileMarkdown").hidden;
  $("expandedFrame").hidden = $("fileFrame").hidden;
  if (!$("fileFrame").hidden) $("expandedFrame").src = $("fileFrame").src;
  else $("expandedFrame").removeAttribute("src");
  $("expandedMedia").replaceChildren(...$("fileMedia").cloneNode(true).childNodes); $("expandedMedia").hidden = $("fileMedia").hidden;
}
function expandPreview() {
  clearError("previewError"); updateExpandedPreview();
  $("previewDialog").showModal();
}
function parseRoute() {
  const parts = location.hash.replace(/^#\/?/, "").split("/").filter(Boolean).map(part => { try { return decodeURIComponent(part); } catch { return ""; } });
  const name = ROUTES.includes(parts[0]) ? parts[0] : "assistant";
  return { name, params: name === parts[0] ? parts.slice(1) : [] };
}
function applyRoute() {
  const next = parseRoute(), previous = route.name;
  route.name = next.name; route.params = next.params;
  document.body.dataset.route = next.name;
  document.querySelectorAll("main > [data-view]").forEach(section => { section.hidden = section.dataset.view !== next.name; });
  const navName = NAV[next.name] || next.name;
  let activeLink;
  document.querySelectorAll("nav.side a").forEach(link => {
    if (link.dataset.nav === navName) { link.setAttribute("aria-current", "page"); activeLink = link; } else link.removeAttribute("aria-current");
  });
  if (previous !== next.name) $("main").scrollTop = 0;
  activeLink?.scrollIntoView({ block: "nearest", inline: "center" });
  if (previous && previous !== next.name) views[previous]?.hide?.();
  if (previous === "files" && next.name !== "files") $("fileMedia").querySelectorAll("audio, video").forEach(player => player.pause());
  const view = views[next.name];
  if (view) {
    if (!view.mounted) { view.mount($(`view-${next.name}`), ctx); view.mounted = true; }
    view.show(next.params);
  }
  if (next.name === "assistant") {
    const id = next.params[0];
    if (id && id !== state.current && state.sessions.some(session => session.id === id)) run(() => choose(id));
    else if (!id && state.current) history.replaceState(null, "", `#/assistant/${encodeURIComponent(state.current)}`);
    renderChat(); renderActivity();
  }
  if (next.name === "files" && previous && previous !== "files") run(loadFiles, "filesError");
  if (next.name === "files" && next.params[0] && (!next.params[1] || state.files.length)) run(() => openFileTarget(next.params[0], next.params[1]), "filesError");
  if ((previous && previous !== next.name) || state.focusComposer) requestAnimationFrame(() => {
    if (route.name !== next.name) return;
    // Move focus to the new view only if it has not already moved there. A fast
    // keyboard user can focus a control before this frame runs, and that focus
    // must not be taken away.
    const active = document.activeElement;
    const inView = active && active !== document.body && active.closest?.(`[data-view="${next.name}"]`);
    if (next.name === "assistant" && state.focusComposer && !$("message").disabled) { state.focusComposer = false; $("message").focus({ preventScroll: true }); }
    else if (!inView) $("main").focus({ preventScroll: true });
  });
}
async function refreshWorkspace() {
  const scope = state.scope;
  connect();
  try {
    await Promise.all([run(async () => {
      await loadSessions();
      if (scope !== state.scope) return;
      const requested = route.name === "assistant" ? route.params[0] : null;
      if (state.current) await loadSession(state.current);
      else if (!state.selectionMade) {
        const selected = state.sessions.find(session => session.id === requested)?.id;
        await choose(selected || (draft(null).text || state.contexts.get(null)?.length ? null : state.sessions[0]?.id) || null);
      }
    }), run(async () => {
      await loadFiles();
      if (route.name === "files" && route.params[0]) await openFileTarget(route.params[0], route.params[1]);
    }, "filesError")]);
  } finally { if (scope === state.scope) { state.booting = false; controls(); } }
}
async function refresh() { await loadStatus(); await refreshWorkspace(); }
const ctx = {
  api, request, bus,
  status: () => state.status,
  workspaceId: () => state.workspaceId,
  navigate: hash => { if (location.hash === hash) applyRoute(); else location.hash = hash; },
  announce: text => { $("announcement").textContent = text; },
  notify: reason => error(reason),
  refreshStatus: () => loadStatus(),
  files: () => state.files,
  conversations: () => state.sessions,
  refreshFiles: () => loadFiles(),
  assistant: {
    addContext,
    open: () => { state.focusComposer = true; ctx.navigate(state.current ? `#/assistant/${encodeURIComponent(state.current)}` : "#/assistant"); },
    // Fills an empty composer only; never overwrites what the person typed.
    prefill: text => {
      if ($("message").value.trim() || typeof text !== "string") return;
      $("message").value = text; setDraft(draft(), text); controls();
    },
    appendDraft: text => {
      if (typeof text !== "string" || !text.trim()) return;
      const next = [$("message").value, text].filter(Boolean).join("\n\n");
      if (next.length > 64000) throw new Error("The request would exceed 64,000 characters. Shorten it first.");
      $("message").value = next; setDraft(draft(), next); controls();
    },
    latestReply: () => entry().messages.filter(message => message.role === "assistant").at(-1)?.content || "",
    prepare: async (text, context, title) => {
      if (!state.modelConfigured || !state.csrf || state.booting || state.creating || state.sending) throw new Error("Wait for Midden to finish loading and connect a model before preparing a conversation.");
      const scope = state.scope;
      state.creating = true; controls();
      try {
        const id = await createSession(title);
        if (scope !== state.scope || !id) return;
        await choose(id, false);
        setDraft(draft(id), text); $("message").value = text;
        if (addContext(context)) ctx.assistant.open();
      } finally { if (scope === state.scope) { state.creating = false; controls(); } }
    },
  },
};
$("message").addEventListener("input", () => { setDraft(draft(), $("message").value); controls(); });
$("retryDrafts").addEventListener("click", retryDrafts);
window.addEventListener("beforeunload", event => {
  if ([...state.drafts.values()].some(record => record.dirty)) { event.preventDefault(); event.returnValue = ""; }
});
window.addEventListener("resize", () => {
  document.querySelector('nav.side a[aria-current="page"]')?.scrollIntoView({ block: "nearest", inline: "center" });
  if (route.name === "assistant") {
    const item = entry();
    if (pending(item).length || asking(item).length || item.messages.length) requestAnimationFrame(() => scrollBottom());
  }
});
$("message").addEventListener("keydown", event => {
  if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !event.isComposing) { event.preventDefault(); run(send); }
});
$("composer").addEventListener("submit", event => { event.preventDefault(); run(send); });
$("newSession").addEventListener("click", () => run(newSession));
$("deleteSession").addEventListener("click", () => run(deleteSession));
$("quitApp").addEventListener("click", () => run(quitApp));
$("stop").addEventListener("click", () => run(stop));
$("activeSession").addEventListener("click", () => { if (state.active?.sessionId) run(() => choose(state.active.sessionId)); });
$("refreshSessions").addEventListener("click", () => run(loadSessions));
$("refreshFiles").addEventListener("click", () => run(loadFiles, "filesError"));
$("fileFilter").addEventListener("input", () => { state.fileFilter = $("fileFilter").value; renderFiles(); });
$("retryApp").addEventListener("click", () => { clearError("notice"); run(refresh); });
$("dismissNotice").addEventListener("click", () => clearError("notice"));
$("setupModel").addEventListener("click", () => ctx.navigate("#/models"));
$("contextPreviewToggle").addEventListener("click", () => { state.contextOpen = !state.contextOpen; renderContext(); });
$("expandPreview").addEventListener("click", expandPreview);
$("toggleSource").addEventListener("click", () => { state.fileSource = !state.fileSource; showSource(); if ($("previewDialog").open) updateExpandedPreview(); });
$("closePreview").addEventListener("click", () => $("previewDialog").close());
$("previewDialog").addEventListener("close", () => { $("expandedFrame").removeAttribute("src"); clearMedia($("expandedMedia")); });
$("downloadFile").addEventListener("click", () => run(download, "filesError"));
$("reviseFile").addEventListener("click", () => run(async () => {
  const path = state.selectedFile, scope = state.scope, session = state.current, version = state.fileRequest;
  if (!path) return;
  let digest = normalizeFileDigest(state.selectedDigest || state.selectedByteDigest);
  if (!digest) {
    const data = await api(`/api/file/fingerprint?path=${encodeURIComponent(path)}`);
    if (scope !== state.scope || session !== state.current || version !== state.fileRequest || route.name !== "files") return;
    digest = normalizeFileDigest(data?.sha256);
    if (/^[0-9a-f]{64}$/.test(digest)) state.selectedByteDigest = digest;
  }
  if (!addContext({ kind: "file", label: path, path, digest })) return;
  ctx.assistant.open();
  $("message").focus();
}));
window.addEventListener("hashchange", applyRoute);
quoteCheck($("quoteCheck"), ctx);
const revisions = revisionPanel($("revisionPanel"), ctx);
applyRoute();
run(refresh);
