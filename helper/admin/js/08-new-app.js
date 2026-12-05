// ---------------------------------------------------------------------------
// New app: hi app new's ten steps as pages, each answer checked by the
// machine as it's given and kept there, so a reload loses nothing. The
// page holds no secret: a token is sent once, and the machine says only
// whether it has one.

const allNewSteps = [
  ["lead", "Lead"], ["slack", "Slack app"], ["channel", "Channel"], ["people", "People"],
  ["members", "Agents"], ["models", "Models"], ["code", "Code"], ["network", "Network"], ["heartbeats", "Heartbeats"],
];
// A new app on the server's Slack app, @hi, has no Slack app step
// (hi_slack_one_app.md), and no lead step: its lead is @hi in Slack.
const onServerSlack = (d) => !!(d && d.config && d.config.slack === "server");
function newSteps() { return onServerSlack(draft) ? allNewSteps.filter(([key]) => key !== "slack" && key !== "lead") : allNewSteps; }
let draft = null;      // the open new app, as the machine keeps it
let newStep = 0;       // its step on the page; newSteps().length is the review
let newHome = null;    // /api/new
let slackLists = { channels: null, people: null, error: "" };
let newChannelNames = {}; // what's typed for the channels hi makes, by new app
let draftPoll = 0;

function openNew(name) {
  setMiddle(name ? ":new/" + name : ":new");
  if (narrow()) { panes.left.open = false; keepPanes(); renderPanes(); }
  draft = null;
  slackLists = { channels: null, people: null, error: "" };
  if (name) loadDraft(name, true); else loadNewHome();
}
$("apps-new").addEventListener("click", () => openNew(""));
$("home-new").addEventListener("click", () => openNew(""));

async function loadNewHome() {
  $("newapp").replaceChildren(el("p", { class: "muted" }, "…"));
  try { newHome = await api("/api/new"); } catch (e) { if (!(e instanceof SignIn)) $("newapp").replaceChildren(el("p", { class: "error" }, e.message)); return; }
  renderNewHome();
}

function renderNewHome() {
  const box = $("newapp");
  const parts = [el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, "New app"))];
  parts.push(el("p", { class: "purpose" }, "An app serves the people in one Slack channel. It has a lead, members and a project. The steps are the same as in hi app new. hi saves each step, so you can stop and continue later."));
  const name = el("input", { id: "new-name", required: true, maxlength: "20", pattern: "[a-z][a-z0-9-]*", placeholder: "App name, for example payments", "aria-label": "App name", autocomplete: "off" });
  const folder = el("input", { id: "new-folder", maxlength: "300", placeholder: (newHome.folder || "~") + "/app-<name>", "aria-label": "App folder", autocomplete: "off" });
  const file = el("input", { id: "new-file", type: "file", accept: ".json,application/json", "aria-label": "Answers from a file" });
  const error = el("p", { class: "error small" });
  name.addEventListener("input", () => { folder.placeholder = (newHome.folder || "~") + "/app-" + (name.value.trim() || "<name>"); });
  const form = el("form", { class: "new-start stack", autocomplete: "off" },
    el("label", { class: "field" }, el("span", { class: "muted small" }, "Name. Use lowercase letters, digits and dashes. The folder and the Slack command get this name."), name),
    el("label", { class: "field" }, el("span", { class: "muted small" }, "Folder. The project, tasks and memory of the app go here."), folder),
    el("label", { class: "field" }, el("span", { class: "muted small" }, "Answers from a file, in the format of hi app new --from. Do not put secrets in it."), file),
    error,
    el("div", { class: "data-actions" }, el("button", { class: "primary", type: "submit", id: "new-start", disabled: true }, "Start")));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    error.textContent = "";
    let from = null;
    if (file.files && file.files[0]) {
      try { from = JSON.parse(await file.files[0].text()); } catch (e) { error.textContent = "This file is not valid JSON: " + e.message; return; }
    }
    try {
      draft = await api("/api/new", { action: "start", name: name.value.trim(), folder: folder.value.trim(), from });
      setMiddle(":new/" + draft.name);
      newStep = 0;
      renderDraft();
    } catch (e) { if (!(e instanceof SignIn)) error.textContent = e.message; }
  });
  parts.push(el("h2", {}, "What all apps need on this machine"),
    needsBox("", (ready) => { const start = $("new-start"); if (start) start.disabled = !ready; }));
  parts.push(form);

  if (newHome.drafts.length) {
    const list = el("ul", { class: "list" });
    for (const d of newHome.drafts) {
      const steps = onServerSlack(d) ? allNewSteps.filter(([key]) => key !== "slack" && key !== "lead") : allNewSteps;
      const done = steps.filter(([key]) => d.done && d.done[key]).length;
      list.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, d.name), " ", el("span", { class: "muted small" }, d.job_state === "running" ? "hi is making it" : d.job_state === "failed" ? "failed. See Jobs" : done + " of " + steps.length + " steps"),
        el("span", { class: "muted small block" }, "started by " + (d.by || "?") + " " + ago(d.started) + " · " + d.folder)),
        el("span", { class: "actions" }, el("button", { onclick: () => openNew(d.name) }, "Continue"),
          el("button", { class: "danger", onclick: async () => {
            if (!(await ask({ title: "Discard the new app " + d.name + "?", text: "hi deletes the answers and tokens for this app. hi did not make the app yet.", ok: "Discard" }))) return;
            try { await api("/api/new", { action: "discard", name: d.name }); loadNewHome(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
          } }, "Discard"))));
    }
    parts.push(el("h2", {}, "In progress"), list);
  }

  parts.push(el("h2", {}, "Bring an app back"));
  parts.push(el("p", { class: "muted small" }, "These app folders are on this machine, but they are not apps here now. An admin removed the app and kept the folder, or moved the app, or copied the folder from another machine. The app starts again from its folder."));
  const back = el("ul", { class: "list" });
  for (const b of newHome.back || []) {
    back.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, b.name), el("span", { class: "muted small block" }, b.folder + (b.purpose ? " · " + b.purpose : ""))),
      el("span", { class: "actions" }, el("button", { onclick: () => bringBack(b.folder, b.name) }, "Bring back"),
        el("button", { class: "danger", onclick: () => forgetApp(b.folder, b.name) }, "Delete…"))));
  }
  if (!(newHome.back || []).length) back.append(el("li", { class: "plain muted small" }, "None, other than the folders of the apps."));
  parts.push(back);
  const typed = el("input", { maxlength: "300", placeholder: "Or the full path of the app folder", "aria-label": "App folder" });
  const backForm = el("form", { class: "say-form", autocomplete: "off" }, typed, el("button", { type: "submit" }, "Bring back"));
  backForm.addEventListener("submit", (event) => { event.preventDefault(); if (typed.value.trim()) bringBack(typed.value.trim(), ""); });
  parts.push(backForm);
  box.replaceChildren(...parts);
  name.focus();
}

// forgetApp deletes a folder in Bring an app back for good: the folder,
// the app's settings in the vault, and its snapshots.
async function forgetApp(folder, name) {
  if (!(await ask({ title: "Delete " + name + " for good?", text: "hi deletes the folder " + folder + ", the settings of the app in the vault, and its snapshots. You cannot bring the app back after this. An offsite copy of the snapshots stays.", ok: "Delete", typed: name }))) return;
  try { const job = await api("/api/apps", { action: "forget", app: name, folder }); toast("Deleting " + name + ". See the output in Jobs."); followJob(job); afterJob(job.id, refreshNewHome); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function bringBack(folder, name) {
  if (!(await ask({ title: "Bring back " + (name || "the app in " + folder) + "?", text: "hi makes it an app on this machine again, with the same name, and starts it. This is the same as hi app up " + folder + ".", ok: "Bring back" }))) return;
  try { const job = await api("/api/apps", { action: "back", folder }); toast("Bringing the app back. See the output in Jobs."); followJob(job); afterJob(job.id, refreshNewHome); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function loadDraft(name, first) {
  if (first) $("newapp").replaceChildren(el("p", { class: "muted" }, "…"));
  try {
    const fresh = await api("/api/new/draft?name=" + encodeURIComponent(name));
    if (middle !== ":new/" + name) return;
    const same = draft && JSON.stringify(draft) === JSON.stringify(fresh);
    draft = fresh;
    if (first) newStep = Math.max(0, newSteps().findIndex(([key]) => !(draft.done || {})[key]));
    if (first && newSteps().every(([key]) => (draft.done || {})[key])) newStep = newSteps().length;
    if (!same && !(first === false && document.activeElement && $("newapp").contains(document.activeElement) && document.activeElement.tagName !== "BUTTON")) renderDraft();
  } catch (e) {
    if (e instanceof SignIn) return;
    if (first) $("newapp").replaceChildren(el("p", { class: "error" }, e.message), el("button", { onclick: () => openNew("") }, "New app"));
  }
}

// A step's answers go to the machine, which checks them as the terminal
// does; on to the next when it took them.
async function saveStep(answers) {
  const key = newSteps()[newStep][0];
  const error = $("step-error");
  if (error) error.textContent = "";
  const busy = $("step-next");
  if (busy) { busy.disabled = true; busy.textContent = "Checking…"; }
  try {
    draft = await api("/api/new", Object.assign({ action: "step", name: draft.name, step: key }, answers));
    newStep = Math.min(newStep + 1, newSteps().length);
    renderDraft();
  } catch (e) {
    if (e instanceof SignIn) return;
    if (busy) { busy.disabled = false; busy.textContent = "Next"; }
    if ($("step-error")) $("step-error").textContent = e.message;
  }
}

function stepNav() {
  const nav = el("div", { class: "chips new-steps", role: "group", "aria-label": "Steps" });
  newSteps().forEach(([key, label], i) => {
    const done = draft.done && draft.done[key];
    nav.append(el("button", { "aria-pressed": String(i === newStep), class: done ? "done" : "", onclick: () => { newStep = i; renderDraft(); } }, (done ? "✓ " : (i + 1) + " ") + label));
  });
  const all = newSteps().every(([key]) => draft.done && draft.done[key]);
  nav.append(el("button", { "aria-pressed": String(newStep === newSteps().length), disabled: !all, onclick: () => { newStep = newSteps().length; renderDraft(); } }, "Create"));
  return nav;
}

const field = (label, input, help) => el("label", { class: "field" }, el("span", { class: "muted small" }, label), input, help ? el("span", { class: "muted small" }, help) : null);
function input(attrs) { return el("input", Object.assign({ autocomplete: "off", maxlength: "300" }, attrs)); }

// Model search: a text box that lists the models of a role's agent as you
// type, nearest first. The lists come from /api/models: OpenRouter's, the
// ChatGPT plan's, and Claude's. hi still checks the model when you save.
const modelListsLoaded = {};
function modelLists(query) {
  if (!modelListsLoaded[query]) modelListsLoaded[query] = api("/api/models?" + query).catch((e) => { delete modelListsLoaded[query]; throw e; });
  return modelListsLoaded[query];
}
const modelSources = { openrouter: "OpenRouter", chatgpt: "the ChatGPT plan", claude: "Claude" };
// Dots, spaces and dashes are the same: "opus 5.5" finds claude-opus-5-5.
const modelNorm = (s) => s.toLowerCase().replace(/[\s._]+/g, "-");
// Nearest first: the whole id, then every word of the query a whole word
// of the id ("sol" finds gpt-6-sol before solar), then the start of the
// id or of its words, then anywhere in the id or the name, then the
// letters in order. A -latest alias leads its tier, as it does on the
// ChatGPT and Claude lists; OpenRouter's :free and :batch come after the
// plain model; ties keep the list's order, newest or best first.
function modelScore(choice, q) {
  if (!q) return 1;
  const id = modelNorm(choice.id), name = modelNorm(choice.name || "");
  const tail = id.replace(/^~/, "").replace(/^[^/]*\//, "");
  const variant = (id.includes(":") ? 50 : 0) - (/-latest$/.test(id) ? 5 : 0);
  if (id === q || tail === q) return 1000;
  const words = q.split("-").filter(Boolean), parts = id.split(/[/~:-]+/);
  if (words.every((w) => parts.includes(w))) return 900 - variant;
  if (tail.startsWith(q) || id.startsWith(q)) return 800 - variant;
  if (words.every((w) => parts.some((p) => p.startsWith(w)))) return 700 - variant;
  if (id.includes(q)) return 600 - variant;
  if (words.every((w) => id.includes(w) || name.includes(w))) return 500 - variant;
  let i = 0;
  for (const c of id) if (c === q[i]) i++;
  return i === q.length ? 100 : 0;
}
// modelListed is a typed model's entry on its list, as hi maps it: a
// bare gpt- name is openai/ on OpenRouter, and [1m] is a Claude context
// size. Anything with a provider passes for Claude, as hi passes it on.
function modelListed(value, source, list) {
  const find = (id) => list.find((c) => c.id === id);
  if (source === "openrouter") return find(value) || (/^gpt-/.test(value) ? find("openai/" + value) || find("~openai/" + value) : null);
  if (source === "chatgpt") return find(value.replace(/^~?openai\//, ""));
  return find(value) || find(value.split("[")[0]) || (value.includes("/") ? { id: value } : null);
}
let modelPop = null;
// A press elsewhere blurs the box; its line under it changes only once the
// press ends, so the button pressed (Next) doesn't move from under it.
let modelPress = false;
document.addEventListener("pointerdown", () => { modelPress = true; }, true);
document.addEventListener("pointerup", () => { setTimeout(() => { modelPress = false; }, 0); }, true);
function afterPress(fn) {
  if (!modelPress) { fn(); return; }
  document.addEventListener("pointerup", () => setTimeout(fn, 0), { once: true, capture: true });
}
function modelSearch(box, query, source) {
  if (!modelPop) {
    modelPop = el("div", { class: "model-pop", role: "listbox", id: "model-pop", hidden: true });
    document.body.append(modelPop);
    const close = () => { modelPop.hidden = true; if (modelPop.owner) modelPop.owner.setAttribute("aria-expanded", "false"); };
    modelPop.close = close;
    window.addEventListener("resize", close);
    document.addEventListener("scroll", (event) => { if (!modelPop.contains(event.target)) close(); }, true);
  }
  const hint = el("span", { class: "small model-hint", hidden: true });
  box.setAttribute("role", "combobox");
  box.setAttribute("aria-autocomplete", "list");
  box.setAttribute("aria-controls", "model-pop");
  box.setAttribute("aria-expanded", "false");
  box.spellcheck = false;
  let shown = [], active = -1, lists = null, problem = "";
  const load = () => modelLists(query).then((l) => { lists = l; problem = ""; }, (e) => { problem = e.message; });
  const pick = (choice) => { box.value = choice.id; modelPop.close(); check(); box.dispatchEvent(new Event("change", { bubbles: true })); };
  const mark = () => {
    [...modelPop.children].forEach((node, i) => { if (node.classList.contains("model-option")) node.setAttribute("aria-selected", String(i === active)); });
    const node = modelPop.children[active];
    if (node) { node.scrollIntoView({ block: "nearest" }); box.setAttribute("aria-activedescendant", node.id); } else box.removeAttribute("aria-activedescendant");
  };
  const draw = () => {
    if (document.activeElement !== box) return;
    const src = source();
    const list = lists ? lists[src] || [] : [];
    const q = modelNorm(box.value.trim());
    shown = list.map((c, i) => [modelScore(c, q), i, c]).filter(([s]) => s > 0).sort((a, b) => b[0] - a[0] || a[1] - b[1]).slice(0, 60).map(([, , c]) => c);
    active = q && shown.length ? 0 : -1;
    modelPop.replaceChildren(...shown.map((c, i) => el("div", { class: "model-option", role: "option", id: "model-option-" + i, "aria-selected": "false",
      onmousedown: (event) => { event.preventDefault(); pick(c); }, onmousemove: () => { if (active !== i) { active = i; mark(); } } },
      el("span", { class: "model-id" }, c.id), c.name || c.note ? el("span", { class: "muted small" }, [c.name, c.note].filter(Boolean).join(" · ")) : null)));
    const why = !lists ? problem || "Loading the models…" : (lists.problems || {})[src];
    if (why) modelPop.append(el("div", { class: "muted small model-why" }, why));
    else if (!shown.length) modelPop.append(el("div", { class: "muted small model-why" }, "No model of " + modelSources[src] + " matches."));
    const at = box.getBoundingClientRect();
    const below = window.innerHeight - at.bottom - 12;
    modelPop.style.left = at.left + "px";
    modelPop.style.width = Math.max(at.width, 320) + "px";
    modelPop.style.maxHeight = Math.max(160, Math.min(320, below > 200 ? below : at.top - 12)) + "px";
    modelPop.style.top = (below > 200 ? at.bottom + 4 : Math.max(8, at.top - 4 - Math.min(320, modelPop.scrollHeight))) + "px";
    modelPop.owner = box;
    modelPop.hidden = false;
    box.setAttribute("aria-expanded", "true");
    mark();
  };
  const check = () => {
    const value = box.value.trim(), src = source();
    const list = lists && lists[src];
    const known = value && list && list.length && !(lists.problems || {})[src];
    const entry = known ? modelListed(value, src, list) : null;
    const off = !!(known && !entry);
    // As ocr_bench does: the picked model's name, price and context under it.
    const about = entry ? [entry.name, entry.note].filter(Boolean).join(" · ") : "";
    hint.classList.toggle("muted", !off);
    hint.classList.toggle("model-off", off);
    hint.hidden = !off && !about;
    hint.textContent = off ? "Not a model of " + modelSources[src] + ". hi refuses it when you save." : about;
    box.setAttribute("aria-invalid", String(off));
  };
  box.addEventListener("focus", () => { if (lists) draw(); else load().then(draw); });
  box.addEventListener("input", () => { hint.hidden = true; box.removeAttribute("aria-invalid"); if (lists) draw(); });
  box.addEventListener("blur", () => { if (modelPop.owner === box) modelPop.close(); afterPress(check); });
  box.addEventListener("keydown", (event) => {
    const open = !modelPop.hidden && modelPop.owner === box;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) { draw(); return; }
      if (!shown.length) return;
      active = event.key === "ArrowDown" ? (active + 1) % shown.length : (active <= 0 ? shown.length : active) - 1;
      mark();
    } else if (event.key === "Enter" && open && active >= 0) {
      event.preventDefault();
      pick(shown[active]);
    } else if (event.key === "Escape" && open) {
      event.preventDefault();
      modelPop.close();
    }
  });
  load().then(check);
  // When the agent or who pays changes, the list does too.
  box.recheck = () => { check(); if (!modelPop.hidden && modelPop.owner === box) draw(); };
  return el("span", { class: "model-search" }, box, hint);
}
function radios(name, options, value, onchange) {
  const box = el("div", { class: "radios" });
  for (const [v, label, disabled] of options) {
    const r = el("input", { type: "radio", name, value: v, disabled: !!disabled });
    r.checked = v === value;
    r.addEventListener("change", () => onchange && onchange(v));
    box.append(el("label", { class: "check" + (disabled ? " muted" : "") }, r, " " + label));
  }
  return box;
}
const picked = (name) => { const r = document.querySelector('input[name="' + name + '"]:checked'); return r ? r.value : ""; };

function renderDraft() {
  if (!draft) return;
  clearTimeout(draftPoll);
  const d = draft;
  const box = $("newapp");
  const parts = [el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, "New app " + d.name), el("span", { class: "muted small" }, d.folder))];
  if (d.job) {
    const words = { running: "hi is making the app now. See the output in Jobs.", failed: "hi could not make the app. See the reason in Jobs. Fix the step that it names, then click Create again.", done: "The app is ready." };
    parts.push(el("p", { class: "note " + (d.job_state === "failed" ? "error" : "") }, words[d.job_state] || ""));
  }
  parts.push(stepNav());
  const body = el("div", { class: "new-step" });
  const error = el("p", { id: "step-error", class: "error" }, (d.errors && Object.values(d.errors)[0]) || "");
  let collect = null; // the step's answers, for Next
  const c = d.config;
  const m = d.machine;
  const key = newStep < newSteps().length ? newSteps()[newStep][0] : "review";
  switch (key) {
    case "lead": {
      const lead = input({ id: "s-lead", maxlength: "40", value: (c.members.lead && c.members.lead.name) || "", placeholder: d.name });
      body.append(el("p", {}, "The lead talks with the people in the Slack channel of the app. Its name is the name of the Slack app. Give it a name, for example a person's name. Or keep " + d.name + "."),
        field("Lead name", lead, "In Slack, the lead is @" + d.handle + (d.done.lead ? "" : " (after Next, it uses the name you give)") + ". Its command is " + d.slash + "."));
      collect = () => ({ lead_name: lead.value.trim() });
      break;
    }
    case "slack": {
      const bot = input({ id: "s-bot", type: "password", placeholder: d.has_bot ? "Saved. Paste a new value to change it." : "xoxb-…" });
      const app = input({ id: "s-app", type: "password", placeholder: d.has_app ? "Saved. Paste a new value to change it." : "xapp-…" });
      body.append(el("p", {}, "Each app has its own Slack app. hi writes the manifest for it."),
        el("ol", { class: "how" },
          el("li", {}, "Click ", el("a", { class: "button-like rainbow", href: d.manifest_url, target: "_blank", rel: "noopener noreferrer" }, "Create the Slack app ↗"), ". Slack opens with the manifest filled in. Pick the workspace, then click ", el("strong", {}, "Create"), "."),
          el("li", {}, "On the page that Slack opens, go to ", el("strong", {}, "Basic Information → App-Level Tokens"), ". Generate an app token with the connections:write scope (xapp-…)."),
          el("li", {}, "Click ", el("strong", {}, "Install to Workspace"), ", and allow it. Copy the bot token from ", el("strong", {}, "OAuth & Permissions"), " (xoxb-…).")),
        el("details", { class: "small" }, el("summary", { class: "muted" }, "Manifest to paste by hand (api.slack.com/apps → Create New App → From a manifest → JSON)"), el("pre", { class: "job-output manifest" }, d.manifest)),
        field("App token", app), field("Bot token", bot),
        d.workspace ? el("p", { class: "muted small" }, "Both tokens work, in the workspace " + d.workspace + ".") : "");
      collect = () => ({ bot_token: bot.value.trim(), app_token: app.value.trim() });
      break;
    }
    case "channel": {
      const main = el("select", { id: "s-channel", "aria-label": "App channel" });
      const ops = el("select", { id: "s-ops", "aria-label": "Ops channel" });
      const fill = () => {
        const list = slackLists.channels || [];
        // The server's ops channel is every app's (hi_slack_one_ops_channel.md).
        const label = (ch) => (ch.private ? "🔒 " : "#") + ch.name + (d.ops_feed && ch.id === d.ops_feed ? " (the ops channel of all apps)" : "");
        const options = (value, none, skip) => [none ? el("option", { value: "" }, none) : el("option", { value: "" }, "Choose a channel"), ...list.filter((ch) => ch.id !== skip).map((ch) => el("option", { value: ch.id, selected: ch.id === value }, label(ch)))];
        main.replaceChildren(...options(c.channel, "", d.ops_feed));
        ops.replaceChildren(...options(c.ops_channel, onServerSlack(d) ? "" : "None. All messages go to the main channel."));
        if (c.ops_channel && !list.some((ch) => ch.id === c.ops_channel)) ops.append(el("option", { value: c.ops_channel, selected: true }, c.ops_channel));
        if (c.channel && !list.some((ch) => ch.id === c.channel)) main.append(el("option", { value: c.channel, selected: true }, c.channel));
      };
      fill();
      const refresh = el("button", { type: "button", class: "small", onclick: async () => { await loadSlack("channels"); fill(); note.textContent = slackLists.error || "The app is in " + (slackLists.channels || []).length + " channels."; } }, "Read again");
      const note = el("p", { class: "muted small" }, slackLists.error || (slackLists.channels ? "The app is in " + slackLists.channels.length + " channels." : "…"));
      if (onServerSlack(d)) {
        // The server's bot: hi makes the app's channel, or @hi is invited
        // to one people have. Operations go to the server's ops channel
        // (hi_slack_one_ops_channel.md).
        const names = newChannelNames[d.name] || (newChannelNames[d.name] = { main: d.name });
        const mainName = input({ value: names.main, placeholder: d.name, maxlength: "80", "aria-label": "Name of the app channel" });
        mainName.addEventListener("input", () => { names.main = mainName.value; });
        const privateBox = el("input", { type: "checkbox" });
        const made = el("p", { class: names.error ? "small error" : "small" }, names.error || "");
        const make = el("button", { type: "button", class: "small", onclick: async () => {
          make.disabled = true; made.className = "small muted"; made.textContent = "hi is making the channel…";
          try {
            draft = await api("/api/new", { action: "channels", name: d.name, private: privateBox.checked, channel_name: mainName.value.trim() });
            names.error = "";
          } catch (e) {
            if (e instanceof SignIn) return;
            names.error = e.message;
            if (e.draft) { draft = e.draft; delete draft.errors; }
          }
          await loadSlack("channels");
          renderDraft();
        } }, "Make the channel");
        const feedName = (slackLists.channels || []).find((ch) => ch.id === d.ops_feed);
        ops.hidden = true;
        body.append(el("p", {}, "The app has a channel for the people who use it. Its incidents and warnings go to the server's ops channel" + (feedName ? ", #" + feedName.name : "") + "."),
          el("h2", {}, "Make a new channel"),
          field("App channel", mainName),
          el("label", { class: "check small" }, privateBox, " Make the app channel private"),
          el("ul", { class: "bullets small muted" },
            el("li", {}, "hi invites you and the owners to the app channel. The server admins add people to the ops channel themselves.")),
          el("div", { class: "data-actions" }, make), made,
          el("h2", {}, "Or use a channel you have"),
          el("p", { class: "small" }, "In the channel, type ", el("code", {}, "/invite @" + d.handle), ". Then click Read again, and pick the channel."),
          el("div", { class: "data-actions" }, refresh), note,
          field("App channel", main));
      } else {
        body.append(el("p", {}, "First, invite the Slack app to the app channel. In the channel, type ", el("code", {}, "/invite @" + d.handle), ". Then click Read again, and pick the channel."),
          el("div", { class: "data-actions" }, refresh), note,
          field("App channel", main),
          field("Ops channel, for operations and security (optional)", ops, "hi sends incidents, warnings, downtime, advisories, key changes and access changes here. Use a private channel for owners and developers. Invite the app to it too."));
      }
      if (!slackLists.channels) loadSlack("channels").then(() => { if (key === "channel" && newSteps()[newStep][0] === "channel") { fill(); note.textContent = slackLists.error || "The app is in " + slackLists.channels.length + " channels."; } });
      collect = () => ({ channel: main.value, ops_channel: ops.value });
      break;
    }
    case "people": {
      const chosen = new Set(c.owners || []);
      if (!chosen.size && state.me.slack) chosen.add(state.me.slack);
      const search = input({ type: "search", placeholder: "Find someone", "aria-label": "Find someone" });
      const list = el("ul", { class: "list people-pick" });
      const chips = el("div", { class: "chosen" });
      const draw = () => {
        const people = slackLists.people || [];
        const q = search.value.trim().toLowerCase();
        list.replaceChildren();
        for (const p of people.filter((p) => !q || (p.name + " " + (p.real_name || "")).toLowerCase().includes(q)).slice(0, 60)) {
          const box = el("input", { type: "checkbox" });
          box.checked = chosen.has(p.id);
          box.addEventListener("change", () => { if (box.checked) chosen.add(p.id); else chosen.delete(p.id); drawChips(); });
          list.append(el("li", {}, el("label", { class: "check" }, box, " ", el("strong", {}, p.real_name || p.name), p.real_name ? el("span", { class: "muted small" }, " @" + p.name) : null)));
        }
        if (!people.length) list.append(el("li", { class: "plain muted small" }, slackLists.error || "…"));
      };
      const drawChips = () => {
        const people = slackLists.people || [];
        chips.replaceChildren(...[...chosen].map((id) => { const p = people.find((x) => x.id === id); return el("span", { class: "pill" }, p ? p.real_name || p.name : id); }));
        if (!chosen.size) chips.append(el("span", { class: "muted small" }, "Nobody yet."));
      };
      search.addEventListener("input", draw);
      body.append(el("p", {}, "Owners build the app in the dev box and publish it from the dev page. Pick the owners from the people in the workspace."), el("div", { class: "chosen-row" }, el("span", { class: "muted small" }, "Owners: "), chips), search, list);
      draw(); drawChips();
      if (!slackLists.people) loadSlack("people").then(() => { draw(); drawChips(); });
      collect = () => ({ owners: [...chosen] });
      break;
    }
    case "members":
      collect = renderMembers(body, d);
      break;
    case "models": {
      m.shared = m.shared || [];
      // A shared key named openrouter is the default, before this
      // machine's key, until the step is saved.
      const sharedOR = m.shared.includes("openrouter") && !(d.done || {}).models;
      let way = d.own_key ? "own" : c.openrouter_from || sharedOR ? "shared" : m.shared.length && !m.openrouter ? "shared" : m.openrouter ? "machine" : "own";
      const key = input({ id: "s-orkey", type: "password", placeholder: d.has_own_key ? "Saved. Paste a new value to change it." : "sk-or-…" });
      const pick = sharedKeyPicker(m.shared, c.openrouter_from || "openrouter", "An OpenRouter key, sk-or-…, from openrouter.ai/settings/keys.");
      const ways = { shared: el("div", { class: "field" }, el("span", { class: "muted small" }, "Shared key"), pick.box), own: field("OpenRouter key of the app", key) };
      const show = () => { for (const [k, f] of Object.entries(ways)) f.hidden = k !== way; };
      body.append(el("p", {}, "The lead and the app use models through OpenRouter" + (Object.values(c.members).some((x) => x.provider === "chatgpt" || x.agent === "codex") ? ". Roles on ChatGPT use OpenRouter as a fallback" : "") + ". With its own key, the app has separate billing and limits. A shared key or the machine key counts use together with the other apps. No box ever holds the key."),
        radios("s-or", [["machine", "The key of this machine (the Hermes key)" + (m.openrouter ? "" : ". There is none here"), !m.openrouter],
          ["shared", "A shared key from the vault. Many apps can use one key, and you change it in one place"],
          ["own", "A key for this app only (openrouter.ai/settings/keys)"]], way, (v) => { way = v; show(); if (way === "own") key.focus(); }),
        ways.shared, ways.own);
      show();
      collect = () => ({ own_key: way === "own", openrouter_key: way === "own" ? key.value.trim() : "", openrouter_from: way === "shared" ? pick.value() : "" });
      break;
    }
    case "code":
      collect = renderCode(body, d);
      break;
    case "network": {
      const nb = input({ id: "s-netbird", type: "password", placeholder: d.has_netbird ? "Saved. Paste a new value to change it." : "NetBird setup key (optional)" });
      // The server's key, when it keeps one, is the default; another key
      // is for another NetBird network.
      let joinWith = m.netbird ? (d.netbird_from === "server" ? "server" : d.has_netbird ? "own" : "later") : "own";
      const nbBox = el("div", { class: "stack" });
      const drawNB = () => { nbBox.replaceChildren(); if (joinWith === "own") nbBox.append(field("NetBird setup key", nb)); };
      const current = c.addresses || "";
      const addresses = current === "" ? (m.domain ? "domain" : "netbird") : current === "netbird" || current === "names" ? current : "host";
      let choice = addresses;
      const production = input({ value: c.names ? c.names.production || "" : "", placeholder: "demo.example.com" });
      const https = el("input", { type: "checkbox" });
      https.checked = c.names ? !!c.names.https : true;
      const host = input({ value: choice === "host" ? current : "", placeholder: "demo.corp.example" });
      const extra = el("div", { class: "stack" });
      const drawExtra = () => {
        extra.replaceChildren();
        if (choice === "names") extra.append(field("Production name. Stage and the dev page use names under it.", production), el("label", { class: "check small" }, https, " A proxy of your IT team handles TLS for these names, so the links use https"));
        if (choice === "host") extra.append(field("Name that your IT team keeps. It points to the NetBird address of the app.", host, "Production is http://<name>/, the preview is :8080, and the dev page is :8888."));
      };
      const options = [];
      if (m.domain) options.push(["domain", "The domain of this machine, on https: " + m.domain + " and names like it"]);
      options.push(["names", "A name for each address, kept by your IT team"], ["host", "One name kept by your IT team, with ports"], ["netbird", m.peer ? "The NetBird name, " + m.peer + ", on plain http" : "The NetBird name of the dev box, on plain http"]);
      body.append(el("ul", { class: "bullets small" },
          el("li", {}, "The addresses of the app are on your NetBird network. The owners build in the dev box over SSH there."),
          el("li", {}, "The dev box joins NetBird one time, with a setup key. " + (m.netbird ? "The server keeps a key for its apps." : "Make one in the NetBird dashboard, Setup Keys.")),
          el("li", {}, "Until it joins, nobody can open the addresses or the dev page. The lead still answers in Slack."),
          el("li", {}, "To join later: Network of the app, or hi app dev " + d.name + " netbird.")),
        m.netbird ? radios("s-nb", [["server", "The NetBird key of the server"], ["own", "Another key, for another NetBird network"], ["later", "Later"]], joinWith, (v) => { joinWith = v; drawNB(); }) : null,
        nbBox, el("h2", {}, "Address names"), radios("s-addr", options, choice, (v) => { choice = v; drawExtra(); }), extra);
      drawNB();
      drawExtra();
      collect = () => ({ netbird_key: joinWith === "own" ? nb.value.trim() : "", netbird_from: m.netbird ? joinWith : "", addresses: choice, production: production.value.trim(), https: https.checked, host: host.value.trim() });
      break;
    }
    case "heartbeats": {
      const beat = input({ value: d.heartbeat || "", placeholder: "https://hc-ping.com/… (optional)" });
      const every = input({ value: c.heartbeat_every || "", placeholder: "1m" });
      const machine = input({ value: d.machine_heartbeat || "", placeholder: "https://hc-ping.com/… (optional)" });
      body.append(el("p", {}, "A heartbeat tells an outside service that the app runs. An example is healthchecks.io, which is free for 20 checks. The service sends an alert when the heartbeats stop. Make a check there. Then set who gets the alert, for example your IT team or the ops channel."),
        field("Heartbeat URL of the app", beat, "hi sends one heartbeat now, as a test."), field("Every", every, "From 30s to 1h. The default is 1m."));
      if (!m.heartbeat) body.append(field("Heartbeat URL of this machine", machine, "This machine has no heartbeat. A machine heartbeat tells that the machine is up, even if no app runs."));
      collect = () => ({ heartbeat: beat.value.trim(), every: every.value.trim(), machine_heartbeat: machine.value.trim() });
      break;
    }
    case "review":
      renderReview(body, d);
      break;
  }
  parts.push(body, error);
  if (key !== "review") {
    const buttons = el("div", { class: "data-actions" });
    if (newStep > 0) buttons.append(el("button", { type: "button", onclick: () => { newStep--; renderDraft(); } }, "Back"));
    buttons.append(el("button", { id: "step-next", class: "primary", type: "button", onclick: () => collect && saveStep(collect()) }, "Next"));
    buttons.append(el("span", { class: "grow" }), el("button", { type: "button", onclick: () => openNew("") }, "Continue later"));
    parts.push(buttons);
  }
  box.replaceChildren(...parts);
  const first = body.querySelector("input:not([type=radio]):not([type=checkbox]):not(:disabled), textarea, select");
  if (first && !narrow()) first.focus();
  // A ChatGPT code waits for someone to sign in: read again until it's done.
  if (d.chatgpt_code || d.job_state === "running") draftPoll = setTimeout(() => loadDraft(d.name, false), 3000);
}

async function loadSlack(what) {
  try {
    const list = await api("/api/new/slack?name=" + encodeURIComponent(draft.name) + "&what=" + what);
    slackLists[what] = list || [];
    slackLists.error = "";
  } catch (e) {
    if (e instanceof SignIn) return;
    slackLists[what] = [];
    slackLists.error = e.message;
  }
}

// Agents: each role's agent, model, who pays, and effort, and the
// sign-ins they need.
function renderMembers(body, d) {
  const c = d.config, m = d.machine;
  const roles = ["lead", ...Object.keys(c.members).filter((r) => r !== "lead").sort()];
  const rows = {};
  body.append(el("p", {}, "Set the agent, model and effort for each role. For Hermes, also set who pays: OpenRouter, or a ChatGPT plan with OpenRouter as a fallback."));
  const signin = el("div", { class: "card-box pad stack" });
  const claude = el("div", { class: "card-box pad stack" });
  let chatgptChoice = d.chatgpt_signin || (m.chatgpt ? "machine" : "app");
  m.shared = m.shared || [];
  // A shared key named claude is the default, before this machine's
  // sign-in, until the step is saved.
  const sharedClaude = m.shared.includes("claude") && !(d.done || {}).members;
  let claudeWay = c.claude_from || sharedClaude ? "shared" : d.has_claude || !m.claude ? "own" : "machine";
  const claudeToken = input({ type: "password", placeholder: d.has_claude ? "Saved. Paste a new value to change it." : "sk-ant-oat…, from claude setup-token" });
  const claudePick = sharedKeyPicker(m.shared, c.claude_from || "claude", "A Claude token, sk-ant-oat…. Get it with claude setup-token, signed in to the account that pays.");
  const needs = () => {
    let chatgpt = false, cl = false;
    for (const role of roles) {
      const r = rows[role];
      if (r.agent.value === "hermes" && r.provider.value === "chatgpt") chatgpt = true;
      if (r.agent.value === "codex" && !(m.codex_key && chatgptChoice !== "app")) chatgpt = true;
      if (r.agent.value === "claude") cl = true;
    }
    return { chatgpt, claude: cl };
  };
  const drawSignins = () => {
    const n = needs();
    signin.hidden = !n.chatgpt;
    claude.hidden = !n.claude;
    signin.replaceChildren(el("strong", {}, "ChatGPT sign-in"), el("p", { class: "muted small" }, "All roles on ChatGPT use one sign-in. Use a sign-in for the app only, with a code on any device. Only the app refreshes it. Or use the Codex sign-in of this machine."),
      radios("s-chatgpt", [["app", "For the app only"], ["machine", "The Codex sign-in of this machine" + (m.chatgpt ? "" : " (not signed in)"), !m.chatgpt]], chatgptChoice, (v) => { chatgptChoice = v; drawSignins(); }));
    if (chatgptChoice === "app") {
      if (d.chatgpt) signin.append(el("p", { class: "small" }, "Signed in: " + d.chatgpt + "."));
      if (d.chatgpt_code) signin.append(el("p", {}, "Open ", el("a", { href: d.chatgpt_url, target: "_blank", rel: "noopener noreferrer" }, d.chatgpt_url + " ↗"), ". Sign in to the ChatGPT account that pays, and type ", el("code", { class: "big-code" }, d.chatgpt_code), ". This page shows when you are done."));
      if (d.chatgpt_error) signin.append(el("p", { class: "error small" }, d.chatgpt_error));
      signin.append(el("button", { type: "button", class: "small", onclick: async () => {
        try { draft = await api("/api/new", { action: "chatgpt", name: d.name }); renderDraft(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
      } }, d.chatgpt ? "Sign in again" : d.chatgpt_code ? "Get a new code" : "Sign in"));
    }
    const showClaude = () => { claudeToken.hidden = claudeWay !== "own"; claudePick.box.hidden = claudeWay !== "shared"; };
    claude.replaceChildren(el("strong", {}, "Claude"), el("p", { class: "muted small" }, "Use the sign-in of this machine, a shared key from the vault, or a token for the app only. Many apps can use one shared key. Get a token with claude setup-token, signed in to the account that pays. A token lasts one year."),
      radios("s-claude", [["machine", "The sign-in of this machine" + (m.claude ? "" : " (none here)"), !m.claude], ["shared", "A shared key from the vault"], ["own", "A token for the app only"]], claudeWay, (v) => { claudeWay = v; showClaude(); if (v === "own") claudeToken.focus(); }),
      claudePick.box, claudeToken);
    showClaude();
  };
  for (const role of roles) {
    const member = c.members[role];
    const agent = el("select", { "aria-label": role + ": agent", disabled: role === "lead" });
    for (const [v, label] of [["hermes", "Hermes"], ["claude", "Claude Code"], ["codex", "Codex"]]) agent.append(el("option", { value: v, selected: member.agent === v }, label));
    const model = input({ value: member.model || "", placeholder: member.agent === "hermes" && member.provider === "chatgpt" ? "first model of the plan" : "default of the agent", "aria-label": role + ": model" });
    const provider = el("select", { "aria-label": role + ": who pays" });
    provider.append(el("option", { value: "openrouter", selected: member.provider !== "chatgpt" }, "OpenRouter, per call"), el("option", { value: "chatgpt", selected: member.provider === "chatgpt" }, "A ChatGPT plan, with OpenRouter as fallback"));
    const effort = el("select", { "aria-label": role + ": effort" });
    for (const e of m.efforts) effort.append(el("option", { value: e, selected: (member.effort || "medium") === e }, e));
    const fallback = input({ value: member.fallback || "", placeholder: "the default", "aria-label": role + ": fallback on OpenRouter" });
    // The ChatGPT sign-in is in the query, so signing in reads the plan's list.
    const query = "draft=" + encodeURIComponent(d.name) + "&chatgpt=" + encodeURIComponent(d.chatgpt || "");
    const source = () => agent.value === "claude" ? "claude" : agent.value === "codex" || provider.value === "chatgpt" ? "chatgpt" : "openrouter";
    const modelBox = modelSearch(model, query, source), fallbackBox = modelSearch(fallback, query, () => "openrouter");
    const providerField = field("Who pays", provider);
    const sync = () => {
      providerField.hidden = agent.value !== "hermes";
      model.placeholder = agent.value === "hermes" && provider.value === "chatgpt" ? "first model of the plan" : "default of the agent";
      model.recheck();
      drawSignins();
    };
    agent.addEventListener("change", () => { model.value = ""; sync(); });
    provider.addEventListener("change", sync);
    rows[role] = { agent, model, provider, effort, fallback };
    body.append(el("div", { class: "card-box member-card" }, el("div", { class: "card-head pad" }, el("strong", { class: "card-name" }, role)),
      el("div", { class: "policy-fields" }, field("Agent", agent), field("Model", modelBox), providerField, field("Effort", effort), field("Fallback on OpenRouter", fallbackBox, "Only if OpenRouter does not have the default model"))));
    providerField.hidden = agent.value !== "hermes";
  }
  body.append(signin, claude);
  drawSignins();
  return () => {
    const members = {};
    for (const role of roles) {
      const r = rows[role];
      members[role] = { agent: r.agent.value, model: r.model.value.trim(), provider: r.agent.value === "hermes" ? r.provider.value : "", effort: r.effort.value, fallback: r.fallback.value.trim() };
    }
    return { members, chatgpt_signin: chatgptChoice, claude_token: claudeWay === "own" ? claudeToken.value.trim() : "", claude_machine: claudeWay === "machine", claude_from: claudeWay === "shared" ? claudePick.value() : "" };
  };
}

// Code: what the project starts from.
function renderCode(body, d) {
  const code = Object.assign({}, d.code);
  const m = d.machine;
  const options = [["new", "A new web app: a blank page on Bun, with a database, tests and the helper chat"], ["empty", "A repository with only a README"]];
  for (const t of m.templates) options.push(["template:" + t.name, t.name + (t.summary ? ": " + t.summary : "")]);
  options.push(["adopt", "Adopt a project, for example github.com/owner/name, or a folder on this machine"]);
  let kind = code.kind === "template" ? "template:" + code.template : code.kind;
  const source = input({ value: code.source || "", placeholder: "github.com/owner/name, a URL, or a folder path" });
  const ref = input({ value: code.ref || "", placeholder: "default branch" });
  const shallow = el("input", { type: "checkbox" }); shallow.checked = !!code.shallow;
  const push = el("input", { type: "checkbox", id: "s-push" }); push.checked = !!code.push;
  push.addEventListener("change", () => drawForge());
  const nosurvey = el("input", { type: "checkbox" }); nosurvey.checked = !!code.no_survey;
  // Where the project is kept too: nowhere else, GitHub, or GitLab.
  let forge = code.gitlab ? "gitlab" : code.github ? "github" : "";
  const repoName = input({ value: code.gitlab || code.github || "", "aria-label": "Repository" });
  const forgeBox = el("div", { class: "stack" });
  const drawForge = () => {
    const push = kind === "adopt" && d.look && d.look.can_push && document.querySelector("#s-push") && document.querySelector("#s-push").checked;
    forgeBox.replaceChildren(el("h2", {}, "Also keep it on GitHub or GitLab"),
      radios("s-forge", [["", "No. It stays on this machine"], ["github", "GitHub: a new private repository, with the GitHub sign-in (gh) of this machine" + (m.gh ? "" : ". gh is not installed. Run hi install gh"), !m.gh], ["gitlab", "GitLab (gitlab.com or your own): a new private project, with the GitLab sign-in (glab) of this machine" + (m.glab ? "" : ". glab is not installed. Run hi install glab, then glab auth login"), !m.glab]], forge, (v) => { forge = v; drawForge(); }));
    if (forge === "github") { repoName.placeholder = "owner/name, for example octocat/world-clock"; forgeBox.append(field("Repository", repoName, "hi makes it if it does not exist. hi uses an empty one that exists. The app pushes each merge to it.")); }
    if (forge === "gitlab") { repoName.placeholder = "group/name on gitlab.com, or host/group/name, for example gitlab.example.com/team/billing"; forgeBox.append(field("Project", repoName, "hi makes it if it does not exist. hi uses an empty one that exists. The app pushes each merge to it.")); }
    forgeBox.hidden = !!push;
  };
  const adoptBox = el("div", { class: "stack" });
  const look = el("div", {});
  const drawLook = () => {
    const l = d.look;
    look.replaceChildren();
    if (!l || l.source !== source.value.trim()) return;
    if (l.error) { look.append(el("p", { class: "error small" }, l.error)); return; }
    const facts = el("dl", { class: "facts" });
    const fact = (t, v) => { if (v) facts.append(el("dt", {}, t), el("dd", {}, v)); };
    fact("Project", l.folder || l.github || l.gitlab || l.source);
    fact("About", l.description);
    fact("Size", l.size_mb ? l.size_mb + " MB" + (l.files ? ", " + l.files + " files" : "") : l.files ? l.files + " files" : "");
    fact("Branch", l.branch);
    fact("Licence", l.licence || (l.github ? "not given" : ""));
    look.append(el("div", { class: "card-box pad" }, facts,
      l.archived ? el("p", { class: "warn small" }, "The project is archived. Nobody works on it now.") : null,
      l.private ? el("p", { class: "muted small" }, "The project is private. hi gets it with the " + (l.gitlab ? "GitLab sign-in (glab)" : "GitHub sign-in") + " of this machine.") : null,
      l.folder ? el("p", { class: "muted small" }, "hi copies the folder without its history or secrets. hi does not change the folder.") : null));
  };
  const drawAdopt = () => {
    adoptBox.hidden = kind !== "adopt";
    const l = d.look && d.look.source === source.value.trim() ? d.look : null;
    adoptBox.replaceChildren(field("Project", source), el("div", { class: "data-actions" }, el("button", { type: "button", class: "small", onclick: lookNow }, "Check it")), look);
    if (l && !l.folder && !l.error) {
      adoptBox.append(field("Branch, tag, or commit (optional)", ref));
      if (l.big) adoptBox.append(el("label", { class: "check small" }, shallow, " Only the latest commit. The project is over 1 GB. With the full history, the members can see why the code is as it is."));
      else adoptBox.append(el("label", { class: "check small" }, shallow, " Only the latest commit (smaller and faster; the copy stays on this machine)"));
      if (l.can_push) adoptBox.append(el("label", { class: "check small" }, push, " Push to it. The " + (l.gitlab ? "GitLab sign-in (glab)" : "GitHub sign-in") + " of this machine can push there. The app pushes its merges, the branch production, and the tags release-1, release-2, …"));
    }
    if (l && !l.error) adoptBox.append(el("label", { class: "check small" }, nosurvey, " Skip the first task (the survey that makes the project run and maps it)"));
    drawLook();
  };
  const lookNow = async () => {
    try { draft = await api("/api/new", { action: "look", name: d.name, source: source.value.trim() }); d.look = draft.look; drawAdopt(); } catch (e) { if (!(e instanceof SignIn)) $("step-error").textContent = e.message; }
  };
  source.addEventListener("keydown", (event) => { if (event.key === "Enter") { event.preventDefault(); lookNow(); } });
  body.append(el("p", {}, "The app keeps a copy of the project in " + d.folder + "/repo."), radios("s-code", options, kind, (v) => { kind = v; drawAdopt(); drawForge(); }), adoptBox, forgeBox);
  drawAdopt();
  drawForge();
  return () => {
    const answer = { kind: kind.startsWith("template:") ? "template" : kind, template: kind.startsWith("template:") ? kind.slice(9) : "", source: source.value.trim(), ref: ref.value.trim(), shallow: shallow.checked, push: push.checked, no_survey: nosurvey.checked, github: forge === "github" ? repoName.value.trim() : "", gitlab: forge === "gitlab" ? repoName.value.trim() : "" };
    return { code: answer };
  };
}

// What an app needs on this machine (hi_admin.md, release 8): each tool,
// with Install, and Install all; what needs root takes the machine's
// sudo password, which the page passes to that install alone. ready says
// whether nothing is missing, each time the list is drawn.
function needsBox(name, ready) {
  const box = el("div", { class: "needs" }, el("p", { class: "muted small" }, "Checking what apps need on this machine…"));
  let busy = "";
  const draw = async () => {
    let view;
    try { view = await api("/api/needs" + (name ? "?name=" + encodeURIComponent(name) : "")); } catch (e) {
      // The server checks again at Start and Create: the buttons stay usable.
      if (!(e instanceof SignIn)) box.replaceChildren(el("p", { class: "error small" }, e.message));
      if (ready) ready(true);
      return;
    }
    const missing = view.needs.filter((n) => !n.present);
    const password = missing.some((n) => n.root) ? input({ type: "password", placeholder: "sudo password of the account that runs hi", "aria-label": "sudo password of the machine", autocomplete: "new-password" }) : null;
    const error = el("p", { class: "error small" });
    const install = async (ids) => {
      error.textContent = "";
      const root = view.needs.some((n) => ids.includes(n.id) && n.root);
      if (root && password && !password.value) { error.textContent = "This install needs root. Type the sudo password."; password.focus(); return; }
      try {
        const job = await api("/api/needs", { ids, password: root && password ? password.value : "" });
        busy = job.id;
        toast("Installing. See the output in Jobs.", true);
        draw();
        const wait = async () => {
          let answer;
          try { answer = await api("/api/job?id=" + encodeURIComponent(job.id) + "&from=0"); } catch (e) { setTimeout(wait, 2000); return; }
          if (answer.job.state === "running") { setTimeout(wait, 2000); return; }
          busy = "";
          if (answer.job.state === "failed") toast("The install failed. See the reason in Jobs.", true);
          draw();
        };
        setTimeout(wait, 2000);
      } catch (e) { if (!(e instanceof SignIn)) error.textContent = e.message; }
    };
    const rows = view.needs.map((n) => el("li", {},
      el("span", { class: "what" }, el("span", { class: "dot " + (n.present ? "idle" : "bad"), "aria-hidden": "true" }), " ", el("strong", {}, n.title), " ",
        el("span", { class: "muted small" }, n.for + (n.present ? "" : n.root ? " · missing, needs the sudo password" : " · missing"))),
      n.present || busy ? "" : el("button", { class: "small", onclick: () => install([n.id]) }, "Install")));
    const parts = [el("ul", { class: "list needs-list" }, ...rows)];
    if (busy) parts.push(el("p", { class: "muted small" }, "Installing. See the progress in Jobs. This list checks again when the install is done."));
    else if (missing.length) {
      if (password) parts.push(field("Some tools need root. Type the sudo password of the account that runs hi. hi uses it for this install only, and does not keep it.", password));
      if (missing.length > 1) parts.push(el("div", { class: "data-actions" }, el("button", { class: "primary", onclick: () => install(missing.map((n) => n.id)) }, "Install all")));
      parts.push(error);
    }
    box.replaceChildren(...parts);
    if (ready) ready(missing.length === 0 && !busy);
  };
  draw();
  return box;
}

function renderReview(body, d) {
  const c = d.config;
  const facts = el("dl", { class: "facts" });
  const fact = (t, v) => facts.append(el("dt", {}, t), el("dd", {}, v || "—"));
  fact("Name", d.name + " · @" + d.handle + " · " + d.slash);
  fact("Folder", d.folder);
  if (c.purpose) fact("Purpose", c.purpose);
  fact("Slack", d.workspace ? "workspace " + d.workspace : "");
  fact("Channel", c.channel + (c.ops_channel ? ", ops " + c.ops_channel : ""));
  fact("Owners", (c.owners || []).join(", "));
  for (const role of Object.keys(c.members).sort((a, b) => (a === "lead" ? -1 : b === "lead" ? 1 : a.localeCompare(b)))) {
    const x = c.members[role];
    fact(role, x.agent + (x.model ? " · " + x.model : "") + (x.provider === "chatgpt" ? " · on ChatGPT" : "") + (x.effort ? " · " + x.effort : "") + (x.fallback ? " · fallback " + x.fallback : ""));
  }
  fact("OpenRouter", d.own_key ? "a key for this app only" : c.openrouter_from ? c.openrouter_from + ", a shared key from the vault" : "the key of this machine");
  fact("Code", d.code.kind === "adopt" ? "adopts " + d.code.source + (d.code.push ? ", and pushes to it" : "") : d.code.kind === "template" ? "the template " + d.code.template : d.code.kind === "empty" ? "an empty repository" : "a new web app");
  if (d.code.github) fact("GitHub", d.code.github);
  if (d.code.gitlab) fact("GitLab", d.code.gitlab);
  fact("Network", (d.has_netbird ? "joins NetBird now" : "joins NetBird later. The addresses do not work until it joins, with a setup key in Network") + ". Addresses: " + (c.addresses || "on the domain of this machine"));
  fact("Heartbeat", d.heartbeat || "none");
  body.append(el("p", {}, "Create makes the app with these answers, the same as hi app new, then starts it. See the progress in Jobs. The app opens here when it is up."), facts);
  const create = el("button", { class: "primary", disabled: true, onclick: async () => {
    create.disabled = true;
    try {
      const job = await api("/api/new", { action: "create", name: d.name });
      toast("Creating " + d.name + ". See the output in Jobs. The app opens here when it is up.", true);
      creating = { job: job.id, name: d.name };
      followJob(job);
      loadDraft(d.name, false);
    } catch (e) { create.disabled = false; if (!(e instanceof SignIn)) $("step-error").textContent = e.message; }
  } }, "Create " + d.name);
  body.append(el("h2", {}, "What the app needs on this machine"),
    needsBox(d.name, (ready) => { create.disabled = !ready || d.job_state === "running"; }));
  body.append(el("div", { class: "data-actions" }, el("button", { onclick: () => { newStep = newSteps().length - 1; renderDraft(); } }, "Back"), create));
}
let creating = null;

// Rename and Remove, from an app's Overview.
async function renameApp(app) {
  const answer = await ask({ title: "Rename " + app + "?", text: "The Slack bot, command and service get the new name. The folder also gets it, if the folder has the app name. Memory, tasks and snapshots stay. The app stops during the rename, then starts again. After the rename, update the manifest of the Slack app. Slack shows the new name only after that. Type the app name to continue.", ok: "Rename", field: "New name", fieldCheck: (v) => (/^[a-z][a-z0-9-]{0,19}$/.test(v) && v !== app ? "" : "Give a new name. Use lowercase letters, digits and dashes, up to 20."), typed: app });
  if (!answer) return;
  try { const job = await api("/api/apps", { action: "rename", app, to: answer.field }); toast("Renaming " + app + " to " + answer.field + ". See the output in Jobs."); creating = { job: job.id, name: answer.field }; followJob(job); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}
async function removeApp(app) {
  const answer = await ask({ title: "Remove " + app + "?", text: "The app stops. hi deletes its service, its name on this machine and the boxes of its members. The snapshots stay. The Slack app, the channel and any GitHub repository also stay. Type the app name to continue.", ok: "Remove", typed: app, check: "Keep the folder, so the app can come back (Bring an app back)", checked: true });
  if (!answer) return;
  try { const job = await api("/api/apps", { action: "remove", app, keep_folder: answer.checked }); toast("Removing " + app + ". See the output in Jobs."); followJob(job); openView(""); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

