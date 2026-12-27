// ---------------------------------------------------------------------------
// the server, on its machine: Requests, Running, and Spend on the
// right; Org, People, and Keys on the left; the policy in the middle.
// Everything goes to the server under the admin's own name.

const dollars = (n) => "$" + (Number(n) || 0).toFixed(2);
function hours(seconds) {
  const s = Number(seconds) || 0;
  if (s < 3600) return Math.round(s / 60) + " min";
  const h = s / 3600;
  return (Number.isInteger(h) ? h : h.toFixed(1)) + " h";
}
const clock = (when) => new Date(when).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });

let org = null;       // /api/org: what runs and what waits
let orgSettings = null; // /api/org/settings
let spendDays = 30;

async function orgDo(change, done) {
  try {
    const answer = await api("/api/org", change);
    if (done) toast(done);
    await Promise.all([refreshState(), refreshOrg(), orgSettings ? refreshOrgSettings() : null]);
    return answer.answer || {};
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return null;
  }
}

async function refreshOrg() {
  if (!state || !state.org) return;
  try { org = await api("/api/org"); } catch (e) {
    if (e instanceof SignIn) return;
    org = null;
    $("requests-list").replaceChildren(el("li", { class: "empty error" }, e.message));
    $("running-list").replaceChildren();
    $("running-sum").textContent = "";
    return;
  }
  renderRequests();
  renderRunning();
}

function requestWhat(r) {
  const who = el("strong", {}, r.user);
  switch (r.kind) {
    case "enroll":
      return [who, r.owner ? " (an agent for " + r.owner + ")" : "", " wants to join, from ", el("strong", {}, r.hostname || "a device")];
    case "extend":
      return [who, " asks for ", hours(r.seconds), " more on ", el("strong", {}, r.name)];
    case "serve":
      return [who, " wants to serve ", el("strong", {}, r.model || r.name), " to the server"];
  }
  return [who, ": ", el("strong", {}, r.hardware || "a machine"), r.provider ? " on " + r.provider : "", r.seconds ? " for " + hours(r.seconds) : "", r.rate ? ", " + r.rate : ""];
}

function renderRequests() {
  const box = $("requests-list");
  box.replaceChildren();
  const list = org ? org.requests : [];
  if (!list.length) box.append(el("li", { class: "empty" }, "Nothing waits for an approval."));
  const groups = $("org-groups");
  groups.replaceChildren(...(org ? org.groups || [] : []).map((g) => el("option", { value: g })));
  for (const r of list) {
    const li = el("li", { class: "incident" },
      el("div", {}, ...requestWhat(r)),
      el("div", { class: "muted small" }, r.id + " · " + ago(r.created) + (r.agent ? " · sent by " + r.agent : "")));
    if (r.reason) li.append(el("div", { class: "small clamp3", title: r.reason }, "Why: " + r.reason));
    if (r.budget) li.append(el("div", { class: (r.over_budget ? "warn" : "muted") + " small" }, r.budget));
    if (r.waits && r.state === "pending") li.append(el("div", { class: "muted small" }, "A person must approve: " + r.waits + "."));
    if (r.state === "starting") {
      li.append(el("div", { class: "muted small" }, "Approved by " + (r.decided_by || "?") + ". Starting" + (r.progress ? ": " + r.progress : "…")));
    } else if (r.mine) {
      li.append(el("div", { class: "muted small" }, "Your request. Another approver decides."));
    } else {
      const acts = el("div", { class: "data-actions" });
      let group = null;
      if (r.new_user) {
        group = el("input", { list: "org-groups", placeholder: "Their group", "aria-label": "Their group", maxlength: "32", class: "small-input" });
        acts.append(group);
      }
      acts.append(el("button", { class: "primary small", onclick: () => {
        if (group && !group.value.trim()) { group.focus(); toast(r.user + " is a new user. Choose a group first."); return; }
        orgDo({ what: "decide", action: "approve", id: r.id, group: group ? group.value.trim() : "" }, "Approved " + r.id + ".");
      } }, "Approve"));
      if (r.kind === "compute" && r.rate && r.policy_group && !r.over_budget && r.waits) {
        acts.append(el("button", { class: "small", title: "Approve this request. Also change auto-approval for " + r.policy_group + ", so that similar requests start without approval.", onclick: () => approveAndAllow(r) }, "Approve, and auto-approve similar…"));
      }
      acts.append(el("button", { class: "small", onclick: async () => {
        const why = await ask({ title: "Deny " + r.id + "?", text: "hi tells " + r.user + " that you denied the request. If you give a reason, hi tells it too.", ok: "Deny", why: "Reason (optional). hi tells " + r.user + ".", whyOptional: true });
        if (why === false) return;
        orgDo({ what: "decide", action: "deny", id: r.id, reason: typeof why === "string" ? why : "" }, "Denied " + r.id + ".");
      } }, "Deny…"));
      li.append(acts);
    }
    box.append(li);
  }
}

function renderRunning() {
  const box = $("running-list");
  box.replaceChildren();
  const live = org ? org.live : null;
  const running = live ? live.running || [] : [];
  if (live) {
    let sum = running.length ? running.length + " running, " + dollars(live.rate_per_hour) + " an hour" : "Nothing runs";
    sum += " · today " + dollars(live.today) + " · this month " + dollars((live.month || 0) + (live.models_month || 0));
    if (live.month_budget) sum += " of " + dollars(live.month_budget);
    $("running-sum").textContent = sum;
  }
  if (!running.length) box.append(el("li", { class: "empty" }, "No compute machine runs now."));
  const perUser = {};
  for (const r of running) perUser[r.user] = (perUser[r.user] || 0) + 1;
  for (const r of running) {
    const li = el("li", { class: "incident" },
      el("div", { class: "incident-head" }, el("span", { class: "dot working", "aria-hidden": "true" }), el("strong", {}, r.name),
        el("span", { class: "muted small" }, r.user + (r.group ? " · " + r.group : "") + (r.agent ? " · " + r.agent : ""))),
      el("div", { class: "small" }, r.hardware + " on " + r.provider + " · " + r.rate + " · " + dollars(r.cost) + " so far"),
      el("div", { class: "muted small" }, "since " + clock(r.started) + ", stops at " + clock(r.deadline) + ((r.doing || []).length ? " · " + r.doing.join(", ") + " open" : "")));
    if (r.reason) li.append(el("div", { class: "muted small clamp2", title: r.reason }, r.reason));
    const acts = el("div", { class: "data-actions" },
      el("button", { class: "small", onclick: async () => {
        const ok = await ask({ title: "Stop " + r.name + "?", text: "The machine stops now. hi tells " + r.user + " who stopped it. Data on the machine that is not saved in another place is lost.", ok: "Stop" });
        if (ok) orgDo({ what: "stop", name: r.name }, "Stopping " + r.name + ".");
      } }, "Stop"));
    if (perUser[r.user] > 1) {
      acts.append(el("button", { class: "small danger", onclick: async () => {
        const ok = await ask({ title: "Stop all machines of " + r.user + "?", text: "All " + perUser[r.user] + " machines of " + r.user + " stop now. Type the user name to continue.", ok: "Stop all", typed: r.user });
        if (ok) orgDo({ what: "stop", user: r.user }, "Stopping all machines of " + r.user + ".");
      } }, "Stop all of " + r.user));
    }
    li.append(acts);
    box.append(li);
  }
}

async function refreshSpend() {
  for (const b of document.querySelectorAll("#side-spend [data-days]")) b.setAttribute("aria-pressed", String(Number(b.dataset.days) === spendDays));
  try {
    const answer = await api("/api/org/spend?days=" + spendDays);
    $("spend-text").textContent = answer.text;
  } catch (e) { if (!(e instanceof SignIn)) $("spend-text").textContent = e.message; }
}
for (const b of document.querySelectorAll("#side-spend [data-days]")) {
  b.addEventListener("click", () => { spendDays = Number(b.dataset.days); refreshSpend(); });
}

async function refreshOrgSettings() {
  if (!state || !state.org) return;
  try { orgSettings = await api("/api/org/settings"); } catch (e) {
    if (e instanceof SignIn) return;
    orgSettings = null;
    if (orgOpen() && orgSection !== "overview" && orgSection !== "policy") $("orgview").replaceChildren(orgHead(), el("p", { class: "error" }, e.message));
    else if (orgOpen() && orgSection === "overview") renderOrgSection();
    return;
  }
  if (orgOpen() && orgSection === "policy") { if (!policyEdited) renderPolicy(); }
  else if (orgOpen()) {
    const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
    if (!typing) renderOrgSection();
  }
}

// A small form that opens under its button.
function inlineForm(fields, submit, label) {
  const form = el("form", { class: "machine-block stack", autocomplete: "off", hidden: true });
  const inputs = {};
  for (const f of fields) {
    const input = f.type === "checkbox"
      ? el("input", { type: "checkbox" })
      : el("input", { type: f.type || "text", required: f.required, maxlength: f.max || "200", placeholder: f.placeholder, "aria-label": f.placeholder || f.label, autocomplete: "off", value: f.value, list: f.list, pattern: f.pattern });
    inputs[f.name] = input;
    form.append(f.type === "checkbox" ? el("label", { class: "check" }, input, " " + f.label) : input);
  }
  form.append(el("div", { class: "buttons" }, el("button", { type: "button", onclick: () => { form.hidden = true; } }, "Cancel"), el("button", { class: "primary", type: "submit" }, label || "Save")));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const values = {};
    for (const [name, input] of Object.entries(inputs)) values[name] = input.type === "checkbox" ? input.checked : input.value.trim();
    // false or null (orgDo's failure, already toasted) keeps what was typed.
    const result = await submit(values);
    if (result !== false && result !== null) { form.reset(); form.hidden = true; }
  });
  return form;
}
function heading(text, button) { return el("h2", { class: "with-action" }, text, el("span", { class: "grow" }), button || null); }
function plus(title, form) { return el("button", { class: "side-icon", title, "aria-label": title, onclick: () => { form.hidden = !form.hidden; const first = form.querySelector("input"); if (first && !form.hidden) first.focus(); } }, "+"); }

// ---------------------------------------------------------------------------
// the server, opened: its sections in the middle and on the bar, as an app's.
// Someone who isn't one of the server's admins sees them, and changes nothing.

const orgSectionNames = { overview: "Overview", vault: "Vault", backups: "Backups", firecrawl: "Firecrawl", devcost: "Developer cost", chat: "Chat", users: "Users", admins: "Admins", policy: "Budgets and approval", keys: "Keys", templates: "Templates", data: "Data", models: "Models", slack: "Slack", walls: "Wall screens" };
for (const chip of document.querySelectorAll("#org-sections [data-org-section]")) {
  chip.addEventListener("click", () => openOrg(chip.dataset.orgSection));
}

function openOrg(section) {
  if (!state || !state.org) return;
  const was = orgOpen();
  orgSection = orgSectionNames[section] ? section : "overview";
  for (const chip of document.querySelectorAll("#org-sections [data-org-section]")) chip.setAttribute("aria-pressed", String(chip.dataset.orgSection === orgSection));
  if (orgSection === "policy") { policyEdited = false; policyText = false; policyDraft = null; }
  setMiddle(":org");
  if (narrow()) { panes.left.open = false; keepPanes(); renderPanes(); }
  if (!was) moved();
  if (orgSection === "policy") renderPolicy(); else renderOrgSection();
  if (orgSection === "vault") { vaultHistory = null; refreshVault(); }
  else if (orgSection === "backups") refreshBackups();
  else if (orgSection === "firecrawl") refreshFirecrawl();
  else if (orgSection === "devcost") refreshDevCostAdmin();
  else if (orgSection === "chat") refreshChatAdmin();
  else if (orgSection !== "overview" || !orgSettings) refreshOrgSettings();
}

function orgHead() {
  const o = state.org;
  return el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, "The server"),
    el("span", { class: "pill " + (o.up ? "open" : "closed") }, el("span", { class: "dot " + (o.up ? "idle" : "bad"), "aria-hidden": "true" }), o.up ? "runs" : "does not answer"),
    el("span", { class: "muted" }, orgSection === "overview" ? (o.owner ? "owned by " + o.owner : "") : orgSectionNames[orgSection]));
}
const orgCanChange = () => !!(state && state.me && state.me.org);
function orgReadOnlyNote() {
  return orgCanChange() ? null : el("p", { class: "note muted small" }, "You can see the server. Only its owner and admins can change it.");
}

function renderOrgSection() {
  if (!orgOpen() || orgSection === "policy") return;
  const box = $("orgview");
  const parts = [orgHead()];
  const note = orgReadOnlyNote();
  if (note) parts.push(note);
  const s = orgSettings;
  if (orgSection === "overview") parts.push(...orgOverview(s));
  else if (orgSection === "vault") parts.push(vaultBlock(true));
  else if (orgSection === "backups") parts.push(...backupsBlock());
  else if (orgSection === "firecrawl") parts.push(...firecrawlBlock());
  else if (orgSection === "devcost") parts.push(...devCostBlock());
  else if (orgSection === "chat") parts.push(...chatBlock());
  else if (!s) parts.push(el("p", { class: "muted" }, "…"));
  else {
    const build = { users: orgUsers, admins: orgAdmins, keys: orgKeys, templates: orgTemplates, data: orgData, models: orgModels, slack: orgSlack, walls: orgWalls }[orgSection];
    parts.push(...build(s));
    if ((s.problems || []).length) parts.push(el("p", { class: "warn small" }, s.problems.join(" · ")));
  }
  box.replaceChildren(...parts);
}

function orgStats(o) {
  const stats = el("div", { class: "org-stats pad" });
  const stat = (n, label, view, warn) => el("button", { class: "org-stat" + (warn ? " warn" : ""), "data-nav": "", onclick: (e) => { e.stopPropagation(); if (!orgOpen()) openOrg(""); showView(view); } }, el("strong", {}, n), el("span", { class: "muted small" }, label));
  stats.append(stat(o.waiting, o.waiting === 1 ? "request waits" : "requests wait", "requests", o.waiting > 0),
    stat(o.running, (o.running === 1 ? "machine runs" : "machines run") + (o.running ? ", " + dollars(o.rate_per_hour) + "/h" : ""), "running"),
    stat(dollars(o.today), "today", "spend"),
    stat(dollars(o.month), "this month" + (o.month_budget ? " of " + dollars(o.month_budget) : ""), "spend", o.month_budget && o.month > o.month_budget));
  if (o.incidents) stats.append(stat(o.incidents, o.incidents === 1 ? "incident" : "incidents", "incidents", true));
  return stats;
}

function orgOverview(s) {
  const o = state.org;
  const parts = [];
  if (o.no_owner) parts.push(el("p", { class: "warn" }, "The server has no owner yet. On the machine, run ", el("code", {}, "hi server owner <Slack member ID> --email <address>")));
  if (o.up) parts.push(el("div", { class: "card-box org-card" }, orgStats(o)));
  // In cards, as an app's Overview.
  const cards = el("div", { class: "admin-cards" });
  parts.push(cards);
  cards.append(card("The server", orgServerBlock(s)));
  if (s && s.net) cards.append(card("Network", orgNetBlock(s.net)));
  const apps = (state.apps || []).filter((a) => !a.error);
  if (apps.length) {
    const t = el("table", { class: "people-matrix spend-table" });
    t.append(el("tr", {}, el("th", {}, "App"), el("th", {}, "Models this month")));
    let total = 0;
    for (const a of [...apps].sort((x, y) => (y.month_usd || 0) - (x.month_usd || 0))) {
      total += a.month_usd || 0;
      t.append(el("tr", {}, el("th", { scope: "row" }, el("button", { class: "link-button", onclick: async () => { await openView(a.name); showSection("spend"); } }, a.name)), el("td", {}, dollars(a.month_usd))));
    }
    t.append(el("tr", {}, el("th", { scope: "row" }, "All"), el("td", {}, el("strong", {}, dollars(total)))));
    cards.append(wide(card("Model spend", el("div", { class: "matrix-scroll" }, t))));
  }
  if (state.org_apart) parts.push(el("p", { class: "muted small" }, "This machine also runs apps. The machine admins manage the apps. The server owner and admins (in Admins) manage the server."));
  return parts;
}

// The server's NetBird peer (hi_server_peer.md): where devices reach it,
// its old addresses during a move, and, for its owner, moving it to
// another network. The machine stays where it is.
function orgNetBlock(n) {
  const owns = orgCanChange() && !!(state.me && state.me.owner);
  const block = el("div", { class: "machine-block" });
  const p = n.peer;
  const move = inlineForm([
    { name: "key", type: "password", placeholder: "Setup key from the NetBird dashboard (Setup Keys)", required: true },
    { name: "url", placeholder: "Management server, if not the NetBird cloud, for example https://netbird.example.com" },
    { name: "name", placeholder: "Peer name (optional, default " + ((p && p.name) || "<machine>-server") + ")", max: "63", pattern: "[a-z0-9]([a-z0-9\\-]*[a-z0-9])?" },
  ], async (v) => {
    toast("Joining the network. This can take up to 90 seconds…", true);
    const answer = await orgDo({ what: "net", action: "join", key: v.key, url: v.url, name: v.name }, "");
    if (answer === null) return false;
    if (answer.text) toast(answer.text, true);
  }, p ? "Move" : "Join");
  if (!p) {
    block.append(el("p", { class: "small" }, n.listen ? "The server uses the NetBird address of this machine, " : "The server has no NetBird address yet", n.listen ? el("code", {}, n.listen) : null,
      n.listen ? ". If the machine moves, the server moves with it." : "."),
      el("p", { class: "muted small" }, "With its own NetBird peer, the server can move to another network without the machine. It can also have its own access policies."));
    if (owns) block.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { move.hidden = !move.hidden; } }, "Give the server its own peer…")), move);
    return block;
  }
  block.append(el("p", { class: "incident-head" }, el("span", { class: "dot " + (p.connected ? "idle" : "bad"), "aria-hidden": "true" }),
    "On NetBird as ", el("code", {}, p.fqdn || p.name), p.address ? " (" + p.address + ")" : "", ", at " + (p.network || "NetBird") + "."));
  if (!p.connected) block.append(el("p", { class: "warn small" }, "The peer is not on its network" + (p.problem ? ": " + p.problem : "") + ". Devices can reach the server again when the peer is back."));
  const old = [];
  if (n.old) old.push(el("p", { class: "small" }, "The server also answers as ", el("code", {}, n.old.fqdn || n.old.name), ". This is the old peer from before the move. It answers until all devices move to the new address, or until " + new Date(n.old.until).toLocaleDateString() + "."));
  if (n.listen) old.push(el("p", { class: "small" }, "The server also answers at ", el("code", {}, n.listen), ". This is the NetBird address of this machine, from before the server had its own peer."));
  if (old.length) {
    block.append(...old);
    const recent = (n.old_devices || []).filter((d) => Date.now() - new Date(d.last).getTime() < 24 * 3600 * 1000);
    block.append(el("p", { class: "muted small" }, recent.length ? "Devices that used the old address in the last day: " + recent.map((d) => d.user + " on " + d.hostname).join(", ") + ". hi tells these devices the new address, and they move to it." : "No device used the old address in the last day."));
    if (owns) block.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => {
      if (await ask({ title: "Stop answering at the old addresses?", text: recent.length ? "Devices that did not move yet must join again at the new address, with hi server join " + n.join + ". They stay the same devices." : "All devices moved, or no device used the old address in the last day.", ok: "Stop" })) { const answer = await orgDo({ what: "net", action: "forget-old" }, ""); if (answer && answer.text) toast(answer.text); }
    } }, "Forget the old address")));
  }
  if (n.page) block.append(el("p", { class: "small" }, "The admin page is also at ", el("code", {}, "http://" + (n.join || p.name) + ":1984/"), "."));
  block.append(el("p", { class: "muted small" }, "Ask your IT team for these NetBird policies. Devices can reach ", el("code", {}, n.join || p.name), " on TCP 7373.", n.page ? " Admins can reach it on TCP 1984." : "", " The peer can reach the team machines on the ports that serve their models."));
  if (owns && !n.old) block.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { move.hidden = !move.hidden; } }, "Move to another network…")), move);
  return block;
}

function orgServerBlock(s) {
  const o = state.org;
  const block = el("div", { class: "machine-block" });
  block.append(el("p", { class: "incident-head" }, el("span", { class: "dot " + (o.up ? "idle" : "bad"), "aria-hidden": "true" }), o.up ? "The server runs." : "The server does not answer."));
  if (o.error) block.append(el("p", { class: "error small" }, o.error));
  const join = (s && s.net && s.net.join) || (s && s.listen);
  if (join) block.append(el("p", { class: "muted small" }, "To join a device, run ", el("code", {}, "hi server join " + join)));
  const actions = el("div", { class: "data-actions" });
  if (o.service === "user") {
    block.append(el("p", { class: "muted small" }, "The server runs as a user service, hi-server.service, next to this page."));
    actions.append(el("button", { class: "small", onclick: async () => {
      const ok = await ask({ title: "Restart the server?", text: "The server stops for about one second. Machines continue to run, and requests wait.", ok: "Restart" });
      if (ok) orgDo({ what: "restart" }, "The server restarted.");
    } }, o.up ? "Restart" : "Start"));
  } else if (o.service === "system") {
    block.append(el("p", { class: "warn small" }, "The server runs as a system service, so this page cannot restart it. The guide (Manage compute, A server from before hi 2.6.203) says how to make it a user service."));
  } else {
    block.append(el("p", { class: "warn small" }, "No service runs the server. To make one, run ", el("code", {}, "hi server init"), " on the machine."));
  }
  actions.append(el("button", { class: "small", "data-nav": "", onclick: () => showView("logs") }, "Logs"));
  block.append(actions);
  return block;
}

// Users: the server's users, their groups and devices.
function orgUsers(s) {
  const users = s.users || [];
  const search = el("input", { type: "search", placeholder: "Find someone", "aria-label": "Find someone", autocomplete: "off", "data-nav": "" });
  const list = el("ul", { class: "list people-list" });
  const show = () => {
    const query = search.value.trim().toLowerCase();
    const shownUsers = users.filter((u) => !query || u.name.includes(query) || (u.group || "").includes(query));
    list.replaceChildren();
    if (!users.length) list.append(el("li", { class: "empty" }, "No users yet. A device asks to join with hi server join. The request shows in Requests."));
    else if (!shownUsers.length) list.append(el("li", { class: "empty" }, "Nobody matches."));
    for (const u of shownUsers) {
      const devices = (u.devices || []).map((d) => d.hostname + (d.last_seen && new Date(d.last_seen).getTime() > 0 ? " (" + ago(d.last_seen) + ")" : ""));
      list.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, u.name), " ", el("span", { class: "muted small" }, (u.group || "no group") + (u.kind === "agent" ? " · agent of " + u.owner : u.kind === "viewer" ? " · viewer" : "")),
        el("span", { class: "muted small block" }, devices.length ? devices.join(", ") : "no devices")),
        el("span", { class: "actions" }, el("button", { class: "danger", onclick: async () => {
          const ok = await ask({ title: "Remove " + u.name + "?", text: "The user and their " + (u.devices || []).length + " devices leave the server. Nothing new starts for them. Machines that run now continue until someone stops them in Running. Type the user name to continue.", ok: "Remove", typed: u.name });
          if (ok) orgDo({ what: "user", action: "remove", name: u.name }, u.name + " has left the server.");
        } }, "Remove"))));
    }
  };
  search.addEventListener("input", show);
  show();
  const add = inlineForm([
    { name: "name", placeholder: "Their hi user name, for example olga", required: true, max: "32", pattern: "[a-z0-9._\\-]+" },
    { name: "group", placeholder: "Their group, for example staff", required: true, max: "32", list: "org-groups" },
    { name: "key", placeholder: "Device key, from hi server key on the device (optional)" },
  ], async (v) => ((await orgDo({ what: "user", action: "add", name: v.name, group: v.group, key: v.key }, v.name + " is on the server.")) === null ? false : undefined), "Add");
  $("org-groups").replaceChildren(...((org && org.groups) || []).map((g) => el("option", { value: g })));
  return [el("p", { class: "purpose" }, "Users ask the server for compute from their devices and agents. Each user is in a group. The policy sets limits for each group. Users are not the people of an app (People), and not admins of this page."),
    heading("Users", plus("Add a user", add)), add, el("div", { class: "logs-tools" }, search), list];
}

// Admins: the owner, and the admins, who approve and run the server.
function orgAdmins(s) {
  const owner = s.people.owner;
  const owns = !!(state.me && state.me.owner);
  const parts = [el("p", { class: "purpose" }, "The owner and admins approve requests, in Slack and here. They change the users, policy and keys of the server. " +
    (state.org_apart ? "They sign in to this page to manage the server. The machine admins (Machine) manage the apps." : "On this machine, they are also admins of this page."))];
  const handOn = inlineForm([
    { name: "slack", placeholder: "Slack member ID of the new owner", required: true, max: "20" },
    { name: "email", type: "email", placeholder: "Their email", required: true },
    { name: "name", placeholder: "Their hi user name (if empty, hi uses their email)", max: "32" },
  ], (v) => orgDo({ what: "owner", slack: v.slack, email: v.email, name: v.name }, "The server has a new owner."), "Change owner");
  parts.push(heading("Owner"));
  if (!owner) parts.push(el("p", { class: "warn small" }, "The server has no owner yet. On the machine, run ", el("code", {}, "hi server owner <Slack member ID> --email <address>")));
  else {
    parts.push(el("div", { class: "machine-block" }, el("p", {}, el("strong", {}, owner.name), " ", el("span", { class: "muted small" }, "Slack " + owner.slack + (owner.email ? " · " + owner.email : ""))),
      owns ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { handOn.hidden = !handOn.hidden; } }, "Change owner…")) : null));
    parts.push(handOn);
  }
  const add = inlineForm([
    { name: "name", placeholder: "Their hi user name, for example olga", required: true, max: "32" },
    { name: "slack", placeholder: "Their Slack member ID", required: true, max: "20" },
    { name: "email", type: "email", placeholder: "Their email (optional)" },
  ], async (v) => {
    const answer = await orgDo({ what: "admins", action: "add", name: v.name, slack: v.slack, email: v.email });
    if (answer === null) return false;
    if (answer.link) showLink(v.name + " is an admin of the server", answer.text, answer.link); else toast(answer.text || "Done.");
  }, "Add");
  parts.push(heading("Admins", owns ? plus("Add an admin of the server", add) : null), add);
  const list = el("ul", { class: "list admins-list" });
  for (const a of s.people.admins || []) {
    list.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, a.name), el("span", { class: "muted small block" }, "Slack " + a.slack + (a.email ? " · " + a.email : "") + (a.by ? " · added by " + a.by : ""))),
      owns ? el("span", { class: "actions" }, el("button", { class: "danger", onclick: async () => {
        if (await ask({ title: "Remove " + a.name + " from the server admins?", text: "They cannot approve requests or change the server after this." + (state.org_apart ? " If they are a machine admin, they still manage the machine." : " Their links to this page stop working."), ok: "Remove" })) {
          const answer = await orgDo({ what: "admins", action: "remove", name: a.slack });
          if (answer) toast(answer.text || "Done.");
        }
      } }, "Remove")) : null));
  }
  if (!(s.people.admins || []).length) list.append(el("li", { class: "plain muted small" }, "No admins other than the owner."));
  parts.push(list);
  const approvers = Object.entries(s.approvers || {}).sort((a, b) => a[1].localeCompare(b[1]));
  if (approvers.length) parts.push(el("p", { class: "muted small" }, "Approvers in Slack: " + approvers.map(([id, name]) => name).join(", ") + ". To add a person who only approves, run ", el("code", {}, "hi server approvers add"), "."));
  return parts;
}

// Keys: the providers' and the server's OpenRouter key, set or not, never shown.
function orgKeys(s) {
  // The NetBird setup key the machine's apps join with.
  const nbForm = inlineForm([{ name: "key", type: "password", placeholder: "NetBird setup key", required: true }],
    (v) => orgDo({ what: "netbird", action: "set", key: v.key }, "hi keeps the key. New apps join NetBird with it."), "Save");
  const nbParts = [heading("NetBird for apps"),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "New apps join your NetBird network with this key. You do not need a key for each app."),
      el("li", {}, "In the NetBird dashboard, go to Setup Keys. Make a reusable key, for as many apps as you need, or unlimited. Do not make it ephemeral."),
      el("li", {}, "Give it an auto-group, for example hi-apps. Your NetBird policies use that group."),
      el("li", {}, "An app can still use another key, for another NetBird network.")),
    el("div", { class: "machine-block" }, el("p", {}, el("span", { class: s.netbird ? "" : "warn" }, s.netbird ? "Set. hi never shows the key again." : "Not set. Each app needs a key of its own.")),
      el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { nbForm.hidden = !nbForm.hidden; } }, s.netbird ? "Replace…" : "Set…"),
        s.netbird ? el("button", { class: "small danger", onclick: async () => { if (await ask({ title: "Remove the NetBird key for apps?", text: "Apps on NetBird stay there. New apps need a key of their own.", ok: "Remove" })) orgDo({ what: "netbird", action: "remove" }, "hi removed the key."); } }, "Remove") : null)),
    nbForm];
  const parts = [...nbParts, heading("Compute providers"), el("p", { class: "muted small" }, "The server uses these keys to start machines. hi checks each key with the provider before it keeps it. hi never shows a key again.")];
  const list = el("ul", { class: "list" });
  for (const p of s.providers || []) {
    const form = inlineForm([{ name: "key", type: "password", placeholder: "API key for " + p.name, required: true }], (v) => orgDo({ what: "provider", action: "set", name: p.name, key: v.key }, "hi saved the key for " + p.name + "."), "Check and save");
    list.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, p.name), " ", el("span", { class: p.set ? "muted small" : "warn small" }, p.set ? "set" : "not set")),
      el("span", { class: "actions" }, el("button", { onclick: () => { form.hidden = !form.hidden; } }, p.set ? "Replace" : "Set"),
        p.set ? el("button", { class: "danger", onclick: async () => { if (await ask({ title: "Remove the key for " + p.name + "?", text: "Nothing new starts on " + p.name + ". Machines that run there now continue, and stop at their usual time.", ok: "Remove" })) orgDo({ what: "provider", action: "remove", name: p.name }, "hi removed the key for " + p.name + "."); } }, "Remove") : null)));
    list.append(el("li", { class: "plain" }, form));
  }
  parts.push(list);
  const ai = s.ai || {};
  parts.push(heading("Models for hi q"), el("p", { class: "muted small" }, "On the server devices, hi q sends model requests through the server. The server uses its own key."));
  const aiBlock = el("div", { class: "machine-block" });
  aiBlock.append(el("p", {}, ai.has_key ? (ai.on ? "On" : "Off") : "No key yet", ai.model ? el("span", { class: "muted small" }, " · " + ai.model + (ai.url ? " at " + shown(ai.url).replace(/^https?:\/\//, "") : "")) : null));
  if (ai.usage) aiBlock.append(el("p", { class: "muted small" }, "This month: " + ai.usage));
  const aiForm = inlineForm([
    { name: "key", type: "password", placeholder: ai.has_key ? "New OpenRouter key (leave empty to keep the current key)" : "OpenRouter key", required: !ai.has_key },
    { name: "model", placeholder: "Default model", value: ai.model || "" },
  ], (v) => orgDo({ what: "ai", action: "set", key: v.key, model: v.model }, "hi checked and saved it. hi q uses it now."), "Check and save");
  const aiActions = el("div", { class: "data-actions" });
  aiBlock.append(aiActions);
  aiActions.append(el("button", { class: "small", onclick: () => { aiForm.hidden = !aiForm.hidden; } }, ai.has_key ? "Change…" : "Set the key…"));
  if (ai.has_key) {
    aiActions.append(el("button", { class: "small", onclick: () => orgDo({ what: "ai", action: ai.on ? "off" : "on" }, ai.on ? "Turned off." : "Turned on.") }, ai.on ? "Turn off" : "Turn on"));
    aiActions.append(el("button", { class: "small danger", onclick: async () => { if (await ask({ title: "Remove the OpenRouter key?", text: "hi q on the server devices cannot send model requests through the server after this.", ok: "Remove" })) orgDo({ what: "ai", action: "remove" }, "hi removed the key."); } }, "Remove the key"));
  }
  parts.push(aiBlock, aiForm);
  parts.push(el("p", { class: "muted small" }, "The keys of this machine, for its apps, are in Keys on the left."));
  return parts;
}

function orgTemplates(s) {
  const tForm = inlineForm([
    { name: "name", placeholder: "Name, for example team", required: true, max: "32" },
    { name: "url", placeholder: "Git URL, https://…", required: true },
    { name: "ref", placeholder: "Branch or tag (optional)" },
    { name: "token", type: "password", placeholder: "Read token, if the repository is private (hi never shows it)" },
  ], (v) => orgDo({ what: "template", action: "add", name: v.name, url: v.url, ref: v.ref, token: v.token }, "The server now serves the templates of " + v.name + "."), "Add");
  const templates = el("ul", { class: "list" });
  for (const t of s.templates || []) {
    templates.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, t.name), el("span", { class: "muted small block" }, shown(t.url) + (t.ref ? " @ " + t.ref : "")),
      el("span", { class: "muted small block" }, (t.layers || []).length + " templates, " + (t.skills || []).length + " skills" + (t.commit ? " · " + t.commit.slice(0, 7) : "") + (t.fetched ? " · " + ago(t.fetched) : "")),
      t.problem ? el("span", { class: "warn small block" }, t.problem) : null),
      el("span", { class: "actions" }, el("button", { onclick: () => orgDo({ what: "template", action: "sync", name: t.name }, "Fetched " + t.name + ".") }, "Sync"),
        el("button", { class: "danger", onclick: async () => { if (await ask({ title: "Stop serving " + t.name + "?", text: "Devices cannot see its templates and skills after this. Projects made from them do not change.", ok: "Stop serving" })) orgDo({ what: "template", action: "remove", name: t.name }, "Stopped serving " + t.name + "."); } }, "Remove"))));
  }
  if (!(s.templates || []).length) templates.append(el("li", { class: "plain muted small" }, "None. hi init offers only the built-in templates."));
  return [el("p", { class: "purpose" }, "Repositories of templates and skills. hi init offers them on the server devices."), heading("Templates", plus("Add a template repository", tForm)), tForm, templates];
}

function orgData(s) {
  const dForm = inlineForm([
    { name: "orgs", placeholder: "Hugging Face organizations, with spaces between them", required: true },
    { name: "token", type: "password", placeholder: "Hugging Face read token (hi never shows it)", required: true },
  ], (v) => orgDo({ what: "data", action: "add", orgs: v.orgs.split(/[\s,]+/).filter(Boolean), token: v.token }, "The server now serves their data."), "Add");
  const data = el("ul", { class: "list" });
  for (const d of s.data || []) {
    data.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, d.org),
      el("span", { class: "muted small block" }, d.datasets + " datasets, " + d.models + " models, " + d.buckets + " buckets" + (d.account ? " · as " + d.account + (d.role ? " (" + d.role + ")" : "") : "")),
      d.problem ? el("span", { class: "warn small block" }, d.problem) : null),
      el("span", { class: "actions" }, el("button", { onclick: () => orgDo({ what: "data", action: "test", name: d.org }, "Checked " + d.org + ".") }, "Test"),
        el("button", { class: "danger", onclick: async () => { if (await ask({ title: "Stop serving " + d.org + "?", text: "hi data cannot reach its datasets and models after this. hi deletes its token.", ok: "Stop serving" })) orgDo({ what: "data", action: "remove", name: d.org }, "Stopped serving " + d.org + "."); } }, "Remove"))));
  }
  if (!(s.data || []).length) data.append(el("li", { class: "plain muted small" }, "None."));
  return [el("p", { class: "purpose" }, "Hugging Face organizations. On the server devices, hi data can reach their datasets and models."), heading("Data", plus("Serve a Hugging Face organization", dForm)), dForm, data];
}

function orgModels(s) {
  const served = el("ul", { class: "list" });
  const list = (s.ai && s.ai.served_list) || [];
  for (const m of list) {
    served.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, m.name), el("span", { class: "muted small block" }, (m.model || "") + (m.user ? " · " + m.user : "") + (m.host ? " on " + m.host : "") + " · " + (m.state && m.state !== "approved" ? m.state : m.up ? "up" : "stopped"))),
      el("span", { class: "actions" }, el("button", { class: "danger", onclick: async () => { if (await ask({ title: "Stop sending requests to " + m.name + "?", text: "hi q stops sending server requests to this model. The machine continues to serve it.", ok: "Stop" })) orgDo({ what: "served", name: m.name }, "Stopped sending requests to " + m.name + "."); } }, "Remove"))));
  }
  if (!list.length) served.append(el("li", { class: "plain muted small" }, "None. To add one, run hi serve llm --org on a machine."));
  return [...hiModelsSection(s.hi_models), el("h2", {}, "Served on team machines"), el("p", { class: "purpose" }, "Models that team machines serve. hi q sends server requests to these models."), served];
}

// The models hi itself picks on OpenRouter (server_models.go): each part's
// model and thinking, and each app's memory. What's typed lives in
// hiModelDraft, so the page drawing again keeps it.
const hiModelDraft = {};
function thinkingWords(t) { return t ? t : "the model's own"; }
function hiModelRow(key, current, thinkings, can, save) {
  const draft = hiModelDraft[key] || (hiModelDraft[key] = { model: current.model, thinking: current.thinking || "", provider: current.provider || "", on: current.on || "" });
  const model = input({ value: draft.model, placeholder: "provider/model", "aria-label": "Model", disabled: !can });
  model.addEventListener("input", () => { draft.model = model.value; });
  model.addEventListener("change", () => { draft.model = model.value; });
  const thinking = el("select", { "aria-label": "Thinking", disabled: !can });
  for (const t of thinkings) thinking.append(el("option", { value: t, selected: draft.thinking === t }, "Thinking: " + thinkingWords(t)));
  thinking.addEventListener("change", () => { draft.thinking = thinking.value; });
  // A pinned part (the page reader) goes to one provider only.
  const provider = current.pinned ? input({ value: draft.provider, placeholder: "Any provider", "aria-label": "Provider", disabled: !can, class: "hi-model-provider" }) : null;
  if (provider) provider.addEventListener("input", () => { draft.provider = provider.value; });
  // A part that can run on an endpoint (the Pages part): where it runs.
  // On an endpoint, the model above is where its calls go when it is down.
  let runsOn = null;
  if (current.ons && (current.ons.length || current.on)) {
    runsOn = el("select", { "aria-label": "Runs on", disabled: !can, class: "hi-model-on" });
    runsOn.append(el("option", { value: "", selected: !draft.on }, "Runs on OpenRouter"));
    for (const o of current.ons) runsOn.append(el("option", { value: o, selected: draft.on === o }, "Runs on " + o));
    runsOn.addEventListener("change", () => { draft.on = runsOn.value; });
  }
  const button = el("button", { type: "button", class: "small", disabled: !can, onclick: async () => {
    button.disabled = true;
    const a = await save(model.value.trim(), thinking.value, provider ? provider.value.trim() : "", runsOn ? runsOn.value : "");
    button.disabled = false;
    if (a) { delete hiModelDraft[key]; toast(a.text || "Saved.", true); }
  } }, "Save");
  return el("div", { class: "hi-model-row" }, runsOn, modelSearch(model, "", () => "openrouter"), thinking, provider, button);
}

// The org's own model servers (server_endpoints.go): each with its URL,
// its shared key's name (never the key), how many calls this machine
// sends it at once, its models and which read pictures, and how it is
// doing here.
function endpointsSection(hm, can) {
  const list = hm.endpoints || [];
  const shared = hm.shared || [];
  const keys = el("datalist", { id: "endpoint-shared-keys" }, ...shared.map((k) => el("option", { value: k })));
  const addForm = inlineForm([
    { name: "name", placeholder: "Name, for example dgx", required: true, max: "31", pattern: "[a-z][a-z0-9\\-]{1,30}" },
    { name: "url", placeholder: "URL, for example http://inference.corp.example:4000/v1", required: true },
    { name: "shared", placeholder: "Shared key in the vault, for example local-inference", required: true, list: "endpoint-shared-keys" },
    { name: "at_once", type: "number", placeholder: "At most at once (8)" },
  ], (v) => orgDo({ what: "hi_models", action: "endpoint", name: v.name, url: v.url, shared: v.shared, at_once: parseInt(v.at_once || "0", 10) || 0 }).then((r) => { if (r) toast(r.text || "Saved.", true); return r; }), "Add");
  const parts = [heading("Endpoints", can ? plus("Add an endpoint", addForm) : null), keys, addForm,
    el("p", { class: "purpose" }, "Model servers your organization runs, for example a DGX farm. The Pages part can run on one.")];
  if (!list.length) parts.push(el("p", { class: "muted small" }, "None. The parts run on OpenRouter."));
  for (const e of list) {
    const state = e.down ? el("span", { class: "warn" }, "Down" + (e.error ? ": " + e.error : "") + ". hi sends its calls to OpenRouter, and tries it again every 2 minutes.")
      : el("span", {}, "Up" + (e.last_down ? ", last down " + ago(e.last_down) : ""));
    const block = el("div", { class: "machine-block hi-model" },
      el("strong", {}, e.name), " ", el("span", { class: "muted small" }, shown(e.url)),
      el("p", { class: "small" }, state),
      e.key_refused ? el("p", { class: "warn small" }, "It refused the key. Calls fail until the key in shared/" + e.shared + " is right.") : null,
      e.no_key ? el("p", { class: "warn small" }, "The vault has no shared key " + e.shared + ". Add it in Vault, then Shared keys.") : null,
      el("p", { class: "muted small" }, "Key: shared/" + e.shared + " · At most " + e.at_once + " at once from this machine · " + e.in_use + " in use now" +
        (e.pages ? " · A page took " + e.page_seconds.toFixed(1) + " s on average, over " + e.pages + " pages" : "")));
    const models = el("ul", { class: "list" });
    for (const m of e.models || []) {
      const isForm = inlineForm([{ name: "is", placeholder: "OpenRouter model, for example qwen/qwen4-35b-a3b", value: m.is || "" }],
        (v) => orgDo({ what: "hi_models", action: "endpoint-model", name: e.name, id: m.id, model: v.is }).then((r) => { if (r) toast(r.text || "Saved.", true); return r; }), "Save");
      const tested = !m.tested ? "Not tested" : m.pictures ? "Reads pictures (test page in " + m.seconds.toFixed(1) + " s)" : (m.problem || "Didn't read the test page");
      models.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, e.name + "/" + m.id),
        el("span", { class: "muted small block" }, (m.is ? "Is " + m.is + " on OpenRouter" : "No OpenRouter model: its calls fail when " + e.name + " is down") + " · " + tested)),
        can ? el("span", { class: "actions" }, el("button", { class: "small", onclick: () => { isForm.hidden = !isForm.hidden; } }, "Change…")) : null));
      models.append(el("li", { class: "plain" }, isForm));
    }
    block.append(models);
    if (can) {
      const changeForm = inlineForm([
        { name: "url", placeholder: "URL", required: true, value: e.url },
        { name: "shared", placeholder: "Shared key in the vault", required: true, value: e.shared, list: "endpoint-shared-keys" },
        { name: "at_once", type: "number", placeholder: "At most at once (8)", value: String(e.at_once) },
      ], (v) => orgDo({ what: "hi_models", action: "endpoint", name: e.name, url: v.url, shared: v.shared, at_once: parseInt(v.at_once || "0", 10) || 0 }).then((r) => { if (r) toast(r.text || "Saved.", true); return r; }), "Save");
      const test = el("button", { class: "small", onclick: async () => {
        test.disabled = true; test.textContent = "Testing…";
        const r = await orgDo({ what: "hi_models", action: "endpoint-test", name: e.name });
        test.disabled = false; test.textContent = "Test";
        if (r) toast(r.text || "Tested.", true);
      } }, "Test");
      block.append(el("div", { class: "data-actions" }, test,
        el("button", { class: "small", onclick: () => { changeForm.hidden = !changeForm.hidden; } }, "Change…"),
        el("button", { class: "small danger", onclick: async () => { if (await ask({ title: "Remove " + e.name + "?", text: "hi sends it no calls after this. A part that runs on it must move to OpenRouter first.", ok: "Remove" })) orgDo({ what: "hi_models", action: "endpoint-remove", name: e.name }, "Removed " + e.name + "."); } }, "Remove")), changeForm);
    }
    parts.push(block);
  }
  parts.push(el("ul", { class: "muted small how-list" },
    el("li", {}, "A page read on an endpoint costs nothing. The document goes only to that endpoint, unless it is down."),
    el("li", {}, "When the endpoint is down, hi uses the OpenRouter model of the part. It tries the endpoint again after 2 minutes, and the ops channel hears when it is down and back."),
    el("li", {}, "hi sends an endpoint at most the calls it allows at once, for all apps on this machine. Pages go first."),
    el("li", {}, "The key is a shared key in the vault. hi never shows it."),
    el("li", {}, "Test sends each model a test page, to see which read pictures. The Pages part can run only on one that does.")));
  return parts;
}
function hiModelsSection(hm) {
  if (!hm) return [];
  const can = orgCanChange();
  // First, the models of the apps' developers (app_devmodels.go).
  const dev = [];
  if (hm.pickers) {
    dev.push(el("h2", {}, "Dev page chat: models and effort"),
      el("p", { class: "muted small" }, "What the picker beside the dev page chat's message box shows, for every app. Fable and Astra use the plans' limits fastest."));
    for (const p of hm.pickers) {
      p.reset_models = p.show_models.join(",") !== (p.default_models || []).join(",") ? "Use hi's default" : "";
      p.reset_efforts = p.show_efforts.join(",") !== (p.default_efforts || []).join(",") ? "Use hi's default" : "";
      dev.push(...devPickerCard(p,
        (agent, kind, models) => orgDo({ what: "hi_models", action: "dev", agent, kind, models }),
        (agent, kind) => orgDo({ what: "hi_models", action: "dev", agent, kind, models: null }), !can));
      if (p.apps && p.apps.length) dev.push(el("p", { class: "muted small" }, "Apps with their own " + p.name + " list: " + p.apps.join(", ") + "."));
    }
    dev.push(el("ul", { class: "muted small how-list" },
      el("li", {}, "To show more for one app, open the app, then Agents."),
      el("li", {}, "Each new Claude task starts on the model and effort of the app's coder, on Agents."),
      el("li", {}, "/model in the Terminal is not limited.")));
  }
  const parts = [el("h2", {}, "Models hi uses"), el("p", { class: "purpose" }, "The models hi picks itself on OpenRouter, for every app on this machine. Thinking is how much the model thinks before it answers. More thinking costs more.")];
  for (const p of hm.parts) {
    const isDefault = p.model === p.default && (p.thinking || "") === (p.default_thinking || "") && (p.provider || "") === (p.default_provider || "");
    const onProvider = (pr) => pr ? ", on " + pr : "";
    parts.push(el("div", { class: "machine-block hi-model" },
      el("strong", {}, p.name), el("p", { class: "muted small" }, p.what),
      p.on ? el("p", { class: "small" }, "Runs on " + p.on + ", at no cost. The model below is for when it is down.") : null,
      hiModelRow("part:" + p.id, p, hm.thinkings, can, (model, thinking, provider, on) => orgDo({ what: "hi_models", action: "part", name: p.id, model, thinking, provider, on })),
      el("p", { class: "muted small" }, isDefault ? "hi's default." : "hi's default is " + p.default + ", thinking " + thinkingWords(p.default_thinking) + onProvider(p.default_provider) + ".",
        !isDefault && can ? " " : null, !isDefault && can ? el("button", { type: "button", class: "link-button small", onclick: () => { delete hiModelDraft["part:" + p.id]; orgDo({ what: "hi_models", action: "part", name: p.id, model: p.default, thinking: p.default_thinking, provider: p.default_provider || "", on: p.on || "" }); } }, " Use hi's default") : null)));
  }
  if (hm.apps.length) {
    const t = el("table", { class: "people-matrix hi-model-apps" });
    t.append(el("tr", {}, el("th", {}, "App"), el("th", {}, "Memory model"), el("th", {}, "")));
    for (const a of hm.apps) {
      const key = "app:" + a.name;
      const editing = !!hiModelDraft[key + ":open"];
      let cell;
      if (!a.memory) cell = el("span", { class: "muted small" }, "Memory off");
      else if (editing) cell = hiModelRow(key, a, hm.thinkings, can, (model, thinking) => orgDo({ what: "hi_models", action: "app", name: a.name, model, thinking }).then((r) => { if (r) delete hiModelDraft[key + ":open"]; return r; }));
      else cell = el("span", {}, a.model + ", thinking " + thinkingWords(a.thinking), el("span", { class: "muted small block" }, a.own ? "Its own model" : "The server's"));
      const actions = !can || !a.memory ? null : editing ? el("button", { type: "button", class: "small", onclick: () => { delete hiModelDraft[key + ":open"]; delete hiModelDraft[key]; renderOrgSection(); } }, "Cancel")
        : el("span", {}, el("button", { type: "button", class: "small", onclick: () => { hiModelDraft[key + ":open"] = true; renderOrgSection(); } }, "Change…"),
          a.own ? el("button", { type: "button", class: "small", onclick: () => orgDo({ what: "hi_models", action: "default", name: a.name }) }, "Use the server's") : null);
      t.append(el("tr", {}, el("th", { scope: "row" }, a.name), el("td", {}, cell), el("td", {}, actions)));
    }
    parts.push(el("h3", {}, "Each app's memory"), el("div", { class: "matrix-scroll" }, t));
  }
  parts.push(el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "A new memory model starts each app's memory again within a minute. What it stored stays."),
    el("li", {}, "A new Pages model reads new files. To read old files again, an app's owner uses Read again in the app's Knowledge view."),
    el("li", {}, "Provider: OpenRouter's name for it, such as deepinfra. Empty sends each page to any provider."),
    el("li", {}, "An app with its own memory model keeps it. Use the server's to follow the model above."),
    el("li", {}, "The lead and the roles of each app: the app's Agents card."),
    el("li", {}, "hi q's default model: hi server ai set --model on the machine."),
    el("li", {}, "The cost of each part is in each app's Spend."))));
  return [...dev, ...parts, ...endpointsSection(hm, can)];
}

// The server's Slack app, set up here as hi server slack setup does on the
// machine. What's typed lives in slackSetup, so the page drawing again
// every few seconds keeps it.
let slackSetup = null;

function orgSlack(s) {
  const slack = el("div", { class: "machine-block" });
  const owns = orgCanChange() && !!state.me.owner;
  const sl = s.slack || {};
  if (sl.set && sl.missing && sl.missing.length) slack.append(el("div", { class: "machine-block" },
    el("p", { class: "warn small" }, "The Slack app needs a new manifest. It lacks " + sl.missing.join(", ") + "."),
    el("ul", { class: "bullets small" },
      el("li", {}, "In Slack, open api.slack.com/apps, then the app, then App Manifest."),
      el("li", {}, "Paste the manifest below over the old one. Click Save Changes."),
      el("li", {}, "Click Reinstall to Workspace when Slack asks. The tokens stay the same.")),
    el("div", { class: "data-actions" }, el("button", { type: "button", class: "small", onclick: () => copyText(sl.manifest) }, "Copy the manifest")),
    el("details", { class: "small" }, el("summary", { class: "muted" }, "The manifest"), el("pre", { class: "job-output manifest" }, sl.manifest || ""))));
  if (sl.set) slack.append(el("p", { class: "small" }, "Each person's Home tab in Slack shows their apps, with links."),
    owns && !slackSetup ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { slackSetup = {}; renderOrgSection(); } }, "Change tokens…")) : null);
  else slack.append(el("p", { class: "warn small" }, "Slack is not set up. Approvals are only here and on the machine." + (owns ? " Set it up below." : " The server owner can set it up here, or on the machine with "), owns ? null : el("code", {}, "hi server slack setup")));
  const approvers = Object.entries(s.approvers || {}).sort((a, b) => a[1].localeCompare(b[1]));
  if (approvers.length) slack.append(el("p", { class: "muted small" }, "Approvers: " + approvers.map(([id, name]) => name).join(", ") + ". The owner and admins approve. To add a person who only approves, run ", el("code", {}, "hi server approvers add"), "."));
  const parts = [el("p", { class: "purpose" }, "The Slack app of the server. hi sends approvals and the server's incidents and warnings to its ops channel. Each app has its own channels: App Dev and App Ops."), slack];
  if (sl.set && !slackSetup) parts.push(...opsFeedSection(sl, owns));
  if (owns && (!sl.set || slackSetup)) parts.push(slackSetupForm(sl));
  return parts;
}

// The ops channel: one channel for the admins, the server's approvals and
// warnings, and the operations of every app on @hi
// (hi_slack_one_ops_channel.md). The channels to pick from are read on a
// click, and kept while the page draws again.
let opsFeedPick = null;

function opsFeedSection(sl, owns) {
  const channels = (opsFeedPick && opsFeedPick.channels) || [];
  const nameOf = (id) => { const ch = channels.find((c) => c.id === id); return ch ? (ch.private ? "🔒 " : "#") + ch.name : id; };
  const box = el("div", { class: "machine-block" });
  box.append(el("p", { class: "small" }, "The ops channel is ", el("code", {}, nameOf(sl.channel || "?")), "."),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "One channel for the admins."),
      el("li", {}, "hi sends approvals and the server's incidents and warnings here. Routine changes are not sent."),
      el("li", {}, "An app with no App Ops channel also sends its incidents and warnings here. Each is one short line with the app's name. The details are in its thread."),
      el("li", {}, "To talk to an app's lead, answer in the thread. Or start a message with @hi and the app's name."),
      el("li", {}, "To give an app its own App Ops channel: open the app, then Slack.")));
  if (owns) {
    const error = el("p", { class: "error small" }, (opsFeedPick && opsFeedPick.error) || "");
    if (!opsFeedPick || !opsFeedPick.channels) {
      const read = el("button", { type: "button", class: "small", onclick: async () => {
        read.disabled = true;
        try {
          const a = (await api("/api/org", { what: "slack", action: "check" })).answer || {};
          opsFeedPick = { channels: a.channels || [], error: a.channels ? "" : (a.channels_problem || "Slack did not list the channels.") };
        } catch (e) { if (!(e instanceof SignIn)) opsFeedPick = { channels: null, error: e.message }; }
        renderOrgSection();
      } }, "Change the ops channel…");
      box.append(el("div", { class: "data-actions" }, read), error);
    } else {
      const pick = el("select", { "aria-label": "Ops channel" }, el("option", { value: "" }, "Choose a channel"),
        ...channels.map((ch) => el("option", { value: ch.id, selected: ch.id === sl.channel }, (ch.private ? "🔒 " : "#") + ch.name)));
      const save = el("button", { type: "button", class: "primary small", onclick: async () => {
        if (!pick.value) { error.textContent = "Choose the channel. Type /invite @hi in it first."; return; }
        const a = await orgDo({ what: "slack", action: "ops", channel: pick.value });
        if (a) { toast(a.text || "The ops channel is set."); opsFeedPick = null; renderOrgSection(); }
      } }, "Save");
      box.append(field("Ops channel", pick, "Use a private channel for the admins. Type /invite @hi in it first. Apps with no App Ops channel move with it."),
        el("div", { class: "data-actions" }, save, el("button", { type: "button", class: "small", onclick: () => { opsFeedPick = null; renderOrgSection(); } }, "Cancel")), error);
    }
  }
  const apps = sl.apps || [];
  if (apps.length) box.append(el("p", { class: "small" }, el("strong", {}, "Apps on @hi: "), apps.map((a) => a.name).join(", ")));
  return [el("h2", {}, "Ops channel"), box];
}

function slackSetupForm(sl) {
  const st = slackSetup || (slackSetup = {});
  const box = el("div", { class: "new-step" });
  const bound = (attrs, key) => { const i = input(attrs); i.value = st[key] || ""; i.addEventListener("input", () => { st[key] = i.value; }); return i; };
  const app = bound({ type: "password", placeholder: sl.has_app ? "Saved. Paste a new token to change it." : "xapp-…" }, "app");
  const bot = bound({ type: "password", placeholder: sl.set ? "Saved. Paste a new token to change it." : "xoxb-…" }, "bot");
  const error = el("p", { class: "error" }, st.error || "");
  const tokens = () => ({ app_token: (st.app || "").trim(), bot_token: (st.bot || "").trim() });
  const check = el("button", { type: "button", class: (st.checked ? "" : "primary"), onclick: async () => {
    check.disabled = true; error.textContent = "";
    try {
      const a = (await api("/api/org", Object.assign({ what: "slack", action: "check" }, tokens()))).answer || {};
      Object.assign(st, { checked: true, team: a.team, user: a.user, channels: a.channels || null, problem: a.channels_problem || "", channel: st.channel || a.channel || "", error: "" });
    } catch (e) { if (!(e instanceof SignIn)) st.error = e.message; }
    renderOrgSection();
  } }, st.checked ? (st.channels ? "Read the channels again" : "Check again") : "Check the tokens");
  box.append(el("h2", {}, sl.set ? "Change the Slack app" : "Set up the Slack app"),
    el("p", {}, "The server has its own Slack app. hi writes the manifest for it. hi sends approvals, incidents and warnings to one private ops channel. Approvers act from that channel."),
    el("ol", { class: "how" },
      el("li", {}, "Click ", el("a", { class: "button-like rainbow", href: sl.manifest_url, target: "_blank", rel: "noopener noreferrer" }, "Create the Slack app ↗"), ". Slack opens with the manifest filled in. Pick the workspace, then click ", el("strong", {}, "Create"), "."),
      el("li", {}, "On the page that Slack opens, go to ", el("strong", {}, "Basic Information → App-Level Tokens"), ". Generate an app token with the connections:write scope (xapp-…)."),
      el("li", {}, "Click ", el("strong", {}, "Install to Workspace"), ", and allow it. Copy the bot token from ", el("strong", {}, "OAuth & Permissions"), " (xoxb-…)."),
      el("li", {}, "Make a private ops channel for the admins. Invite the app with ", el("code", {}, "/invite @" + (st.user || "hi")), " in the channel. Then check the tokens and pick the channel.")),
    el("details", { class: "small" }, el("summary", { class: "muted" }, "Manifest to paste by hand (api.slack.com/apps → Create New App → From a manifest → JSON)"),
      el("div", { class: "data-actions" }, el("button", { type: "button", class: "small", onclick: () => copyText(sl.manifest) }, "Copy the manifest")),
      el("pre", { class: "job-output manifest" }, sl.manifest || "")),
    field("App token", app), field("Bot token", bot), el("div", { class: "data-actions" }, check));
  if (st.checked) {
    // Without channels:read and groups:read the app can't list them: its ID, then.
    let pick;
    if (st.channels) {
      pick = el("select", { "aria-label": "Ops channel" }, el("option", { value: "" }, "Choose a channel"),
        ...st.channels.map((ch) => el("option", { value: ch.id, selected: ch.id === st.channel }, (ch.private ? "🔒 " : "#") + ch.name)));
      if (st.channel && !st.channels.some((ch) => ch.id === st.channel)) pick.append(el("option", { value: st.channel, selected: true }, st.channel));
      pick.addEventListener("change", () => { st.channel = pick.value; });
    } else {
      pick = input({ placeholder: "C0123456789", "aria-label": "Ops channel ID", maxlength: "20" });
      pick.value = st.channel || "";
      pick.addEventListener("input", () => { st.channel = pick.value.trim(); });
    }
    const connect = el("button", { type: "button", class: "primary", onclick: async () => {
      if (!st.channel) { error.textContent = st.channels ? "Choose the ops channel." : "Type the channel ID, for example C0123456789."; return; }
      connect.disabled = true; error.textContent = "";
      try {
        const a = (await api("/api/org", Object.assign({ what: "slack", action: "set", channel: st.channel }, tokens()))).answer || {};
        slackSetup = null;
        toast(a.text || "Slack is set up.");
        await Promise.all([refreshState(), refreshOrg(), refreshOrgSettings()]);
      } catch (e) { if (!(e instanceof SignIn)) { st.error = e.message; error.textContent = e.message; } connect.disabled = false; }
    } }, "Connect");
    box.append(el("p", { class: "muted small" }, "Both tokens work, in the workspace " + (st.team || "?") + " as @" + (st.user || "?") + ". " +
      (!st.channels ? "" : st.channels.length ? "The app is in " + st.channels.length + " channels." : "The app is in no channel yet. Invite it, then read the channels again.")),
      st.problem ? el("p", { class: "warn small" }, st.problem) : null,
      field(st.channels ? "Ops channel" : "Ops channel ID", pick, (st.channels ? "" : "Find the ID at the bottom of the channel details in Slack. ") + "Connect posts a message in the channel. After that, the server sends approvals, incidents and warnings there."),
      el("div", { class: "data-actions" }, connect, sl.set ? el("button", { type: "button", onclick: () => { slackSetup = null; renderOrgSection(); } }, "Cancel") : null));
  }
  box.append(error);
  return box;
}

function orgWalls(s) {
  const wForm = inlineForm([
    { name: "name", placeholder: "Where the screen is, for example Office TV", required: true, max: "40" },
    { name: "full", type: "checkbox", label: "Show full names, not initials" },
    { name: "reasons", type: "checkbox", label: "Show the reason for each machine request" },
  ], async (v) => {
    try {
      const answer = await api("/api/walls", { action: "add", name: v.name, full: v.full, reasons: v.reasons });
      showLink("A wall link for " + v.name, answer.text, answer.link);
      refreshOrgSettings();
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return false; }
  }, "Make the link");
  const walls = el("ul", { class: "list" });
  for (const w of s.walls || []) {
    walls.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, w.name), el("span", { class: "muted small block" }, (w.full ? "names in full" : "initials") + (w.reasons ? ", with reasons" : "") + " · by " + (w.by || "?") + " " + ago(w.made) + (w.seen ? " · open " + ago(w.seen) : " · not opened yet"))),
      el("span", { class: "actions" }, el("button", { class: "danger", onclick: async () => { if (await ask({ title: "End the wall link for " + w.name + "?", text: "The screen stops showing data immediately.", ok: "End" })) wallEnd(w.name); } }, "End"))));
  }
  if (!(s.walls || []).length) walls.append(el("li", { class: "plain muted small" }, "None. A screen opens a wall link in a browser. The link is read-only."));
  return [el("p", { class: "purpose" }, "Show Running and Requests on a screen. The link is read-only. It works until an admin ends it."), heading("Wall screens", plus("Make a wall link for a screen", wForm)), wForm, walls];
}

async function wallEnd(name) {
  try { toast((await api("/api/walls", { action: "end", name })).text); refreshOrgSettings(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

// People: everyone with a level in the apps. The server's users are the server's.
function renderPeople() {
  $("people-apps").replaceChildren(peopleAppsBlock());
}
$("people-search").addEventListener("input", renderPeople);
$("people-add").addEventListener("click", () => openPerson("new"));

// Keys: the machine's, set or not, never shown. The server's are the server's.
function renderKeys() {
  const parts = [state && state.org ? vaultLine() : vaultBlock(false), machineKeysBlock(), mailBlock()];
  if (state && state.org) parts.push(el("p", { class: "muted small" }, "The server keys, for compute providers and hi q, are in ", el("button", { class: "link-button", "data-nav": "", onclick: () => openOrg("keys") }, "Server > Keys"), "."));
  $("keys-view").replaceChildren(...parts);
}

// ---------------------------------------------------------------------------
// Budgets and approval, in the middle: each group's people and this
// month's spend, its limits and budgets, and what is approved without a
// person, with what the last 30 days' requests say a rule approves. The
// server checks the policy before it's saved.

let policyDraft = null;
let policyEdited = false;
let policyText = false;

function hoursText(h) {
  h = Number(h) || 0;
  if (h < 1) return Math.round(h * 60) + " min";
  return (Number.isInteger(h) ? h : h.toFixed(1)) + " h";
}
// policyCovers says whether an auto-approval covers a request the like
// of one asked (budgets aside).
function policyCovers(auto, a) {
  return !!auto && a.rate <= (auto.max_price_per_hour || 0) + 1e-9 && a.hours <= (auto.max_hours || 0) + 1e-9;
}
const byPolicy = (a) => (a.by || "").startsWith("policy");
const byPerson = (a) => !!a.by && !byPolicy(a);
// policyAsked is a group's requests of the last 30 days.
function policyAsked(spend, name) { return ((spend && spend.asked) || []).filter((a) => a.group === name); }

function policyRuleWords(g) {
  const a = g.auto_approve;
  if (!a) return "A person must approve each request.";
  return "A request for up to " + dollars(a.max_price_per_hour) + "/h and up to " + hoursText(a.max_hours) + " starts without approval" +
    (g.user_monthly_budget_usd || g.group_monthly_budget_usd ? ", if the user and group are under their monthly budgets" : "") + ". A larger request waits for a person.";
}

function policyPreviewWords(name, g, spend) {
  const asked = policyAsked(spend, name);
  if (!asked.length) return "No requests from this group in the last 30 days.";
  const people = asked.filter(byPerson).length;
  const covered = asked.filter((a) => policyCovers(g.auto_approve, a)).length;
  let text = "Last 30 days: " + asked.length + (asked.length === 1 ? " request" : " requests") + ". A person decided " + people + " of them. ";
  text += g.auto_approve ? "This rule auto-approves " + covered + " of the " + asked.length + "." : "There is no auto-approval, so a person decides all of them.";
  return text;
}

function renderPolicy() {
  const box = $("policy");
  const p = orgSettings && orgSettings.policy;
  if (!p) { box.replaceChildren(el("p", { class: "muted" }, "…")); refreshOrgSettings(); return; }
  if (!policyDraft) {
    try { policyDraft = JSON.parse(JSON.stringify(p.policy || JSON.parse(p.exists && p.text ? p.text : p.example))); } catch (e) { policyDraft = { groups: {} }; }
    if (!policyDraft.groups) policyDraft.groups = {};
  }
  const spend = p.spend || { users: {}, groups: {}, asked: [] };
  const changed = () => { policyEdited = true; };
  const parts = [orgHead()];
  if (orgReadOnlyNote()) parts.push(orgReadOnlyNote());
  if (!p.exists) parts.push(el("p", { class: "muted small" }, "No policy yet. This is an example to start from."));
  parts.push(el("p", { class: "purpose" }, "Monthly budgets, limits and auto-approval for each group."));
  if (p.error) parts.push(el("p", { class: "error" }, "hi cannot read the policy on the machine: " + p.error));
  // Where the approvals come from: the groups a person still decides for.
  const waiting = Object.keys(policyDraft.groups).map((name) => [name, policyAsked(spend, name).filter((a) => byPerson(a) && !policyCovers(policyDraft.groups[name].auto_approve, a)).length]).filter(([, n]) => n > 0);
  if (waiting.length) {
    parts.push(el("p", { class: "warn small" }, "In the last 30 days, a person decided these requests: " + waiting.map(([name, n]) => n + " from " + name).join(", ") + ". The rules below still send them to a person."));
  }
  const outside = Object.entries(spend.users || {}).filter(([, u]) => u.group && !policyDraft.groups[u.group]).map(([name, u]) => name + " (" + u.group + ")");
  if (outside.length) parts.push(el("p", { class: "muted small" }, "These users are in a group that is not in the policy. A person approves all their requests: " + outside.join(", ") + "."));
  const error = el("p", { class: "error", id: "policy-error" });
  if (policyText) {
    const area = el("textarea", { id: "policy-text", class: "policy-text", rows: "24", spellcheck: "false", "aria-label": "Policy as JSON" });
    area.value = JSON.stringify(policyDraft, null, 2);
    area.addEventListener("input", changed);
    parts.push(area);
  } else {
    for (const [name, g] of Object.entries(policyDraft.groups)) parts.push(policyGroup(name, g, spend, changed));
    const add = el("form", { class: "say-form", autocomplete: "off" },
      el("input", { id: "policy-new-group", maxlength: "32", placeholder: "Name of a new group, for example students", "aria-label": "Name of a new group" }),
      el("button", { type: "submit" }, "Add the group"));
    add.addEventListener("submit", (event) => {
      event.preventDefault();
      const name = $("policy-new-group").value.trim().toLowerCase();
      if (!name || policyDraft.groups[name]) return;
      policyDraft.groups[name] = {};
      changed();
      renderPolicy();
    });
    parts.push(add);
    const reports = policyDraft.reports || {};
    const box2 = el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Spend reports in the ops channel (off unless ticked):"));
    for (const which of ["daily", "weekly", "monthly"]) {
      const input = el("input", { type: "checkbox" });
      input.checked = reports[which] === true;
      input.addEventListener("change", () => { policyDraft.reports = Object.assign({}, policyDraft.reports, { [which]: input.checked }); changed(); });
      box2.append(el("label", { class: "check small" }, input, " " + which));
    }
    parts.push(box2);
  }
  parts.push(error);
  parts.push(el("div", { class: "data-actions" },
    el("button", { class: "primary", onclick: savePolicy }, "Check and save"),
    el("button", { "data-nav": "", onclick: () => { if (policyText) { try { policyDraft = JSON.parse($("policy-text").value); } catch (e) { error.textContent = "This is not valid JSON: " + e.message; return; } } policyText = !policyText; renderPolicy(); } }, policyText ? "As a form" : "As text"),
    el("button", { onclick: () => { policyDraft = null; policyEdited = false; renderPolicy(); } }, "Undo my changes")));
  parts.push(el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "A request inside the auto-approval of its group starts immediately, if the user and group are under budget."),
    el("li", {}, "Other requests wait for an approver, in Slack and in Requests."),
    el("li", {}, "A budget never stops a machine that runs. When a user or group goes over budget, hi sends a warning, and new requests go to a person."),
    el("li", {}, "A change applies to the next request."))));
  box.replaceChildren(...parts);
}

function policyGroup(name, g, spend, changed) {
  const card = el("div", { class: "card-box policy-group" });
  const words = el("p", { class: "small pad policy-words" });
  const preview = el("p", { class: "muted small pad" });
  const budgets = el("div", { class: "meters pad policy-spend" });
  const members = Object.entries(spend.users || {}).filter(([, u]) => u.group === name).sort((a, b) => b[1].spend - a[1].spend);
  const drawSpend = () => {
    const groupSpend = (spend.groups || {})[name] || 0;
    const rows = [g.group_monthly_budget_usd
      ? meter("The group this month", groupSpend / g.group_monthly_budget_usd, dollars(groupSpend) + " of " + dollars(g.group_monthly_budget_usd))
      : el("div", { class: "meter" }, el("div", { class: "meter-head" }, el("span", {}, "The group this month"), el("span", { class: "muted small" }, dollars(groupSpend) + ", no group budget")))];
    for (const [user, u] of members.slice(0, 12)) {
      rows.push(g.user_monthly_budget_usd
        ? meter(user, u.spend / g.user_monthly_budget_usd, dollars(u.spend) + " of " + dollars(g.user_monthly_budget_usd))
        : el("div", { class: "meter" }, el("div", { class: "meter-head" }, el("span", {}, user), el("span", { class: "muted small" }, dollars(u.spend)))));
    }
    if (members.length > 12) rows.push(el("p", { class: "muted small" }, "And " + (members.length - 12) + " more. See them in Users."));
    budgets.replaceChildren(...rows);
  };
  const redraw = () => { words.textContent = policyRuleWords(g); preview.textContent = policyPreviewWords(name, g, spend); drawSpend(); changed(); };
  const num = (label, get, set, step, hint) => {
    const input = el("input", { type: "number", min: "0", step: step || "any", value: get() ?? "", placeholder: hint || "none", "aria-label": name + ": " + label });
    input.addEventListener("input", () => { set(input.value === "" ? undefined : Number(input.value)); redraw(); });
    return el("label", { class: "field" }, el("span", { class: "muted small" }, label), input);
  };
  const setKey = (key) => (value) => { if (value === undefined || value === 0) delete g[key]; else g[key] = value; };
  const hardware = el("input", { value: (g.hardware || []).join(", "), placeholder: "any", "aria-label": name + ": only this hardware" });
  hardware.addEventListener("input", () => { const list = hardware.value.split(/[\s,]+/).filter(Boolean); if (list.length) g.hardware = list; else delete g.hardware; changed(); });
  const auto = el("input", { type: "checkbox", "aria-label": name + ": auto-approve" });
  auto.checked = !!g.auto_approve;
  const autoFields = el("div", { class: "policy-fields", hidden: !g.auto_approve },
    num("Up to $ per hour", () => g.auto_approve && g.auto_approve.max_price_per_hour, (v) => { g.auto_approve = Object.assign({}, g.auto_approve, { max_price_per_hour: v || 0 }); }, "0.01"),
    num("Up to hours for each start", () => g.auto_approve && g.auto_approve.max_hours, (v) => { g.auto_approve = Object.assign({}, g.auto_approve, { max_hours: v || 0 }); }, "0.5"));
  auto.addEventListener("change", () => {
    if (auto.checked) g.auto_approve = g.auto_approve || { max_price_per_hour: 1, max_hours: 2 };
    else delete g.auto_approve;
    changed();
    renderPolicy();
  });
  // Cover what the group asked in the last 30 days, rounded up.
  const asked = policyAsked(spend, name);
  const cover = asked.length ? el("button", { class: "small", title: "Set auto-approval to the highest rate and longest start that the group asked for in the last 30 days", onclick: () => {
    const rate = Math.ceil(Math.max(...asked.map((a) => a.rate)) * 100 - 1e-6) / 100;
    const hours = Math.ceil(Math.max(...asked.map((a) => a.hours)) * 2 - 1e-6) / 2;
    g.auto_approve = { max_price_per_hour: Math.max(rate, (g.auto_approve && g.auto_approve.max_price_per_hour) || 0), max_hours: Math.max(hours, (g.auto_approve && g.auto_approve.max_hours) || 0) };
    changed();
    renderPolicy();
  } }, "Cover recent requests") : null;
  const kept = [];
  if (g.template_sources) kept.push("template sources");
  if (g.data) kept.push("data");
  card.append(el("div", { class: "card-head pad" }, el("strong", { class: "card-name" }, name),
    el("span", { class: "muted small" }, members.length + (members.length === 1 ? " user" : " users")), el("span", { class: "grow" }),
    el("button", { class: "small danger", onclick: () => { delete policyDraft.groups[name]; changed(); renderPolicy(); } }, "Remove the group")));
  card.append(budgets);
  card.append(el("h3", { class: "pad policy-sub" }, "Auto-approval"));
  card.append(el("div", { class: "data-actions pad" }, el("label", { class: "check small" }, auto, " On, with these limits:"), el("span", { class: "grow" }), cover));
  card.append(autoFields, words, preview);
  card.append(el("h3", { class: "pad policy-sub" }, "Budgets and limits"));
  card.append(el("div", { class: "policy-fields" },
    num("$ for each user each month", () => g.user_monthly_budget_usd, setKey("user_monthly_budget_usd")),
    num("$ for the group each month", () => g.group_monthly_budget_usd, setKey("group_monthly_budget_usd")),
    num("Up to hours for each start", () => g.max_hours, setKey("max_hours")),
    el("label", { class: "field wide" }, el("span", { class: "muted small" }, "Only this hardware"), hardware)));
  if (kept.length) card.append(el("p", { class: "muted small pad" }, "This group also has " + kept.join(" and ") + ". hi keeps them. To change them, use As text."));
  words.textContent = policyRuleWords(g);
  preview.textContent = policyPreviewWords(name, g, spend);
  drawSpend();
  return card;
}

// approveAndAllow approves a request and widens its group's
// auto-approval to cover the like of it from now on.
async function approveAndAllow(r) {
  const rate = Math.ceil((parseFloat(String(r.rate || "").replace(/[^0-9.]/g, "")) || 0) * 100 - 1e-6) / 100;
  const hours = Math.ceil(((r.max_seconds || 0) / 3600) * 2 - 1e-6) / 2;
  const group = r.policy_group;
  const ok = await ask({ title: "Auto-approve requests like " + r.id + "?", ok: "Approve and save",
    text: "From now on, requests from the group " + group + " for up to " + dollars(rate) + "/h and up to " + hoursText(hours) + " for each start do not need a person. This applies while the user and group are under budget. A rule that already allows more does not change. You approve " + r.id + " now. To change the rule later, go to Server > Budgets and approval." });
  if (!ok) return;
  try {
    const settings = await api("/api/org/settings");
    const p = settings.policy || {};
    const policy = JSON.parse(JSON.stringify(p.policy || JSON.parse(p.exists && p.text ? p.text : p.example)));
    policy.groups = policy.groups || {};
    const g = policy.groups[group] = policy.groups[group] || {};
    const was = g.auto_approve || {};
    g.auto_approve = { max_price_per_hour: Math.max(rate, was.max_price_per_hour || 0), max_hours: Math.max(hours, was.max_hours || 0) };
    await api("/api/org", { what: "policy", text: JSON.stringify(policy, null, 2) });
    if (!policyEdited) policyDraft = null;
  } catch (e) { if (!(e instanceof SignIn)) toast("hi did not save the policy: " + e.message, true); return; }
  orgDo({ what: "decide", action: "approve", id: r.id, group: "" }, "Approved " + r.id + ". Similar requests are auto-approved from now on.");
}

async function savePolicy() {
  let text;
  if (policyText) text = $("policy-text").value;
  else text = JSON.stringify(policyDraft, null, 2);
  try {
    await api("/api/org", { what: "policy", text });
    policyEdited = false;
    policyDraft = null;
    toast("Saved. The change applies to the next request.");
    await refreshOrgSettings();
    renderPolicy();
  } catch (e) {
    if (!(e instanceof SignIn)) $("policy-error").textContent = e.message;
  }
}

// Home's card: the server's day. It opens the server, as an app's card opens
// the app.
function renderHomeOrg() {
  const box = $("home-org");
  const o = state.org;
  if (!o) { box.replaceChildren(); return; }
  const card = el("div", { class: "card-box org-card" });
  const head = el("button", { class: "card-head pad org-open", onclick: () => openOrg(""), title: "Open the server: requests, users, admins, budgets and keys" },
    el("span", { class: "dot " + (o.up ? "idle" : "bad"), "aria-hidden": "true" }), el("strong", { class: "card-name" }, "The server"),
    el("span", { class: "muted small" }, o.up ? "runs" : "does not answer"), el("span", { class: "grow" }), o.owner ? el("span", { class: "muted small" }, "owned by " + o.owner) : null);
  card.append(head);
  if (o.no_owner) card.append(el("p", { class: "warn small pad" }, "The server has no owner yet. On the machine, run ", el("code", {}, "hi server owner <Slack member ID> --email <address>")));
  if (!o.up) card.append(el("p", { class: "error small pad" }, o.error || "The server does not answer."));
  else card.append(orgStats(o));
  box.replaceChildren(card);
}

