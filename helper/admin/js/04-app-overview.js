// ---------------------------------------------------------------------------
// an app's Overview

function renderOverview() {
  const d = detail;
  const box = $("overview");
  if (d.moved) { box.replaceChildren(...movedView(d.moved)); return; }
  // What's being typed to the lead stays.
  const typing = $("say-text") ? { text: $("say-text").value, focus: document.activeElement === $("say-text") } : null;
  const stopped = d.stopped;
  const up = d.state === "up" || d.state === "paused" || d.state === "frozen";
  const head = el("div", { class: "admin-head" },
    el("h1", { class: "admin-title" }, d.name),
    el("span", { class: "pill " + (d.state === "up" ? "open" : d.state === "down" ? "closed" : "working") }, stateDot(d.state), stateWords[d.state] || d.state),
    el("span", { class: "muted" }, d.production ? "production v" + d.production : "nothing released yet"));
  const parts = [head];
  if (d.purpose) parts.push(el("p", { class: "purpose" }, d.purpose));
  if (stopped) {
    parts.push(el("p", { class: "note warn" }, (stopped.frozen ? "Frozen" : "Paused") + (stopped.by ? " by " + stopped.by : "") + (stopped.at ? ", " + ago(stopped.at) : "") + (stopped.because ? ": " + stopped.because : "") + "."));
  }
  if (d.error) parts.push(el("p", { class: "error" }, d.error));
  parts.push(el("p", { class: "small" }, el("span", { class: "muted" }, "Models this month: "), dollars(d.month_usd), d.budget_monthly ? " of " + dollars(d.budget_monthly) : "", " ",
    el("button", { class: "link-button", "data-nav": "", onclick: () => showSection("spend") }, "Spend")));

  // The rest in cards, as the dev page's Release view has them: where it
  // is and what to do side by side, then what it is, its boxes, and its
  // releases (dev.css's raised cards, admin.css's .admin-cards).
  const cards = el("div", { class: "admin-cards" });

  // Where it is.
  // Every address goes through the app's NetBird peer: until it joins,
  // they're names nobody reaches, so they don't open.
  const where = el("ul", { class: "list where-list" });
  for (const address of d.addresses) {
    where.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, address.what), " ", el("span", { class: "muted small" }, address.waits ? "after the dev box joins NetBird" : shown(address.url))),
      d.joined && address.url ? el("a", { class: "button-like small", href: address.url, target: "_blank", rel: "noopener noreferrer" }, "Open ↗") : ""));
  }
  where.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, "Dev page"), " ", el("span", { class: "muted small" }, d.dev_waits ? "after the dev box joins NetBird" : d.dev_page || "when the app runs")),
    d.joined ? el("button", { class: "small", onclick: () => openDevPage(d.name) }, "Open ↗") : ""));
  cards.append(card("Where it is", !d.joined ? el("p", { class: "note warn" }, "You cannot open " + d.name + " yet. All its addresses go through NetBird, and the app did not join NetBird. Give the app a setup key in ",
    el("button", { class: "link-button", onclick: () => showSection("network") }, "Network"), ".") : null, where));

  // What it can do.
  const actions = el("div", { class: "data-actions" });
  const button = (label, action, extra) => el("button", Object.assign({ onclick: () => act(action) }, extra || {}), label);
  if (d.state === "down" || d.state === "failed" || d.state === "broken") actions.append(button("Start", "start", { class: "primary" }));
  else actions.append(button("Restart", "restart"), button("Stop", "stop"));
  actions.append(button("Rebuild", "rebuild"), button("Snapshot now", "snapshot"));
  if (stopped && stopped.frozen) actions.append(button("Unfreeze", "unfreeze", { class: "primary" }));
  else if (up) actions.append(button("Freeze…", "freeze"));
  if (stopped && stopped.paused) actions.append(button("Unpause", "unpause", { class: "primary" }));
  else if (up && !(stopped && stopped.frozen)) actions.append(button("Pause…", "pause"));
  actions.append(el("button", { onclick: () => moveApp(d.name) }, "Move…"));
  const rarer = el("div", { class: "data-actions danger-row" }, el("button", { onclick: () => renameApp(d.name) }, "Rename…"), el("button", { class: "danger", onclick: () => removeApp(d.name) }, "Remove…"));

  // Tell the lead.
  const say = el("form", { class: "say-form", autocomplete: "off" },
    el("textarea", { id: "say-text", rows: "2", maxlength: "4000", placeholder: "Send a message to the lead of " + d.name + ". The lead answers in the app channel.", "aria-label": "Tell the lead" }),
    el("button", { type: "submit" }, "Tell the lead"));
  say.addEventListener("submit", async (event) => {
    event.preventDefault();
    const text = $("say-text").value.trim();
    if (!text) return;
    if (await act("say", { text })) $("say-text").value = "";
  });
  cards.append(card("What to do", actions, rarer, up ? say : null));
  if ((d.signins || []).length) cards.append(signinsCard(d));

  // Who works on it.
  const facts = el("dl", { class: "facts" });
  const fact = (term, value) => { if (value) facts.append(el("dt", {}, term), el("dd", {}, value)); };
  for (const member of d.members) fact(member.role, member.label);
  fact("Channel", d.channel + (d.ops_channel ? ", ops " + d.ops_channel : ""));
  fact("Owners", (d.owners || []).join(", ") || "none");
  fact("You", d.level === "none" ? "no access level in this app" : d.level);
  fact("Dev", d.dev);
  facts.append(el("dt", {}, "Uses"), el("dd", { id: "overview-usage" }, usageLine(d.name) || "…"));
  const lines = [d.snapshot, d.heartbeat].filter(Boolean);
  cards.append(wide(card("What it is", facts, lines.length ? el("div", { class: "muted small lines" }, lines.map((line) => el("p", {}, line))) : null)));
  cards.append(wide(el("section", { class: "admin-card" }, ...boxesPart(d))));

  if (d.releases.length) {
    const releases = el("ul", { class: "list" });
    for (const release of d.releases) {
      releases.append(el("li", {}, el("span", { class: "what clamp3", title: release.notes || "" }, el("strong", {}, "v" + release.version), " ", release.notes || ""),
        el("span", { class: "muted small" }, ago(release.released))));
    }
    cards.append(wide(card("Releases", releases)));
  }
  parts.push(cards);
  box.replaceChildren(...parts);
  if (typing && $("say-text")) {
    $("say-text").value = typing.text;
    if (typing.focus) $("say-text").focus();
  }
  if (menuApp) renderOpenMenu(menuApp);
}

// signinsCard is the Overview's Sign-ins: each subscription the app's
// agents run on, whether it works, and what to do when it doesn't.
function signinsCard(d) {
  const list = el("ul", { class: "list signin-list" });
  for (const g of d.signins) {
    const about = [signinSource(g.source) + (g.source && g.source.startsWith("shared/") ? "" : " sign-in"), g.plan].filter(Boolean).join(", ");
    const item = el("li", {}, el("span", { class: "what" },
      el("span", { class: "dot " + signinClass(g.state), "aria-hidden": "true" }), " ", el("strong", {}, g.label), " ",
      el("span", { class: "muted small" }, about),
      el("div", { class: "small" + (g.state === "signed-out" || g.state === "limited" ? " error" : g.state === "low" || g.state === "expiring" ? " warn" : "") }, signinLine(g) + (g.why && g.state === "signed-out" ? ": " + g.why : "")),
      g.fix ? el("div", { class: "muted small" }, g.fix) : null),
      el("span", { class: "muted small", title: g.seen ? new Date(g.seen).toLocaleString() : "" }, g.seen ? "seen " + ago(g.seen) : ""));
    list.append(item);
  }
  return card("Sign-ins", el("p", { class: "muted small" }, "The subscriptions that the app agents use. hi tells the server channel when a subscription stops, or has less than 10% of its weekly limit left."), list);
}

// card is one of an Overview's cards: its title, then what it holds; wide
// ones take the row.
function card(title, ...children) {
  return el("section", { class: "admin-card" }, el("h2", {}, title), ...children);
}
function wide(node) {
  node.classList.add("wide");
  return node;
}

// An app's boxes: each container it has on the machine, running or not,
// what it's for, and what it uses. CPU and memory come with each poll's
// usage; the rest with the app's detail.
const boxStates = { running: "up", paused: "paused", created: "activating", restarting: "activating" };
function boxesPart(d) {
  const boxes = d.boxes || [];
  if (!boxes.length) return [el("h2", {}, "Boxes"), el("p", { class: "muted" }, "No box of " + d.name + " is on the machine now.")];
  const running = boxes.filter((b) => b.state === "running").length;
  const intro = el("p", { class: "muted small" }, running + " of " + boxes.length + " running. Each box is a separate container on " + state.machine +
    ". It has its own files, processes and limits. Production, stage and dev boxes do not share a container.");
  const table = el("table", { class: "boxes-table" },
    el("thead", {}, el("tr", {}, el("th", {}, "Box"), el("th", {}, "State"), el("th", { class: "num" }, "CPU"), el("th", { class: "num" }, "Memory"), el("th", {}, ""))));
  const body = el("tbody");
  for (const b of boxes) {
    const facts = [b.name, b.image];
    if (b.version) facts.push(b.version + (b.commit ? " (" + b.commit + ")" : ""));
    if (b.command) facts.push((b.port ? "port " + b.port + ": " : "") + b.command);
    if (b.pids) facts.push(b.pids + " process" + (b.pids === 1 ? "" : "es"));
    if (b.memory_peak) facts.push("peak " + size(b.memory_peak));
    if (b.cpus) facts.push("at most " + b.cpus + " core" + (b.cpus === 1 ? "" : "s"));
    if (b.restarts) facts.push(b.restarts + " restart" + (b.restarts === 1 ? "" : "s"));
    let when = "";
    if (b.state === "running" && b.started) when = "for " + uptime((Date.now() - new Date(b.started)) / 1000);
    else if (b.finished) when = ago(b.finished) + (b.exit_code ? ", exit " + b.exit_code : "");
    const terminal = b.term && b.state === "running" && state.me.machine
      ? el("button", { class: "small", title: "Open a shell in the " + b.what, onclick: () => { termWanted = b.term; showSection("terminal"); } }, "Terminal")
      : "";
    body.append(el("tr", { "data-box": b.name },
      el("td", {}, el("strong", {}, b.what), b.does ? el("div", { class: "muted small" }, b.does) : null,
        el("div", { class: "muted small box-facts" }, facts.filter(Boolean).join(" · ")),
        b.oom_kills ? el("div", { class: "warn small" }, b.oom_kills + " process" + (b.oom_kills === 1 ? " was" : "es were") + " killed because memory was low, since the box started") : null),
      el("td", { class: "nowrap" }, stateDot(boxStates[b.state] || "down"), " ", b.state, el("div", { class: "muted small" }, when)),
      el("td", { class: "num nowrap", "data-cpu": "" }, "…"),
      el("td", { class: "num nowrap", "data-memory": "" }, "…"),
      el("td", { class: "num" }, terminal)));
  }
  table.append(body);
  // Filled now as well as with each poll, so a new render isn't blank.
  setTimeout(() => boxUsage(d.name, boxes));
  return [el("h2", {}, "Boxes"), intro, el("div", { class: "boxes-scroll" }, table)];
}
function boxUsage(name, boxes) {
  const u = state && state.usage;
  const each = (u && u.apps && u.apps[name] && u.apps[name].per_box) || {};
  for (const b of boxes) {
    const row = document.querySelector('#overview tr[data-box="' + CSS.escape(b.name) + '"]');
    if (!row) continue;
    const use = each[b.name];
    const cpu = row.querySelector("[data-cpu]"), memory = row.querySelector("[data-memory]");
    if (b.state !== "running" || !use) { cpu.textContent = b.state === "running" ? "…" : ""; memory.textContent = b.state === "running" ? "…" : ""; memory.className = "num nowrap"; continue; }
    cpu.textContent = use.cpu === undefined || use.cpu === null ? "…" : percent(use.cpu);
    cpu.title = "CPU use, of " + u.cores + " cores";
    memory.textContent = size(use.memory) + (b.memory_max ? " of " + size(b.memory_max) : "");
    memory.title = b.memory_max ? "If the box goes past its limit, the kernel kills a process in it" : "This box has no memory limit";
    memory.className = "num nowrap " + (b.memory_max ? level(use.memory / b.memory_max) : "");
  }
}

// The Open ▾ menu: production, Stage, the dev page, and the docs. Each app's row in
// the apps list has its own Open button; with the list not shown (another
// view, the panel closed, or a search that leaves the app out), the open
// app's button is in the bar. One menu serves them all. It lives in the
// body, fixed under the button that opened it: inside a panel, the panel
// would clip it, and the other panel and its drag edge would lie over it.
let menuApp = "";          // the app the menu is open for; "" is closed
let menuButton = null;     // the button that opened it
document.body.append($("open-menu"));
function placeOpenBox() {
  const inList = viewShown("apps") && Boolean($("apps-list").querySelector("li[data-app]"));
  $("open-box").hidden = !openApp || movedOpen() || inList;
  if (!menuApp) return;
  // The list was drawn again: the menu follows its app's new button.
  const rowButton = $("apps-list").querySelector('button[data-open="' + CSS.escape(menuApp) + '"]');
  const button = rowButton && viewShown("apps") ? rowButton : menuApp === openApp && !$("open-box").hidden ? $("open-button") : null;
  if (!button) { closeMenu(); return; }
  if (button !== menuButton) { menuButton.setAttribute("aria-expanded", "false"); menuButton = button; button.setAttribute("aria-expanded", "true"); }
  placeOpenMenu();
}
function placeOpenMenu() {
  const menu = $("open-menu"), at = menuButton.getBoundingClientRect();
  menu.style.top = at.bottom + 4 + "px";
  menu.style.left = Math.max(8, Math.min(at.left, window.innerWidth - menu.offsetWidth - 8)) + "px";
}
function renderOpenMenu(app) {
  const menu = $("open-menu");
  const shown = state && state.apps.find((a) => a.name === app);
  const addresses = (shown && shown.addresses) || (detail && detail.name === app ? detail.addresses : []) || [];
  menu.replaceChildren();
  for (const address of addresses) {
    menu.append(address.url
      ? el("button", { role: "menuitem", onclick: () => { closeMenu(); window.open(address.url, "_blank", "noopener,noreferrer"); } }, address.what + " ↗")
      : el("button", { role: "menuitem", disabled: true, title: "After the app joins NetBird" }, address.what + " (waits)"));
  }
  menu.append(el("button", { role: "menuitem", onclick: () => { closeMenu(); openDevPage(app); } }, "Dev page ↗"));
  // The app's docs, at /docs/ on its first address (hi_app_docs.md).
  const live = addresses.find((address) => address.url);
  if (live) menu.append(el("button", { role: "menuitem", title: "The app's docs, on " + live.what, onclick: () => { closeMenu(); window.open(live.url.replace(/\/+$/, "") + "/docs/", "_blank", "noopener,noreferrer"); } }, "Docs ↗"));
}
function toggleMenu(app, button) {
  const again = menuApp === app && menuButton === button;
  closeMenu();
  if (again) return;
  menuApp = app;
  menuButton = button;
  renderOpenMenu(app);
  $("open-menu").hidden = false;
  button.setAttribute("aria-expanded", "true");
  placeOpenMenu();
}
function closeMenu() {
  $("open-menu").hidden = true;
  if (menuButton) menuButton.setAttribute("aria-expanded", "false");
  menuApp = "";
  menuButton = null;
}
$("open-button").addEventListener("click", (event) => { event.stopPropagation(); toggleMenu(openApp, event.currentTarget); });
$("apps-list").addEventListener("scroll", closeMenu);
window.addEventListener("resize", closeMenu);
document.addEventListener("click", (event) => { if (!$("open-menu").contains(event.target)) closeMenu(); });
document.addEventListener("keydown", (event) => { if (event.key === "Escape" && menuApp) { const b = menuButton; closeMenu(); b.focus(); } });

// openDevPage opens the dev page as the admin is in the app. The window
// opens now, while the click counts, and goes to the link once the app's
// service has made it.
async function openDevPage(app) {
  const win = window.open("about:blank", "_blank");
  try {
    const answer = await api("/api/devpage", { app });
    if (answer.builds && answer.link) {
      if (win) { win.opener = null; win.location = answer.link; } else location.assign(answer.link);
      return;
    }
    if (win) win.close();
    const ok = await ask({
      title: "Make me an owner of " + app,
      text: (answer.why || "") + " An admin of the machine can make themselves an owner. hi tells the app channel about each owner change.",
      ok: "Make me an owner",
    });
    if (!ok) return;
    const job = await api("/api/owner", { app });
    toast("Making you an owner of " + app + ". When the job is done, open the dev page again.");
    followJob(job);
  } catch (e) {
    if (win) win.close();
    if (!(e instanceof SignIn)) toast(e.message, true);
  }
}

// The confirmations, each saying what the action does.
const actionAsks = {
  stop: (app) => ({ title: "Stop " + app + "?", text: "The lead, stage and production stop. The app does not answer in Slack until someone starts it again. The folder and data stay.", ok: "Stop" }),
  rebuild: (app) => ({ title: "Rebuild " + app + "?", text: "hi builds the box image of this machine again, with the current Ubuntu packages. This takes a few minutes. Then all apps on this machine move to the new image. Their addresses do not change. Dev boxes move when they restart.", ok: "Rebuild" }),
  freeze: (app) => ({ title: "Freeze " + app + "?", text: "The boxes stop. The lead can reach only Slack. This continues until someone unfreezes the app. hi tells the ops channel why.", ok: "Freeze", why: "Why? hi tells the ops channel." }),
  pause: (app) => ({ title: "Pause " + app + "?", text: "The work stops where it is, until someone unpauses the app. hi tells the ops channel why.", ok: "Pause", why: "Why? hi tells the ops channel." }),
};
const actionToasts = {
  start: "Starting", restart: "Restarting", stop: "Stopping", rebuild: "Rebuilding", snapshot: "Taking a snapshot of",
  freeze: "Freezing", unfreeze: "Unfreezing", pause: "Pausing", unpause: "Unpausing", say: "Telling the lead of",
};

async function act(action, extra) {
  const app = openApp;
  const request = Object.assign({ app, action }, extra || {});
  if (actionAsks[action]) {
    const answer = await ask(actionAsks[action](app));
    if (!answer) return false;
    if (typeof answer === "string") request.why = answer;
  }
  try {
    const job = await api("/api/action", request);
    toast(actionToasts[action] + " " + app + ". See the output in Jobs.");
    followJob(job);
    return true;
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return false;
  }
}

// ask is the dialog for a yes: it answers false, true, or the why typed.
function ask({ title, text, ok, why, whyOptional, typed, field, fieldValue, fieldCheck, check, checked }) {
  return new Promise((resolve) => {
    const dialog = $("ask");
    $("ask-title").textContent = title;
    $("ask-text").textContent = text;
    $("ask-ok").textContent = ok || "OK";
    $("ask-error").textContent = "";
    const reason = $("ask-why");
    reason.hidden = !why;
    reason.value = "";
    reason.placeholder = why || "";
    const typedBox = $("ask-typed");
    typedBox.hidden = !typed;
    typedBox.value = "";
    typedBox.placeholder = typed ? "Type " + typed : "";
    const fieldBox = $("ask-field");
    fieldBox.hidden = !field;
    fieldBox.value = fieldValue || "";
    fieldBox.placeholder = field || "";
    $("ask-check-label").hidden = !check;
    $("ask-check-text").textContent = check || "";
    $("ask-check").checked = !!checked;
    const done = (value) => {
      dialog.close();
      $("ask-form").onsubmit = null;
      $("ask-cancel").onclick = null;
      resolve(value);
    };
    $("ask-form").onsubmit = (event) => {
      event.preventDefault();
      if (field) {
        const value = fieldBox.value.trim();
        const problem = fieldCheck ? fieldCheck(value) : value ? "" : "Fill in this field.";
        if (problem) { $("ask-error").textContent = problem; return; }
      }
      if (typed && typedBox.value.trim() !== typed) { $("ask-error").textContent = "Type " + typed + " to continue."; return; }
      if (field || check) { done({ field: fieldBox.value.trim(), checked: $("ask-check").checked }); return; }
      if (why) {
        if (!reason.value.trim() && !whyOptional) { $("ask-error").textContent = "Give a reason. hi tells the people of the app."; return; }
        done(reason.value.trim() || true);
      } else done(true);
    };
    $("ask-cancel").onclick = () => done(false);
    // A closed ask's close event comes a moment later, when the next ask
    // may already be open: only a close that leaves the dialog shut
    // (Escape) cancels this one.
    dialog.onclose = () => { if (!dialog.open) resolve(false); };
    dialog.showModal();
    (field ? fieldBox : typed ? typedBox : why ? reason : $("ask-ok")).focus();
  });
}

function showLink(title, text, link) {
  $("link-title").textContent = title;
  $("link-text").textContent = text;
  $("link-value").value = link;
  $("link-dialog").showModal();
  $("link-value").select();
}
$("link-copy").addEventListener("click", async () => {
  await copyText($("link-value").value);
});
$("link-close").addEventListener("click", () => { $("link-value").value = ""; $("link-dialog").close(); });

