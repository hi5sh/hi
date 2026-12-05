// ---------------------------------------------------------------------------
// reading again

async function refreshState() {
  try {
    const fresh = await api("/api/state");
    if (restarting) toast("The admin page is back.");
    restarting = false;
    if (waitFor && fresh.version !== waitFor) { toast("The admin page runs hi " + fresh.version + " now.", true); waitFor = ""; }
    state = fresh;
  } catch (e) {
    if (e instanceof SignIn) return false;
    restarting = true;
    if (state) renderBar();
    return false;
  }
  if (!booted) return true;
  if (orgOpen() && !state.org) setMiddle("");
  if (renderTabs() && panes.right.open) freshView(panes.right.view);
  renderBar();
  renderApps();
  if (!middle) renderHome();
  renderOrgBadges();
  renderJobsBadge();
  renderVaultBanner();
  if (openApp && $("overview-usage")) $("overview-usage").textContent = usageLine(openApp) || "…";
  if (openApp && detail && detail.boxes) boxUsage(detail.name, detail.boxes);
  if (viewShown("machine")) renderMachine();
  else badge("machine-badge", state.latest ? 1 : 0);
  return true;
}

function renderOrgBadges() {
  const o = state.org;
  badge("requests-count", o ? o.waiting : 0);
  badge("running-count", o ? o.running : 0);
  // Who may change what: the page shows the rest, and changes nothing.
  document.body.classList.toggle("no-org-changes", !!o && !(state.me && state.me.org));
  document.body.classList.toggle("no-machine-changes", !(state.me && state.me.machine));
}

let pollTimer = 0;
let settingsShownAt = 0;
let advisoriesAt = 0;
let settingsAt = 0;
async function poll() {
  clearTimeout(pollTimer);
  const ok = await refreshState();
  if (ok) {
    if (openApp && appSection === "overview") refreshDetail();
    if (openApp && appSection !== "overview" && appSection !== "data" && Date.now() - settingsShownAt > 10000) { settingsShownAt = Date.now(); refreshSettings(); }
    if (Date.now() - advisoriesAt > 60000) { advisoriesAt = Date.now(); refreshAdvisories(); }
    for (const view of [panes.right.view]) if (viewShown(view) && view !== "logs" && view !== "spend") freshView(view);
    // The server's settings: every fifteen seconds while one is open.
    if (orgOpen() && orgSection === "vault" && Date.now() - settingsAt > 15000) { settingsAt = Date.now(); refreshVault(); }
    else if (orgOpen() && orgSection !== "overview" && Date.now() - settingsAt > 15000) { settingsAt = Date.now(); refreshOrgSettings(); }
    if (orgOpen() && orgSection === "overview") renderOrgSection();
    // Logs: every three seconds in view, every fifteen behind another,
    // for the dot.
    if (viewShown("logs") || Date.now() - logs.at > 15000) refreshLogs(false);
  }
  pollTimer = setTimeout(poll, restarting ? 1500 : document.hidden ? 15000 : 3000);
}
document.addEventListener("visibilitychange", () => { if (!document.hidden) poll(); });

async function boot() {
  try {
    state = await api("/api/state");
  } catch (e) {
    if (e instanceof SignIn) return;
    document.body.replaceChildren(el("p", { class: "locked" }, "The admin page does not answer: " + e.message));
    return;
  }
  $("signin").hidden = true;
  $("work").hidden = false;
  booted = true;
  if (window.hiPresence) hiPresence.start();
  renderTabs();
  renderPanes();
  let wanted = "";
  try { wanted = decodeURIComponent(location.hash.slice(1)); } catch (e) { /* a malformed #… opens Home */ }
  renderBar();
  renderApps();
  renderHome();
  renderOrgBadges();
  renderVaultBanner();
  const [wantedApp, wantedSection] = wanted.split("/");
  if (wantedApp && state.apps.some((a) => a.name === wantedApp)) await openView(wantedApp, ["people", "agents", "slack", "settings", "network", "data", "spend"].includes(wantedSection) ? wantedSection : "");
  else if (wantedApp === ":org" && state.org) openOrg(wantedSection || "");
  else if (wanted === ":policy" && state.org) openOrg("policy");
  else if (wanted === ":new" || wanted.startsWith(":new/")) openNew(wanted.slice(5));
  else if (wanted.startsWith(":person/")) openPerson(wanted.slice(8));
  for (const which of ["left", "right"]) if (panes[which].open) freshView(panes[which].view);
  refreshJobs();
  pollTimer = setTimeout(poll, 3000);
}

boot();

