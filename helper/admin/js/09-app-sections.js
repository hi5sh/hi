// ---------------------------------------------------------------------------
// An app's sections: People, Agents, Slack, and Settings. What's shown is
// read from the machine, never a secret's value; each change runs the hi
// app command, and the app's ops channel hears it.

let appSection = "overview";
let settings = null; // /api/app/settings for the open app

for (const chip of document.querySelectorAll("#sections [data-section]")) {
  chip.addEventListener("click", () => showSection(chip.dataset.section));
}

function showSection(section) {
  if (section !== "terminal") closeTerm();
  appSection = section;
  for (const chip of document.querySelectorAll("#sections [data-section]")) chip.setAttribute("aria-pressed", String(chip.dataset.section === section));
  if (openApp) history.replaceState(null, "", "#" + encodeURIComponent(openApp) + (section === "overview" ? "" : "/" + section));
  if (section === "overview") { if (detail) renderOverview(); else refreshDetail(); return; }
  if (settings && settings.name === openApp && settings._section === sectionSource(section)) renderSection(); else $("overview").replaceChildren(el("p", { class: "muted" }, "…"));
  refreshSettings();
}

// sectionSource is where a section reads from.
function sectionSource(section) { return { network: "/api/app/network", data: "/api/app/data", terminal: "/api/app/terminal", spend: "/api/app/spend" }[section] || "/api/app/settings"; }

// refreshSettings reads the open section again, and draws it unless
// someone is typing in it; force draws it anyway, as after a choice in a
// select, which keeps the focus.
async function refreshSettings(force) {
  if (!openApp || appSection === "overview") return;
  const name = openApp;
  try {
    const source = sectionSource(appSection);
    const fresh = await api(source + "?name=" + encodeURIComponent(name) + (appSection === "spend" && spendMonth ? "&month=" + spendMonth : ""));
    if (openApp !== name || sectionSource(appSection) !== source) return;
    fresh._section = source;
    const same = settings && JSON.stringify(settings) === JSON.stringify(fresh);
    settings = fresh;
    const typing = document.activeElement && $("overview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
    if (!same && (force || !typing)) renderSection();
  } catch (e) { if (!(e instanceof SignIn) && openApp === name) $("overview").replaceChildren(el("p", { class: "error" }, e.message)); }
}

// change sends one change, and shows what the command said.
async function change(what, fields, done) {
  try {
    const answer = await api("/api/app/settings", Object.assign({ app: openApp, what }, fields));
    if (answer.job) { toast((done || "Started") + ". See the output in Jobs.", true); followJob(answer.job); }
    else toast(done || firstLine(answer.text) || "Done.", true);
    await refreshSettings();
    return true;
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return false;
  }
}
const firstLine = (text) => String(text || "").split("\n")[0];

function renderSection() {
  const s = settings;
  const box = $("overview");
  const head = el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, s.name), el("span", { class: "muted" }, { people: "People", agents: "Agents", slack: "Slack", settings: "Settings", network: "Network", data: "Data", spend: "Spend", terminal: "Terminal" }[appSection]));
  const parts = [head];
  if (appSection === "people") parts.push(...sectionPeople(s));
  if (appSection === "agents") parts.push(...sectionAgents(s));
  if (appSection === "slack") parts.push(...sectionSlack(s));
  if (appSection === "settings") parts.push(...sectionSettings(s));
  if (appSection === "network") parts.push(...sectionNetwork(s));
  if (appSection === "data") parts.push(...sectionData(s));
  if (appSection === "spend") parts.push(...sectionSpend(s));
  if (appSection === "terminal") parts.push(...sectionTerminal(s));
  box.replaceChildren(...parts);
}

// ---------------------------------------------------------------------------
// an app's Spend (hi_model_spend.md): what its model calls cost through
// hi in the last 12 months, by month, or in one month, by day; by who and
// model, and the plans' calls in tokens.

let spendMonth = ""; // "" or "year": the last 12 months; or YYYY-MM
const tokens = (n) => (n = Number(n) || 0) >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? Math.round(n / 1e3) + "k" : String(n);
const monthName = (m, short) => { if (m === "year") return "Last 12 months"; const [y, mo] = m.split("-"); return new Date(Date.UTC(+y, +mo - 1, 1)).toLocaleDateString(undefined, short ? { month: "short", timeZone: "UTC" } : { month: "long", year: "numeric", timeZone: "UTC" }); };
const openSpendMonth = (m) => { spendMonth = m; refreshSettings(true); };

// spendBudget is the app's budget: how much of it is spent, and, for the
// machine's admins, a form to change it.
function spendBudget(s) {
  const b = s.budget || {};
  const box = el("div", { class: "machine-block" });
  if (b.monthly) box.append(meter("This month", b.month_usd / b.monthly, dollars(b.month_usd) + " of " + dollars(b.monthly)));
  if (b.daily) box.append(meter("Today", b.day_usd / b.daily, dollars(b.day_usd) + " of " + dollars(b.daily)));
  if (!b.monthly && !b.daily) box.append(el("p", { class: "muted small" }, "No budget. hi does not stop paid calls of the app at any amount."));
  if (b.stopped) box.append(el("p", { class: "warn small" }, b.message));
  if (!s.may_change) return box;
  const monthly = el("input", { type: "number", min: "0", step: "1", placeholder: "Monthly, $", value: b.monthly || "", "aria-label": "Monthly budget in dollars" });
  const daily = el("input", { type: "number", min: "0", step: "1", placeholder: "Daily, $ (optional)", value: b.daily || "", "aria-label": "Daily budget in dollars" });
  const form = el("form", { class: "signin-row spend-budget", autocomplete: "off" }, monthly, daily, el("button", { class: "small", type: "submit" }, "Set budget"));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const answer = await api("/api/app/spend", { name: s.name, monthly: Number(monthly.value) || 0, daily: Number(daily.value) || 0 });
      toast(answer.text, true);
      refreshSettings();
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  });
  box.append(form, el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "At the budget, hi stops the paid calls of the app, from its agents and its code."),
    el("li", {}, "Calls that a Claude or ChatGPT plan pays for continue."),
    el("li", {}, "hi tells the ops channel at 80% and at 100%."),
    el("li", {}, "Empty or 0 means no budget."))));
  return box;
}

function sectionSpend(s) {
  const sp = s.spend;
  const parts = [el("p", { class: "purpose" }, "The cost of model calls that the app makes through hi. This includes calls from its agents, its dev box, and its code in production and the preview, with any key. hi counts calls on a Claude or ChatGPT sign-in in tokens, not dollars.")];
  const year = sp.month === "year";
  const months = ["year", ...sp.months];
  if (!months.includes(sp.month)) months.splice(1, 0, sp.month);
  const pick = el("select", { "aria-label": "Period" }, ...months.map((m) => el("option", { value: m, selected: m === sp.month }, monthName(m))));
  pick.addEventListener("change", () => openSpendMonth(pick.value));
  parts.push(el("div", { class: "data-actions spend-head" }, el("strong", { class: "spend-total" }, dollars(sp.usd)), el("span", { class: "muted small" }, sp.calls + (sp.calls === 1 ? " call" : " calls")), el("span", { class: "grow" }), pick));
  parts.push(spendBudget(s));
  if (!sp.calls) {
    parts.push(el("p", { class: "muted small" }, (year ? "No model calls through hi in the last 12 months." : "No model calls through hi in " + monthName(sp.month) + ".") + " hi counts the calls of an agent after its box starts again on this version of hi."));
    return parts;
  }
  const table = (title, rows, money, name) => {
    if (!rows.length) return [];
    const t = el("table", { class: "people-matrix spend-table" });
    t.append(el("tr", {}, el("th", {}, name), money ? el("th", {}, "Cost") : null, el("th", {}, "Calls"), el("th", {}, "In"), el("th", {}, "Out")));
    for (const r of rows) t.append(el("tr", {}, el("th", { scope: "row" }, r.name), money ? el("td", {}, dollars(r.usd)) : null, el("td", {}, String(r.calls)), el("td", {}, tokens(r.in)), el("td", {}, tokens(r.out))));
    return [el("h2", {}, title), el("div", { class: "matrix-scroll" }, t)];
  };
  // By month: a bar for each of the last 12 months, as tall as its share
  // of the busiest; a bar opens its month.
  if (year && sp.by_month.length) {
    const most = Math.max(...sp.by_month.map((r) => r.usd), 0.0001);
    const bars = el("div", { class: "spend-days spend-months" });
    for (const r of sp.by_month) {
      const label = monthName(r.name) + ": " + dollars(r.usd) + ", " + r.calls + (r.calls === 1 ? " call" : " calls");
      bars.append(el("button", { type: "button", class: "spend-day spend-month", title: label, "aria-label": label, disabled: !r.calls, onclick: () => openSpendMonth(r.name) },
        el("span", { style: "height:" + (r.usd ? Math.max(2, Math.round(60 * r.usd / most)) : 0) + "px" }), el("small", { class: "muted" }, monthName(r.name, true))));
    }
    parts.push(el("h2", {}, "By month"), bars, el("p", { class: "muted small" }, "Select a month to see it by day."));
  }
  // By day: a bar each, as tall as its share of the busiest day.
  if (!year && sp.by_day.length) {
    const most = Math.max(...sp.by_day.map((r) => r.usd), 0.0001);
    const bars = el("div", { class: "spend-days", role: "img", "aria-label": "Cost by day" });
    for (const r of sp.by_day) bars.append(el("div", { class: "spend-day", title: r.name + ": " + dollars(r.usd) + ", " + r.calls + " calls" }, el("span", { style: "height:" + Math.max(2, Math.round(60 * r.usd / most)) + "px" })));
    parts.push(el("h2", {}, "By day"), bars);
  }
  parts.push(...table("By who", sp.by_who, true, "Who"), ...table("By model", sp.by_model, true, "Model"), ...table("On a plan (tokens)", sp.plans, false, "Who"));
  return parts;
}

// ---------------------------------------------------------------------------
// an app's Terminal: a shell in one of its boxes, for the machine's owner
// (hi_admin.md, release 7), as the dev page's terminal is.

let adminTerm = null; // the open terminal: { app, box, term, fit, socket, node }
let termWanted = "";  // the box Overview's Terminal button picked

function closeTerm() {
  if (!adminTerm) return;
  const t = adminTerm;
  adminTerm = null;
  t.closing = true;
  if (t.socket) t.socket.close();
  if (t.observer) t.observer.disconnect();
  t.term.dispose();
}

function sectionTerminal(s) {
  const parts = [el("p", {}, "A shell in a running box of " + s.name + ", as the user of the box.")];
  if (!s.you) parts.push(el("p", { class: "note" }, "Only the owner of the machine" + (s.owner ? ", " + s.owner + "," : "") + " can open a terminal here. This is the server owner. To change the owner, run hi server owner <Slack ID> --email <address> on the machine."));
  if (!s.boxes.length) {
    if (adminTerm && adminTerm.app === s.name) closeTerm();
    parts.push(el("p", { class: "muted" }, "No box of " + s.name + " runs now."));
    parts.push(terminalHow());
    return parts;
  }
  if (!s.you) {
    parts.push(el("ul", { class: "list" }, ...s.boxes.map((b) => el("li", {}, b.label))));
    parts.push(terminalHow());
    return parts;
  }
  const mine = adminTerm && adminTerm.app === s.name;
  const select = el("select", { "aria-label": "Box" });
  for (const b of s.boxes) select.append(el("option", { value: b.id, selected: mine ? adminTerm.box === b.id : termWanted === b.id }, b.label));
  parts.push(el("div", { class: "data-actions" }, select, el("button", { onclick: () => openTerm(s.name, select.value) }, mine ? "Open again" : "Open")));
  if (mine) parts.push(adminTerm.node);
  parts.push(terminalHow());
  return parts;
}

function terminalHow() {
  return el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "The shell is in the box, not on the machine. The boxes hold no keys of the app."),
    el("li", {}, "hi writes each terminal in Activity and tells the ops channel of the app."),
    el("li", {}, "A terminal closes after 30 minutes without a key press.")));
}

function openTerm(app, box) {
  closeTerm();
  const screen = el("div", { class: "admin-term-screen" });
  const why = el("p", { class: "muted small" });
  const node = el("div", { class: "admin-term" }, why, screen);
  const term = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    fontFamily: 'ui-monospace, "SF Mono", Menlo, "DejaVu Sans Mono", monospace',
    // The page's theme's colours (theme.js).
    theme: window.hiTheme ? window.hiTheme.terminal() : undefined,
  });
  const fit = new FitAddon.FitAddon();
  term.loadAddon(fit);
  const t = adminTerm = { app, box, term, fit, node, socket: null };
  renderSection();
  term.open(screen);
  if (window.hiTheme) window.hiTheme.onChange(function () { term.options.theme = window.hiTheme.terminal(); });
  try { fit.fit(); } catch (e) { /* not drawn yet */ }
  const url = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/api/app/term?name=" + encodeURIComponent(app) +
    "&box=" + encodeURIComponent(box) + "&cols=" + term.cols + "&rows=" + term.rows;
  const socket = t.socket = new WebSocket(url);
  socket.binaryType = "arraybuffer";
  const encoder = new TextEncoder();
  socket.onopen = () => { why.textContent = ""; term.focus(); };
  socket.onmessage = (event) => term.write(typeof event.data === "string" ? event.data : new Uint8Array(event.data));
  socket.onclose = (event) => {
    if (t.closing) return;
    why.textContent = "The terminal closed" + (event.reason ? ": " + event.reason : "") + ". Click Open again for a new terminal.";
  };
  term.onData((data) => { if (socket.readyState === 1) socket.send(encoder.encode(data)); });
  const resize = () => {
    try { fit.fit(); } catch (e) { return; }
    if (socket.readyState === 1) socket.send(JSON.stringify({ cols: term.cols, rows: term.rows }));
  };
  t.observer = new ResizeObserver(resize);
  t.observer.observe(screen);
}

// A developer is "pro" between the page and the machine, as it was.
const levelOptions = [["owner", "Owner"], ["pro", "Developer"], ["contributor", "Contributor"], ["none", "None"]];
function levelSelect(value, label, onchange) {
  const select = el("select", { "aria-label": label });
  for (const [v, text] of levelOptions) select.append(el("option", { value: v, selected: v === value }, text));
  select.addEventListener("change", () => onchange(select.value, select));
  return select;
}
async function setLevel(app, person, name, level, select, before) {
  const words = { owner: "an owner", pro: "a developer", contributor: "a contributor", none: "nobody in it" };
  if (!(await ask({ title: "Make " + (name || person) + " " + words[level] + " of " + app + "?", text: level === "none" ? "They lose their access level, their private links and their SSH key. hi tells the app channel." : "hi tells the app channel." + (level === "owner" ? " An owner has only the owner level. Their old level goes." : ""), ok: "Change" }))) { if (select) select.value = before; return false; }
  try {
    await api("/api/app/settings", { app, what: "level", person, level });
    toast((name || person) + " is " + words[level] + " of " + app + ".");
    return true;
  } catch (e) { if (select) select.value = before; if (!(e instanceof SignIn)) toast(e.message, true); return false; }
}

function sectionPeople(s) {
  const list = el("ul", { class: "list" });
  for (const p of s.people) {
    const keyButtons = el("span", { class: "actions" },
      el("button", { class: "small", onclick: async () => {
        const answer = await ask({ title: "SSH key of " + (p.name || p.id) + " for the dev box", text: "Paste their public key, for example the contents of ~/.ssh/id_ed25519.pub. Their old key stops working.", ok: "Save", field: "ssh-ed25519 AAAA…" });
        if (answer) change("sshkey", { person: p.id, key: answer.field }, "The SSH key of " + (p.name || p.id) + " is in the dev box.");
      } }, p.key ? "New key" : "Set key"),
      p.key ? el("button", { class: "small", onclick: async () => { if (await ask({ title: "Remove the SSH key of " + (p.name || p.id) + "?", text: "They cannot SSH into the dev box after this.", ok: "Remove" })) change("sshkey", { person: p.id, remove: true }); } }, "Remove key") : null);
    list.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, p.name || p.id), " ", el("span", { class: "muted small" }, p.id), el("span", { class: "muted small block" }, p.key ? "SSH key " + p.key : p.level === "owner" || p.level === "pro" ? "no SSH key" : "")),
      levelSelect(p.level, "Access level of " + (p.name || p.id), async (level, select) => { if (await setLevel(s.name, p.id, p.name, level, select, p.level)) refreshSettings(); }), keyButtons));
  }
  if (!s.people.length) list.append(el("li", { class: "plain muted small" }, "Nobody yet."));
  const id = el("input", { maxlength: "200", placeholder: "Their email, or Slack member ID", "aria-label": "Their email, or Slack member ID" });
  let level = "pro";
  const add = el("form", { class: "say-form", autocomplete: "off" }, id, levelSelect("pro", "Their access level", (v) => { level = v; }), el("button", { type: "submit" }, "Add"));
  add.addEventListener("submit", async (event) => {
    event.preventDefault();
    const who = id.value.trim();
    if (!who) return;
    // By email: the machine's list finds their Slack account (hi_people.md).
    if (who.includes("@")) {
      if (!(await ask({ title: "Make " + who + " " + ({ owner: "an owner", pro: "a developer", contributor: "a contributor" })[level] + " of " + s.name + "?", text: "hi tells the app channel.", ok: "Add" }))) return;
      try {
        const answer = await api("/api/person", { action: "add", email: who, levels: { [s.name]: level } });
        toast(answer.text, true);
        id.value = "";
        refreshSettings();
      } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
      return;
    }
    if (await setLevel(s.name, who, "", level, null, "none")) { id.value = ""; refreshSettings(); }
  });
  return [el("p", { class: "purpose" }, "The people of the app and their access levels."),
    list, el("h2", {}, "Add a person"), add, el("p", { class: "muted small" }, "Type an email or a Slack member ID. If the person is in the Slack workspace of the app, hi adds their Slack account."),
    el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
      el("li", {}, "Owners build in the dev box and publish."),
      el("li", {}, "Developers can do the same, but not rollbacks. They also cannot change production data, production env variables, keys or access levels."),
      el("li", {}, "Contributors report bugs."),
      el("li", {}, "Vibe and Pro are views of the dev page. Each person picks their own view."),
      el("li", {}, "This is the same as hi app owners and hi app access. On the dev page, owners can change all levels except owner."),
      el("li", {}, "To see the SSH key, sign-ins and other apps of a person, open People on the left.")))];
}

// signinNote is how the open app's sign-in of a kind is, for Agents.
function signinNote(kind) {
  const app = state && state.apps.find((a) => a.name === openApp);
  const g = app && (app.signins || []).find((x) => x.kind === kind);
  if (!g || g.state === "unknown") return "";
  return el("p", { class: "small key-status" }, el("span", { class: "dot " + signinClass(g.state), "aria-hidden": "true" }),
    el("span", {}, signinLine(g) + (g.why && g.state === "signed-out" ? ": " + g.why : "") + (g.seen ? " (seen " + ago(g.seen) + ")" : "")));
}

// payers are who can pay for an agent's calls, with OpenRouter first.
function payers(agent) {
  const list = [["openrouter", "OpenRouter, per call"]];
  if (agent !== "claude") list.push(["chatgpt", "A ChatGPT plan, with OpenRouter as fallback"]);
  if (agent === "claude") list.push(["claude", "A Claude plan, with OpenRouter as fallback"]);
  return list;
}

// memberFields are who pays for an agent, its model, fallback and effort: the
// same for the roles of an app and for the coders of Chat.
function memberFields(m, query) {
  const provider = el("select", { "aria-label": m.role + ": who pays" });
  for (const [v, text] of payers(m.agent)) provider.append(el("option", { value: v, selected: m.provider === v }, text));
  const model = input({ value: m.model || "", placeholder: "default of the agent", "aria-label": m.role + ": model" });
  const fallback = input({ value: m.fallback || "", placeholder: "the default", "aria-label": m.role + ": fallback" });
  const modelBox = modelSearch(model, query, () => provider.value), fallbackBox = modelSearch(fallback, query, () => "openrouter");
  const effort = el("select", { "aria-label": m.role + ": effort" });
  for (const e of ["low", "medium", "high", "xhigh", "max"]) effort.append(el("option", { value: e, selected: m.effort === e }, e));
  const fallbackField = field("Fallback on OpenRouter", fallbackBox);
  const sync = () => { fallbackField.hidden = provider.value === "openrouter"; };
  // The names of one payer are not those of another.
  provider.addEventListener("change", () => { model.value = fallback.value = ""; model.recheck(); sync(); });
  sync();
  return {
    fields: el("div", { class: "policy-fields" }, field("Who pays", provider), field("Model", modelBox), fallbackField, field("Effort", effort)),
    changed: () => {
      const fields = {};
      if (provider.value !== m.provider) fields.provider = provider.value;
      if (model.value.trim() !== (m.model || "") && model.value.trim()) fields.model = model.value.trim();
      if (fallback.value.trim() !== (m.fallback || "") && !fallbackField.hidden) fields.fallback = fallback.value.trim();
      if (effort.value !== m.effort) fields.effort = effort.value;
      return fields;
    },
  };
}

function sectionAgents(s) {
  const parts = [el("p", { class: "purpose" }, "The model, payer and effort of each role. The app restarts after a change. This is the same as hi app member.")];
  for (const m of s.members) {
    const f = memberFields(m, "app=" + encodeURIComponent(s.name));
    parts.push(el("div", { class: "card-box member-card" }, el("div", { class: "card-head pad" }, el("strong", { class: "card-name" }, m.role), el("span", { class: "muted small" }, m.label)),
      f.fields,
      el("div", { class: "data-actions pad" }, el("button", { class: "small", onclick: () => {
        const fields = Object.assign({ role: m.role }, f.changed());
        if (Object.keys(fields).length === 1) { toast("Nothing changed."); return; }
        change("member", fields, "The " + m.role + " changed. The app restarts.");
      } }, "Save"))));
  }
  // Keys and sign-ins.
  const or = el("div", { class: "machine-block" }, el("p", {}, el("strong", {}, "OpenRouter: "), s.openrouter_from ? s.openrouter_from + ", a shared key from the vault" : s.own_openrouter ? "a key for this app only" : "the key of this machine" + (s.machine_openrouter ? "" : ". This machine has no key")));
  const orShared = useSharedRow(s, s.openrouter_from, "An OpenRouter key, sk-or-…, from openrouter.ai/settings/keys.", (from) => change("openrouter", { from }, "The app now uses the OpenRouter key " + from + "."));
  or.append(el("div", { class: "data-actions" },
    el("button", { class: "small", onclick: async () => { const answer = await ask({ title: "OpenRouter key for this app only", text: "The app gets separate billing and limits. hi checks the key and keeps it on the machine. hi never shows it again.", ok: "Check and save", field: "sk-or-…" }); if (answer) change("openrouter", { key: answer.field }, "The app has its own OpenRouter key."); } }, s.own_openrouter ? "Replace the key" : "Give the app its own key"),
    orShared.button,
    s.own_openrouter || s.openrouter_from ? el("button", { class: "small", onclick: async () => { if (await ask({ title: "Use the OpenRouter key of this machine?", text: s.openrouter_from ? "The app stops using " + s.openrouter_from + "." : "hi deletes the key of the app.", ok: "Use the machine key" })) change("openrouter", { remove: true }); } }, "Use the machine key") : null),
    orShared.row);
  const models = el("input", { type: "checkbox" });
  models.checked = s.models;
  models.addEventListener("change", () => change("models", { on: models.checked }));
  parts.push(el("h2", {}, "Dev page chat"), el("label", { class: "check" }, models, " Developers can pick the model and effort next to the message box. When this is off, there is no picker, and each session keeps its first model (hi app models)."));
  parts.push(...devModelsBlock(s));
  parts.push(el("h2", {}, "Keys and sign-ins"), or);
  if (s.uses_chatgpt) {
    parts.push(el("div", { class: "machine-block" }, el("p", {}, el("strong", {}, "ChatGPT: "), s.chatgpt ? "a sign-in for this app only, " + s.chatgpt : "the Codex sign-in of this machine" + (s.machine_chatgpt ? "" : ", which is not signed in")),
      s.chatgpt_failed ? el("p", { class: "error small" }, "The sign-in stopped working: " + s.chatgpt_failed + ". Sign in again.") : signinNote("chatgpt"),
      el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("chatgpt", {}, "Signing in. Find the code to type in Jobs") }, s.chatgpt ? "Sign in again" : "Sign the app in"),
        s.chatgpt ? el("button", { class: "small", onclick: () => change("chatgpt", { machine: true }) }, "Use the machine sign-in") : "")));
  }
  if (s.uses_claude) {
    const clShared = useSharedRow(s, s.claude_from, "A Claude token, sk-ant-oat…. Get it with claude setup-token, signed in to the account that pays.", (from) => change("claude", { from }, "The Claude members of the app now use " + from + "."));
    parts.push(el("div", { class: "machine-block" }, el("p", {}, el("strong", {}, "Claude: "), s.claude_from ? s.claude_from + ", a shared key from the vault" : s.own_claude ? "a token for this app only" : "the sign-in of this machine" + (s.machine_claude ? "" : ", which does not exist")),
      signinNote("claude"),
      el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => { const answer = await ask({ title: "Claude token for this app only", text: "Get it with claude setup-token, signed in to the account that pays. It lasts one year. hi keeps it on the machine and never shows it again.", ok: "Save", field: "sk-ant-oat…" }); if (answer) change("claude", { key: answer.field }, "The app has its own Claude token."); } }, s.own_claude ? "Replace the token" : "Give the app its own token"),
        clShared.button,
        s.own_claude || s.claude_from ? el("button", { class: "small", onclick: () => change("claude", { machine: true }) }, "Use the machine sign-in") : ""),
      clShared.row));
  }
  // Stage's limit, and the boxes' memory.
  const usd = el("input", { value: s.stage_limit > 0 ? String(s.stage_limit) : "", placeholder: "off", "aria-label": "Dollars a day", class: "small-input" });
  parts.push(el("h2", {}, "Stage model calls"), el("p", { class: "small" }, (s.stage_limit > 0 ? "Up to $" + s.stage_limit.toFixed(2) + " each day" : "No daily limit") + ". Today: $" + s.stage_spent.toFixed(2) + " in " + s.stage_calls + " call" + (s.stage_calls === 1 ? "" : "s") + ". hi sets no limit for production."),
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "$ each day"), usd, el("button", { class: "small", onclick: () => change("limit", { usd: usd.value.trim() || "off" }) }, "Save"), el("button", { class: "small", onclick: () => change("limit", { usd: "off" }) }, "No limit")));
  const dev = el("input", { value: s.memory_dev, class: "small-input", "aria-label": "Dev box memory" });
  const app = el("input", { value: s.memory_app, class: "small-input", "aria-label": "Memory of stage and production boxes" });
  parts.push(el("h2", {}, "Memory"), el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Dev box"), dev, el("button", { class: "small", onclick: () => change("memory", { box: "dev", size: dev.value.trim() }) }, "Save"),
    el("span", { class: "muted small" }, "Stage and production boxes"), app, el("button", { class: "small", onclick: () => change("memory", { box: "app", size: app.value.trim() }) }, "Save"),
    s.memory_own ? el("button", { class: "small", onclick: () => change("memory", { box: "default" }) }, "Use the hi default") : ""), el("p", { class: "muted small" }, "For example 24g or 512m. Running boxes get the change immediately."));
  return parts;
}

// The dev page chat's picker: which model families and efforts it shows
// for Claude Code, Codex, and agy. The server's lists (Server → Models),
// or the app's own (app_devmodels.go).
const EFFORT_NAMES = { low: "Low", medium: "Medium", high: "High", xhigh: "XHigh", max: "Max" };
function devPickChecks(items, on, disabled) {
  const boxes = {};
  const row = el("div", { class: "dev-models" });
  for (const [id, label] of items) {
    boxes[id] = el("input", { type: "checkbox", disabled });
    boxes[id].checked = on.includes(id);
    row.append(el("label", { class: "check" }, boxes[id], " " + label));
  }
  return { row, picked: () => items.map((i) => i[0]).filter((id) => boxes[id].checked) };
}
// One agent's picker: its models and its efforts, each with Save, and
// Use the server's (an app) or Use hi's default (the server).
function devPickerCard(p, save, reset, disabled) {
  const models = devPickChecks(p.models.map((m) => [m.id, m.label]), p.show_models, disabled);
  const efforts = devPickChecks(p.efforts.map((e) => [e, EFFORT_NAMES[e] || e]), p.show_efforts, disabled);
  const part = (what, checks, resetLabel) => el("div", { class: "dev-pick-part" },
    el("span", { class: "muted small dev-pick-what" }, what === "models" ? "Models" : "Effort"), checks.row,
    el("span", { class: "data-actions" },
      el("button", { type: "button", class: "small", disabled, onclick: () => save(p.agent, what, checks.picked()) }, "Save"),
      resetLabel ? el("button", { type: "button", class: "small", disabled, onclick: () => reset(p.agent, what) }, resetLabel) : null));
  return [el("p", { class: "dev-models-name" }, el("strong", {}, p.name)), part("models", models, p.reset_models), part("efforts", efforts, p.reset_efforts)];
}
function devModelsBlock(s) {
  const parts = [el("h2", {}, "Dev page chat: models and effort")];
  for (const p of s.pickers || []) {
    p.reset_models = p.own_models ? "Use the server's" : "";
    p.reset_efforts = p.own_efforts ? "Use the server's" : "";
    parts.push(...devPickerCard(p,
      (agent, kind, models) => change("dev_models", { agent, kind, models }, "The chat shows the " + kind + " you picked, for this app."),
      (agent, kind) => change("dev_models", { agent, kind, server: true }, "The app uses the server's list."), false));
  }
  const start = s.start_model.charAt(0).toUpperCase() + s.start_model.slice(1) + ", effort " + s.start_effort;
  parts.push(el("ul", { class: "muted small how-list" },
    el("li", {}, "The picker beside the message box shows only what is ticked. Lists not changed here follow the server's (Server → Models)."),
    el("li", {}, "A new Claude task starts on " + start + ": the coder's model and effort, above. They always show."),
    el("li", {}, "/model in the Terminal is not limited.")));
  return parts;
}

function sectionSlack(s) {
  if (s.on_server_slack) return sectionServerSlack(s);
  // An app from before the server's Slack app: it can't start until it
  // moves there.
  return [
    el("dl", { class: "facts" }, el("dt", {}, "Bot"), el("dd", {}, "A Slack app of its own. hi no longer runs it."), el("dt", {}, "Channel"), el("dd", {}, s.channel)),
    ...useServerSlack(s),
    el("h2", {}, "Name"), el("div", { class: "data-actions" }, el("button", { onclick: () => renameApp(s.name) }, "Rename…"))];
}

// An app with a Slack app of its own can move to the server's, @hi
// (hi_slack_one_app.md).
function useServerSlack(s) {
  const parts = [el("h2", {}, "The server's Slack app")];
  if (s.server_slack) {
    parts.push(el("ul", { class: "bullets small muted" },
      el("li", {}, "The app can use the server's Slack app, @hi, instead of its own."),
      el("li", {}, "Not yet: " + s.server_slack + ".")));
    return parts;
  }
  parts.push(el("ul", { class: "bullets small muted" },
      el("li", {}, "People write to @hi in the app's channel. Nobody DMs the lead."),
      el("li", {}, "The app's incidents and warnings go to the server's ops channel. Type /invite @hi in the app's channel first."),
      el("li", {}, "The app's own Slack app is not used after that. You can delete it at api.slack.com.")),
    el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => {
      const channel = "";
      if (!(await ask({ title: "Use the server's Slack app for " + s.name + "?", text: "The lead restarts on @hi. Nobody can DM the lead after that.", ok: "Use @hi" }))) return;
      change("slack-shared", { channel }, "The app uses @hi now. The lead restarts.");
    } }, "Use the server's Slack app")));
  return parts;
}

// An app on the server's Slack app: its two channels, App Dev and App
// Ops (hi_slack_one_ops_channel.md, "Three channels"). The channels to
// pick from are read on a click, and kept while the page draws again.
let appChannelPick = null; // { app, which: "dev" or "ops", channels, error }

function sectionServerSlack(s) {
  if (!appChannelPick || appChannelPick.app !== s.name) {
    // The channels' names, read once for the app; their IDs until then.
    appChannelPick = { app: s.name, which: "", channels: null, error: "" };
    api("/api/app/slack-channels").then((a) => {
      if (appChannelPick.app !== s.name || appChannelPick.channels) return;
      appChannelPick.channels = a.channels || [];
      if (appSection === "slack" && settings && settings.name === s.name) renderSection();
    }).catch(() => {});
  }
  const pick = appChannelPick;
  const channels = pick.channels || [];
  const nameOf = (id) => { const ch = channels.find((c) => c.id === id); return ch ? (ch.private ? "🔒 " : "#") + ch.name : id; };
  const parts = [
    el("dl", { class: "facts" },
      el("dt", {}, "Bot"), el("dd", {}, "@" + s.handle + ", the server's Slack app · " + s.slash),
      el("dt", {}, "App Dev"), el("dd", {}, nameOf(s.channel)),
      el("dt", {}, "App Ops"), el("dd", {}, s.ops_own ? nameOf(s.ops_channel) : "None. The server's ops channel (" + nameOf(s.ops_channel || "?") + ") gets the app's incidents.")),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "App Dev: people write to @hi here. Nobody DMs the lead."),
      el("li", {}, "App Dev: hi posts a new version here when Notify in Slack is on in Publish. Feedback, bug reports and requests for help also come here."),
      el("li", {}, "App Ops: hi sends the app's incidents, stuck jobs, warnings and security here. A job's incident tags the owners and developers."),
      el("li", {}, "hi invites the owners and developers to App Ops, also people who get that level later."),
      el("li", {}, "With no App Ops channel, these go to the server's ops channel: Server → Slack.")),
  ];
  const error = el("p", { class: "error small" }, pick.error || "");
  if (!pick.which) {
    const read = (which) => async (event) => {
      event.target.disabled = true;
      try {
        const a = await api("/api/app/slack-channels");
        appChannelPick = { app: s.name, which, channels: a.channels || [], error: "" };
      } catch (e) {
        if (e instanceof SignIn) return;
        appChannelPick = { app: s.name, which: "", channels, error: e.message };
      }
      renderSection();
    };
    const back = async () => {
      if (!(await ask({ title: "Use the server's ops channel for " + s.name + "?", text: "The app's incidents and warnings go to the server's ops channel again. hi does not post in the App Ops channel after that. The channel stays in Slack. The lead restarts.", ok: "Use the server's" }))) return;
      change("slack-ops", { server: true }, "The app's incidents go to the server's ops channel now.");
    };
    parts.push(el("div", { class: "data-actions" },
      el("button", { class: "small", onclick: read("dev") }, "Change App Dev…"),
      el("button", { class: "small", onclick: read("ops") }, s.ops_own ? "Change App Ops…" : "Set App Ops…"),
      s.ops_own ? el("button", { class: "small", onclick: back }, "Use the server's ops channel") : null), error);
  } else {
    const dev = pick.which === "dev";
    const other = dev ? (s.ops_own ? s.ops_channel : "") : s.channel;
    const current = dev ? s.channel : (s.ops_own ? s.ops_channel : "");
    const select = el("select", { "aria-label": dev ? "App Dev channel" : "App Ops channel" }, el("option", { value: "" }, "Choose a channel"),
      ...channels.filter((ch) => ch.id !== s.ops_feed && ch.id !== other).map((ch) => el("option", { value: ch.id, selected: ch.id === current }, (ch.private ? "🔒 " : "#") + ch.name)));
    const done = () => { appChannelPick = { app: s.name, which: "", channels, error: "" }; };
    const save = el("button", { type: "button", class: "primary small", onclick: async () => {
      if (!select.value) { error.textContent = "Choose the channel. If it is not in the list, type /invite @hi in it first."; return; }
      if (select.value === current) { done(); renderSection(); return; }
      save.disabled = true;
      if (await change(dev ? "slack-channel" : "slack-ops", { channel: select.value }, dev ? "App Dev is " + nameOf(select.value) + " now. The lead restarts." : "App Ops is " + nameOf(select.value) + " now. The lead restarts.")) done();
      else save.disabled = false;
      renderSection();
    } }, "Save");
    const cancel = el("button", { type: "button", class: "small", onclick: () => { done(); renderSection(); } }, "Cancel");
    parts.push(field(dev ? "App Dev channel" : "App Ops channel", select, "Only channels that @hi is in. To add one, type /invite @hi in it."),
      el("div", { class: "data-actions" }, save, cancel), error);
    if (!dev) {
      const name = input({ value: s.name + "-ops", "aria-label": "Name of the new channel", maxlength: "80" });
      const make = el("button", { type: "button", class: "small", onclick: async () => {
        make.disabled = true;
        // The new channel's name is read again with the list.
        if (await change("slack-ops", { kind: "new", name: name.value.trim() }, "hi made the channel and invited the owners and developers. The lead restarts.")) appChannelPick = null;
        else make.disabled = false;
        renderSection();
      } }, "Make the channel");
      parts.push(el("h3", {}, "Or make a new channel"),
        el("p", { class: "muted small" }, "hi makes a private channel and invites the owners and developers."),
        el("div", { class: "data-actions" }, name, make));
    }
  }
  parts.push(el("h2", {}, "Name"), el("div", { class: "data-actions" }, el("button", { onclick: () => renameApp(s.name) }, "Rename…")));
  return parts;
}

function sectionSettings(s) {
  const scopes = { all: "stage and production", production: "production only", stage: "stage only", dev: "dev box only" };
  const list = el("ul", { class: "list" });
  for (const e of s.env) {
    list.append(el("li", {}, el("span", { class: "what" }, el("code", {}, e.name), " ", el("span", { class: "muted small" }, scopes[e.scope] + (e.file ? ", a file" : "") + (e.from ? ", from " + e.from : ""))),
      el("span", { class: "actions" }, e.file || e.from ? "" : el("button", { class: "small", onclick: () => setEnv(e.name, e.scope) }, "New value"),
        el("button", { class: "small danger", onclick: async () => { if (await ask({ title: "Remove " + e.name + "?", text: "hi removes it from the settings files of the app boxes within one minute. It leaves the environment of a box when the box starts again.", ok: "Remove" })) change("env", { name: e.name, scope: e.scope, remove: true }); } }, "Remove"))));
  }
  if (!s.env.length) list.append(el("li", { class: "plain muted small" }, "None yet."));
  const helper = (slot, label) => {
    const box = el("input", { type: "checkbox" });
    box.checked = !!s.helper[slot];
    box.addEventListener("change", () => change("helper", { slot, on: box.checked }));
    return el("label", { class: "check" }, box, " " + label);
  };
  const freeze = el("input", { type: "checkbox" });
  freeze.checked = s.auto_freeze;
  freeze.addEventListener("change", () => change("watch", { on: freeze.checked }));
  const patches = el("select", { "aria-label": "Security patches" }, el("option", { value: "on" }, "On their own"), el("option", { value: "ask" }, "Ask first"), el("option", { value: "off" }, "Off"));
  patches.value = s.patches || "on";
  patches.addEventListener("change", () => change("patches", { value: patches.value }));
  const beat = el("input", { placeholder: s.heartbeat ? "Set. A new URL replaces it." : "https://hc-ping.com/…", "aria-label": "Heartbeat URL" });
  const every = el("input", { value: s.every || "", placeholder: "1m", class: "small-input", "aria-label": "Every" });
  const parts = [
    el("h2", {}, "Env variables"), el("p", { class: "muted small" }, "Env variables in the boxes of the app."),
    list, el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => setEnv("", "all") }, "+ Env variable"),
      (s.shared || []).length ? el("button", { class: "small", onclick: () => setEnvFrom(s) }, "+ From a shared key") : ""),
    el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
      el("li", {}, "The app reads each variable from its environment."),
      el("li", {}, "hi keeps the values encrypted in the server vault, under hi/app/" + s.name + "/…. This page never shows a value."),
      el("li", {}, "The Vault tab shows the versions of each value."),
      el("li", {}, "A variable can get its value from a shared key that an admin shared with the app. When the shared key changes, the variable changes too."),
      el("li", {}, "To set a file, for example a certificate, run hi app env " + s.name + " --file KEY=<path> on the machine."))),
    el("h2", {}, "Helper"), el("p", { class: "muted small" }, "Help and feedback on the pages of the app. A change applies at the next page load."), el("div", { class: "radios" }, helper("preview", "On stage"), helper("production", "On production")),
    el("h2", {}, "Watcher"), el("label", { class: "check" }, freeze, " Freeze the app automatically if an advisory for its packages is exploited, or if it sends a burst of traffic to a watched host. When this is off, an owner decides."),
    el("label", { class: "check" }, "Security patches ", patches),
    el("ul", { class: "muted small" },
      el("li", {}, "For an exploited advisory with a fixed version, hi updates the package from production's code, in the dev box. hi checks the update and puts it on Stage."),
      el("li", {}, "On their own: hi releases the update when the checks pass. The freeze waits " + (s.patch_first || "60m") + " for it."),
      el("li", {}, "Ask first: an owner releases it on the dev page. The app freezes at once."),
      el("li", {}, "Other advisories with a fixed version: listed on Monday in the app's ops channel, a week after their fix. Owners start the work."),
      el("li", {}, "Off: a task for people. The app freezes at once.")),
    el("h2", {}, "Heartbeat"), el("p", { class: "muted small" }, s.heartbeat ? "The app sends a heartbeat" + (s.every ? " every " + s.every : " every minute") + "." : "No heartbeat. Nobody gets an alert if the app stops."),
    el("div", { class: "data-actions" }, beat, every, el("button", { class: "small", onclick: () => change("heartbeat", { url: beat.value.trim(), every: every.value.trim() }) }, "Save"), s.heartbeat ? el("button", { class: "small", onclick: () => change("heartbeat", { remove: true }) }, "Off") : ""),
  ];
  parts.push(el("h2", {}, "Code"));
  if (s.remote) parts.push(el("p", { class: "small" }, "The app pushes each merge to ", el("code", {}, shown(s.remote)), s.forge !== "hi" ? ". Its tasks are " + (s.forge === "github" ? "GitHub" : "GitLab") + " issues." : "."));
  else {
    const repo = el("input", { placeholder: "owner/name, or for GitLab group/name or host/group/name", "aria-label": "Repository" });
    parts.push(el("p", { class: "muted small" }, "The code is only on this machine. You can put it on GitHub or GitLab, in a new private repository or an empty one. hi uses the sign-in of this machine."),
      el("div", { class: "data-actions" }, repo, el("button", { class: "small", onclick: () => change("github", { repo: repo.value.trim() }, "Putting the code on GitHub") }, "On GitHub"), el("button", { class: "small", onclick: () => change("gitlab", { repo: repo.value.trim() }, "Putting the code on GitLab") }, "On GitLab")));
  }
  if (s.adopted) parts.push(el("p", { class: "small" }, "Adopted from ", el("code", {}, s.adopted.from), s.adopted.local ? ", a folder on this machine." : ". It follows " + (s.adopted.follow || "the default branch") + "."),
    s.adopted.local ? "" : el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("upstream", {}, "Fetching the upstream") }, "Fetch upstream changes")));
  parts.push(el("h2", {}, "Remove the app"), el("div", { class: "data-actions" }, el("button", { class: "danger", onclick: () => removeApp(s.name) }, "Remove…")));
  return parts;
}

async function setEnvFrom(s) {
  const values = await vaultForm({ title: "Env variable from a shared key", ok: "Save",
    text: "The app keeps only a reference. The value stays in the vault. When the value changes, the app boxes get the new value within one minute.",
    fields: [{ label: "NAME, for example MARKET_API_KEY" }, { label: "Shared key", options: s.shared }],
    live: (v) => {
      const bad = v[0] && !/^[A-Za-z_][A-Za-z0-9_]*$/.test(v[0].trim()) ? [0] : [];
      return { ok: /^[A-Za-z_][A-Za-z0-9_]*$/.test(v[0].trim()) && !!v[1], bad, hint: bad.length ? "Use letters, digits and _." : "" };
    } });
  if (!values) return;
  change("env", { name: values[0].trim(), from: values[1], scope: "all" }, values[0].trim() + " now gets its value from " + values[1] + ".");
}

async function setEnv(name, scope) {
  const answer = await ask({ title: name ? "New value for " + name : "New env variable", text: (name ? "" : "Type the name, then the value. ") + "hi sends the value to the machine one time and never shows it again. The app boxes get it in their settings files within one minute. A box gets it in its environment when it starts again.", ok: "Save", field: name ? "Value" : "NAME=value", fieldCheck: (v) => (name ? (v ? "" : "Type a value.") : /^[A-Za-z_][A-Za-z0-9_]*=/.test(v) ? "" : "Use NAME=value, for example STRIPE_KEY=sk_live_…"), check: name ? "" : "Production only. Stage must not use it." });
  if (!answer) return;
  let key = name, value = answer.field;
  if (!name) { key = answer.field.slice(0, answer.field.indexOf("=")); value = answer.field.slice(answer.field.indexOf("=") + 1); scope = answer.checked ? "production" : "all"; }
  change("env", { name: key, value, scope }, key + " is set.");
}

