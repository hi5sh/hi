// ---------------------------------------------------------------------------
// Activity, Jobs, Logs, Incidents

async function refreshActivity() {
  try {
    const list = await api("/api/activity");
    const box = $("activity-list");
    box.replaceChildren();
    if (!list.length) box.append(el("li", { class: "empty" }, "Nothing yet. What admins do shows here, and news from hi that needs no action" + (state && state.org ? ", with the server audit." : ".")));
    for (const entry of list) {
      box.append(el("li", {}, el("div", {}, el("strong", {}, entry.who), " ", entry.what, entry.app ? el("span", { class: "muted" }, " · " + entry.app) : null, entry.org ? el("span", { class: "muted" }, " · the server") : null),
        el("div", { class: "muted small" }, ago(entry.at))));
    }
  } catch (e) { /* the next round */ }
}

let jobs = [];
let jobOpen = "";
let jobFrom = 0;
// jobGen counts the times a job was opened: an answer for an earlier
// opening is old, even for the same job.
let jobGen = 0;
function jobsSeen() { return Number(localStorage.getItem("hi-admin-jobs-seen") || 0); }
function markJobsSeen() { try { localStorage.setItem("hi-admin-jobs-seen", String(Date.now())); } catch (e) { /* private mode */ } renderJobsBadge(); }
// Jobs are the open app's; on Home, every job, the machine's too.
const jobsShown = () => (openApp ? jobs.filter((j) => j.app === openApp) : jobs);
function renderJobsBadge() {
  const node = $("jobs-badge");
  const mine = jobsShown();
  const running = mine.some((j) => j.state === "running") || (!openApp && state && state.running > 0);
  const failed = mine.some((j) => j.state === "failed" && new Date(j.ended).getTime() > jobsSeen());
  node.hidden = !running && !failed;
  node.classList.toggle("running", running);
  node.classList.toggle("failed", !running && failed);
}

async function refreshJobs() {
  try { jobs = await api("/api/jobs"); } catch (e) { return; }
  renderJobsBadge();
  const list = $("jobs-list");
  list.replaceChildren();
  const shownJobs = jobsShown();
  if (!openApp && jobs.length) list.append(el("li", { class: "empty" }, "All jobs, also the machine jobs. Open an app to see only its jobs."));
  if (!shownJobs.length) list.append(el("li", { class: "empty" }, openApp ? "No jobs for " + openApp + " in the last two weeks. Restarts, rebuilds and snapshots show here, with their output." : "No jobs yet. Restarts, rebuilds, snapshots and updates show here, with their output."));
  for (const job of shownJobs) {
    const cls = job.state === "running" ? "working" : job.state === "done" ? "done" : "bad";
    list.append(el("li", {}, el("span", { class: "dot " + cls, "aria-hidden": "true" }),
      el("button", { class: "stask-row", onclick: () => openJob(job.id) }, el("span", { class: "stask-title" }, job.title),
        el("span", { class: "stask-num" }, (openApp || !job.app ? "" : job.app + " · ") + job.by + " · " + ago(job.started)))));
  }
  if (jobOpen) refreshJob();
}

// afterJob runs then once a job has ended, done or failed: whatever the
// Jobs view shows meanwhile, and on a phone, where it may be shut.
function afterJob(id, then) {
  const started = Date.now();
  const check = async () => {
    try {
      const answer = await api("/api/job?id=" + encodeURIComponent(id) + "&from=999999999");
      if (answer.job.state !== "running") { then(answer.job); return; }
    } catch (e) { if (e instanceof SignIn) return; }
    if (Date.now() - started < 60 * 60 * 1000) setTimeout(check, 2000);
  };
  setTimeout(check, 1500);
}

// The New app screen drawn again, when it is the one open: a folder
// brought back or deleted leaves its list.
function refreshNewHome() {
  if (middle === ":new") loadNewHome();
}

function followJob(job) {
  if (!hasView("jobs")) openView("");
  refreshState();
  if (!narrow()) { showView("jobs"); openJob(job.id); } else refreshJobs();
}

function openJob(id) {
  jobOpen = id;
  jobFrom = 0;
  jobGen++;
  $("jobs-list").hidden = true;
  $("job-one").hidden = false;
  $("job-output").textContent = "";
  refreshJob();
}
$("job-back").addEventListener("click", () => { jobOpen = ""; $("job-one").hidden = true; $("jobs-list").hidden = false; refreshJobs(); });

let jobTimer = 0;
async function refreshJob() {
  clearTimeout(jobTimer);
  const id = jobOpen, gen = jobGen, from = jobFrom;
  if (!id) return;
  try {
    const answer = await api("/api/job?id=" + encodeURIComponent(id) + "&from=" + from);
    // The jobs list asks for the open job too, so two rounds may ask for
    // the same part at once: only the answer that follows on from what is
    // shown adds to it, once.
    if (jobOpen !== id || jobGen !== gen || jobFrom !== from) return;
    $("job-title").textContent = answer.job.title;
    const words = { running: "running", done: "done", failed: "failed" };
    $("job-state").textContent = (words[answer.job.state] || answer.job.state) + " · " + answer.job.by + " · " + ago(answer.job.started);
    $("job-state").className = answer.job.state === "failed" ? "error small" : "muted small";
    const out = $("job-output");
    const atEnd = out.scrollTop + out.clientHeight >= out.scrollHeight - 8;
    if (answer.text) out.textContent += answer.text;
    jobFrom = answer.next;
    if (atEnd) out.scrollTop = out.scrollHeight;
    clearTimeout(jobTimer);
    if (answer.job.state === "running") jobTimer = setTimeout(refreshJob, 1500);
    else {
      refreshState();
      if (openApp && answer.job.app === openApp) refreshDetail();
      // A new app, or a renamed one, opens once its job is done.
      if (creating && creating.job === id && answer.job.state === "done") { const name = creating.name; creating = null; openView(name); }
    }
  } catch (e) { /* the next round */ }
}

// Logs: which app's, its lines as they come; a dot when new ones came
// while the view was away, red when one says something failed.
const logs = { app: null, cursor: "", lines: 0, at: 0, news: "" };
const errorLine = /\b(error|failed|fail|panic|fatal|refused|denied|traceback|exception)\b|\b5\d\d\b/i;
const warnLine = /\bwarn(ing)?\b/i;
// Logs are what's open: an app's, or the server's; on Home, the
// server's on a machine that runs only the server, or the admin page's own.
function logsApp() {
  const here = openApp && !movedOpen() ? openApp : "";
  const app = here || (state && state.org && (orgOpen() || !state.apps.length) ? ":org" : "");
  $("logs-whose").textContent = here ? here : app === ":org" ? "The server" : "The admin page";
  $("logs-whose").title = here ? "The lead and service of " + here : app === ":org" ? "hi-server.service" : "Open an app or the server to see its logs";
  return app;
}
$("logs-errors").addEventListener("click", () => {
  const on = $("logs-errors").getAttribute("aria-pressed") !== "true";
  $("logs-errors").setAttribute("aria-pressed", String(on));
  $("logs-lines").classList.toggle("errors-only", on);
});

async function refreshLogs(reset) {
  const app = logsApp();
  if (reset || app !== logs.app) { logs.app = app; logs.cursor = ""; logs.lines = 0; $("logs-lines").replaceChildren(); }
  logs.at = Date.now();
  try {
    const answer = await api("/api/logs?app=" + encodeURIComponent(app) + "&cursor=" + encodeURIComponent(logs.cursor));
    if (logs.app !== app) return;
    const box = $("logs-lines");
    const atEnd = box.scrollTop + box.clientHeight >= box.scrollHeight - 8;
    let failed = false;
    for (const line of answer.lines) {
      const cls = errorLine.test(line.text) ? "err" : warnLine.test(line.text) ? "warn" : "";
      if (cls === "err") failed = true;
      box.append(el("div", { class: "log-line " + cls }, el("span", { class: "log-at" }, new Date(line.at).toLocaleTimeString()), line.text));
    }
    const fresh = logs.cursor !== "" && answer.lines.length > 0;
    logs.cursor = answer.cursor;
    logs.lines += answer.lines.length;
    while (box.childElementCount > 2000) box.firstElementChild.remove();
    $("logs-note").textContent = logs.lines ? "" : "Nothing in the log yet.";
    if (atEnd || reset) box.scrollTop = box.scrollHeight;
    if (fresh && !viewShown("logs")) {
      logs.news = failed || logs.news === "failed" ? "failed" : "running";
      renderLogsDot();
    }
  } catch (e) { /* the next round */ }
}
function renderLogsDot() {
  const node = $("logs-badge");
  node.hidden = !logs.news;
  node.classList.toggle("pulse", !!logs.news);
  node.classList.toggle("running", logs.news === "running");
  node.classList.toggle("failed", logs.news === "failed");
}
function clearLogsDot() { logs.news = ""; renderLogsDot(); }

// Incidents seen: for each app (":org" for the server), when the newest open
// incident Incidents has shown opened. The red counts are the open ones
// opened since; this browser's own, as Jobs' dot is.
function incidentsSeen() {
  try { return JSON.parse(localStorage.getItem("hi-admin-incidents-seen") || "{}") || {}; } catch (e) { return {}; }
}
function unseenIncidents(whose, opened) {
  const seen = incidentsSeen()[whose] || 0;
  return (opened || []).filter((t) => new Date(t).getTime() > seen).length;
}
function markIncidentsSeen(list) {
  const seen = incidentsSeen();
  const changed = new Set();
  for (const incident of list) {
    const t = new Date(incident.opened).getTime();
    if (incident.status !== "closed" && t > (seen[incident.app] || 0)) { seen[incident.app] = t; changed.add(incident.app); }
  }
  if (!changed.size) return;
  try { localStorage.setItem("hi-admin-incidents-seen", JSON.stringify(seen)); } catch (e) { /* private mode */ }
  if (!state) return;
  // The seen apps' red counts shrink and fade first, then the list
  // draws without them.
  const going = [...$("apps-list").querySelectorAll(".count[data-app]")].filter((n) => changed.has(n.dataset.app));
  if (!going.length) { renderApps(); return; }
  for (const n of going) n.classList.add("leaving");
  let done = false;
  const finish = () => { if (!done) { done = true; renderApps(); } };
  going[0].addEventListener("animationend", finish, { once: true });
  setTimeout(finish, 600);
}

async function refreshIncidents() {
  try {
    const all = await api("/api/incidents");
    const whose = orgOpen() ? ":org" : openApp;
    const list = whose ? all.filter((i) => i.app === whose) : all;
    const box = $("incidents-list");
    box.replaceChildren();
    if (!whose && all.length) box.append(el("li", { class: "empty" }, state && state.org ? "Incidents of all apps and the server. Open one to see only its incidents." : "Incidents of all apps. Open an app to see only its incidents."));
    if (!list.length) box.append(el("li", { class: "empty" }, (whose === ":org" ? "The server has no incidents. An incident is an instance that no request started, or a machine that a failed start left behind" : whose ? whose + " has had no incidents" : "No incidents") + (whose === ":org" ? "." : " in the last month.")));
    for (const incident of list) {
      const cls = incident.status === "closed" ? "done" : incident.status === "waiting" ? "blocked" : "bad";
      box.append(el("li", { class: "incident" },
        el("div", { class: "incident-head" }, el("span", { class: "dot " + cls, "aria-hidden": "true" }),
          whose ? null : el("button", { class: "link-button", onclick: () => (incident.app === ":org" ? openOrg("") : openView(incident.app)) }, incident.app === ":org" ? "the server" : incident.app), el("span", { class: "muted small" }, (incident.app === ":org" ? "" : incident.id + " · ") + incident.status + " · " + ago(incident.opened)),
          incident.acts === "machine" ? el("span", { class: "muted small", title: "Only an admin of the machine can fix it. The lead is not woken for it." }, " · for the machine's admins") : null),
        el("div", { class: "clamp3", title: incident.title }, incident.title),
        el("div", { class: "muted small clamp2", title: incident.last || "" }, incident.where + (incident.last ? " · " + incident.last : ""))));
    }
    if (viewShown("incidents")) markIncidentsSeen(list);
  } catch (e) { /* the next round */ }
}

