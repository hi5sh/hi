// ---------------------------------------------------------------------------
// Machine: hi, the page's address, its admins

let machineShown = "";
function renderMachine(force) {
  if (!state) return;
  const shown = JSON.stringify([state.version, state.latest, state.address, state.line, state.policy, state.lingers, state.needs_key, state.admins, state.me, !!state.org, state.solidcraft, cadJob]);
  if (shown === machineShown && !force) return;
  machineShown = shown;
  const version = $("machine-version");
  version.replaceChildren(el("p", {}, el("strong", {}, "hi " + state.version), state.latest ? el("span", { class: "warn" }, " · " + state.latest + " is out") : el("span", { class: "muted" }, " · the newest version on GitHub")));
  version.append(el("button", { class: state.latest ? "primary" : "", onclick: update }, state.latest ? "Update to " + state.latest : "Update hi"));
  version.append(el("p", { class: "muted small" }, (state.org ? "After an update, the server, the apps and this page restart." : "After an update, the apps and this page restart.") + " Each app lead stops for about 30 seconds. This page stops for about one second."));
  badge("machine-badge", state.latest ? 1 : 0);

  $("machine-3d").replaceChildren(...solidcraftBlock());

  const reach = $("machine-reach");
  reach.replaceChildren(
    el("p", {}, el("a", { href: state.address }, state.address)),
    el("p", { class: "muted small" }, state.line));
  if (state.policy) reach.append(el("p", { class: "small" }, "Ask your IT team for this: ", el("span", { class: "copyable" }, state.policy), "."));
  // What the apps need on this machine, Start at boot among it, with
  // Install (hi_admin.md, release 8).
  reach.append(el("h2", {}, "What the apps need here"), needsBox("", null));
  $("netbird-form").hidden = !state.needs_key;
  $("machine-user").textContent = state.user;

  renderAdmins();
}

// solidcraftBlock is the switch for the CAD program in the apps' boxes
// (app_solidcraft.go). cadJob is the job that turns it on or off.
let cadJob = "";
function solidcraftBlock() {
  const cad = state.solidcraft || {}, old = cad.on && cad.version !== cad.pinned;
  const line = el("p", {}, el("strong", {}, "SolidCraft"), cad.on ? " " + (cad.version || "is not here yet") : "",
    el("span", { class: old ? "warn" : "muted" }, old ? " · this hi has " + cad.pinned : cad.on ? " · on for all apps" : " · off"));
  const acts = [];
  if (cadJob) acts.push(el("span", { class: "muted small" }, "Working… See the output in Jobs."));
  else if (state.me.machine) {
    if (!cad.on || old) acts.push(el("button", { class: old ? "primary" : "", onclick: () => setSolidcraft(true) }, old ? "Get " + cad.pinned : "Turn on"));
    if (cad.on) acts.push(el("button", { onclick: () => setSolidcraft(false) }, "Turn off"));
  }
  return [line, ...acts, el("ul", { class: "bullets small muted" },
    el("li", {}, "SolidCraft is a CAD program. With it, apps show, measure and change STEP and other CAD files, and people edit them in the page."),
    el("li", {}, "All apps on this machine get it. An app that does not use it runs nothing more."),
    el("li", {}, "The live app and Stage get it in a few minutes. A dev box gets it when it restarts."))];
}

async function setSolidcraft(on) {
  const ok = await ask(on
    ? { title: "Turn on SolidCraft?", text: "hi downloads one copy for this machine: about 280 MB, 570 MB on the disk. Then each running app moves to a new box, on the same version and address.", ok: "Turn on" }
    : { title: "Turn off SolidCraft?", text: "Apps on this machine can't read or change CAD files after this. Models that they converted already still show. Each running app moves to a new box, on the same version and address.", ok: "Turn off" });
  if (!ok) return;
  try {
    const job = await api("/api/solidcraft", { on });
    cadJob = job.id;
    renderMachine(true);
    followJob(job);
    let now = job;
    while (now.state === "running") {
      await new Promise((resolve) => setTimeout(resolve, 2000));
      try { now = (await api("/api/job?id=" + encodeURIComponent(job.id) + "&from=" + Number.MAX_SAFE_INTEGER)).job; } catch (e) { if (e instanceof SignIn) return; }
    }
    if (now.state === "failed") toast("SolidCraft did not change. See the job's output in Jobs.", true);
    else {
      state.solidcraft = Object.assign({}, state.solidcraft, { on, version: on ? state.solidcraft.pinned : "" });
      toast(on ? "SolidCraft is on. A dev box gets it when it restarts." : "SolidCraft is off.");
    }
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); } finally { cadJob = ""; renderMachine(true); }
}

// The admins: the server's owner and admins, or the machine's own, in
// People under Server (or Admins on a machine without a server).
function renderAdmins() {
  if (!state) return;
  const list = $("admins-list");
  list.replaceChildren();
  // One list, the server's, on a machine that runs only the server; the
  // machine's own beside an org that keeps its admins apart.
  const orgAdmins = !!(state.org && !state.org.no_owner && !state.org_apart);
  const canChange = (!orgAdmins || state.me.owner) && state.me.machine;
  $("admin-add-open").hidden = !canChange;
  $("admin-add-email").hidden = !orgAdmins;
  $("admin-add-slack").required = orgAdmins;
  $("admin-add-slack").placeholder = orgAdmins ? "Their Slack member ID" : "Their Slack member ID (optional)";
  $("admin-add-name").placeholder = orgAdmins ? "Their hi user name, such as olga" : "Their name";
  $("admins-note").hidden = !orgAdmins && !state.org_apart;
  $("admins-note").textContent = orgAdmins ? "Each admin can also approve requests, in Slack and here." + (state.me.owner ? "" : " Only the owner adds and removes admins.")
    : state.org_apart ? "These admins run this machine and its apps. The owner and admins of the server are in the server section Admins. An admin of this machine is not an approver." : "";
  $("admins-title").textContent = orgAdmins ? "Server owner and admins" : "Machine admins";
  const query = $("people-search").value.trim().toLowerCase();
  const admins = state.admins.filter((a) => (!state.org_apart || a.machine) && (!query || [a.name, a.email, a.slack].join(" ").toLowerCase().includes(query)));
  if (!admins.length) list.append(el("li", { class: "empty" }, "No one matches."));
  for (const admin of admins) {
    const me = admin.name === state.me.name;
    const acts = el("span", { class: "actions" });
    acts.append(el("button", { onclick: () => newLink(admin, false), title: "Make a new link to copy. Their old link stops working." }, "New link"));
    if (admin.slack) acts.append(el("button", { onclick: () => newLink(admin, true), title: "Send a new link in a Slack DM. Their old link stops working." }, "By Slack"));
    if (!me && canChange && (!admin.owner || state.org_apart)) acts.append(el("button", { class: "danger", onclick: () => removeAdmin(admin) }, "Remove"));
    const what = el("span", { class: "what" }, adminPersonName(admin), me ? el("span", { class: "muted" }, " (you)") : null, admin.owner ? el("span", { class: "muted" }, " · server owner") : state.org_apart && admin.org ? el("span", { class: "muted" }, " · also a server admin") : null,
      el("span", { class: "muted small block" }, (admin.slack ? "Slack " + admin.slack : "no Slack member ID") + (admin.email ? " · " + admin.email : "")));
    const li = el("li", {}, what, acts);
    list.append(li);
    if (me && !admin.slack && !orgAdmins && !admin.org) {
      const form = el("form", { class: "stack slack-form", autocomplete: "off" },
        el("label", { for: "my-slack" }, "Your Slack member ID. With it, you open dev pages as yourself and get new links in a Slack DM. To find it in Slack, open your profile, click ⋮, then Copy member ID."),
        el("div", { class: "signin-row" }, el("input", { id: "my-slack", required: true, maxlength: "20", placeholder: "U012AB3CD" }), el("button", { class: "primary", type: "submit" }, "Save")));
      form.addEventListener("submit", async (event) => {
        event.preventDefault();
        try {
          await api("/api/admins", { action: "slack", name: admin.name, slack: $("my-slack").value.trim() });
          toast("Saved.");
          await refreshState();
        } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
      });
      list.append(el("li", { class: "plain" }, form));
    }
  }
}

async function update() {
  const ok = await ask({ title: state.latest ? "Update hi to " + state.latest + "?" : "Update hi?", text: "hi updates itself. Then it restarts the apps and this page on the new version. Each app lead stops for about 30 seconds. This page stops for about one second, then comes back.", ok: "Update" });
  if (!ok) return;
  try {
    const job = await api("/api/update", {});
    waitFor = state.version;
    toast("Updating hi. See the output in Jobs. This page comes back on the new version.", true);
    followJob(job);
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function newLink(admin, send) {
  try {
    const answer = await api("/api/admins", { action: "link", name: admin.name, send });
    if (answer.link) showLink("A new link for " + admin.name, answer.text + " Their old link has ended.", answer.link);
    else toast(answer.text);
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function removeAdmin(admin) {
  const ok = await ask({ title: "Remove " + admin.name + " from the admins?", text: "Their links and sign-ins stop now. If they can log in to the machine, they still can.", ok: "Remove" });
  if (!ok) return;
  try { toast((await api("/api/admins", { action: "remove", name: admin.name })).text); await refreshState(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

$("admin-add-open").addEventListener("click", () => { $("admin-add").hidden = false; $("admin-add-name").focus(); });
$("admin-add-cancel").addEventListener("click", () => { $("admin-add").hidden = true; });
$("admin-add").addEventListener("submit", async (event) => {
  event.preventDefault();
  const name = $("admin-add-name").value.trim(), slack = $("admin-add-slack").value.trim(), email = $("admin-add-email").value.trim(), send = $("admin-add-send").checked;
  try {
    const answer = await api("/api/admins", { action: "add", name, slack, email, send });
    $("admin-add").reset();
    $("admin-add").hidden = true;
    if (answer.link) showLink(name + " is an admin", answer.text, answer.link);
    else toast(answer.text);
    await refreshState();
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
});

$("netbird-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  try {
    const answer = await api("/api/netbird", { key: $("netbird-key").value });
    $("netbird-key").value = "";
    toast(answer.text, true);
    await refreshState();
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
});

// ---------------------------------------------------------------------------
// Other machines, and an app's Move… (hi_app_move.md): this machine's key,
// the machines it moves apps to, and the ones it takes apps from.

let machines = null;

async function refreshMachines() {
  const box = $("machines-view");
  if (!machines) box.replaceChildren(el("p", { class: "muted small" }, "Checking the other machines…"));
  try { machines = await api("/api/machines"); } catch (e) { if (!(e instanceof SignIn)) box.replaceChildren(el("p", { class: "error small" }, e.message)); return; }
  renderMachines();
}

function machineState(m) {
  if (m.takes) return el("span", { class: "muted small" }, " can take apps from this machine" + (m.version ? " · hi " + m.version : ""));
  return el("span", { class: "warn small" }, " " + (m.problem || "does not answer"));
}

function renderMachines() {
  const box = $("machines-view");
  if (!machines) return;
  const parts = [el("p", { class: "muted small" }, "hi can move an app to another machine. The addresses of the app do not change. A machine can take apps from another machine only if it has the key of that machine. The key lets it receive and start apps. It does not let it log in.")];

  // Where this machine moves apps to.
  const to = el("ul", { class: "list machines-list" });
  for (const m of machines.to) {
    to.append(el("li", {}, el("span", { class: "what" }, el("span", { class: "dot " + (m.takes ? "idle" : "bad"), "aria-hidden": "true" }), el("strong", {}, m.name), machineState(m)),
      el("span", { class: "actions" }, el("button", { class: "small", onclick: () => forgetMachine(m.name) }, "Remove"))));
    if (!m.takes) to.append(el("li", { class: "plain" }, machineFix(m)));
  }
  if (!machines.to.length) to.append(el("li", { class: "empty" }, "No machines yet. Add one here, or with Move… on an app."));
  const addTo = el("form", { class: "signin-row", autocomplete: "off" }, input({ placeholder: "Name on NetBird, for example " + machines.machine, title: "Name of the other machine on NetBird. This machine is " + machines.machine + ".", "aria-label": "A machine to move apps to", required: true }), el("button", { type: "submit" }, "Add"));
  addTo.addEventListener("submit", async (event) => {
    event.preventDefault();
    try { await api("/api/machines", { action: "to", name: addTo.querySelector("input").value.trim() }); addTo.reset(); await refreshMachines(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  });
  parts.push(el("h3", {}, "Moves apps to"), to, addTo);

  // This machine's key, for another machine to take apps from it.
  parts.push(el("h3", {}, "This machine's key"),
    el("p", { class: "muted small" }, "To let another machine take apps from this one, paste this line on its admin page, under Takes apps from. Or run the line on that machine, as the account that runs hi."),
    el("div", { class: "key-line" }, el("code", {}, machines.line), el("button", { class: "small", onclick: () => copyText(machines.line) }, "Copy")));

  // Where this machine takes apps from.
  const from = el("ul", { class: "list machines-list" });
  for (const name of machines.from) {
    from.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, name)), el("span", { class: "actions" }, el("button", { class: "small danger", onclick: () => untakeMachine(name) }, "Remove"))));
  }
  if (!machines.from.length) from.append(el("li", { class: "empty" }, "None. No machine can move apps to this machine."));
  const pasted = el("textarea", { rows: "2", maxlength: "800", placeholder: "Key of the other machine. Its admin page shows the key under This machine's key.", "aria-label": "Key of the other machine", required: true });
  const take = el("form", { class: "stack", autocomplete: "off" }, pasted, el("div", { class: "buttons" }, el("button", { class: "primary", type: "submit" }, "Take apps from it")));
  take.addEventListener("submit", async (event) => {
    event.preventDefault();
    try { toast((await api("/api/machines", { action: "take", key: pasted.value })).text); take.reset(); await refreshMachines(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  });
  parts.push(el("h3", {}, "Takes apps from"), from, take);
  box.replaceChildren(...parts);
}

// machineFix says what to do about a machine that doesn't take apps from
// this one: the line to paste there, or why it may not answer.
function machineFix(m) {
  const again = el("button", { class: "small", onclick: () => refreshMachines() }, "Check again");
  if ((m.problem || "").includes("doesn't take apps")) {
    return el("div", { class: "machine-fix small" },
      el("p", {}, "Open the admin page of " + m.name + ". Go to Machine, Other machines. Paste this line under Takes apps from. Or run the line on " + m.name + ", as the account that runs hi."),
      el("div", { class: "key-line" }, el("code", {}, machines.line), el("button", { class: "small", onclick: () => copyText(machines.line) }, "Copy")),
      el("div", { class: "data-actions" }, again));
  }
  return el("div", { class: "machine-fix small" },
    el("p", {}, "Check the name. Use the name of the machine on NetBird. This machine is " + machines.machine + ". The other machine must be on, on NetBird, and have hi."),
    el("div", { class: "data-actions" }, again));
}

// movedView is an app that moved to another machine: where, and how the
// move went.
function movedView(m) {
  const seconds = (n) => (n >= 90 ? Math.round(n / 60) + " minutes" : n + " seconds");
  const facts = el("dl", { class: "facts" });
  const fact = (term, value) => { if (value) facts.append(el("dt", {}, term), el("dd", {}, value)); };
  fact("Moved", new Date(m.at).toLocaleString() + " (" + ago(m.at) + ")" + (m.by ? ", by " + m.by : ""));
  fact("Copied", m.size ? size(m.size) + " (folder, secrets, NetBird identity and snapshots)" : "");
  fact("Took", m.took ? seconds(m.took) : "");
  fact("Stopped for", m.stopped ? seconds(m.stopped) + ". hi copied the last changes and started the app there." : "");
  fact("Snapshot", m.snapshot ? m.snapshot + ". hi took it here just before the move." : "");
  fact("Folder here", m.folder ? el("code", {}, m.folder) : "");
  const actions = el("div", { class: "data-actions" });
  if (m.admin) actions.append(el("a", { class: "button-like primary", href: m.admin, target: "_blank", rel: "noopener noreferrer" }, "Open the admin page of " + m.to + " ↗"));
  actions.append(el("button", { onclick: () => forgetMoved(m.app) }, "Remove from this list"));
  return [
    el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, m.app), el("span", { class: "pill open" }, "moved"), el("span", { class: "muted" }, "to " + m.to)),
    el("p", { class: "note" }, m.app + " runs on " + m.to + " now. Its addresses, people, links and Slack channel did not change. Manage it on the admin page of " + m.to + "."),
    facts, actions,
    el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
      el("li", {}, "To bring the app back, open the admin page of " + m.to + ". Open " + m.app + ", click Move…, and pick " + (state && state.move_name ? state.move_name : "this machine") + "."),
      el("li", {}, "hi keeps the app folder on this machine. A move back copies only the changes."),
      el("li", {}, "Remove from this list does not delete the folder.")))];
}

async function forgetMoved(app) {
  try { toast((await api("/api/machines", { action: "forget-moved", name: app })).text); await refreshState(); openView(""); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function forgetMachine(name) {
  try { await api("/api/machines", { action: "forget", name }); await refreshMachines(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

async function untakeMachine(name) {
  const ok = await ask({ title: "Stop taking apps from " + name + "?", text: name + " cannot move apps to this machine after this. Apps that it moved here stay.", ok: "Stop" });
  if (!ok) return;
  try { toast((await api("/api/machines", { action: "untake", name })).text); await refreshMachines(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

// moveApp is Move…: pick a machine, see what it has and lacks for the app,
// then move it as a job.
async function moveApp(app) {
  const dialog = $("move-dialog");
  let picked = "";
  let checking = 0;
  $("move-title").textContent = "Move " + app + " to another machine";
  $("move-text").textContent = "The lead, production, stage and the dev page stop for about one minute. Then they run on the other machine, at the same addresses. hi copies the data, snapshots and secrets of the app. The folder stays on this machine, with a note that tells where the app went.";
  $("move-ok").disabled = true;
  $("move-check").replaceChildren();
  const list = $("move-list");
  const draw = () => {
    list.replaceChildren();
    if (machines) $("move-add-name").placeholder = "Name of another machine on NetBird, for example " + machines.machine;
    const known = machines ? machines.to : [];
    for (const m of known) {
      const li = el("li", { role: "option", "aria-selected": String(m.name === picked), tabindex: "0" },
        el("span", { class: "what" }, el("span", { class: "dot " + (m.takes ? "idle" : "bad"), "aria-hidden": "true" }), el("strong", {}, m.name), machineState(m)));
      li.addEventListener("click", () => pick(m.name));
      li.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(m.name); } });
      list.append(li);
    }
    if (!machines) list.append(el("li", { class: "empty" }, "Checking the other machines…"));
    else if (!known.length) list.append(el("li", { class: "empty" }, "No machines yet. Add the machine to move the app to."));
  };
  const pick = async (name) => {
    picked = name;
    draw();
    $("move-ok").disabled = true;
    const box = $("move-check");
    box.replaceChildren(el("p", { class: "muted small" }, "Checking " + name + " for " + app + "…"));
    const mine = ++checking;
    let view;
    try { view = await api("/api/move/check", { app, machine: name }); } catch (e) { if (mine === checking && !(e instanceof SignIn)) box.replaceChildren(el("p", { class: "error small" }, e.message)); return; }
    if (mine !== checking) return;
    const parts = [];
    if (view.error) {
      parts.push(el("p", { class: "error small" }, view.error + "."));
      if (view.access) {
        parts.push(el("p", { class: "small" }, "Open the admin page of " + view.machine + ". Go to Machine, Other machines. Paste this line under Takes apps from. Or run the line on " + view.machine + ", as the account that runs hi. Then pick the machine again."),
          el("div", { class: "key-line" }, el("code", {}, view.access), el("button", { class: "small", onclick: () => copyText(view.access) }, "Copy")));
      }
    } else {
      parts.push(el("p", { class: "small" }, view.machine + " runs hi " + view.version + ". The folder goes to ", el("code", {}, view.folder), " on that machine."));
      if (view.problems.length) parts.push(el("p", { class: "error small" }, "Fix these first:"), el("ul", { class: "small" }, ...view.problems.map((p) => el("li", {}, p))));
      if (view.warnings.length) parts.push(el("p", { class: "warn small" }, "These work differently on that machine:"), el("ul", { class: "small" }, ...view.warnings.map((w) => el("li", {}, w))));
      if (!view.problems.length) parts.push(el("p", { class: "muted small" }, "Nothing stops the move."));
      $("move-ok").disabled = view.problems.length > 0;
    }
    box.replaceChildren(...parts);
    // What the check found about the machine shows in the list too.
    if (machines) { const m = machines.to.find((x) => x.name === name); if (m) { m.takes = !view.access && !(view.error || "").includes("doesn't answer"); if (view.version) m.version = view.version; m.problem = view.access ? "doesn't take apps from this machine yet" : m.takes ? "" : view.error; draw(); } }
  };
  $("move-add").onsubmit = async (event) => {
    event.preventDefault();
    const name = $("move-add-name").value.trim();
    if (!name) return;
    try {
      const answer = await api("/api/machines", { action: "to", name });
      $("move-add-name").value = "";
      if (machines && !machines.to.some((m) => m.name === answer.machine.name)) machines.to.push(answer.machine);
      pick(answer.machine.name);
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  };
  const close = () => { checking++; dialog.close(); };
  $("move-cancel").onclick = close;
  $("move-ok").onclick = async () => {
    if (!picked) return;
    const machine = picked;
    close();
    try {
      const job = await api("/api/action", { app, action: "move", machine });
      toast("Moving " + app + " to " + machine + ". See the progress in Jobs.", true);
      followJob(job);
      const wait = async () => {
        let answer;
        try { answer = await api("/api/job?id=" + encodeURIComponent(job.id) + "&from=0"); } catch (e) { setTimeout(wait, 3000); return; }
        if (answer.job.state === "running") { setTimeout(wait, 3000); return; }
        await refreshState();
        if (openApp === app) { detail = null; refreshDetail(); }
        if (answer.job.state === "done") toast(app + " moved to " + machine + " and runs there now.", true);
        else toast(app + " did not move. It runs here as before. See the reason in Jobs.", true);
      };
      setTimeout(wait, 3000);
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  };
  draw();
  dialog.showModal();
  if (!machines) refreshMachines().then(draw);
  else api("/api/machines").then((fresh) => { machines = fresh; draw(); }).catch(() => {});
}

