// ---------------------------------------------------------------------------
// An app's Network and Data, the machine's Network, and Advisories.

function sectionNetwork(s) {
  const parts = [el("p", { class: "purpose" }, "How people reach the app: the NetBird peer, the address names, the allowed addresses and the sign-in.")];
  // NetBird.
  const nb = el("input", { type: "password", placeholder: "NetBird setup key", "aria-label": "NetBird setup key", class: "wide-input" });
  parts.push(el("h2", {}, "NetBird"), el("p", { class: "small incident-head" }, el("span", { class: "dot " + (s.joined ? "idle" : "blocked"), "aria-hidden": "true" }), s.joined ? (s.peer ? "The peer " + s.peer + " is on NetBird." : "The dev box is on NetBird.") : "The dev box did not join NetBird."),
    el("pre", { class: "job-output short" }, s.dev),
    !s.joined && s.server_netbird ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("netbird", { from: "server" }, "The dev box joins NetBird within one minute.") }, "Join with the server's key")) : null,
    el("div", { class: "data-actions" }, nb, el("button", { class: "small", onclick: () => change("netbird", { key: nb.value.trim() }, "The dev box joins NetBird within one minute.") }, s.joined ? "Join again" : "Join")),
    el("p", { class: "muted small" }, "In the NetBird dashboard, click Add Peer → Server. Make a one-off key with the auto-group hi-" + s.name + ". hi uses it one time, then deletes it."));
  // Addresses.
  let mode = s.mode;
  const host = el("input", { value: s.host || "", placeholder: "demo.corp.example", class: "wide-input", "aria-label": "Host name" });
  const production = el("input", { value: s.names ? s.names.production || "" : "", placeholder: "demo.example.com", class: "wide-input", "aria-label": "Production name" });
  const https = el("input", { type: "checkbox" }); https.checked = s.names ? !!s.names.https : true;
  const extra = el("div", { class: "stack" });
  const draw = () => {
    extra.replaceChildren();
    if (mode === "host") extra.append(field("Name that your IT team keeps. It is an A record to the NetBird address of the app.", host));
    if (mode === "names") extra.append(field("Production name. Stage and the dev page use names under it.", production), el("label", { class: "check small" }, https, " A proxy of your IT team handles TLS, so the links use https"));
  };
  const options = [];
  if (s.domain) options.push(["domain", "The domain of this machine, on https"]);
  options.push(["names", "A name for each address, kept by your IT team"], ["host", "One name kept by your IT team, with ports"], ["netbird", s.peer ? "The NetBird name, " + s.peer + ", on plain http" : "The NetBird name of the dev box, on plain http"]);
  parts.push(el("h2", {}, "Addresses"), el("p", { class: "small" }, "Now: " + s.addresses + "."),
    s.taken ? el("ul", { class: "bullets small error" }, el("li", {}, s.taken + "."), el("li", {}, "hi keeps the app on its NetBird name until the name is free."),
      el("li", {}, "Rename the app on one of the machines (hi app rename), or ask who has the name.")) : null,
    el("ul", { class: "list" }, ...s.urls.map((u) => el("li", {}, el("span", { class: "what" }, el("strong", {}, u.what), " ", el("span", { class: "muted small" }, u.waits ? "after the dev box joins NetBird" : shown(u.url)))))),
    radios("n-addr", options, mode, (v) => { mode = v; draw(); }), extra,
    el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => {
      if (!(await ask({ title: "Change the addresses of " + s.name + "?", text: "The app restarts. The owners get the new dev page link in Slack. Links to the old addresses stop working.", ok: "Change" }))) return;
      change("addresses", { mode, host: host.value.trim(), production: production.value.trim(), https: https.checked }, "Changing the addresses");
    } }, "Change addresses")));
  draw();
  if (s.domain) {
    const on = el("input", { type: "checkbox" }); on.checked = s.domain_on;
    on.addEventListener("change", () => change("domain", { on: on.checked }));
    parts.push(el("label", { class: "check small" }, on, " Fixed names: production at " + s.name + "." + s.domain + " and stage at " + s.name + "-preview." + s.domain));
  }
  // Who gets in.
  const ips = el("input", { value: s.allow_ips.join(","), placeholder: "any address with the link", class: "wide-input", "aria-label": "Allowed addresses" });
  parts.push(el("h2", {}, "Allowed addresses"), el("p", { class: "muted small" }, "Stage and production let in only these IPs or ranges. hi sets this in NetBird Access Control, with the domain token. If this is empty, any address with the link can get in."),
    el("div", { class: "data-actions" }, ips, el("button", { class: "small", onclick: () => change("allowip", { ips: ips.value.trim() }) }, "Save")));
  // Sign-in.
  const provider = el("select", { "aria-label": "Sign-in provider" });
  provider.append(el("option", { value: "" }, "None. The link is enough"), ...s.providers.map((p) => el("option", { value: p }, p)));
  const domains = el("input", { placeholder: "example.com (optional)", class: "wide-input", "aria-label": "Email domains" });
  const groups = el("input", { placeholder: "a group (optional)", class: "wide-input", "aria-label": "Groups" });
  const anyone = el("input", { type: "checkbox" });
  parts.push(el("h2", {}, "Sign-in"), el("pre", { class: "job-output short" }, s.sso),
    s.providers.length ? el("div", { class: "stack" }, field("Provider", provider), field("Only these email domains", domains), field("Only these groups", groups), el("label", { class: "check small" }, anyone, " Anyone who signs in with this provider"),
      el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("sso", { sso: provider.value, domains: domains.value.trim(), groups: groups.value.trim(), anyone: anyone.checked }) }, "Save"))) : el("p", { class: "muted small" }, "This machine has no sign-in provider yet. Add one in Network, on the left."));
  // hi's check of the sites the dev box asks for.
  const checkOn = s.sites_check !== "off";
  parts.push(el("h2", {}, "Dev box sites"),
    el("p", { class: "small" }, checkOn
      ? "The hi site check is on."
      : "The hi site check is off. The owners decide on each site that the dev box asks for."),
    s.sites_paused ? el("p", { class: "small" }, "Paused: " + s.sites_paused + ".") : "",
    el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("sites-check", { on: !checkOn || !!s.sites_paused }, checkOn && !s.sites_paused ? "The owners now decide on all sites." : "The hi site check is on.") },
      checkOn && !s.sites_paused ? "Turn off" : (s.sites_paused ? "Turn on again" : "Turn on"))),
    checkOn ? el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
      el("li", {}, "When the dev box asks for a site, hi can allow it automatically for 7 days."),
      el("li", {}, "hi allows a site only if it is in the 100,000 most used sites, is more than one year old, and is on no threat list."),
      el("li", {}, "Also, only the site owner can make names or put files on it."),
      el("li", {}, "hi tells the ops channel about these sites once a day, with Keep and Undo."),
      el("li", {}, "The owners decide on all other sites."),
      s.sites_check === "watch" ? el("li", {}, "Gemini Decision 1 also watches. It judges each request that the rules send to the owners because of rank or age. hi records what it would do, but allows nothing. To see how often it agreed with the owners, run hi app dev " + s.name + " sites check.") : null)) : "");
  parts.push(el("h2", {}, "What to ask your IT team"), el("pre", { class: "job-output copyable" }, s.ask),
    el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => copyText(s.ask) }, "Copy")));
  return parts;
}
// copyText copies text. On plain http, where browsers offer no clipboard
// API, it copies the old way, from a text box it selects for a moment, in
// the open dialog when there is one (a modal dialog makes the rest inert).
async function copyText(text) {
  if (navigator.clipboard && window.isSecureContext) {
    try { await navigator.clipboard.writeText(text); toast("Copied."); return true; } catch (e) { /* the old way */ }
  }
  const box = el("textarea", { readonly: "", "aria-hidden": "true", style: "position:fixed;top:0;left:0;width:1px;height:1px;opacity:0" });
  box.value = text;
  (document.querySelector("dialog[open]") || document.body).append(box);
  box.select();
  let copied = false;
  try { copied = document.execCommand("copy"); } catch (e) { /* not copied */ }
  box.remove();
  if (copied) toast("Copied."); else toast("Select it and copy it.", true);
  return copied;
}

function sectionData(s) {
  const parts = [el("p", { class: "purpose" }, "Snapshots, releases, stage data and backups of the app. For an action that you cannot undo, hi first tells what it does. Then you type the app name.")];
  const snaps = el("ul", { class: "list" });
  for (const snap of s.snapshots.slice(0, 40)) {
    snaps.append(el("li", {}, el("span", { class: "what" }, el("strong", {}, snap.id), " ", el("span", { class: "muted small" }, new Date(snap.time).toLocaleString() + " · " + (snap.label || snap.kind) + (snap.size ? " · " + size(snap.size) : "")), snap.warning ? el("span", { class: "warn small block" }, snap.warning) : ""),
      el("button", { class: "small", onclick: () => restore(s.name, snap.id) }, "Restore…")));
  }
  if (!s.snapshots.length) snaps.append(el("li", { class: "plain muted small" }, s.snap_error || "None yet."));
  parts.push(el("h2", { class: "with-action" }, "Snapshots", el("span", { class: "grow" }), el("button", { class: "small", onclick: () => act("snapshot") }, "Snapshot now")), snaps);
  const releases = el("ul", { class: "list" });
  for (const r of s.releases) {
    releases.append(el("li", {}, el("span", { class: "what clamp2" }, el("strong", {}, "v" + r.version), " ", r.version === s.production ? el("span", { class: "pill open" }, "production") : "", " ", el("span", { class: "muted small" }, r.notes || "")),
      el("span", { class: "actions" }, r.version !== s.production ? el("button", { class: "small", onclick: () => rollback(s.name, r.version) }, "Roll back…") : "",
        el("a", { class: "button-like small", href: "/api/app/bom?name=" + encodeURIComponent(s.name) + "&release=v" + r.version }, "BOM"))));
  }
  if (!s.releases.length) releases.append(el("li", { class: "plain muted small" }, "Nothing published yet."));
  parts.push(el("h2", {}, "Releases"), releases);
  // Stage's data.
  const empty = el("input", { type: "checkbox" }); empty.checked = s.stage_empty;
  empty.addEventListener("change", () => change("stagedata", { on: empty.checked }));
  parts.push(el("h2", {}, "Stage data"), el("pre", { class: "job-output short" }, s.data),
    el("label", { class: "check small" }, empty, " Start stage empty at each release. Use this if stage must not show the data of real people."),
    el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => change("fork", {}, "Stage has a new fork of the production data.") }, "New fork for stage"),
      el("button", { class: "small danger", onclick: async () => {
        const answer = await ask({ title: "Copy the stage data to production?", text: "Production starts from the stage data. hi takes a snapshot of the production data first, so a restore can bring it back. Type the app name to continue.", ok: "Copy", typed: s.name });
        if (answer) change("copy", { confirm: s.name }, "Copying the stage data to production");
      } }, "Copy stage data to production…")));
  // Backups.
  const keep = el("input", { placeholder: "7,4,6", class: "small-input", "aria-label": "Daily, weekly, monthly" });
  parts.push(el("h2", {}, "Backups"), el("pre", { class: "job-output short" }, s.backups),
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Keep daily, weekly, monthly"), keep, el("button", { class: "small", onclick: () => change("keep", { keep: keep.value.trim() }) }, "Save")),
    el("div", { class: "data-actions" },
      state && state.org ? el("button", { class: "small", onclick: () => openOrg("backups") }, "The server's Backups") : null,
      el("button", { class: "small", onclick: () => change("offsite", { offsite: "server" }, "The app now uses the server's bucket. hi copies it after its next snapshot.") }, "Use the server's bucket"),
      el("button", { class: "small", onclick: offsite }, "Use another bucket…"),
      el("button", { class: "small", onclick: () => change("offsite", { offsite: "off" }) }, "Do not copy offsite")),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "The server's Backups sets one bucket for all apps."),
      el("li", {}, "Use another bucket only if this app must go somewhere else."),
      el("li", {}, "To see the encryption key of the backups, run hi app backups " + s.name + " --show-key.")));
  parts.push(el("h2", {}, "Jobs"), el("pre", { class: "job-output short" }, s.jobs),
    el("div", { class: "data-actions" }, el("a", { class: "button-like small", href: "/api/app/bom?name=" + encodeURIComponent(s.name) }, "Production bill of materials (CycloneDX)")));
  return parts;
}

async function restore(app, snapshot) {
  const answer = await ask({ title: "Restore " + app + " from " + snapshot + "?", text: "The memory of the lead, the record of the app and its data go back to that time. hi takes a snapshot of the current state first. Type the app name to continue.", ok: "Restore", typed: app, check: "Also restore the code (repo/)" });
  if (answer) change("restore", { snapshot, code: answer.checked, confirm: app }, "Restoring " + app);
}
async function rollback(app, version) {
  const answer = await ask({ title: "Roll " + app + " back to v" + version + "?", text: "Production goes back to v" + version + ", with the data from that version. hi keeps newer data in a snapshot. Type the app name to continue.", ok: "Roll back", typed: app, check: "Only the code. The production data does not change." });
  if (answer) change("rollback", { version, code: answer.checked, confirm: app }, "Rolling " + app + " back");
}
async function offsite() {
  const answer = await ask({ title: "Another bucket for this app", text: "Only for an app that must not use the server's bucket. Give an S3-compatible bucket, as s3:https://<host>/<bucket>. Add /<app> to keep each app in its own folder. Then give its region and keys.", ok: "Next", field: "s3:https://s3.eu-central-003.backblazeb2.com/my-bucket/app", fieldCheck: (v) => (!v.startsWith("s3:") ? "The address must start with s3:" : /^s3:(https?:\/\/)?[^/]+\/[^/]+/.test(v) ? "" : "Add the bucket name after the host: s3:https://<host>/<bucket>") });
  if (!answer) return;
  const region = await ask({ title: "Region of the bucket", text: "For example eu-central-003 for Backblaze, from the host s3.eu-central-003.backblazeb2.com. Leave it empty to use us-east-1.", ok: "Next", field: "us-east-1", fieldValue: bucketRegion(answer.field), fieldCheck: (v) => (/^[a-z0-9-]*$/.test(v) ? "" : "Use only small letters, digits, and -.") });
  if (!region) return;
  const id = await ask({ title: "Access key ID of the bucket", text: "hi keeps it on the machine and never shows it again.", ok: "Next", field: "Access key ID" });
  if (!id) return;
  const secret = await ask({ title: "Secret access key of the bucket", text: "hi keeps it on the machine and never shows it again.", ok: "Save", field: "Secret access key" });
  if (!secret) return;
  change("offsite", { offsite: answer.field, region: region.field, key_id: id.field, secret: secret.field }, "hi now also copies the snapshots offsite.");
}
// bucketRegion is the region in a bucket's host, when the host names it.
function bucketRegion(address) {
  const host = address.replace(/^s3:/, "").replace(/^https?:\/\//, "").split("/")[0].toLowerCase();
  const m = host.match(/^s3[.-]([a-z0-9-]+)\.(?:backblazeb2|wasabisys|amazonaws)\.com$/);
  return m ? m[1] : "";
}

// The machine's Network.
let machineNet = null;
async function refreshMachineNetwork() {
  try { machineNet = await api("/api/network"); } catch (e) { return; }
  if (viewShown("network")) renderMachineNetwork();
}
function renderMachineNetwork() {
  const box = $("network-view");
  const n = machineNet;
  if (!n) { box.replaceChildren(el("p", { class: "muted pad" }, "…")); return; }
  const domain = el("input", { value: n.domain || "", placeholder: "apps.example.com", "aria-label": "App domain" });
  const token = el("input", { type: "password", placeholder: n.has_token ? "NetBird token saved. A new token replaces it." : "NetBird API token", "aria-label": "NetBird token" });
  const apps = el("ul", { class: "list" });
  for (const a of n.apps) {
    apps.append(el("li", {}, el("span", { class: "what" }, el("button", { class: "link-button", onclick: async () => { await openView(a.name); showSection("network"); } }, a.name),
      el("span", { class: "muted small block" }, (a.joined ? "" : "not on NetBird · ") + (a.peer ? a.peer + " · " : "") + a.addresses + (a.allow_ips && a.allow_ips.length ? " · only " + a.allow_ips.join(", ") : "")),
      a.taken ? el("span", { class: "error small block" }, a.taken) : null)));
  }
  const pName = el("input", { placeholder: "Name, for example google", "aria-label": "Provider name" });
  const pIssuer = el("input", { placeholder: "Issuer, https://…", "aria-label": "Issuer" });
  const pClient = el("input", { placeholder: "Client ID", "aria-label": "Client ID" });
  const pSecret = el("input", { type: "password", placeholder: "Client secret (hi never shows it)", "aria-label": "Client secret" });
  const parts = [...adminPageAddress(n).filter(Boolean),
    el("h2", {}, "App domain"), el("p", { class: "muted small" }, n.domain ? "Apps can have fixed names under " + n.domain + "." : "NetBird makes up the addresses of the apps. With a domain verified in NetBird, apps get fixed names."),
    el("div", { class: "stack" }, domain, token, el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => { await netChange("domain", { name: domain.value.trim(), key: token.value.trim() }); } }, "Save"), n.domain ? el("button", { class: "small", onclick: () => netChange("domain", { name: "off" }) }, "Off") : "")),
    el("h2", {}, "App peers"), apps,
    el("h2", {}, "Sign-in providers"), el("pre", { class: "job-output short" }, n.sso),
    el("details", { class: "small" }, el("summary", {}, "Add a provider"), el("div", { class: "stack" }, pName, pIssuer, pClient, pSecret,
      el("button", { class: "small", onclick: () => netChange("provider", { sso: pName.value.trim(), host: pIssuer.value.trim(), name: pClient.value.trim(), secret: pSecret.value.trim() }) }, "Check and add"))),
  ];
  parts.push(...machineSites(n.sites));
  if (n.expose) parts.push(el("h2", {}, "Server for cloud runs"), el("p", { class: "small" }, el("code", {}, shown(n.expose))));
  parts.push(el("h2", {}, "What to ask your IT team"), el("p", { class: "muted small" }, "Text to send to your IT team. It lists the policies and records that the admin page and the apps need."),
    el("pre", { class: "job-output copyable" }, n.ask || "Nothing."), el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => copyText(n.ask) }, "Copy")));
  box.replaceChildren(...parts);
}
// The admin page's own address: where it is, and its name under the
// machine's domain (hi server address), which hi keeps.
function adminPageAddress(n) {
  const parts = [el("h2", {}, "Admin page address"), el("p", { class: "small" }, "Now: ", el("a", { href: n.page_url }, n.page_url))];
  if (n.page_host) {
    parts.push(el("ul", { class: "bullets small muted" },
      el("li", {}, "Your IT team keeps this name."),
      el("li", {}, "To have hi keep a name under this machine's domain instead: hi server address default, then set the name here.")));
    return parts;
  }
  if (!n.page_domain) {
    parts.push(el("ul", { class: "bullets small muted" },
      el("li", {}, "This machine has no domain. With one (hi net domain), the page gets a name under it, on https."),
      el("li", {}, "A name your IT team keeps: hi server address <host>.")));
    return parts;
  }
  const name = el("input", { value: n.page_name || "", placeholder: n.page_default || "", "aria-label": "Name of the admin page", pattern: "[a-z0-9]([a-z0-9\\-]*[a-z0-9])?", maxlength: "63" });
  const save = async () => {
    const v = name.value.trim().toLowerCase() || n.page_default;
    if (!v || v === n.page_name) return;
    if (!(await ask({ title: "Move the admin page to " + v + "." + n.page_domain + "?", text: "hi puts the new name in the zone and removes the old name. The old address stops working. Open the page at the new address after about a minute.", ok: "Move" }))) return;
    await netChange("page-address", { name: v === n.page_default ? "default" : v });
  };
  name.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(); } });
  parts.push(el("div", { class: "data-actions page-name" }, name, el("span", { class: "muted" }, "." + n.page_domain), el("button", { class: "small", onclick: save }, "Save")),
    n.page_taken ? el("ul", { class: "bullets small error" }, el("li", {}, n.page_taken + "."), el("li", {}, "Pick another name.")) : null,
    el("ul", { class: "bullets small muted" },
      el("li", {}, "Empty name: hi uses " + n.page_default + ", the name of the page's NetBird peer."),
      el("li", {}, "hi keeps the name in the zone, with the certificate for *." + n.page_domain + "."),
      el("li", {}, "hi refuses a name that another machine or your IT team has in the zone."),
      el("li", {}, "The NetBird policy to the page needs TCP 443."),
      el("li", {}, "A name your IT team keeps instead: hi server address <host>.")));
  return parts;
}

// What every app's dev box reaches beyond its own list: the sites an
// admin allowed, the organisation's domains, and sites several apps'
// owners allowed, to allow for all.
function machineSites(s) {
  if (!s) return [];
  const site = el("input", { placeholder: "docs.example.com", "aria-label": "Site for all dev boxes" });
  const why = el("input", { placeholder: "Reason", "aria-label": "Why the dev boxes need the site" });
  const allowed = el("ul", { class: "list" });
  for (const a of s.allowed) {
    allowed.append(el("li", {}, el("span", { class: "what" }, el("code", {}, a.host),
      el("span", { class: "muted small block" }, [a.by, (a.at || "").slice(0, 10), a.why].filter(Boolean).join(" · "))),
      el("button", { class: "small", onclick: () => netChange("site", { name: a.host, remove: true }) }, "Remove")));
  }
  if (!s.allowed.length) allowed.append(el("li", { class: "muted small" }, "None yet."));
  const parts = [
    el("h2", {}, "Dev box sites"),
    el("p", { class: "muted small" }, "All dev boxes can reach these sites. They can also reach the sites that development needs, their own stage and dev page, and the sites that their owners allowed."),
    allowed,
    el("div", { class: "stack" }, site, why, el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { if (site.value.trim()) netChange("site", { name: site.value.trim(), key: why.value.trim() }); } }, "Allow for all apps"))),
  ];
  if (s.org.length) {
    parts.push(el("p", { class: "small" }, s.org_on ? "All dev boxes can reach the organisation domains, " + s.org.join(", ") + ". This does not include the production of an app." : "The dev boxes cannot reach the organisation domains, " + s.org.join(", ") + ".",
      " ", el("button", { class: "small", onclick: () => netChange("sites-org", { remove: s.org_on }) }, s.org_on ? "Off" : "On")));
  } else {
    parts.push(el("p", { class: "muted small" }, "After you set the organisation domains (in People), the dev boxes can also reach them."));
  }
  if (s.shared.length) {
    const shared = el("ul", { class: "list" });
    for (const x of s.shared) {
      shared.append(el("li", {}, el("span", { class: "what" }, el("code", {}, x.host), el("span", { class: "muted small block" }, "Allowed in " + x.apps.join(", "))),
        el("button", { class: "small", onclick: () => netChange("site", { name: x.host }) }, "Allow for all apps")));
    }
    parts.push(el("h3", {}, "Allowed in several apps"), shared);
  }
  return parts;
}
async function netChange(what, fields) {
  try { const answer = await api("/api/network", Object.assign({ what }, fields)); toast(firstLine(answer.text) || "Done.", true); refreshMachineNetwork(); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

// Advisories: every app's, worst first.
let advisories = null;
async function refreshAdvisories() {
  try { advisories = await api("/api/advisories"); } catch (e) { return; }
  renderAdvisories();
}
// checkPending says an app's ask to check its advisories waits or runs.
function checkPending(c) { return !!(c && c.asked && !c.error); }
// advisoriesChecked is the line above the list: when production's packages
// were last matched, or that a check waits, runs, or failed.
function advisoriesChecked() {
  const checks = advisories.checks || {};
  if (openApp) {
    const c = checks[openApp];
    if (!c) return "";
    if (c.error) return "The check failed: " + c.error + ".";
    if (c.started && !c.error) return "Checking the packages of production " + c.bom + ", since " + ago(c.started) + "…";
    if (c.asked) return "Asked " + ago(c.asked) + ". The app starts the check within one minute.";
    if (!c.bom) return "Nothing published, so there is nothing to check.";
    if (!c.matched) return "Production " + c.bom + " is not checked yet.";
    return "Production " + c.bom + " checked " + ago(c.matched) + ". hi checks again each day.";
  }
  const all = Object.values(checks);
  const pending = all.filter(checkPending).length;
  const failed = Object.entries(checks).filter(([, c]) => c.error).map(([app]) => app);
  if (pending) return "Checking " + pending + (pending === 1 ? " app" : " apps") + "…";
  const times = all.map((c) => c.matched).filter(Boolean).sort();
  let text = times.length ? "Oldest check " + ago(times[0]) + ", newest " + ago(times[times.length - 1]) + "." : "";
  if (failed.length) text += " Failed: " + failed.join(", ") + ".";
  return text.trim();
}
let advisoriesPoll = 0;
async function checkAdvisories() {
  const button = $("advisories-check");
  button.disabled = true;
  try {
    const answer = await api("/api/advisories/check", { app: openApp || "" });
    const skipped = Object.entries(answer.skipped || {}).map(([app, why]) => app + ": " + why);
    toast((answer.asked.length ? "Checking " + answer.asked.join(", ") + ". This takes a few minutes." : "Nothing to check.") + (skipped.length ? " Not " + skipped.join("; ") + "." : ""), skipped.length > 0);
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
  refreshAdvisories();
}
function renderAdvisories() {
  const list = $("advisories-list");
  if (!advisories) return;
  const all = advisories.advisories.filter((a) => !openApp || a.app === openApp);
  badge("advisories-count", advisories.advisories.filter((a) => (a.tier === "kev" || a.tier === "incident") && (!openApp || a.app === openApp)).length);
  if (!viewShown("advisories")) return;
  const checks = advisories.checks || {};
  const pending = openApp ? checkPending(checks[openApp]) : Object.values(checks).some(checkPending);
  const c = openApp ? checks[openApp] : null;
  $("advisories-checked").textContent = advisoriesChecked();
  const button = $("advisories-check");
  button.textContent = pending ? "Checking…" : "Check now";
  button.disabled = pending || (openApp ? !c || !c.bom || !c.up : !Object.values(checks).some((x) => x.bom && x.up));
  button.title = openApp && c && !c.up ? openApp + " does not run. Its watcher checks when it starts." : "Check the production packages of " + (openApp || "all apps") + " against advisories now. hi also checks once a day.";
  button.onclick = checkAdvisories;
  clearTimeout(advisoriesPoll);
  if (pending) advisoriesPoll = setTimeout(() => { if (viewShown("advisories")) refreshAdvisories(); }, 5000);
  list.replaceChildren();
  if (!openApp) list.append(el("li", { class: "empty" }, "Advisories of all apps. Open an app to see only its advisories."));
  if (!all.length) list.append(el("li", { class: "empty" }, "No advisories for the production packages." + Object.entries(advisories.notes || {}).filter(([app]) => !openApp || app === openApp).map(([app, note]) => " " + app + ": " + note + ".").join("")));
  const words = { kev: "exploited", incident: "act now", report: "for the weekly report", "": "ignored" };
  for (const a of all) {
    const cls = a.tier === "kev" ? "bad" : a.tier === "incident" ? "blocked" : a.tier === "" ? "done" : "";
    list.append(el("li", { class: "incident" },
      el("div", { class: "incident-head" }, el("span", { class: "dot " + cls, "aria-hidden": "true" }), openApp ? null : el("button", { class: "link-button", onclick: () => openView(a.app) }, a.app), el("strong", {}, a.id), el("span", { class: "muted small" }, a.malicious && a.tier ? "malware" : words[a.tier])),
      el("div", { class: "small" }, a.package + " " + a.version + " (" + (a.part === "machine" ? "Linux kernel of the machine" + (a.kernel ? ", " + a.kernel : "") : a.part + (a.use === "build" ? ", only the build uses it" : "")) + ")" + ((a.fixed || []).length ? ", fixed in " + a.fixed.join(", ") : "") + (a.epss >= 0.01 ? ", EPSS " + a.epss.toFixed(2) : "")),
      a.summary ? el("div", { class: "muted small clamp2", title: a.summary }, a.summary) : null,
      a.action ? el("div", { class: "small advisory-action" }, el("strong", {}, a.part === "machine" ? "The machine needs an update. " : "Fix: "), a.action) : null,
      a.ignored ? el("div", { class: "muted small" }, "Ignored: " + a.ignored) : null,
      el("div", { class: "data-actions" }, a.tier === "" ? el("button", { class: "small", onclick: () => advisoryChange(a, true) }, "Show again") : el("button", { class: "small", onclick: () => advisoryChange(a, false) }, "Ignore…"))));
  }
}
async function advisoryChange(a, unignore) {
  let because = "";
  if (!unignore) {
    const answer = await ask({ title: "Ignore " + a.id + " in " + a.app + "?", text: "You say that it does not apply. This stays until the advisory changes. The people of the app see your reason.", ok: "Ignore", why: "Why it does not apply" });
    if (!answer) return;
    because = typeof answer === "string" ? answer : "";
  }
  try {
    await api("/api/app/settings", { app: a.app, what: "advisory", id: a.id, package: a.package, because, remove: unignore });
    toast(unignore ? "hi shows " + a.id + " again if it matches." : a.id + " is ignored.");
    refreshAdvisories();
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}

