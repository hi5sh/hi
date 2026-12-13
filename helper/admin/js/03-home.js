// ---------------------------------------------------------------------------
// the bar, Home, and the apps

const stateWords = { up: "up", down: "down", frozen: "frozen", paused: "paused", broken: "broken", failed: "failed", activating: "starting", deactivating: "stopping" };
function stateClass(s) {
  if (s === "up") return "idle";
  if (s === "frozen" || s === "paused" || s === "activating" || s === "deactivating") return "blocked";
  if (s === "failed" || s === "broken") return "bad";
  return "";
}
function stateDot(s) { return el("span", { class: "dot " + stateClass(s), "aria-hidden": "true" }); }

// An app's sign-ins (Claude, ChatGPT, agy): whether each works, as its
// service last checked (admin_signin_health.go).
const signinWords = { ok: "works", low: "nearly used up", limited: "limit reached", "signed-out": "signed out", expiring: "about to end", unknown: "not checked yet" };
function signinClass(s) {
  if (s === "ok") return "idle";
  if (s === "low" || s === "expiring") return "blocked";
  if (s === "limited" || s === "signed-out") return "bad";
  return "";
}
function signinSource(source) {
  if (source === "own") return "its own";
  if (source === "machine") return "the machine's";
  return source || "";
}
function signinWhen(t) {
  if (!t) return "";
  const d = new Date(t);
  return d.toLocaleString([], { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}
// signinLine is one sign-in in words: what it is, how it is, and why.
function signinLine(g) {
  // About to end: the date first. It is no warning about the limit.
  if (g.state === "expiring" && g.why) return g.why + signinWeekly(g, " (", ")");
  const bits = [signinWords[g.state] || g.state];
  if (g.state !== "signed-out") bits.push(signinWeekly(g, "", ""));
  if (g.resets && (g.state === "limited" || g.state === "low")) bits.push((g.state === "limited" ? "until " : "resets ") + signinWhen(g.resets));
  return bits.filter(Boolean).join(", ");
}
// signinWeekly is what is left of the weekly limit, and when that was
// measured if it is older than the last check: a claude setup-token
// can't read its usage, so hi learns it only when the app's agents work.
function signinWeekly(g, before, after) {
  if (g.weekly_left === undefined || g.weekly_left === null) return "";
  const old = g.weekly_old ? (g.weekly_at ? ", measured " + ago(g.weekly_at) : ", measured earlier") : "";
  return before + g.weekly_left + "% of the weekly limit left" + old + after;
}
function signinTitle(app) {
  return (app.signins || []).filter((g) => g.state !== "ok" && g.state !== "unknown").map((g) => g.label + ": " + (g.why || signinWords[g.state])).join(" · ");
}

// movedOpen says the open app moved to another machine: it has no
// sections, menu, or logs here.
function movedOpen() {
  return !!(openApp && state && (state.moved || []).some((m) => m.app === openApp) && !state.apps.some((a) => a.name === openApp));
}

function renderBar() {
  $("machine").textContent = state.machine;
  $("home-machine").textContent = state.machine;
  const person = middle.startsWith(":person/") ? (personOpen === "new" ? "Add someone" : ((peopleApps && peopleApps.people.find((x) => x.key === personOpen)) || {}).name || personOpen) : "";
  const named = openApp || (orgOpen() ? "The server" : middle === ":new" ? "New app" : middle.startsWith(":new/") ? "New app " + middle.slice(5) : person ? "People ▸ " + person : "");
  $("crumb").hidden = !named;
  $("sections").hidden = !openApp || movedOpen();
  $("org-sections").hidden = !orgOpen();
  placeOpenBox();
  $("crumb-app").textContent = named;
  document.title = (named ? named + " · " : "") + "Admin page · " + state.machine;
  $("bar-note").textContent = restarting ? "The admin page is restarting…" : state.running ? (state.running === 1 ? "A job runs" : state.running + " jobs run") : "";
}

function renderApps() {
  const query = $("apps-search").value.trim().toLowerCase();
  const list = $("apps-list");
  list.replaceChildren();
  const apps = state.apps.filter((a) => !query || a.name.includes(query) || (a.purpose || "").toLowerCase().includes(query));
  // The server first, on a machine that runs it: opened as an app is.
  const o = state.org;
  if (o && (!query || "the server".includes(query))) {
    const li = el("li", { class: orgOpen() ? "current" : "" }, el("span", { class: "dot " + (o.up && !o.no_owner ? "idle" : "bad"), "aria-hidden": "true" }),
      el("button", { class: "stask-row", onclick: () => openOrg(""), title: "Open the server: requests, users, admins, budgets and keys" },
        el("span", { class: "stask-title" }, "The server"), el("span", { class: "stask-num" }, o.up ? (o.running ? o.running + " running" : "") : "does not answer")));
    if (o.waiting) li.append(el("span", { class: "count", title: o.waiting + " request" + (o.waiting === 1 ? "" : "s") + " wait" + (o.waiting === 1 ? "s" : "") }, o.waiting));
    list.append(li);
  }
  if (!state.apps.length) list.append(el("li", { class: "empty" }, (state.moved || []).length ? "No apps run on this machine now." : o ? "No apps on this machine." : "No apps on this machine yet."));
  else if (!apps.length) list.append(el("li", { class: "empty" }, "No app matches."));
  for (const app of apps) {
    const row = el("button", { class: "stask-row", onclick: () => openView(app.name), title: app.purpose || app.name },
      el("span", { class: "stask-title" }, app.name),
      el("span", { class: "stask-num" }, app.state === "up" ? (app.production ? "v" + app.production : "") : stateWords[app.state] || app.state),
      app.purpose ? el("span", { class: "stask-sub" }, app.purpose) : null);
    const li = el("li", { class: app.name === openApp ? "current" : "" }, stateDot(app.state), row);
    if (app.signin_worst) {
      li.append(el("span", { class: "count signin-mark " + signinClass(app.signin_worst), title: "Sign-ins: " + signinTitle(app) }, "!"));
    }
    const unseen = unseenIncidents(app.name, app.incidents_opened);
    if (unseen) li.append(el("span", { class: "count", "data-app": app.name, title: unseen + " open incident" + (unseen === 1 ? "" : "s") + " that you did not see yet" }, unseen));
    li.append(el("button", { class: "row-open", "data-open": app.name, "aria-haspopup": "menu", "aria-expanded": "false", title: "Open production, Stage or the dev page of " + app.name,
      onclick: (event) => { event.stopPropagation(); toggleMenu(app.name, event.currentTarget); } }, "Open ▾"));
    if (app.name === openApp) li.dataset.app = app.name;
    list.append(li);
  }
  for (const m of (state.moved || []).filter((x) => !query || x.app.includes(query))) {
    const row = el("button", { class: "stask-row", onclick: () => openView(m.app), title: m.app + " moved to " + m.to + ", " + ago(m.at) },
      el("span", { class: "stask-title muted" }, m.app), el("span", { class: "stask-num" }, "→ " + m.to));
    const li = el("li", { class: m.app === openApp ? "current" : "" }, el("span", { class: "dot", "aria-hidden": "true" }), row);
    list.append(li);
  }
  placeOpenBox();
  // Home's number: apps that aren't up, and the server's requests waiting.
  badge("apps-count", state.apps.filter((a) => a.state !== "up").length + (o ? o.waiting + (o.up ? 0 : 1) : 0));
  const orgIncidents = o ? unseenIncidents(":org", o.incidents_opened) : 0;
  badge("incidents-count", orgOpen() ? orgIncidents : state.apps.reduce((n, a) => n + (!openApp || a.name === openApp ? unseenIncidents(a.name, a.incidents_opened) : 0), openApp ? 0 : orgIncidents));
}
$("apps-search").addEventListener("input", renderApps);

// ---------------------------------------------------------------------------
// what the machine and its apps use

function size(bytes) {
  const n = Number(bytes) || 0;
  const units = [["TB", 2 ** 40], ["GB", 2 ** 30], ["MB", 2 ** 20], ["KB", 2 ** 10]];
  for (const [unit, value] of units) if (n >= value) return (n / value).toFixed(n / value >= 100 ? 0 : 1) + " " + unit;
  return n + " B";
}
const percent = (share) => (share < 0.01 && share > 0 ? "<1" : Math.round(share * 100)) + "%";
function level(share) { return share >= 0.9 ? "bad" : share >= 0.75 ? "warn" : ""; }
function meter(label, share, text, title) {
  const bar = el("span", { class: "meter-bar " + level(share) });
  bar.style.setProperty("--share", (Math.min(Math.max(share, 0), 1) * 100).toFixed(1) + "%");
  return el("div", { class: "meter", title: title || "" }, el("div", { class: "meter-head" }, el("span", {}, label), el("span", { class: "muted small" }, text)), bar);
}
function uptime(seconds) {
  const s = Number(seconds) || 0;
  if (s >= 86400) return Math.floor(s / 86400) + " d";
  if (s >= 3600) return Math.floor(s / 3600) + " h";
  return Math.max(1, Math.floor(s / 60)) + " min";
}

function renderHomeMachine() {
  const box = $("home-machine-card");
  const u = state.usage;
  if (!u) { box.replaceChildren(...[agentsCard()].filter(Boolean)); return; }
  const head = el("div", { class: "card-head pad" }, el("span", { class: "dot " + (level(Math.max(u.cpu || 0, u.mem_total ? u.mem_used / u.mem_total : 0, ...u.disks.map((d) => d.used / d.total))) === "bad" ? "bad" : "idle"), "aria-hidden": "true" }),
    el("strong", { class: "card-name" }, state.machine), el("span", { class: "muted small" }, "up " + uptime(u.uptime)), el("span", { class: "grow" }),
    el("span", { class: "muted small", title: "Load: the average number of tasks that wait for a core, over 1, 5 and 15 minutes" }, u.cores + " cores · load " + u.load.map((l) => l.toFixed(2)).join(" ")));
  const meters = el("div", { class: "meters pad" });
  meters.append(u.cpu === undefined || u.cpu === null ? meter("CPU", 0, "…") : meter("CPU", u.cpu, percent(u.cpu) + " busy", "Use of all " + u.cores + " cores in the last few seconds"));
  if (u.mem_total) meters.append(meter("Memory", u.mem_used / u.mem_total, size(u.mem_used) + " of " + size(u.mem_total), "Memory in use. hi counts the kernel cache as free."));
  if (u.swap_total) meters.append(meter("Swap", u.swap_used / u.swap_total, size(u.swap_used) + " of " + size(u.swap_total)));
  for (const d of u.disks) meters.append(meter("Disk " + d.mount, d.used / d.total, size(d.used) + " of " + size(d.total), size(d.total - d.used) + " free on " + d.mount));
  box.replaceChildren(...[el("div", { class: "card-box machine-card" }, head, meters), agentsCard()].filter(Boolean));
}

// agentsCard is the machine's agents, the version of each and the newest,
// with Update agents when one is behind (agent_versions.go). The boxes
// run the agents installed on the machine.
let agentsJob = "";
function agentsCard() {
  const agents = (state.agents || []).filter((a) => a.installed);
  if (!agents.length) return null;
  const behind = agents.filter((a) => a.update);
  const head = el("div", { class: "card-head pad" }, el("strong", { class: "card-name" }, "Agents"),
    el("span", { class: "muted small" }, "the apps' boxes run these"), el("span", { class: "grow" }));
  if (agentsJob) head.append(el("span", { class: "muted small" }, "Updating…"));
  else if (behind.length) {
    head.append(state.me.machine ? el("button", { class: "primary", onclick: () => updateAgents() }, behind.length === agents.length && agents.length > 1 ? "Update all agents" : "Update agents")
      : el("span", { class: "warn small" }, behind.length === 1 ? "1 update" : behind.length + " updates"));
  } else head.append(el("span", { class: "muted small" }, "All up to date"));
  const list = el("div", { class: "agents-list pad" });
  for (const a of agents) {
    const where = a.update ? el("span", { class: "warn" }, a.newest + " is out") : a.newest ? el("span", { class: "muted" }, "the newest") : el("span", { class: "muted", title: a.problem || "" }, "newest not known");
    list.append(el("div", { class: "agent-version" }, el("span", { class: "agent-name" }, a.name), el("span", { class: "mono" }, a.installed), where));
  }
  return el("div", { class: "card-box agents-card" }, head, list);
}

async function updateAgents() {
  const behind = (state.agents || []).filter((a) => a.update);
  const ok = await ask({ title: "Update the agents?", text: "hi updates " + behind.map((a) => a.name + " " + a.installed + " to " + a.newest).join(", ") + ". Each agent updates with its own updater. The apps keep running. After the update, hi asks to restart the apps and dev boxes." + (behind.some((a) => a.id === "hindsight") ? " Each app's memory moves to the new Hindsight within a minute, and keeps a copy of its data from before." : ""), ok: "Update" });
  if (!ok) return;
  const before = Object.fromEntries((state.agents || []).map((a) => [a.id, a.installed]));
  try {
    const job = await api("/api/agents", { action: "update" });
    agentsJob = job.id;
    renderHome();
    toast("Updating the agents. See the output in Jobs.");
    followJob(job);
    afterAgentsUpdate(job.id, before);
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

// afterAgentsUpdate waits for the update's job to end, then reads the
// versions again. If one changed, it asks to restart the apps and the
// dev boxes: a running box keeps the version it started with.
async function afterAgentsUpdate(id, before) {
  let job = null;
  while (!job || job.state === "running") {
    await new Promise((resolve) => setTimeout(resolve, 2000));
    try { job = (await api("/api/job?id=" + encodeURIComponent(id) + "&from=" + Number.MAX_SAFE_INTEGER)).job; } catch (e) { if (e instanceof SignIn) { agentsJob = ""; return; } }
  }
  try { state.agents = await api("/api/agents?fresh=1"); } catch (e) { /* the state's next round */ }
  agentsJob = "";
  if (!middle) renderHome();
  const changed = (state.agents || []).filter((a) => a.installed && before[a.id] && a.installed !== before[a.id]);
  if (!changed.length) {
    toast(job.state === "failed" ? "The agents didn't update. See the job's output in Jobs." : "The agents are up to date.", job.state === "failed");
    return;
  }
  const answer = await ask({
    title: "Restart the apps and dev boxes?",
    text: "Updated: " + changed.map((a) => a.name + " " + before[a.id] + " to " + a.installed).join(", ") + (job.state === "failed" ? ". Some did not update; see the job's output." : ".") +
      " A running box keeps its old version until it restarts." + (changed.some((a) => a.id === "hermes") ? " The leads run Hermes' new code beside the old until they restart, so restart them soon." : "") +
      " Each app lead stops for about 30 seconds. hi waits for a release or a snapshot to end first.",
    ok: "Restart", check: "Also restart the dev boxes. Agents that work in them stop. herdr brings their conversations back.", checked: true,
  });
  if (!answer) { toast("Not restarted. The apps get the new versions when they restart."); return; }
  try {
    const restart = await api("/api/agents", { action: "restart", dev: answer.checked });
    toast(answer.checked ? "Restarting the apps and dev boxes. See the output in Jobs." : "Restarting the apps. See the output in Jobs.");
    followJob(restart);
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

// usageOf is an app's use as a card shows it.
function usageOf(name) {
  const u = state.usage;
  const app = u && u.apps ? u.apps[name] : null;
  if (!app) return null;
  const row = el("div", { class: "card-usage" });
  row.append(meter("CPU", app.cpu || 0, app.cpu === undefined || app.cpu === null ? "…" : percent(app.cpu), "CPU use of the app lead and boxes, of " + u.cores + " cores"));
  row.append(meter("Memory", u.mem_total ? app.memory / u.mem_total : 0, size(app.memory), "Memory of the app lead and " + app.boxes + " running boxes. The machine has " + size(u.mem_total) + "."));
  row.append(el("div", { class: "meter", title: "Size of the app folder. hi measures it every ten minutes." }, el("div", { class: "meter-head" }, el("span", {}, "Disk"), el("span", { class: "muted small" }, app.disk >= 0 ? size(app.disk) : "…"))));
  return row;
}
function usageLine(name) {
  const u = state && state.usage;
  const app = u && u.apps ? u.apps[name] : null;
  if (!app) return "";
  const cpu = app.cpu === undefined || app.cpu === null ? "" : "CPU " + percent(app.cpu) + ", ";
  return cpu + "memory " + size(app.memory) + " (the lead and " + app.boxes + " running box" + (app.boxes === 1 ? "" : "es") + ")" + (app.disk >= 0 ? ", disk " + size(app.disk) + " (the app folder)" : "");
}

function renderHome() {
  renderHomeMachine();
  renderHomeOrg();
  $("home-what").textContent = state.org && !state.apps.length ? "The server" : "Apps";
  $("home-new").hidden = !state.me.machine;
  const note = $("home-note");
  note.hidden = !!state.me.machine;
  note.textContent = state.me.machine ? "" : "You are an admin of the server. You can see this machine and its apps. Only an admin of the machine can change them.";
  const cards = $("home-cards");
  cards.replaceChildren();
  const up = state.apps.filter((a) => a.state === "up").length;
  $("home-summary").textContent = state.apps.length ? `${up} of ${state.apps.length} up` : "";
  for (const m of state.moved || []) {
    cards.append(el("div", { class: "card-box" }, el("button", { class: "app-card moved-card", onclick: () => openView(m.app) },
      el("div", { class: "card-head" }, el("span", { class: "dot", "aria-hidden": "true" }), el("strong", { class: "card-name" }, m.app),
        el("span", { class: "muted small" }, "moved to " + m.to), el("span", { class: "grow" }), el("span", { class: "muted small" }, ago(m.at))))));
  }
  if (!state.apps.length) {
    cards.append(el("div", { class: "app-card empty-card" },
      el("p", {}, state.org ? "No apps on this machine: it runs the server." : "No apps on this machine yet."),
      el("p", { class: "muted" }, "To make an app, click + New app. Or run ", el("code", {}, "hi app new <name>"), " on the machine.")));
    return;
  }
  for (const app of state.apps) {
    const addresses = el("div", { class: "card-links" });
    for (const address of app.addresses) {
      addresses.append(el("a", { href: address.url, target: "_blank", rel: "noopener noreferrer", onclick: (e) => e.stopPropagation() }, address.what + " ↗"));
    }
    const card = el("button", { class: "app-card", onclick: () => openView(app.name) },
      el("div", { class: "card-head" }, stateDot(app.state), el("strong", { class: "card-name" }, app.name),
        el("span", { class: "muted small" }, stateWords[app.state] || app.state),
        el("span", { class: "grow" }),
        el("span", { class: "muted small" }, app.production ? "production v" + app.production : "nothing released")),
      app.purpose ? el("p", { class: "card-purpose" }, app.purpose) : null,
      app.error ? el("p", { class: "error small" }, app.error) : null,
      app.incidents ? el("p", { class: "warn small" }, app.incidents + " open incident" + (app.incidents === 1 ? "" : "s")) : null,
      usageOf(app.name));
    cards.append(el("div", { class: "card-box" }, card, app.addresses.length ? addresses : null));
  }
}

$("home-button").addEventListener("click", (event) => {
  if (event.detail) event.currentTarget.blur(); // a click, not a key: no focus ring left on the bar
  openView("");
});

function setMiddle(what) {
  middle = what;
  const app = what && !what.startsWith(":") ? what : "";
  if (app !== openApp) detail = null;
  openApp = app;
  $("home").hidden = !!what;
  $("overview").hidden = !app;
  $("orgview").hidden = what !== ":org" || orgSection === "policy";
  $("policy").hidden = what !== ":org" || orgSection !== "policy";
  $("newapp").hidden = !what.startsWith(":new");
  $("person").hidden = !what.startsWith(":person/");
  if (!what.startsWith(":person/")) personOpen = "";
  if (!what.startsWith(":new")) clearTimeout(draftPoll);
  history.replaceState(null, "", what ? "#" + encodeURIComponent(what).replace(/^%3A/, ":") + (what === ":org" && orgSection !== "overview" ? "/" + orgSection : "") : "/");
  renderBar();
  renderApps();
  if (!what) renderHome();
}

// moved: the right panel follows what's open now.
function moved() {
  renderTabs();
  if (viewShown("logs")) refreshLogs(true);
  if (viewShown("incidents")) refreshIncidents();
  if (viewShown("requests") || viewShown("running")) refreshOrg();
  if (viewShown("spend")) refreshSpend();
  if (viewShown("advisories")) refreshAdvisories(); else if (advisories) renderAdvisories();
  if (viewShown("jobs")) { if (jobOpen) { jobOpen = ""; $("job-one").hidden = true; $("jobs-list").hidden = false; } refreshJobs(); }
  else renderJobsBadge();
  renderApps();
}

async function openView(name, section) {
  if (name !== openApp || (section && section !== "terminal")) closeTerm();
  if (name !== openApp || section) {
    appSection = section || "overview";
    settings = null;
    for (const chip of document.querySelectorAll("#sections [data-section]")) chip.setAttribute("aria-pressed", String(chip.dataset.section === appSection));
  }
  setMiddle(name);
  if (name) {
    $("overview").replaceChildren(el("p", { class: "muted" }, "…"));
    if (narrow()) { panes.left.open = false; keepPanes(); renderPanes(); }
  }
  moved();
  if (name && appSection !== "overview") showSection(appSection);
  else if (name) await refreshDetail();
}

async function refreshDetail() {
  if (!openApp) return;
  const name = openApp;
  try {
    const fresh = await api("/api/app?name=" + encodeURIComponent(name));
    if (openApp !== name) return;
    const same = detail && JSON.stringify(detail) === JSON.stringify(fresh);
    detail = fresh;
    if (!same && appSection === "overview") renderOverview();
  } catch (e) {
    if (e instanceof SignIn) return;
    if (openApp === name) $("overview").replaceChildren(el("p", { class: "error" }, e.message));
  }
}

