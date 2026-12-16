import { el, button, chip, emptyState, errorBox, loading, dialog, field } from "/js/components.js";

let root, ctx;
const view = { state: null, error: "", busy: "", where: "", message: "", failed: false, free: null, local: null, extension: null, extensionLoading: false, extensionTyped: null, flows: new Map(), route: null, providerQuery: "", providerFilter: "all" };
const FREE_STATUS = { answers_text: ["Answers text", ""], connected: ["Lists models, didn't answer", ""], busy: ["Busy (rate limited), try later", "warn"], failed: ["Failed", "warn"] };
const SOURCE = { free: "free", key: "API key", local: "local", extension: "extension" };
// Messages from Midden never get to show back a secret the person just typed.
const redact = (text, secret) => secret ? String(text).split(secret).join("[redacted]") : String(text);

function targets(state) {
  const list = [];
  for (const instance of state.instances) if (instance.state === "enabled") for (const model of instance.models) list.push(`${instance.id}/${model.id}`);
  return list;
}

// act runs an action of the controls at where; its progress and what it
// reports show there, not at the top of a long page.
async function act(where, work, secret = "") {
  view.busy = where; view.where = where; view.message = ""; view.failed = false; render();
  try {
    const result = await work();
    if (result?.state) view.state = result.state; else await reload(false);
    ctx.refreshStatus().catch(() => {});
    return result;
  } catch (reason) { view.message = redact(reason.message, secret); view.failed = true; return null; }
  finally { view.busy = ""; render(); }
}

function report(where, message, failed = false) {
  view.where = where; view.message = message; view.failed = failed;
}

// status is the running action, or the last message, of the controls at where;
// a failure shows as an error.
function status(where) {
  if (view.busy === where) return loading("Working...");
  if (!view.message || view.where !== where) return null;
  return view.failed ? errorBox(view.message) : el("p", { class: "status-message", text: view.message, attrs: { role: "status" } });
}

async function reload(draw = true) {
  try { const data = await ctx.api("/api/models/state"); view.state = data?.state || data; view.error = ""; }
  catch (reason) { view.error = reason.message; }
  if (draw) render();
}

// loadExtension asks Midden for the connected service's providers, as the
// service declares them now, so they and their sign-in controls show
// whenever the service is connected, not only right after connecting.
async function loadExtension() {
  if (!view.state?.extension?.connected) { view.extension = null; render(); return; }
  view.extensionLoading = true; render();
  try { view.extension = await ctx.api("/api/models/extension"); }
  catch (reason) { view.extension = { providers: [], error: reason.message }; }
  finally { view.extensionLoading = false; render(); }
}

function freeTarget(state, target) {
  const instance = state.instances.find(i => i.source === "free" && i.state === "enabled" && target.startsWith(`${i.id}/`));
  if (!instance) return null;
  const model = target.slice(instance.id.length + 1);
  return { instance, model, check: instance.checks?.[model] };
}

async function testTools(instance, model) {
  const result = await ctx.api(`/api/models/instances/${encodeURIComponent(instance.id)}/check`, "POST", { model }, undefined, 65000);
  view.message = `${instance.id}/${model}: ${result.message}`;
  view.failed = result.status !== "tested";
}

function defaultSection(state) {
  const choices = [...state.routes.map(route => ({ value: route.name, label: `Route “${route.name}” · ${route.targets.length} model${route.targets.length === 1 ? "" : "s"}` })),
    ...targets(state).map(target => ({ value: target, label: target }))];
  const select = el("select", { attrs: { "aria-label": "Default model" } },
    el("option", { text: choices.length ? "Choose the model the assistant uses" : "Connect a model first", attrs: { value: "" } }),
    ...choices.map(choice => {
      const option = el("option", { text: choice.label, attrs: { value: choice.value } });
      option.disabled = freeTarget(state, choice.value)?.check?.status === "failed";
      return option;
    }));
  select.value = state.defaultModel || "";
  const free = freeTarget(state, state.defaultModel || "");
  const save = button("Use as default", { primary: !free, onClick: () => act("default", () => ctx.api("/api/models/default", "PUT", { selection: select.value })) });
  const updateSave = () => { save.disabled = !choices.length || !!view.busy || !!select.selectedOptions[0]?.disabled || (!!free && select.value === state.defaultModel); };
  select.addEventListener("change", updateSave);
  updateSave();
  let guidance;
  if (free && !state.setupError && !view.busy) {
    if (free.check?.status === "tested") {
      guidance = el("div", { class: "row" }, chip("Tool check passed", "ok"),
        el("a", { class: "button-link primary", text: "Return to chat", attrs: { href: "#/assistant" } }));
    } else {
      const failed = free.check?.status === "failed";
      guidance = el("div", {}, el("p", { class: "sub", text: failed ?
        "This model failed its tool check. Check again later or test another model under Connected." :
        "Check that the selected model can use Midden's tools before sending a question." }),
        button(failed ? "Check again" : "Check model for chat", { primary: true,
          onClick: () => act("default", () => testTools(free.instance, free.model)) }));
    }
  }
  return el("div", { class: "card" }, el("h2", { text: "Default model" }),
    el("p", { class: "sub", text: state.configured ? `${free ? "Selected:" : "The assistant uses"} ${state.defaultModel}.` : "No working default yet. Sessions, Sources and Files work offline." }),
    state.setupError ? errorBox(state.setupError) : null,
    guidance,
    el("div", { class: "filters" }, el("label", { class: "field grow" }, el("span", { text: "Default" }), select), save), status("default"));
}

function checkChip(instance, model) {
  const check = instance.checks?.[model.id];
  if (!check) return chip("Tool calling: not tested");
  return check.status === "tested" ? chip("Tool calling: tested", "ok") : chip("Tool calling: failed", "warn");
}

function instanceCard(instance, state) {
  const where = `instance:${instance.id}`;
  const models = el("details", {}, el("summary", { text: `${instance.models.length} model${instance.models.length === 1 ? "" : "s"}` }),
    ...instance.models.slice(0, 200).map(model => {
      const target = `${instance.id}/${model.id}`;
      return el("div", { class: "model-row" }, el("span", { class: "mono grow", text: model.displayName ? `${model.displayName} (${model.id})` : model.id }), checkChip(instance, model),
        button("Test tool calling", { small: true, link: true, disabled: !!view.busy, onClick: () => act(where, () => testTools(instance, model.id)) }),
        state.defaultModel === target ? chip("default") : button("Use as default", { small: true, link: true,
          disabled: !!view.busy || (instance.source === "free" && instance.checks?.[model.id]?.status === "failed"),
          onClick: () => act(where, () => ctx.api("/api/models/default", "PUT", { selection: target })) }));
    }));
  return el("div", { class: "card instance" },
    el("div", { class: "row" }, el("h2", { text: instance.label || instance.id }), chip(SOURCE[instance.source] || instance.source),
      instance.state === "enabled" ? chip("enabled", "ok") : chip(instance.credentialReady ? "disabled" : "sign-in needed", "warn")),
    el("p", { class: "sub mono", text: `${instance.id} · ${instance.endpoint || "default endpoint"}` }),
    models,
    el("div", { class: "row" },
      button("Refresh models", { small: true, onClick: () => act(where, () => ctx.api(`/api/models/instances/${encodeURIComponent(instance.id)}/sync`, "POST", {}, undefined, 65000)) }),
      instance.source === "extension" ? null : button("Remove", { small: true, onClick: () => act(where, () => ctx.api(`/api/models/instances/${encodeURIComponent(instance.id)}`, "DELETE")) })),
    status(where));
}

function freeSection(state) {
  const outcomes = view.free?.outcomes || [];
  return el("section", { class: "section" }, el("h2", { text: "Free models, no key" }),
    el("div", { class: "row" }, button("Try free models", { primary: !state?.configured, disabled: !!view.busy, onClick: () => act("free", async () => {
      view.free = null;
      const result = await ctx.api("/api/models/free", "POST", {}, undefined, 130000);
      view.free = result;
      const next = result.state;
      const selected = next && freeTarget(next, next.defaultModel || "");
      if (!state.defaultModel && selected && result.outcomes?.some(o => o.instanceId === selected.instance.id && o.status === "answers_text")) {
        view.state = next;
        await testTools(selected.instance, selected.model);
        return;
      }
      if (!next?.defaultModel) report("free", "No free model was selected. Try again later, choose another connection or browse Sessions offline.", true);
      return result;
    }) }), el("span", { class: "sub", text: "Checks public services and tests tools on the first new default. Checks send no draft or session text. When you chat, the selected service can receive your prompts and records the assistant reads." })),
    status("free"),
    outcomes.length ? el("ul", { class: "list" }, ...outcomes.map(outcome => {
      const [label, kind] = FREE_STATUS[outcome.status] || [outcome.status, ""];
      return el("li", {}, el("span", { class: "grow" }, el("strong", { text: outcome.label || outcome.instanceId }), ` · ${outcome.models ? `${outcome.models} model${outcome.models === 1 ? "" : "s"}` : "no models"}`,
        outcome.error ? el("span", { class: "quiet", text: ` · ${outcome.error}` }) : null), chip(label, kind));
    })) : null,
    outcomes.length ? el("p", { class: "quiet", text: "“Answers text” is a short reply, not a tool check. See Default model above or test another model under Connected." }) : null);
}

function localSection() {
  const servers = view.local?.servers;
  return el("section", { class: "section" }, el("h2", { text: "On this computer" }),
    el("div", { class: "row" }, button("Find local model servers", { disabled: !!view.busy, onClick: () => act("local", async () => {
      view.local = await ctx.api("/api/models/local", "POST", {}, undefined, 65000); return null;
    }) }), el("span", { class: "sub", text: "Looks for Ollama, LM Studio, llama.cpp, vLLM, LocalAI and Jan on their usual local ports." })),
    status("local"),
    servers ? (servers.length ? el("ul", { class: "list" }, ...servers.map(server => el("li", {},
      el("span", { class: "grow" }, el("strong", { text: server.label }), " at ", el("span", { class: "mono", text: server.endpoint }), ` · ${server.models.length} model${server.models.length === 1 ? "" : "s"}`),
      server.connectedInstanceId ? chip("connected", "ok") : button("Connect", { small: true, onClick: () => act("local", () => ctx.api("/api/models/instances", "POST", { providerKind: server.providerKind, endpoint: server.endpoint, label: server.label })) })))) :
      el("p", { class: "quiet", text: "No local model server answered." })) : null);
}

function connectDialog(entry) {
  const endpoint = el("input", { class: "mono", attrs: { value: entry.defaultEndpoint || "", placeholder: "https://…", spellcheck: "false" } });
  const key = el("input", { attrs: { type: "password", autocomplete: "new-password", spellcheck: "false" } });
  const label = el("input", { attrs: { placeholder: entry.label } });
  const status = el("p", { class: "quiet", attrs: { role: "status" } });
  const modal = dialog(`Connect ${entry.label}`, { onClose: () => {
    key.value = "";
    // Closing restores focus natively when the Connect button still exists.
    // Only hand focus back when the card was re-rendered, and never take it
    // from a control the person has already moved to.
    requestAnimationFrame(() => requestAnimationFrame(() => {
      const active = document.activeElement;
      if (active && active !== document.body &&
          (!active.dataset?.connectProvider || active.dataset.connectProvider !== entry.id)) {
        if (active.matches("input, textarea, select, button, a")) return;
      }
      [...root.querySelectorAll("[data-connect-provider]")]
        .find(control => control.dataset.connectProvider === entry.id)
        ?.focus({ preventScroll: true });
    }));
  } });
  modal.body.append(field(entry.requiresBaseUrl ? "Address" : "Address (optional)", endpoint),
    field(entry.requiresApiKey ? "API key" : "API key (optional)", key, "Saved in the App's data folder (kernel/auth.json) and never shown again."),
    field("Name (optional)", label), status);
  const save = button("Connect", { primary: true, onClick: async () => {
    if (entry.requiresBaseUrl && !endpoint.value.trim()) { status.textContent = "Enter the address."; return; }
    if (entry.requiresApiKey && !key.value) { status.textContent = "Enter the API key."; return; }
    save.disabled = true; status.textContent = "Connecting and loading models...";
    const body = { providerKind: entry.id };
    if (endpoint.value.trim() && endpoint.value.trim() !== entry.defaultEndpoint) body.endpoint = endpoint.value.trim();
    if (key.value) body.apiKey = key.value;
    if (label.value.trim()) body.label = label.value.trim();
    try {
      const result = await ctx.api("/api/models/instances", "POST", body);
      key.value = ""; modal.close();
      if (result?.state) view.state = result.state; else await reload(false);
      report("keys", `Connected ${entry.label}.`); ctx.refreshStatus().catch(() => {}); render();
    } catch (reason) { status.textContent = redact(reason.message, body.apiKey); save.disabled = false; }
  } });
  modal.actions.append(button("Cancel", { onClick: () => modal.close() }), save);
  modal.open(); (entry.requiresBaseUrl ? endpoint : key).focus();
}

function keySection(state) {
  const priority = new Map([
    ["anthropic", 0], ["openai", 1], ["gemini", 2], ["azure_openai", 3],
    ["ollama", 4], ["lmstudio", 5], ["localai", 6], ["custom_openai", 7],
    ["custom_anthropic", 8],
  ]);
  const entries = state.roster.filter(entry => !entry.keyless).sort((left, right) => {
    const li = priority.get(left.id), ri = priority.get(right.id);
    if (li !== undefined && ri !== undefined) return li - ri;
    if (li !== undefined) return -1;
    if (ri !== undefined) return 1;
    return String(left.label || left.id).localeCompare(String(right.label || right.id));
  });
  const loopback = entry => {
    try {
      const url = new URL(entry.defaultEndpoint || "");
      return ["localhost", "[::1]", "::1"].includes(url.hostname) ||
        /^127(?:\.\d{1,3}){3}$/.test(url.hostname);
    } catch {
      return /^(?:https?:\/\/)?(?:localhost|127(?:\.\d{1,3}){3}|\[::1\]|::1)(?:[:/?]|$)/i.test(entry.defaultEndpoint || "");
    }
  };
  const cards = [];
  for (const entry of entries) {
    const connected = state.instances.some(instance => instance.providerKind === entry.id);
    const connect = button("Connect", { small: true, onClick: () => connectDialog(entry) });
    connect.dataset.connectProvider = entry.id;
    cards.push(el("div", { class: "card prov-card", dataset: { provider: entry.id } },
      el("span", { class: "provider-label", text: entry.label }),
      connected ? chip("connected", "ok") : null, connect));
  }
  const search = el("input", { attrs: { type: "search", "aria-label": "Filter providers", placeholder: "Filter providers…" } });
  search.value = view.providerQuery;
  const filters = el("div", { class: "provider-filters" });
  const applyFilter = () => {
    const query = view.providerQuery.toLowerCase();
    cards.forEach((card, index) => {
      const entry = entries[index];
      const matchesQuery = !query || `${entry.label || ""} ${entry.id || ""}`.toLowerCase().includes(query);
      const matchesFilter = view.providerFilter === "all" ||
        (view.providerFilter === "local" && loopback(entry)) ||
        (view.providerFilter === "custom" && !!entry.requiresBaseUrl);
      card.hidden = !(matchesQuery && matchesFilter);
    });
  };
  search.addEventListener("input", () => { view.providerQuery = search.value; applyFilter(); });
  for (const [value, label] of [["all", "All"], ["local", "Local"], ["custom", "Custom"]]) {
    const chipButton = el("button", { class: "provider-filter", text: label, attrs: { type: "button", "aria-pressed": String(view.providerFilter === value) } });
    chipButton.addEventListener("click", () => {
      view.providerFilter = value;
      for (const control of filters.querySelectorAll("button")) control.setAttribute("aria-pressed", String(control === chipButton));
      applyFilter();
    });
    filters.append(chipButton);
  }
  applyFilter();
  return el("section", { class: "section" }, el("h2", { text: "With an API key or address" }),
    el("div", { class: "provider-controls" }, el("label", { class: "field grow" }, el("span", { text: "Search providers" }), search), filters),
    el("div", { class: "prov" }, ...cards), status("keys"));
}

function extensionSection(state) {
  // What the person typed stays until a connection succeeds; the secret is
  // kept as the field's value, never in the page's markup.
  const typed = view.extensionTyped;
  const url = el("input", { class: "mono", attrs: { value: typed?.url ?? (state.extension.url || "http://127.0.0.1:18888"), spellcheck: "false", "aria-label": "Service address" } });
  const secret = el("input", { attrs: { type: "password", autocomplete: "new-password", placeholder: state.extension.connected ? "Unchanged" : "If the service needs one", "aria-label": "Secret" } });
  secret.value = typed?.secret ?? "";
  const keep = () => { view.extensionTyped = { url: url.value, secret: secret.value }; };
  url.addEventListener("input", keep); secret.addEventListener("input", keep);
  const listing = view.extension, providers = listing?.providers || [];
  const connect = button(state.extension.connected ? "Reconnect" : "Connect", { disabled: !!view.busy, onClick: () => act("extension", async () => {
    const body = { url: url.value.trim() };
    if (secret.value) body.secret = secret.value;
    const result = await ctx.api("/api/models/extension", "PUT", body);
    view.extensionTyped = null; view.extension = result;
    const count = result?.providers?.length || 0;
    view.message = `Connected. ${count} provider${count === 1 ? "" : "s"} Midden can use.`;
    return result;
  }, secret.value) });
  const added = listing?.added || [];
  return el("section", { class: "section" }, el("h2", { text: "From an extension service" }),
    el("p", { class: "sub", text: "Connect a separately running service that offers more model providers. Midden lists the ones that can chat." }),
    el("div", { class: "filters" }, el("label", { class: "field" }, el("span", { text: "Service address" }), url),
      el("label", { class: "field" }, el("span", { text: "Secret" }), secret), connect,
      state.extension.connected ? button("Disconnect", { small: true, link: true, disabled: !!view.busy, onClick: () => act("extension", async () => {
        const result = await ctx.api("/api/models/extension", "DELETE"); view.extension = null; view.extensionTyped = null;
        view.message = "Disconnected."; return result;
      }) }) : null),
    status("extension"),
    state.extension.connected && listing?.error ? errorBox(`The service didn't answer, so its providers show as Midden last saw them, without sign-in: ${listing.error}`) : null,
    state.extension.connected && added.length ? el("p", { class: "quiet", attrs: { role: "status" },
      text: `The service now also offers ${added.join(", ")}. Choose Reconnect to add ${added.length === 1 ? "it" : "them"}.` }) : null,
    providers.length && state.extension.connected ? el("ul", { class: "list" }, ...providers.map(provider => extensionProvider(provider))) :
      state.extension.connected ? (view.extensionLoading ? loading("Loading the service's providers...") :
        listing ? el("p", { class: "quiet", text: "The service offers no provider that can chat." }) : null) : null);
}

function extensionProvider(provider) {
  const flow = view.flows.get(provider.instanceId);
  const item = el("li", { class: "ext" }, el("span", { class: "grow" }, el("strong", { text: provider.name || provider.provider })), provider.ready ? chip("Ready", "ok") : chip("Sign-in needed", "warn"));
  if (provider.ready) return item;
  if (provider.credential === "token") {
    const token = el("input", { attrs: { type: "password", autocomplete: "new-password", placeholder: "Token", "aria-label": `Token for ${provider.name}` } });
    item.append(token, button("Save token", { small: true, onClick: () => act("extension", async () => {
      const result = await ctx.api(`/api/models/extension/${encodeURIComponent(provider.instanceId)}/token`, "POST", { token: token.value });
      token.value = ""; provider.ready = true; return result;
    }, token.value) }));
  } else if (provider.credential === "oauth") {
    if (!flow) for (const method of provider.signInMethods || []) item.append(button(method === "device" ? "Sign in (device code)" : "Sign in (paste code)", { small: true, onClick: () => startSignIn(provider, method) }));
    else item.append(signInPanel(provider, flow));
  }
  return item;
}

function webLink(address, text) {
  // Defense in depth: midden-ui already refuses non-web sign-in addresses.
  return /^https?:\/\//i.test(address || "") ? el("a", { text, attrs: { href: address, target: "_blank", rel: "noreferrer noopener" } }) : el("span", { class: "mono", text: address || "" });
}

function signInPanel(provider, flow) {
  const box = el("div", { class: "signin" });
  if (flow.error) box.append(errorBox(flow.error));
  if (flow.userCode) box.append(el("p", {}, "Open ", webLink(flow.verificationUri, flow.verificationUri), " and enter ", el("strong", { class: "mono", text: flow.userCode })),
    el("p", { class: "quiet", text: "Waiting for the sign-in to finish..." }));
  if (flow.authorizationUrl) {
    const code = el("input", { attrs: { placeholder: "Paste the code or the full redirect address", "aria-label": "Sign-in code" } });
    box.append(el("p", {}, "Open ", webLink(flow.authorizationUrl, "the sign-in page"), ", then paste the code here."),
      el("div", { class: "row" }, code, button("Finish sign-in", { small: true, primary: true, onClick: () => finishSignIn(provider, flow, code.value) })));
  }
  box.append(button("Cancel", { small: true, link: true, onClick: () => { flow.cancelled = true; view.flows.delete(provider.instanceId); render(); } }));
  return box;
}

async function startSignIn(provider, method) {
  try {
    const flow = await ctx.api(`/api/models/extension/${encodeURIComponent(provider.instanceId)}/signin`, "POST", { method });
    view.flows.set(provider.instanceId, flow); render();
    if (flow.userCode) poll(provider, flow);
  } catch (reason) { report("extension", reason.message, true); render(); }
}

async function poll(provider, flow) {
  while (!flow.cancelled && view.flows.get(provider.instanceId) === flow) {
    await new Promise(resolve => setTimeout(resolve, Math.max(2, flow.interval || 5) * 1000));
    if (flow.cancelled) return;
    try {
      const result = await ctx.api(`/api/models/extension/signin/${encodeURIComponent(flow.flowId)}/poll`, "POST", {});
      if (result.status === "complete") { signedIn(provider, result); return; }
      if (result.status === "failed") { flow.error = result.error || "Sign-in failed."; render(); return; }
    } catch (reason) { flow.error = reason.message; render(); return; }
  }
}

async function finishSignIn(provider, flow, code) {
  try {
    const result = await ctx.api(`/api/models/extension/signin/${encodeURIComponent(flow.flowId)}/complete`, "POST", { code });
    if (result.status === "complete") signedIn(provider, result);
    else { flow.error = result.error || "Sign-in did not finish."; render(); }
  } catch (reason) { flow.error = reason.message; render(); }
}

function signedIn(provider, result) {
  view.flows.delete(provider.instanceId);
  provider.ready = !result.error;
  report("extension", result.error ? `Signed in, but models didn't load: ${result.error}` : `${provider.name || provider.provider} is ready.`, !!result.error);
  if (result.state) view.state = result.state;
  ctx.refreshStatus().catch(() => {});
  render();
}

function routesSection(state) {
  const all = targets(state);
  const editor = view.route;
  const box = el("section", { class: "section" }, el("h2", { text: "Routes" }),
    el("p", { class: "sub", text: "A route tries models in order: if one is busy or fails, the next one answers." }));
  if (state.routes.length) box.append(el("ul", { class: "list" }, ...state.routes.map(route => el("li", {},
    el("span", { class: "grow" }, el("strong", { text: route.name }), el("span", { class: "mono quiet", text: ` ${route.targets.join(" → ")}` })),
    state.defaultModel === route.name ? chip("default", "ok") : button("Use as default", { small: true, link: true, onClick: () => act("routes", () => ctx.api("/api/models/default", "PUT", { selection: route.name })) }),
    button("Edit", { small: true, onClick: () => { view.route = { name: route.name, targets: [...route.targets], existing: true }; render(); } }),
    button("Delete", { small: true, link: true, onClick: () => act("routes", () => ctx.api(`/api/models/routes/${encodeURIComponent(route.name)}`, "DELETE")) })))));
  if (!editor) { box.append(button("New route", { small: true, disabled: all.length < 1, onClick: () => { view.route = { name: "main", targets: [], existing: false }; render(); } }), status("routes") ?? ""); return box; }
  const name = el("input", { attrs: { value: editor.name, "aria-label": "Route name", pattern: "[a-z][a-z0-9_-]*" } });
  name.disabled = editor.existing;
  const add = el("select", { attrs: { "aria-label": "Add a model to the route" } }, el("option", { text: "Add a model…", attrs: { value: "" } }),
    ...all.filter(target => !editor.targets.includes(target)).map(target => el("option", { text: target, attrs: { value: target } })));
  add.addEventListener("change", () => { if (add.value) { editor.targets.push(add.value); render(); } });
  const order = el("ol", { class: "route-targets" }, ...editor.targets.map((target, index) => el("li", {}, el("span", { class: "mono grow", text: target }),
    button("Up", { small: true, link: true, disabled: index === 0, onClick: () => { [editor.targets[index - 1], editor.targets[index]] = [editor.targets[index], editor.targets[index - 1]]; render(); } }),
    button("Down", { small: true, link: true, disabled: index === editor.targets.length - 1, onClick: () => { [editor.targets[index + 1], editor.targets[index]] = [editor.targets[index], editor.targets[index + 1]]; render(); } }),
    button("Remove", { small: true, link: true, onClick: () => { editor.targets.splice(index, 1); render(); } }))));
  box.append(el("div", { class: "card" }, field("Route name (lowercase)", name), order, add,
    el("div", { class: "row" }, button("Save route", { primary: true, disabled: !editor.targets.length, onClick: () => act("routes", async () => {
      const result = await ctx.api(`/api/models/routes/${encodeURIComponent(name.value.trim())}`, "PUT", { targets: editor.targets });
      view.route = null; return result;
    }) }), button("Cancel", { small: true, link: true, onClick: () => { view.route = null; render(); } }))), status("routes") ?? "");
  return box;
}

function render() {
  if (!root) return;
  const state = view.state;
  const body = [el("div", { class: "view-heading" }, el("h1", { text: "Models" }),
    el("p", { class: "sub", text: "Model connections are managed by Compa. Midden uses whatever you connect; if a model can't use tools, the assistant says so." }))];
  if (view.error) body.push(errorBox(view.error));
  if (!state) { body.push(view.error ? button("Retry", { onClick: () => reload() }) : loading("Loading model connections...")); root.replaceChildren(...body); return; }
  body.push(defaultSection(state));
  body.push(el("section", { class: "section" }, el("h2", { text: "Connected" }),
    state.instances.length ? el("div", { class: "stack" }, ...state.instances.map(instance => instanceCard(instance, state))) : emptyState("Nothing connected yet", "Try the free models, connect a local server, or add a provider below.")));
  body.push(freeSection(state), localSection(), keySection(state), extensionSection(state), routesSection(state));
  root.replaceChildren(...body);
}

export default {
  mount(element, context) {   root = element; ctx = context; ctx.bus.on("workspace-changed", () => { view.state = null; view.extension = null; view.free = null; }); },
  show() { render(); reload().then(loadExtension); },
  hide() { view.message = ""; view.where = ""; view.failed = false; },
};
