// ---------------------------------------------------------------------------
// People across apps, and the machine's keys

// People: one row a person, joined by email across the apps and their
// Slack workspaces (hi_people.md). A person opens in the middle, as an
// app does, with their level in each app, their SSH key, their sign-ins,
// and Remove from everything. The grid shows every level at once.
let peopleApps = null;   // /api/people
let peopleGrid = false;  // the grid instead of the list
let peopleFilter = "";   // an app, or ""
let personOpen = "";     // the person in the middle: their key, or "new"
let slackPeople = null;  // the workspaces' people, for Add person
async function refreshPeopleApps() {
  try { peopleApps = await api("/api/people"); } catch (e) { return; }
  if (viewShown("people")) renderPeople();
  if (middle.startsWith(":person/")) renderPerson();
}
const levelWords = { owner: "Owner", pro: "Developer", vibe: "Developer", contributor: "Contributor" };
function personTitle(person) { return person.name || person.email || person.key; }
function personSummary(person) {
  const apps = Object.keys(person.levels).sort();
  if (!apps.length) return "no access level in any app";
  const counts = {};
  for (const app of apps) counts[person.levels[app]] = (counts[person.levels[app]] || 0) + 1;
  if (apps.length > 2) return Object.entries(counts).map(([level, n]) => levelWords[level] + " in " + n).join(" · ");
  return apps.map((app) => app + ": " + levelWords[person.levels[app]]).join(" · ");
}
// The People dropdown's choice for the server's owner and admins.
const peopleServer = ":server";
function adminPersonName(admin) {
  const person = peopleApps && admin.email && peopleApps.people.find((x) => x.email && x.email.toLowerCase() === admin.email.toLowerCase());
  if (!person) return el("strong", {}, admin.name);
  return el("button", { class: "link-button", title: "Apps, Slack and sign-ins of this person", onclick: () => openPerson(person.key) }, el("strong", {}, admin.name));
}
function peopleAppsBlock() {
  const p = peopleApps;
  const box = el("div", { class: "pad" });
  if (!p) return box;
  const tools = el("div", { class: "people-tools" });
  const server = state && (state.admins || []).length ? el("option", { value: peopleServer, selected: peopleFilter === peopleServer }, state.org && !state.org.no_owner ? "Server" : "Admins") : null;
  if (!server && peopleFilter === peopleServer) peopleFilter = "";
  const filter = el("select", { "aria-label": "Show people of" }, el("option", { value: "" }, "All apps"), server, ...p.apps.map((app) => el("option", { value: app, selected: app === peopleFilter }, app)));
  filter.addEventListener("change", () => { peopleFilter = filter.value; renderPeople(); });
  const toggle = el("div", { class: "chips", role: "group", "aria-label": "View" },
    el("button", { "aria-pressed": String(!peopleGrid), onclick: () => { peopleGrid = false; renderPeople(); } }, "List"),
    el("button", { "aria-pressed": String(peopleGrid), onclick: () => { peopleGrid = true; renderPeople(); } }, "Grid"));
  const onServer = peopleFilter === peopleServer;
  $("people-admins").hidden = !onServer;
  tools.append(filter, el("span", { class: "grow" }), ...(onServer ? [] : [toggle]));
  box.append(tools);
  if (onServer) { renderAdmins(); return box; }
  if (!p.mail) box.append(el("p", { class: "note muted small" }, "This machine does not send email. People can sign in only with Slack links. ", el("button", { class: "link-button", "data-nav": "", onclick: () => showView("keys") }, "Set up email"), "."));
  if ((p.no_email || []).length) box.append(el("p", { class: "note muted small" }, "The Slack apps of " + p.no_email.join(", ") + " do not have the users:read.email scope. So hi cannot find the email of their people. A person can show two times. A person can sign in by email only after you give their address. Add the scope, then click Reinstall to Workspace."));
  const query = $("people-search").value.trim().toLowerCase();
  const people = p.people.filter((x) => (!query || [x.name, x.email, x.key, ...x.slack].join(" ").toLowerCase().includes(query)) && (!peopleFilter || x.levels[peopleFilter]));
  if (peopleGrid) box.append(peopleGridBlock(p, people));
  else {
    const list = el("ul", { class: "stask-list person-list" });
    for (const person of people) {
      const bits = [personSummary(person)];
      if (person.admin) bits.push("admin");
      if (person.face_time >= 60) bits.push(faceTime(person.face_time) + " on dev pages");
      list.append(el("li", { class: middle === ":person/" + person.key ? "current" : "" },
        el("button", { class: "stask-row person-row", onclick: () => openPerson(person.key), title: person.email || person.key },
          el("span", { class: "person-line" }, el("span", { class: "stask-title" }, personTitle(person)),
            el("span", { class: "muted small person-signed" }, person.signed_in ? ago(person.signed_in) : "")),
          el("span", { class: "muted small person-sub" }, (person.email || "no email yet") + " · " + bits.join(" · ")))));
    }
    if (!people.length) list.append(el("li", { class: "empty" }, p.people.length ? "No one matches." : "No people yet."));
    box.append(list);
  }
  const domains = (p.domains || []).join(", ");
  box.append(el("p", { class: "muted small" }, "Email domains of the organisation: " + (domains || "any") + " ",
    el("button", { class: "link-button", onclick: async () => {
      const answer = await ask({ title: "Email domains of the organisation", text: "A new person must have an address in one of these domains. You can allow a person from outside the organisation. If this is empty, all addresses are allowed.", ok: "Save", field: domains || "corp.example, corp-labs.example", fieldCheck: () => "" });
      if (answer === false) return;
      try { toast((await api("/api/person", { action: "domains", domains: answer.field })).text); refreshPeopleApps(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
    } }, "Change")));
  return box;
}
function peopleGridBlock(p, people) {
  const table = el("table", { class: "people-matrix people-grid" });
  table.append(el("tr", {}, el("th", {}, ""), ...p.apps.map((a) => el("th", { title: a }, a))));
  for (const person of people) {
    table.append(el("tr", {}, el("th", { scope: "row", title: person.email || person.key }, el("button", { class: "link-button", onclick: () => openPerson(person.key) }, personTitle(person))),
      ...p.apps.map((app) => {
        const level = person.levels[app] || "none";
        return el("td", {}, el("button", { class: "level-badge level-" + level, title: personTitle(person) + " in " + app + ": " + (levelWords[level] || "no access level") + ". Click to change.", onclick: () => openPerson(person.key) }, level === "none" ? "·" : levelWords[level]));
      })));
  }
  return el("div", { class: "matrix-scroll" }, table);
}

function openPerson(key) {
  personOpen = key;
  setMiddle(":person/" + key);
  if (narrow()) { panes.left.open = false; keepPanes(); renderPanes(); }
  moved();
  if (viewShown("people")) renderPeople();
  if (!peopleApps) refreshPeopleApps(); else renderPerson();
}

async function personDo(change, said) {
  try {
    const answer = await api("/api/person", change);
    toast(said || answer.text, true);
    if (answer.key && personOpen !== "new" && answer.key !== personOpen) openPerson(answer.key);
    await refreshPeopleApps();
    return answer;
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return null; }
}

// outsideWords is the box that lets in an address outside the
// organisation's domains, or "" when none are set and any address goes.
function outsideWords() {
  const domains = (peopleApps && peopleApps.domains) || [];
  if (!domains.length) return "";
  return "Allow this address. It is not at " + (domains.length === 1 ? domains[0] : domains.slice(0, -1).join(", ") + " or " + domains[domains.length - 1]);
}

function renderPerson() {
  const box = $("person");
  if (personOpen === "new") { box.replaceChildren(...addPersonView()); return; }
  const p = peopleApps;
  if (!p) { box.replaceChildren(el("p", { class: "muted" }, "…")); return; }
  const person = p.people.find((x) => x.key === personOpen);
  if (!person) { box.replaceChildren(el("p", { class: "muted" }, "The person " + personOpen + " is not on this machine now.")); return; }
  const title = personTitle(person);
  const parts = [el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, title), person.admin ? el("span", { class: "pill open" }, "admin") : null, person.outside ? el("span", { class: "pill" }, "outside the organisation") : null,
    el("span", { class: "grow" }),
    el("button", { class: "small", disabled: !person.email || !p.mail, title: !person.email ? "Give an email address first" : !p.mail ? "This machine does not send email yet. Set it up in Keys, Email." : "Send one email with a link to each app of this person", onclick: async () => {
      if (await ask({ title: "Send sign-in links to " + person.email + "?", text: "hi sends one email. It has a sign-in link to the dev page or the app, for each app where the person has an access level" + (person.admin ? ", and a link to this page" : "") + ". Each link works one time, for three days.", ok: "Send" })) personDo({ action: "invite", key: person.key });
    } }, "Email a sign-in link"))];
  // Who they are.
  const who = el("dl", { class: "person-facts" });
  const editEmail = el("button", { class: "link-button", onclick: async () => {
    const answer = await ask({ title: person.email ? "Name of " + title : "Email for " + title, text: person.email ? "The name that people use. It shows here and in the app links." : "The email connects the Slack accounts of the person. It also lets them sign in by email. hi gets the email from Slack if the Slack app has users:read.email.", ok: "Save", field: person.email ? title : "anna@corp.example", check: person.email ? "" : outsideWords() });
    if (!answer) return;
    personDo(person.email ? { action: "update", key: person.key, name: answer.field } : { action: "update", key: person.key, email: answer.field, name: person.name, outside: answer.checked });
  } }, person.email ? "Rename" : "Add an email");
  who.append(el("dt", {}, "Email"), el("dd", {}, person.email || el("span", { class: "muted" }, "none yet"), " ", editEmail));
  who.append(el("dt", {}, "Slack"), el("dd", {}, person.slack.length ? person.slack.join(", ") : el("span", { class: "muted" }, "not found in the Slack workspaces of the apps"),
    person.email ? el("span", {}, " ", el("button", { class: "link-button", onclick: async () => {
      const answer = await ask({ title: "Slack account of this person", text: "Their member ID in a workspace where Slack has a different email for them. To find it in Slack, open their profile, click ⋮, then Copy member ID.", ok: "Link", field: "U07ABC123" });
      if (answer) personDo({ action: "update", key: person.key, slack: answer.field });
    } }, "Link an account")) : null));
  who.append(el("dt", {}, "SSH key"), el("dd", {}, person.ssh_key || el("span", { class: "muted" }, "none"), " ",
    person.email ? el("button", { class: "link-button", onclick: async () => {
      const answer = await ask({ title: "SSH key of " + title, text: "Paste their public key, for example the contents of ~/.ssh/id_ed25519.pub. hi puts it in the dev box of each app where they are an owner or developer. This also applies to apps where they get that level later. Their old key stops working.", ok: "Save", field: "ssh-ed25519 AAAA…" });
      if (answer) personDo({ action: "key", key: person.key, ssh_key: answer.field });
    } }, person.ssh_key ? "New key" : "Set key") : null,
    person.ssh_key && person.email ? el("button", { class: "link-button", onclick: async () => { if (await ask({ title: "Remove the SSH key of " + title + "?", text: "hi removes it from the dev box of each app. They cannot SSH in after this.", ok: "Remove" })) personDo({ action: "key", key: person.key, ssh_key: "" }); } }, "Remove") : null));
  who.append(el("dt", {}, "On dev pages"), el("dd", { title: "Time with a dev page open, shown, and in use. A window without a key, click, or scroll for 3 minutes does not count." }, person.face_time >= 60 ? faceTime(person.face_time) : el("span", { class: "muted" }, "not yet")));
  who.append(el("dt", {}, "Signed in"), el("dd", {}, person.signed_in ? "by email " + ago(person.signed_in) : "never by email", person.invited ? el("span", { class: "muted" }, " · invited " + ago(person.invited)) : null));
  parts.push(who);
  // Their level in each app.
  parts.push(el("h2", {}, "Apps"));
  const table = el("table", { class: "people-matrix person-apps" });
  for (const app of p.apps) {
    const level = person.levels[app] || "none";
    table.append(el("tr", {}, el("th", { scope: "row" }, el("button", { class: "link-button", onclick: () => openView(app, "people") }, app)),
      el("td", {}, levelSelect(level, title + " in " + app, async (next, select) => {
        const words = { owner: "an owner", pro: "a developer", contributor: "a contributor", none: "nobody in it" };
        if (!(await ask({ title: "Make " + title + " " + words[next] + " of " + app + "?", text: next === "none" ? "They lose their access level in this app, their private links and their SSH key there. hi tells the app channel." : "hi tells the app channel." + (next === "owner" ? " An owner has only the owner level. Their old level goes." : "") + (person.email || person.slack.length ? "" : ""), ok: "Change" }))) { select.value = level; return; }
        if (!(await personDo({ action: "levels", key: person.key, levels: { [app]: next } }))) select.value = level;
      })),
      el("td", { class: "muted small" }, person.ids[app] && person.ids[app] !== person.email ? "as " + person.ids[app] : "")));
  }
  parts.push(el("div", { class: "matrix-scroll" }, table),
    el("p", { class: "muted small" }, "hi tells the app channel about each change. If the person has a Slack account in the workspace of the app, hi adds them by that account. Then the lead and Slack know them. hi adds other people by email."));
  // Leaving.
  parts.push(el("h2", {}, "Remove"), el("div", { class: "data-actions" }, el("button", { class: "danger", onclick: async () => {
    const typed = person.email || person.key;
    if (await ask({ title: "Remove " + title + " from everything?", text: "They lose their access level in all apps. Their links and sign-ins stop at their next click. hi removes their SSH key from all dev boxes and removes them from this machine. hi tells each app channel. If they are the only owner of an app, they stay owner until the app has another owner.", ok: "Remove", typed })) {
      const answer = await personDo({ action: "remove", key: person.key });
      if (answer) openView("");
    }
  } }, "Remove from everything…")));
  box.replaceChildren(...parts);
}

async function loadSlackPeople() {
  if (slackPeople) return slackPeople;
  try { slackPeople = await api("/api/people/slack"); } catch (e) { slackPeople = []; }
  return slackPeople;
}

function addPersonView() {
  const p = peopleApps || { apps: [], mail: false };
  const email = el("input", { type: "email", required: true, maxlength: "200", placeholder: "anna@corp.example", "aria-label": "Their email", autocomplete: "off", list: "slack-people" });
  const name = el("input", { maxlength: "80", placeholder: "Their name, as people know them", "aria-label": "Their name", autocomplete: "off" });
  const options = el("datalist", { id: "slack-people" });
  loadSlackPeople().then((list) => {
    for (const x of list) if (x.email) options.append(el("option", { value: x.email }, (x.real_name || x.name) + " · " + "Slack of " + x.app));
  });
  email.addEventListener("change", () => {
    const found = (slackPeople || []).find((x) => x.email === email.value.trim().toLowerCase());
    if (found && !name.value.trim()) name.value = found.real_name || found.name;
  });
  const outside = el("input", { type: "checkbox" });
  const invite = el("input", { type: "checkbox", checked: p.mail, disabled: !p.mail });
  const levels = {};
  const table = el("table", { class: "people-matrix person-apps" });
  for (const app of p.apps) table.append(el("tr", {}, el("th", { scope: "row" }, app), el("td", {}, levelSelect("none", "Access level in " + app, (v) => { levels[app] = v; }))));
  const error = el("p", { class: "error small" });
  const form = el("form", { class: "stack person-add", autocomplete: "off" },
    el("label", { class: "field" }, el("span", { class: "muted small" }, "Email. It identifies the person in all apps and Slack workspaces. Pick a person from Slack, or type an address."), email, options),
    el("label", { class: "field" }, el("span", { class: "muted small" }, "Their name"), name),
    outsideWords() ? el("label", { class: "check small" }, outside, " " + outsideWords()) : null,
    p.apps.length ? el("div", { class: "field" }, el("span", { class: "muted small" }, "Access level in each app. hi tells the app channel about each change."), el("div", { class: "matrix-scroll" }, table)) : null,
    el("label", { class: "check small" }, invite, " " + (p.mail ? "Send them an email with a sign-in link to each app" : "Send them an email with sign-in links (this machine does not send email yet. Set it up in Keys, Email)")),
    error, el("div", { class: "buttons" }, el("button", { type: "button", onclick: () => openView("") }, "Cancel"), el("button", { class: "primary", type: "submit" }, "Add")));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    error.textContent = "";
    if (!email.value.trim()) { error.textContent = "Type their email."; email.focus(); return; }
    const chosen = Object.fromEntries(Object.entries(levels).filter(([, v]) => v !== "none"));
    try {
      const answer = await api("/api/person", { action: "add", email: email.value.trim(), name: name.value.trim(), outside: outside.checked, levels: chosen, invite: invite.checked });
      toast(answer.text, true);
      await refreshPeopleApps();
      openPerson(answer.key);
    } catch (e) { if (!(e instanceof SignIn)) error.textContent = e.message; }
  });
  return [el("div", { class: "admin-head" }, el("h1", { class: "admin-title" }, "Add a person")),
    el("p", { class: "purpose" }, "Add a person to this machine by email, with or without Slack. hi uses the email to find their Slack accounts in the workspaces of the apps."), form];
}

let machineKeys = null;
// Email: how the machine sends sign-in links and invitations
// (hi_people.md). The password is never shown.
let mailSettings = null;
async function refreshMail() {
  try { mailSettings = await api("/api/mail"); } catch (e) { return; }
  if (viewShown("keys")) renderKeys();
}
function mailBlock() {
  const m = mailSettings;
  const box = el("div", {});
  box.append(el("h2", {}, "Email"));
  if (!m) return box;
  box.append(el("p", { class: "small incident-head" }, el("span", { class: "dot " + (m.on ? "idle" : ""), "aria-hidden": "true" }),
    m.on ? "From " + (m.name ? m.name + " <" + m.from + ">" : m.from) + ", through " + m.host + ":" + m.port + " (" + m.security + ")" : "Not set up. People can sign in only with Slack links."));
  const field = (name, placeholder, value, type) => el("input", { name, type: type || "text", placeholder, value: value || "", "aria-label": placeholder, autocomplete: "off", maxlength: "200" });
  const host = field("host", "SMTP server, for example smtp.corp.example", m.host);
  const port = field("port", "Port: 587, or 465 for TLS", m.port ? String(m.port) : "");
  const security = el("select", { "aria-label": "Security" }, ...[["starttls", "STARTTLS (587)"], ["tls", "TLS from the start (465)"], ["none", "None (a relay on the network)"]].map(([v, t]) => el("option", { value: v, selected: (m.security || "starttls") === v }, t)));
  const user = field("user", "User name, if the server needs one", m.username);
  const password = field("password", m.password_set ? "Password (saved. Type to change it)" : "Password", "", "password");
  const from = field("from", "From address, for example hi@corp.example", m.from);
  const name = field("name", "From name, for example hi on " + (state ? state.machine : "this machine"), m.name);
  const form = el("form", { class: "machine-block stack", autocomplete: "off" }, host, el("div", { class: "signin-row" }, port, security), user, password, from, name,
    el("div", { class: "buttons" }, el("button", { class: "primary", type: "submit" }, "Save")));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      toast((await api("/api/mail", { host: host.value.trim(), port: Number(port.value.trim()) || 0, security: security.value, username: user.value.trim(), password: password.value, from: from.value.trim(), name: name.value.trim() })).text);
      refreshMail();
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  });
  box.append(form);
  if (m.on) box.append(el("div", { class: "data-actions" },
    el("button", { class: "small", onclick: async () => {
      const answer = await ask({ title: "Send a test email", text: "hi sends a short email to this address. This checks that the machine can send email.", ok: "Send", field: "you@corp.example" });
      if (!answer) return;
      try { toast((await api("/api/mail", { test: answer.field })).text, true); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
    } }, "Send a test"),
    el("button", { class: "small danger", onclick: async () => {
      if (!(await ask({ title: "Stop sending email?", text: "Nobody can sign in by email until you set it up again. Slack links continue to work.", ok: "Stop" }))) return;
      try { toast((await api("/api/mail", { off: true })).text); refreshMail(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
    } }, "Turn off")));
  box.append(el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "hi sends only sign-in links, codes and invitations. It does not track who opens them."),
    el("li", {}, "Ask your IT team for an SMTP account, or a relay that lets this machine send."),
    el("li", {}, "Also ask for SPF and DKIM records for the From domain. Without them, the emails go to spam."))));
  return box;
}

// ---------------------------------------------------------------------------
// The server's vault, first in Keys (hi_server_vault.md): open or locked,
// Unlock and Lock, the ways it opens, the recovery key for the owner,
// each path's versions with Rollback and Forget, and removed apps'
// settings with Purge. No value is ever on the page.

let vaultView = null;
let vaultHistory = null; // { path, versions }
// refreshVault redraws the vault; a poll waits while someone types, a
// change of theirs (force) doesn't.
async function refreshVault(force) {
  try { vaultView = await api("/api/vault"); } catch (e) { return; }
  if (viewShown("keys")) renderKeys();
  const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (orgOpen() && orgSection === "vault" && (force || !typing)) renderOrgSection();
}

