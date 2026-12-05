// ---------------------------------------------------------------------------
// the server's Backups: one bucket for every app on this machine

let backupsView = null;
const backupsPicked = new Set();
const canBackups = () => !!(state && state.me && state.me.machine);

let backupsTimer = 0;
async function refreshBackups() {
  clearTimeout(backupsTimer);
  try { backupsView = await api("/api/backups"); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  const shown = orgOpen() && orgSection === "backups";
  const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (shown && !typing) renderOrgSection();
  // While a backup runs, the table follows it.
  if (shown && (backupsView.running || []).length) backupsTimer = setTimeout(refreshBackups, 5000);
}
// backupsCopying is the running job that copies app a now, if any.
function backupsCopying(a) {
  return (backupsView.running || []).find((j) => !j.server && !j.test && (!j.apps || !j.apps.length ? !!a.offsite : j.apps.includes(a.name)) && (!a.copied || a.copied < j.started));
}
// backupsSize is bytes as people read them.
function backupsSize(n) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) { n /= 1000; i++; }
  return (n >= 10 || i === 0 ? Math.round(n) : n.toFixed(1)) + " " + units[i];
}

// backupsDo sends a change; a failure is toasted, unless handled says it
// took care of it.
async function backupsDo(body, done, handled) {
  try {
    const answer = await api("/api/backups", body);
    if (answer.job) { toast((done || "Started") + ". See the output in Jobs.", true); followJob(answer.job); }
    else toast(done || firstLine(answer.text) || "Done.", true);
    if (answer.view) backupsView = answer.view;
    if (answer.job) await refreshBackups();
    else if (orgOpen() && orgSection === "backups") renderOrgSection();
    return true;
  } catch (e) {
    if (!(e instanceof SignIn) && !(handled && await handled(e))) toast(e.message, true);
    return false;
  }
}

// backupsWhen is a time, short ("3 h ago"), with the full one on hover.
function backupsWhen(t) {
  if (!t) return "—";
  return el("span", { title: new Date(t).toLocaleString() }, ago(t));
}

async function backupsSetBucket() {
  const v = backupsView || {};
  const address = await ask({ title: "The bucket for every app", text: "Give an S3-compatible bucket, as s3:https://<host>/<bucket>. Each app goes in its own folder in it.", ok: "Next",
    field: "s3:https://s3.eu-central-003.backblazeb2.com/my-bucket", fieldValue: v.bucket || "",
    fieldCheck: (x) => (!x.startsWith("s3:") ? "The address must start with s3:" : /^s3:(https?:\/\/)?[^/]+\/[^/]+/.test(x) ? "" : "Add the bucket name after the host: s3:https://<host>/<bucket>") });
  if (!address) return;
  const region = await ask({ title: "Region of the bucket", text: "For example eu-central-003 for Backblaze. Leave it empty to use us-east-1.", ok: "Next", field: "us-east-1",
    fieldValue: bucketRegion(address.field) || v.region || "", fieldCheck: (x) => (/^[a-z0-9-]*$/.test(x) ? "" : "Use only small letters, digits, and -.") });
  if (!region) return;
  const name = await ask({ title: "This server's folder", text: "The folder of this server in the bucket. Each server that uses the bucket needs its own folder. You cannot easily change it later.", ok: "Next", field: v.name || "server",
    fieldValue: v.name || "", fieldCheck: (x) => (/^[a-z0-9][a-z0-9-]{0,62}$/.test(x) ? "" : "Use only small letters, digits, and -.") });
  if (!name) return;
  const id = await ask({ title: "Access key ID of the bucket", text: "hi keeps it in the vault and never shows it again.", ok: "Next", field: "Access key ID" });
  if (!id) return;
  const secret = await ask({ title: "Secret access key of the bucket", text: "hi keeps it in the vault and never shows it again.", ok: "Save", field: "Secret access key" });
  if (!secret) return;
  const body = { what: "bucket", bucket: address.field, region: region.field, name: name.field, key_id: id.field, secret: secret.field };
  const done = "The bucket is set. hi copies each app after its next snapshot.";
  // A folder another server claims: offer to take it over.
  await backupsDo(body, done, async (e) => {
    if (!/belongs to another server/.test(e.message)) return false;
    const take = await ask({ title: "Take over the folder " + name.field + "?", text: e.message + " Take it over only if this machine replaces that server. Otherwise use another folder name.", ok: "Take over", typed: name.field });
    if (take) await backupsDo(Object.assign(body, { take_over: true }), done);
    return true;
  });
}

function backupsBlock() {
  const v = backupsView;
  if (!v) return [el("p", { class: "muted" }, "…")];
  const can = canBackups();
  const parts = [el("p", { class: "purpose" }, "Copies of the apps' snapshots in one S3 bucket, off this machine.")];
  // The bucket.
  const bucket = el("div", { class: "machine-block" });
  if (v.on) {
    bucket.append(el("p", { class: "small" }, "Bucket: ", el("code", {}, v.folder), v.region ? " (region " + v.region + ")" : ""));
  } else {
    bucket.append(el("p", { class: "warn small" }, "No bucket. The apps' snapshots are only on this machine."));
  }
  bucket.append(el("ul", { class: "bullets small muted" },
    el("li", {}, "One bucket for all apps on this machine."),
    el("li", {}, "Each app goes to " + v.name + "/apps/<app>/ in the bucket."),
    el("li", {}, "Several servers can use one bucket. Each server has its own folder."),
    el("li", {}, "Safer: one key for each server, limited to its folder (Backblaze: File name prefix " + v.name + "/)."),
    el("li", {}, "Backblaze: set the bucket's lifecycle to keep prior versions for 30 days. Otherwise deleted snapshots still cost space.")));
  if (can) bucket.append(el("div", { class: "data-actions" },
    el("button", { class: "small" + (v.on ? "" : " primary"), onclick: backupsSetBucket }, v.on ? "Change the bucket or keys…" : "Set the bucket…"),
    v.on ? el("button", { class: "small danger", onclick: async () => {
      if (await ask({ title: "Stop copying to the bucket?", text: "Apps that use the server's bucket are no longer copied offsite. What is in the bucket stays there.", ok: "Stop" })) backupsDo({ what: "off" }, "The server's bucket is off.");
    } }, "Stop using the bucket…") : null));
  parts.push(card("Bucket", bucket));
  // The plan.
  const plan = el("div", { class: "machine-block" });
  const at = input({ type: "time", value: v.at, class: "small-input", "aria-label": "Daily snapshot at" });
  const keep = input({ value: v.keep, class: "small-input", placeholder: "7,4,6", "aria-label": "Keep daily, weekly, monthly" });
  const follow = el("input", { type: "checkbox" });
  follow.checked = !v.apps_off;
  const limit = input({ value: v.limit_upload ? String(v.limit_upload) : "", class: "small-input", placeholder: "none", inputmode: "numeric", "aria-label": "Upload limit in KiB/s" });
  plan.append(el("ul", { class: "bullets small muted" },
    v.queued ? el("li", {}, "Every day at this time, hi backs up the apps one after another, then this server.")
      : el("li", {}, "hi takes a snapshot of each app every day, up to an hour after this time."),
    el("li", {}, "hi copies each snapshot to the bucket, and before each release."),
    el("li", {}, "Once a week, hi reads each copy in the bucket back, to check it. Once a month it also reads 1% of the data."),
    el("li", {}, "Keep: how many daily, weekly and monthly snapshots stay. An app can keep its own number.")),
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Daily at"), at, el("span", { class: "muted small" }, "Keep daily, weekly, monthly"), keep,
      el("span", { class: "muted small" }, "Upload limit (KiB/s)"), limit),
    el("label", { class: "check small" }, follow, " Copy new apps, and apps that did not choose"),
    can ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => backupsDo({ what: "plan", at: at.value, keep: keep.value.trim(), apps_default: follow.checked ? "on" : "off", limit_upload: limit.value.trim() || "off" }, "The plan is saved.") }, "Save the plan")) : null);
  parts.push(card("Plan", plan));
  // The apps.
  const apps = v.apps || [];
  for (const name of [...backupsPicked]) if (!apps.some((a) => a.name === name)) backupsPicked.delete(name);
  const where = { server: "Bucket", own: "Own bucket", off: "Off", none: "—" };
  const t = el("table", { class: "people-matrix backups-table" });
  t.append(el("tr", {}, el("th", {}, ""), el("th", {}, "App"), el("th", { title: "The last snapshot on this machine" }, "Snapshot"), el("th", { title: "The last copy to the bucket" }, "Copy"), el("th", { title: "The last weekly check of the copy in the bucket" }, "Checked"), el("th", { title: "The last restore test: the copy came back whole" }, "Restored"), el("th", {}, "")));
  const testing = (a) => (v.running || []).find((j) => j.test && !j.server && (!j.apps || !j.apps.length ? !!a.offsite : j.apps.includes(a.name)) && (!a.restore_tested || a.restore_tested < j.started));
  const testCell = (tested, failed, running) => running ? el("span", { class: "muted" }, "Testing…")
    : failed ? el("span", { class: "warn", title: failed }, "Failed") : backupsWhen(tested);
  for (const a of apps) {
    const pick = el("input", { type: "checkbox", "aria-label": "Pick " + a.name, disabled: !can });
    pick.checked = backupsPicked.has(a.name);
    pick.addEventListener("change", () => { if (pick.checked) backupsPicked.add(a.name); else backupsPicked.delete(a.name); renderOrgSection(); });
    const snap = a.failed && (!a.last || a.failed_at > a.last) ? el("span", { class: "warn", title: a.failed }, "Failed " + ago(a.failed_at)) : backupsWhen(a.last);
    let copy = a.offsite ? backupsWhen(a.copied) : el("span", { class: "muted", title: a.use === "off" ? "Not copied offsite: turned off" : "Not copied offsite: no bucket" }, where[a.use] || "—");
    const copying = a.offsite && backupsCopying(a);
    if (copying) copy = el("span", { class: "muted", title: copying.title }, "Copying…");
    else if (a.offsite && a.copy_failed) copy = el("span", { class: "warn", title: a.copy_failed }, "Failed " + ago(a.copy_failed_at));
    else if (a.offsite && !a.copied) copy = el("span", { class: "muted" }, "Not yet");
    if (a.use === "own" && a.offsite) copy = el("span", { title: "Its own bucket: " + a.offsite }, copy, " · own bucket");
    t.append(el("tr", {}, el("td", {}, pick), el("th", { scope: "row" }, a.name),
      el("td", {}, snap), el("td", { title: a.offsite || "" }, copy),
      el("td", {}, !a.offsite ? "—" : a.check_failed ? el("span", { class: "warn", title: a.check_failed }, "Failed") : backupsWhen(a.checked)),
      el("td", {}, !a.offsite ? "—" : testCell(a.restore_tested, a.restore_test_failed, testing(a))),
      el("td", { class: "row-buttons" }, can && a.offsite && !copying ? el("button", { class: "small", onclick: () => backupsDo({ what: "now", apps: [a.name] }, "Backing up " + a.name), title: "Back up " + a.name + " now" }, "Back up") : "",
        can && a.offsite && !testing(a) ? el("button", { class: "small", onclick: () => backupsDo({ what: "test", apps: [a.name] }, "Testing the restore of " + a.name), title: "Restore " + a.name + "'s newest copy to a temporary folder, check it, and delete it" }, "Test") : "")));
  }
  if (v.on) {
    const sv = v.server || {};
    const serverCopying = (v.running || []).find((j) => !j.test && (j.server || !j.apps || !j.apps.length) && (!sv.last || sv.last < j.started));
    let last = sv.last ? el("span", { title: new Date(sv.last).toLocaleString() + ", " + backupsSize(sv.size) }, ago(sv.last)) : el("span", { class: "muted" }, "Not yet");
    if (serverCopying) last = el("span", { class: "muted" }, "Copying…");
    else if (sv.failed && (!sv.last || sv.failed_at > sv.last)) last = el("span", { class: "warn", title: sv.failed }, "Failed " + ago(sv.failed_at));
    if (!v.vault) last = el("span", { class: "muted" }, "Needs the vault");
    t.append(el("tr", { class: "backups-server" }, el("td", {}, ""), el("th", { scope: "row", title: "The vault (encrypted), the admins, and the settings of this server" }, "This server"),
      el("td", {}, "—"), el("td", {}, last),
      el("td", {}, sv.check_failed ? el("span", { class: "warn", title: sv.check_failed }, "Failed") : backupsWhen(sv.checked)),
      el("td", {}, testCell(sv.restore_tested, sv.restore_test_failed, (v.running || []).find((j) => j.test && (j.server || !j.apps || !j.apps.length) && (!sv.restore_tested || sv.restore_tested < j.started)))),
      el("td", { class: "row-buttons" }, can && v.vault && !serverCopying ? el("button", { class: "small", onclick: () => backupsDo({ what: "now", server: true }, "Backing up the server"), title: "Back up this server now" }, "Back up") : "",
        can && v.vault && sv.last ? el("button", { class: "small", onclick: () => backupsDo({ what: "test", server: true }, "Testing the restore of this server"), title: "Restore this server's newest copy to a temporary folder, check it, and delete it" }, "Test") : "")));
  }
  const picked = [...backupsPicked];
  const appsBox = el("div", { class: "machine-block" });
  for (const j of v.running || []) {
    const left = apps.filter((a) => a.offsite && backupsCopying(a) === j).length;
    appsBox.append(el("p", { class: "small" }, "Running: " + j.title + ", started " + ago(j.started) + (left ? ", " + left + (left === 1 ? " app" : " apps") + " to go. " : ". "),
      el("button", { class: "small", onclick: () => followJob(j) }, "Show the output")));
  }
  if (!apps.length) appsBox.append(el("p", { class: "muted small" }, "This machine has no apps."));
  else appsBox.append(el("div", { class: "table-scroll" }, t));
  for (const a of apps) if (a.offsite && a.copy_failed) appsBox.append(el("p", { class: "warn small" }, a.name + ": " + a.copy_failed));
  if (can && apps.length) appsBox.append(el("div", { class: "data-actions" },
    el("span", { class: "muted small" }, picked.length ? picked.length + " picked:" : "Pick apps to change them together."),
    el("button", { class: "small", disabled: !picked.length || !v.on, onclick: () => backupsDo({ what: "apps", apps: picked, on: true }, "Copies to the bucket are on for " + picked.join(", ")) }, "Copy to the bucket"),
    el("button", { class: "small", disabled: !picked.length, onclick: () => backupsDo({ what: "apps", apps: picked, on: false }, "Copies offsite are off for " + picked.join(", ")) }, "Do not copy"),
    el("button", { class: "small", disabled: !apps.some((a) => a.offsite) || (v.running || []).length > 0, onclick: () => backupsDo({ what: "now", apps: picked }, picked.length ? "Backing up " + picked.join(", ") : "Backing up every app") }, picked.length ? "Back up picked now" : "Back up all now"),
    el("button", { class: "small", disabled: !apps.some((a) => a.offsite) || (v.running || []).length > 0, onclick: () => backupsDo({ what: "test", apps: picked }, picked.length ? "Testing the restore of " + picked.join(", ") : "Testing the restore of every app and the server") }, picked.length ? "Test restore picked" : "Test restore all")));
  appsBox.append(el("ul", { class: "bullets small muted" },
    el("li", {}, "Do not copy: the snapshots stay on this machine. Rollback still works."),
    el("li", {}, "Own bucket: the app uses its own bucket (hi app backups <app> --offsite). Copy to the bucket moves it to the server's bucket. Its old copies stay where they are."),
    el("li", {}, "This server: the vault (still encrypted), the admins and the settings. Not the vault's key file."),
    el("li", {}, "Test: hi restores the newest copy to a temporary folder, reads every file back, checks it, and deletes it. Nothing else changes."),
    el("li", {}, "A lost machine comes back with hi server restore --from " + (v.folder || "s3:https://<host>/<bucket>/" + v.name + "/") + " on a new machine, with the recovery key."),
    el("li", {}, "The snapshot keys are in the bucket too, sealed to the vault's recovery key. Keep the recovery key off this machine.")));
  const ownKeep = apps.filter((a) => a.own_keep);
  if (ownKeep.length) appsBox.append(el("p", { class: "muted small" }, "Keep their own number of snapshots: " + ownKeep.map((a) => a.name + " (" + a.keep + ")").join(", ") + ". The others keep " + v.keep + "."));
  for (const a of apps) if (a.offsite && a.check_failed) appsBox.append(el("p", { class: "warn small" }, a.name + ": the copy in the bucket failed its check: " + a.check_failed));
  parts.push(card("Apps", appsBox));
  // Recent runs, newest first.
  const runs = v.runs || [];
  const runsBox = el("div", { class: "machine-block" });
  if (!runs.length) runsBox.append(el("p", { class: "muted small" }, "No backups yet."));
  else {
    const rt = el("table", { class: "people-matrix backups-runs" });
    rt.append(el("tr", {}, el("th", {}, "When"), el("th", {}, "What"), el("th", {}, "Took"), el("th", {}, "Size"), el("th", {}, "New"), el("th", {}, "Result")));
    const kinds = { daily: "Daily", now: "Back up now", check: "Check", test: "Restore test", server: "Server" };
    for (const r of runs) {
      const took = r.took < 60 ? Math.round(r.took) + " s" : Math.round(r.took / 60) + " min";
      rt.append(el("tr", {}, el("td", {}, backupsWhen(r.at)), el("td", {}, (kinds[r.what] || r.what) + ": " + (r.app || "this server")),
        el("td", {}, took), el("td", {}, r.size ? backupsSize(r.size) : "—"), el("td", {}, r.added ? backupsSize(r.added) : "—"),
        el("td", {}, r.error ? el("span", { class: "warn", title: r.error }, "Failed") : (r.note || "OK"))));
    }
    runsBox.append(el("div", { class: "table-scroll" }, rt));
  }
  parts.push(card("Recent runs", runsBox));
  return parts;
}

// openVault opens the server's Vault in the middle.
function openVault() {
  if (state && state.org) openOrg("vault");
  else showView("keys");
}
async function vaultDo(body) {
  try {
    const answer = await api("/api/vault", body);
    if (answer.text && !String(body.action).startsWith("store-")) toast(answer.text, true);
    refreshVault(true);
    refreshState();
    return answer;
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return null; }
}

// renderVaultBanner is the first thing an admin sees while the vault is
// locked, and the owner's reminder while the recovery key waits.
function renderVaultBanner() {
  const v = state && state.vault;
  const box = $("vault-banner");
  const open = openVault;
  if (v && v.locked) {
    box.className = "vault-banner vault-locked";
    box.replaceChildren(el("strong", {}, "The server vault is locked."), " hi cannot read the env variables of the apps. An app that starts must wait. ",
      el("button", { class: "small primary", onclick: open }, "Unlock"));
    box.hidden = false;
  } else if (v && v.recovery && state.me && state.me.machine_owner) {
    box.className = "vault-banner";
    box.replaceChildren("Save the recovery key of the vault. If nothing else can open the vault, the recovery key opens all secrets here. ",
      el("button", { class: "small", onclick: open }, "Save it"));
    box.hidden = false;
  } else box.hidden = true;
}

const vaultWays = { tpm: "the TPM of this machine", file: "a key file", passphrase: "a passphrase", recovery: "the recovery key" };

// vaultLine is the vault in the left panel's Keys: open or locked, and
// the way to the server's Vault in the middle.
function vaultLine() {
  const v = vaultView;
  const box = el("div", {}, el("h2", {}, "Server vault"));
  if (!v || !v.exists) return box;
  box.append(el("p", { class: "small incident-head" }, el("span", { class: "dot " + (v.open ? "idle" : "blocked"), "aria-hidden": "true" }),
    v.open ? "Open; " + v.paths.length + (v.paths.length === 1 ? " secret" : " secrets") + ". " : "Locked. ",
    el("button", { class: "link-button", "data-nav": "", onclick: openVault }, v.open ? "The vault" : "Unlock")));
  return box;
}

function vaultBlock(middle) {
  const v = vaultView;
  const box = el("div", { class: middle ? "vault-view" : "" });
  if (!middle) box.append(el("h2", {}, "Server vault"));
  if (!v) { box.append(el("p", { class: "muted" }, "…")); return box; }
  if (!v.exists) {
    box.append(el("p", { class: "muted small" }, "No vault yet. hi keeps the secrets as files. hi update makes the vault on a machine that runs a server or apps."));
    return box;
  }
  box.append(el("p", { class: "small incident-head" }, el("span", { class: "dot " + (v.open ? "idle" : "blocked"), "aria-hidden": "true" }),
    v.open ? "Open. " : "Locked: " + (v.why || "nothing opened it") + ". ", el("span", { class: "muted" }, v.protects || "")));
  if (!v.open) {
    const secret = el("input", { type: "password", placeholder: "Passphrase, or the 24 words of the recovery key", "aria-label": "Passphrase or recovery key", class: "wide-input", autocomplete: "off" });
    const form = el("form", { class: "machine-block signin-row", autocomplete: "off" }, secret, el("button", { class: "primary", type: "submit" }, "Unlock"));
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      const answer = await vaultDo({ action: "unlock", secret: secret.value });
      secret.value = "";
      if (answer) refreshVault();
    });
    box.append(form, el("p", { class: "muted small" }, "This goes to the server on this machine. The server keeps the vault open. The page does not keep it."));
    return box;
  }
  for (const line of v.advice) box.append(el("p", { class: "warn small" }, line));
  if (!v.heartbeat) box.append(el("p", { class: "warn small" }, "Nobody gets an alert if the server is locked or down. Set a heartbeat with hi heartbeat <url>."));

  // How it opens.
  const ways = el("ul", { class: "list" });
  for (const kind of v.kinds) {
    const row = el("li", { class: "row" }, el("span", {}, vaultWays[kind] || kind), el("span", { class: "grow" }));
    if (kind !== "recovery") row.append(el("button", { class: "small danger", onclick: () => vaultRemoveWay(kind, v) }, "Remove"));
    ways.append(row);
  }
  const adds = el("div", { class: "data-actions" });
  for (const kind of ["tpm", "passphrase"]) {
    if (v.kinds.includes(kind) || (kind === "tpm" && v.tpm)) continue;
    adds.append(el("button", { class: "small", onclick: () => vaultAddWay(kind) }, "Add " + vaultWays[kind]));
  }
  if (!v.kinds.includes("file") && !v.kinds.includes("tpm")) adds.append(el("button", { class: "small", onclick: () => vaultAddWay("file") }, "Add a key file"));
  box.append(el("h3", {}, "Ways to open"), ways, adds);
  if (v.tpm && !v.kinds.includes("tpm")) box.append(el("p", { class: "muted small" }, "The TPM cannot keep the key: " + v.tpm + "."));
  box.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => {
    if (!(await ask({ title: "Lock the vault?", text: "The server forgets its key now. Running boxes continue to run. An app that starts waits until someone unlocks the vault" + (v.kinds.some((k) => k === "tpm" || k === "file") ? ". The vault opens automatically when the server starts again." : "."), ok: "Lock" }))) return;
    vaultDo({ action: "lock" });
  } }, "Lock now")));

  // The recovery key.
  box.append(el("h3", {}, "Recovery key"));
  if (v.recovery && v.owner) box.append(el("p", { class: "small" }, "You did not save it yet. ", el("button", { class: "small primary", onclick: vaultShowRecovery }, "Save your recovery key")));
  else if (v.recovery) box.append(el("p", { class: "muted small" }, "The server owner" + (v.owner_is ? ", " + v.owner_is + "," : "") + " must save it, here or with hi server vault recovery."));
  else box.append(el("p", { class: "muted small" }, "Saved. hi does not keep a copy. It opens the vault on any machine, for example after a move, a restore or a lost key file."));
  if (v.owner) box.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: async () => {
    if (!(await ask({ title: "Make a new recovery key?", text: "The old words stop working on this machine immediately. Older backups of the hi state still open with the old words. If a key can have leaked, also change the important secrets at their source.", ok: "Make a new key" }))) return;
    if (await vaultDo({ action: "recovery-new" })) vaultShowRecovery();
  } }, "New recovery key")));

  // Each path's versions.
  const table = el("table", { class: "people-matrix vault-paths" });
  table.append(el("tr", {}, el("th", {}, "Path"), el("th", {}, "Version"), el("th", {}, "Changed"), el("th", {}, "Names")));
  for (const p of v.paths) {
    table.append(el("tr", { class: p.removed ? "muted" : "" },
      el("th", { scope: "row" }, el("button", { class: "link-button", onclick: () => vaultOpenHistory(p.path) }, p.path)),
      el("td", {}, "v" + p.version), el("td", { class: "small" }, ago(p.time) + (p.by ? " · " + p.by : "")),
      el("td", { class: "small" }, (p.names || []).length ? p.names.join(" ") : "empty", p.removed ? el("span", { class: "muted" }, " (removed app)") : "")));
  }
  box.append(el("h3", {}, "Secrets"), v.paths.length ? el("div", { class: "matrix-scroll" }, table) : el("p", { class: "muted small" }, "None yet."));
  if (vaultHistory) box.append(vaultHistoryBlock());

  box.append(vaultSharedBlock(v));
  box.append(vaultStoresBlock(v));

  if (v.removed.length) {
    box.append(el("h3", {}, "Removed apps"), el("p", { class: "muted small" }, "Their env variables and snapshots stay, but nothing reads them. To get them back, run hi app up with the kept folder."));
    const list = el("ul", { class: "list" });
    for (const name of v.removed) list.append(el("li", { class: "row" }, el("span", {}, name), el("span", { class: "grow" }), el("button", { class: "small danger", onclick: async () => {
      if (!(await ask({ title: "Delete the env variables and snapshots of " + name + "?", text: "This deletes the env variables, the snapshot key and the local snapshots of " + name + ". You cannot get them back. An offsite copy stays.", ok: "Delete", typed: name }))) return;
      vaultDo({ action: "purge", app: name });
    } }, "Purge")));
    box.append(list);
  }
  box.append(el("div", { class: "how muted small" }, el("h3", {}, "How it works"), el("ul", {},
    el("li", {}, "The vault is encrypted on disk. The server holds the key while the vault is open."),
    el("li", {}, "On a running machine, root and the user " + ((state && state.user) || "hi") + " can read the secrets."),
    el("li", {}, "The vault protects all copies of the disk and of the hi state."))));
  return box;
}

// vaultForm asks for a few fields in one dialog of its own, and gives
// their values, or null when cancelled. live checks as one types: it
// gives the fields that are wrong (a red border), a hint, and whether
// the form can be sent, which greys the button until it can. A password
// field gets an eye, at the first one's right, that shows them all.
function vaultForm({ title, text, fields, ok, live }) {
  return new Promise((resolve) => {
    const inputs = fields.map((f) => f.options
      ? el("select", { "aria-label": f.label }, ...f.options.map((o) => el("option", { value: o }, o)))
      : el("input", { type: f.type || "text", placeholder: f.label, "aria-label": f.label, autocomplete: "off", spellcheck: "false", value: f.value || "" }));
    const secret = inputs.filter((input) => input.type === "password");
    const rows = inputs.map((input, i) => {
      if (input.type !== "password" || input !== secret[0]) return el("div", { class: "vault-field" }, input);
      const eye = el("button", { type: "button", class: "vault-eye", title: "Show", "aria-label": "Show", "aria-pressed": "false" }, vaultEyeIcon(false));
      eye.addEventListener("click", () => {
        const shown = eye.getAttribute("aria-pressed") !== "true";
        for (const field of secret) field.type = shown ? "text" : "password";
        eye.setAttribute("aria-pressed", String(shown));
        eye.title = shown ? "Hide" : "Show";
        eye.setAttribute("aria-label", eye.title);
        eye.replaceChildren(vaultEyeIcon(shown));
        input.focus();
      });
      return el("div", { class: "vault-field" }, input, eye);
    });
    const hint = el("p", { class: "muted small vault-hint" });
    const send = el("button", { class: "primary", type: "submit" }, ok);
    const form = el("form", { class: "stack", autocomplete: "off", novalidate: true }, el("h2", {}, title), el("p", { class: "small" }, text), ...rows, hint,
      el("div", { class: "buttons" }, el("button", { type: "button", value: "cancel" }, "Cancel"), send));
    const dialog = el("dialog", { class: "vault-dialog" }, form);
    const judge = () => {
      const values = inputs.map((input) => input.value);
      const verdict = live ? live(values) : { ok: values.every((v) => v.trim()), bad: [], hint: "" };
      inputs.forEach((input, i) => {
        const wrong = (verdict.bad || []).includes(i);
        input.classList.toggle("vault-wrong", wrong);
        input.setAttribute("aria-invalid", String(wrong));
      });
      hint.textContent = verdict.hint || "";
      hint.classList.toggle("error", (verdict.bad || []).length > 0);
      send.disabled = !verdict.ok;
      return verdict.ok;
    };
    for (const input of inputs) { input.addEventListener("input", judge); input.addEventListener("change", judge); }
    let result = null;
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      if (!judge()) return;
      result = inputs.map((input) => input.value);
      dialog.close();
    });
    form.querySelector('button[value="cancel"]').addEventListener("click", () => dialog.close());
    dialog.addEventListener("close", () => { for (const input of inputs) input.value = ""; dialog.remove(); resolve(result); }, { once: true });
    document.body.append(dialog);
    judge();
    dialog.showModal();
    inputs[0].focus();
  });
}

function vaultEyeIcon(shown) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("width", "18");
  svg.setAttribute("height", "18");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.8");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("aria-hidden", "true");
  const paths = ["M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z", "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z"];
  if (shown) paths.push("M3 3l18 18");
  for (const d of paths) {
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", d);
    svg.append(path);
  }
  return svg;
}

// vaultPassphraseCheck is the passphrase form's live check: long enough,
// and the second the same as the first.
function vaultPassphraseCheck([a, b]) {
  const bad = b && b !== a ? [1] : [];
  let hint = "";
  if (a && a.length < 12) hint = "Use at least 12 characters. You typed " + a.length + ".";
  else if (bad.length) hint = "The two passphrases are not the same.";
  return { ok: a.length >= 12 && a === b, bad, hint };
}

// vaultSharedBlock is the shared keys: a key several apps use, by
// reference; admins set it, give it to apps, and remove it.
function vaultSharedBlock(v) {
  const box = el("div", {});
  box.append(el("h3", { class: "with-action" }, "Shared keys", el("span", { class: "grow" }),
    el("button", { class: "small", onclick: () => vaultSetShared("") }, "New shared key")));
  box.append(el("p", { class: "muted small" }, "One key that many apps use, for example a market-data API key. An app uses it by reference (hi app env <app> NAME --from shared/<name>). A change reaches all apps within one minute."));
  const list = el("ul", { class: "list" });
  for (const s of v.shared) {
    let note = s.using.length ? "used by " + s.using.join(", ") : s.given.length ? "not used yet" : "shared with no app";
    const spent = Object.entries(s.spent || {});
    if (spent.length) note += " · " + dollars(spent.reduce((n, [, usd]) => n + usd, 0)) + " this month";
    if (s.outside) note += " · ⚠ " + dollars(s.outside.usd) + " spent outside hi apps " + ago(s.outside.at) + ". Change the key, and revoke the old key at OpenRouter";
    list.append(el("li", { class: "vault-key-row" },
      el("strong", {}, "shared/" + s.name),
      el("span", { class: "muted small" }, "v" + s.version + (s.changed ? " · " + ago(s.changed) : "") + " · " + note),
      el("span", { class: "grow" }),
      el("button", { class: "small", title: s.given.length ? "Shared with " + s.given.join(", ") : "Not shared with an app yet", onclick: () => vaultGiveApps(s, v.apps) },
        "Shared with" + (s.given.length ? " (" + s.given.length + ")" : "")),
      el("button", { class: "small", onclick: () => vaultSetShared(s.name) }, "Change value"),
      el("button", { class: "small danger", disabled: s.using.length > 0, title: s.using.length ? "Used by " + s.using.join(", ") : "", onclick: async () => {
        if (!(await ask({ title: "Remove shared/" + s.name + "?", text: "hi deletes its value and versions. The history of who changed it stays.", ok: "Remove" }))) return;
        vaultDo({ action: "shared-rm", name: s.name });
      } }, "Remove")));
  }
  if (!v.shared.length) list.append(el("li", { class: "muted small" }, "None yet."));
  box.append(list);
  return box;
}

// vaultStoresBlock is the team stores: a team's OpenBao or Vault that
// hi reads (apps take paths there with hi app env --from), and where
// hi's own paths are when they moved.
function vaultStoresBlock(v) {
  const box = el("div", {});
  box.append(el("h3", {}, "Team stores"), el("p", { class: "muted small" }, "The OpenBao or Vault of a team. hi reads a prefix there. An app can use the names in a path as env variables (hi app env <app> --from corp/payments/prod). A new version reaches the app within one minute. If the store is not available, the app keeps the last values that hi read."));
  if (v.moved) box.append(el("p", { class: "small" }, v.moved));
  const list = el("ul", { class: "list" });
  for (const s of v.stores) {
    const handoff = el("details", { class: "small" }, el("summary", {}, "For the store owners"),
      el("pre", { class: "job-output short" }, s.handoff),
      el("button", { class: "small", onclick: () => { navigator.clipboard.writeText(s.handoff); toast("Copied."); } }, "Copy"));
    const actions = el("span", { class: "inline-actions" },
      el("button", { class: "small", onclick: async () => { const a = await vaultDo({ action: "store-login", store: { prefix: s.prefix } }); if (a) vaultShowText("Logging in to " + s.prefix + "/", a.text); } }, "Check login"));
    if (s.login === "jwt") actions.append(el("button", { class: "small", onclick: async () => {
      if (!(await ask({ title: "New key pair for " + s.prefix + "/?", text: "hi makes a new key. The old key still logs in until the store owners put in the new public key.", ok: "Make key" }))) return;
      const a = await vaultDo({ action: "store-new-key", store: { prefix: s.prefix } });
      if (a) vaultShowText("New public key for the store owners", a.text);
    } }, "New key"));
    actions.append(el("button", { class: "small danger", onclick: async () => {
      if (!(await ask({ title: "Disconnect " + s.prefix + "/?", text: "hi stops reading the store and deletes its login. This is not possible while an app gets env variables from it.", ok: "Disconnect" }))) return;
      vaultDo({ action: "store-disconnect", store: { prefix: s.prefix } });
    } }, "Disconnect"));
    list.append(el("li", { class: "stack" },
      el("div", { class: "row" }, el("strong", {}, s.prefix + "/"), el("span", { class: "muted small" }, " " + s.where + " in " + s.address + " · " + s.login + " as " + s.role), el("span", { class: "grow" }), actions),
      s.ends ? el("p", { class: "warn small" }, "The secret ID ends " + s.ends + ". Ask the store owners for a new one.") : null,
      handoff));
  }
  box.append(list);
  if (v.sources.length) {
    const table = el("table", { class: "people-matrix" });
    table.append(el("tr", {}, el("th", {}, "Path"), el("th", {}, "Apps"), el("th", {}, "Version"), el("th", {}, "Names")));
    for (const s of v.sources) {
      const names = el("td", { class: "small" }, s.names.join(" ") || "—");
      for (const [name, why] of Object.entries(s.left || {})) names.append(el("div", { class: "muted" }, name + " left out: " + why));
      if (s.error) names.append(el("div", { class: "warn" }, s.error));
      table.append(el("tr", {}, el("th", { scope: "row" }, s.from), el("td", { class: "small" }, s.apps.join(", ")),
        el("td", { class: "small" }, s.read ? (s.version ? "v" + s.version : "read") + " · " + ago(s.read) : "not read yet"), names));
    }
    box.append(el("div", { class: "matrix-scroll" }, table));
  }
  box.append(el("div", { class: "data-actions" }, el("button", { class: "small", onclick: vaultConnectStore }, "+ Connect a team store")));
  return box;
}

async function vaultConnectStore() {
  const values = await vaultForm({ title: "Connect a team store", ok: "Connect",
    text: "hi reads all data under the prefix. It cannot write. With jwt, hi makes a key pair and gives you the public key for the store owners. No secret goes between you. An AppRole needs its role ID and secret ID.",
    fields: [{ label: "Prefix, for example corp" }, { label: "Address, for example https://bao.corp.example:8200" }, { label: "Where, for example vault://kv/corp" },
      { label: "Login: jwt or approle" }, { label: "Namespace (if the store uses one)" }, { label: "AppRole role ID", type: "password" }, { label: "AppRole secret ID", type: "password" }],
    live: (v) => {
      const bad = [];
      if (v[0] && !/^[a-z][a-z0-9-]{0,39}\/?$/.test(v[0].trim())) bad.push(0);
      if (v[1] && !/^(https:\/\/|http:\/\/(127\.0\.0\.1|localhost))/.test(v[1].trim())) bad.push(1);
      if (v[2] && !/^vault:\/\/[^/]+/.test(v[2].trim())) bad.push(2);
      const login = (v[3].trim() || "jwt").toLowerCase();
      if (login !== "jwt" && login !== "approle") bad.push(3);
      const filled = v[0].trim() && v[1].trim() && v[2].trim() && (login !== "approle" || (v[5] && v[6]));
      return { ok: !!filled && bad.length === 0, bad, hint: bad.includes(1) ? "Use https://, or http:// only for this machine." : bad.includes(2) ? "vault://<mount>[/<path>]" : "" };
    } });
  if (!values) return;
  const a = await vaultDo({ action: "store-connect", store: { prefix: values[0].trim().replace(/\/$/, ""), address: values[1].trim(), where: values[2].trim(), login: (values[3].trim() || "jwt").toLowerCase(), namespace: values[4].trim(), role_id: values[5], secret_id: values[6] } });
  if (a) vaultShowText("Connected", a.text);
}

// vaultShowText shows what a command said, such as what to hand a
// store's owners, to read and copy.
function vaultShowText(title, text) {
  const pre = el("pre", { class: "job-output" }, text);
  const dialog = el("dialog", { class: "vault-dialog" }, el("h2", {}, title), pre,
    el("div", { class: "buttons" }, el("button", { onclick: () => { navigator.clipboard.writeText(text); toast("Copied."); } }, "Copy"), el("button", { class: "primary", onclick: () => dialog.close() }, "Done")));
  dialog.addEventListener("close", () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
}

// vaultGiveApps picks which apps may use a shared key: every app, ticked
// where it has it now; one that uses it stays until it stops.
function vaultGiveApps(s, apps) {
  const boxes = apps.map((app) => {
    const input = el("input", { type: "checkbox", value: app });
    input.checked = s.given.includes(app);
    const using = s.using.includes(app);
    if (using) input.disabled = true;
    return { app, input, row: el("label", { class: "check vault-app" }, input, " " + app, using ? el("span", { class: "muted small" }, " · uses the key") : "") };
  });
  const all = el("input", { type: "checkbox" });
  const sync = () => { all.checked = boxes.length > 0 && boxes.every((b) => b.input.checked); all.indeterminate = !all.checked && boxes.some((b) => b.input.checked); };
  all.addEventListener("change", () => { for (const b of boxes) if (!b.input.disabled) b.input.checked = all.checked; sync(); });
  for (const b of boxes) b.input.addEventListener("change", sync);
  sync();
  const dialog = el("dialog", { class: "vault-dialog" });
  const save = el("button", { class: "primary", type: "submit" }, "Save");
  const form = el("form", { class: "stack" },
    el("h2", {}, "Apps that can use shared/" + s.name),
    el("p", { class: "small" }, "A ticked app can use the key. The app then names the env variable that gets it (hi app env <app> NAME --from shared/" + s.name + "). An app that uses the key stays ticked until it stops using it."),
    el("label", { class: "check vault-app vault-all" }, all, " All apps"),
    el("div", { class: "vault-apps" }, ...boxes.map((b) => b.row)),
    el("div", { class: "buttons" }, el("button", { type: "button", onclick: () => dialog.close() }, "Cancel"), save));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    dialog.close();
    await vaultDo({ action: "shared-apps", name: s.name, apps: boxes.filter((b) => b.input.checked).map((b) => b.app) });
  });
  dialog.append(form);
  dialog.addEventListener("close", () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
}

// sharedKeyPicker picks one of the server's shared keys for an app's
// OpenRouter key or Claude token, or makes a new one in place: names is
// the list it shows, and a new key joins it. what says what the key is
// for, as the new key's dialog asks for it.
function sharedKeyPicker(names, current, what, onchange) {
  const pick = el("select", { "aria-label": "Shared key" });
  const none = el("span", { class: "muted small" }, "No shared keys in the vault yet.");
  const draw = (chosen) => {
    pick.replaceChildren(...names.map((n) => el("option", { value: n, selected: "shared/" + n === chosen || n === chosen }, "shared/" + n)));
    pick.hidden = !names.length;
    none.hidden = names.length > 0;
  };
  pick.addEventListener("change", () => onchange && onchange());
  const make = el("button", { type: "button", class: "small", onclick: async () => {
    const values = await vaultForm({ title: "New shared key", ok: "Save",
      text: "hi keeps it in the server vault. " + what + " Each app that you pick it for can use it. A new value reaches all these apps within one minute.",
      fields: [{ label: "Name, for example " + (what.includes("Claude") ? "claude" : "openrouter") }, { label: "Value", type: "password" }],
      live: sharedNameCheck });
    if (!values) return;
    const name = values[0].trim();
    try {
      await api("/api/vault", { action: "shared-set", name, secret: values[1] });
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
    if (!names.includes(name)) { names.push(name); names.sort(); }
    draw(name);
    onchange && onchange();
  } }, "New shared key");
  draw(current);
  const box = el("div", { class: "data-actions" }, pick, none, make);
  return { box, value: () => (names.length && pick.value ? "shared/" + pick.value : ""), set disabled(off) { pick.disabled = off; make.disabled = off; } };
}

// useSharedRow is an app setting's "Use a shared key" button, and the
// row it opens: a shared key to pick or make, and Use it.
function useSharedRow(s, current, what, use) {
  const pick = sharedKeyPicker(s.server_shared || (s.server_shared = []), current, what);
  const row = el("div", { class: "data-actions" }, pick.box, el("button", { class: "small primary", onclick: () => {
    const from = pick.value();
    if (!from) { toast("Make a shared key first.", true); return; }
    use(from);
  } }, "Use"));
  row.hidden = true;
  const button = el("button", { class: "small", onclick: () => { row.hidden = !row.hidden; } }, current ? "Another shared key" : "Use a shared key");
  return { button, row };
}

// sharedNameCheck judges a new shared key's name and value as typed.
function sharedNameCheck(v) {
  const badName = v[0].trim() !== "" && !/^[a-z][a-z0-9-]{0,39}$/.test(v[0].trim());
  return { ok: /^[a-z][a-z0-9-]{0,39}$/.test(v[0].trim()) && v[1] !== "", bad: badName ? [0] : [],
    hint: badName ? "Use lowercase letters, digits and dashes." : "" };
}

async function vaultSetShared(name) {
  const fields = name ? [] : [{ label: "Name, for example openrouter" }];
  fields.push({ label: "Value", type: "password" });
  const values = await vaultForm({ title: name ? "New value for shared/" + name : "New shared key", ok: "Save", fields,
    text: name ? "All apps that use it get the new value within one minute." : "After this, share it with the apps that can use it.",
    live: name ? (v) => ({ ok: v[0] !== "", bad: [], hint: "" }) : sharedNameCheck });
  if (!values) return;
  vaultDo({ action: "shared-set", name: name || values[0].trim(), secret: values[values.length - 1] });
}

async function vaultAddWay(kind) {
  if (kind === "passphrase") {
    const values = await vaultForm({ title: "Passphrase for the vault", ok: "Add",
      text: "After a reboot, an admin types it to unlock the vault, here or with hi server vault unlock. Use at least 12 characters. A few words are easiest. hi does not keep it. If you lose it, the recovery key still opens the vault.",
      fields: [{ label: "Passphrase", type: "password" }, { label: "Type it again", type: "password" }],
      live: vaultPassphraseCheck });
    if (values) vaultDo({ action: "add", kind, secret: values[0] });
    return;
  }
  vaultDo({ action: "add", kind });
}

async function vaultRemoveWay(kind, v) {
  const left = v.kinds.filter((k) => k !== kind && k !== "recovery");
  const byItself = left.some((k) => k === "tpm" || k === "file");
  let text = "The vault cannot open with " + vaultWays[kind] + " after this.";
  if (!byItself && kind !== "passphrase") text = v.warning;
  if (!(await ask({ title: "Remove " + vaultWays[kind] + "?", text, ok: "Remove" }))) return;
  vaultDo({ action: "remove", kind, yes: true });
}

async function vaultOpenHistory(path) {
  try { vaultHistory = await api("/api/vault/history?path=" + encodeURIComponent(path)); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  if (orgOpen() && orgSection === "vault") renderOrgSection(); else renderKeys();
}

function vaultHistoryBlock() {
  const h = vaultHistory;
  const list = el("ul", { class: "list" });
  h.versions.forEach((version, i) => {
    let what = version.changed.length ? "changed " + version.changed.join(" ") : "no change";
    if (version.rollback) what = "put version " + version.rollback + " back (" + what + ")";
    const row = el("li", { class: "row small" }, el("strong", {}, "v" + version.version), " " + ago(version.time) + " · " + (version.by || "hi") + " · " + what, el("span", { class: "grow" }));
    if (version.forgotten) row.append(el("span", { class: "muted" }, "value deleted"));
    else if (i > 0) {
      row.append(el("button", { class: "small", onclick: async () => {
        if (!(await ask({ title: "Go back to version " + version.version + "?", text: "Its values become a new version of " + h.path + ". The boxes get them within one minute.", ok: "Roll back" }))) return;
        await vaultDo({ action: "rollback", path: h.path, version: version.version });
        vaultOpenHistory(h.path);
      } }, "Roll back"),
      el("button", { class: "small danger", title: "Delete this value, for example after a leak", onclick: async () => {
        if (!(await ask({ title: "Delete the value of version " + version.version + "?", text: "hi destroys the value of this version. The entry stays in the history. Older backups of the hi state still have the value, so also change the secret at its source.", ok: "Delete" }))) return;
        await vaultDo({ action: "forget", path: h.path, version: version.version });
        vaultOpenHistory(h.path);
      } }, "Delete value"));
    }
    list.append(row);
  });
  const names = el("ul", { class: "list" });
  for (const n of h.names || []) {
    const row = el("li", { class: "row small" }, el("code", {}, n.name), n.file ? el("span", { class: "muted" }, " (file)") : "", el("span", { class: "grow" }));
    if (h.editable && !n.file) row.append(el("button", { class: "small", onclick: () => vaultSetName(h.path, n.name) }, "Change"));
    if (h.editable) row.append(el("button", { class: "small danger", onclick: async () => {
      if (!(await ask({ title: "Remove " + n.name + "?", text: "hi removes it from the settings files of the app boxes within one minute. It leaves the environment of a box when the box starts again. Its versions stay here.", ok: "Remove" }))) return;
      await vaultDo({ action: "path-remove", path: h.path, kind: n.name });
      vaultOpenHistory(h.path);
    } }, "Remove"));
    names.append(row);
  }
  const how = h.editable
    ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => vaultSetName(h.path, "") }, "+ Env variable"), el("span", { class: "muted small" }, "To set a file, run hi app env <app> --file NAME=<path>, or use the dev page."))
    : el("p", { class: "muted small" }, "Change it with " + h.how + ".");
  const close = () => { vaultHistory = null; if (orgOpen() && orgSection === "vault") renderOrgSection(); else renderKeys(); };
  return el("div", { class: "card-box vault-history" }, el("div", { class: "row" }, el("strong", {}, h.path), el("span", { class: "grow" }), el("button", { class: "small", onclick: close }, "Close")),
    el("h3", {}, "Current names"), names, how, el("h3", {}, "Versions"), list);
}

// vaultSetName sets one name in an app's settings path, through hi app
// env, so it's checked and reaches the boxes as any change.
async function vaultSetName(path, name) {
  const fields = name ? [] : [{ label: "NAME, for example STRIPE_KEY" }];
  fields.push({ label: "Value", type: "password" });
  const values = await vaultForm({ title: name ? "New value for " + name : "New env variable in " + path, ok: "Save", fields,
    text: "hi sends the value to the vault one time and never shows it again. The app boxes get it within one minute.",
    live: (v) => {
      const bad = !name && v[0] && !/^[A-Za-z_][A-Za-z0-9_]*$/.test(v[0].trim()) ? [0] : [];
      return { ok: (name || /^[A-Za-z_][A-Za-z0-9_]*$/.test(v[0].trim())) && v[v.length - 1] !== "", bad, hint: bad.length ? "Use letters, digits and _." : "" };
    } });
  if (!values) return;
  await vaultDo({ action: "path-set", path, kind: name || values[0].trim(), secret: values[values.length - 1] });
  vaultOpenHistory(path);
}

// vaultShowRecovery shows the recovery key once, then asks two of its
// words back; once they match, hi forgets it.
async function vaultShowRecovery() {
  let answer;
  try { answer = await api("/api/vault", { action: "recovery-show" }); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  const grid = el("ol", { class: "recovery-words" }, ...answer.words.map((w) => el("li", {}, w)));
  const dialog = el("dialog", { class: "recovery-dialog" },
    el("h2", {}, "Your recovery key"),
    el("p", { class: "small" }, "Write it down, or keep it in a password manager, not on this machine. It opens all secrets here. hi shows it only now. Never send it by Slack or email."),
    grid,
    el("div", { class: "buttons" },
      el("button", { title: "Copy the 24 words on one line, with numbers, for a password manager", onclick: async (event) => {
        const button = event.currentTarget;
        button.textContent = (await copyText(answer.words.map((w, i) => (i + 1) + ". " + w).join(" "))) ? "Copied" : "Not copied. Write them down.";
        setTimeout(() => { button.textContent = "Copy"; }, 2000);
      } }, "Copy"),
      el("button", { class: "primary", onclick: () => dialog.close("saved") }, "I saved it")));
  document.body.append(dialog);
  dialog.showModal();
  await new Promise((resolve) => dialog.addEventListener("close", resolve, { once: true }));
  grid.replaceChildren();
  dialog.remove();
  const [a, b] = answer.ask;
  const values = await vaultForm({ title: "Check two words", ok: "Done", text: "Type words " + a + " and " + b + " of the 24. This checks that you saved the key.",
    fields: [{ label: "Word " + a }, { label: "Word " + b }] });
  if (!values) { toast("You did not save the recovery key yet. Show it again when you are ready.", true); return; }
  vaultDo({ action: "recovery-saved", words: values.map((w) => w.trim()) });
}

async function refreshMachineKeys() {
  try { machineKeys = await api("/api/keys"); } catch (e) { return; }
  if (viewShown("keys")) renderKeys();
}
function machineKeysBlock() {
  const k = machineKeys;
  const box = el("div", {});
  if (!k) return box;
  const line = (label, ok, how) => el("p", { class: "small key-status" }, el("span", { class: "dot " + (ok ? "idle" : ""), "aria-hidden": "true" }),
    el("span", {}, el("strong", {}, label), ": " + (ok ? "set" : "not set"), ok ? "" : el("span", { class: "muted" }, " · " + how)));
  box.append(el("h2", {}, "Machine keys"), el("div", { class: "machine-block" },
    line("OpenRouter (Hermes)", k.openrouter, "run hermes setup on the machine"),
    line("Claude Code sign-in", k.claude, "run claude, then /login, on the machine"),
    line("Codex ChatGPT sign-in", k.chatgpt, k.codex_key ? "Codex uses an API key" : "run codex login on the machine")),
    el("p", { class: "muted small" }, "Apps without their own keys use these. The keys of an app are in its Agents section."));
  if (k.apps.length) {
    const table = el("table", { class: "people-matrix" });
    table.append(el("tr", {}, el("th", {}, ""), el("th", {}, "OpenRouter"), el("th", {}, "Claude"), el("th", {}, "ChatGPT"), el("th", {}, "agy")));
    for (const a of k.apps) {
      const states = a.states || {};
      const cell = (v, kind) => {
        const words = v === "own" ? "own" : v === "machine" ? "machine" : String(v).startsWith("shared/") ? v : "—";
        const st = kind && v ? states[kind] : "";
        return el("td", { class: (v === "own" || String(v).startsWith("shared/") ? "" : "muted") + " nowrap", title: st ? signinWords[st] || st : "" },
          st ? el("span", { class: "dot " + signinClass(st), "aria-hidden": "true" }) : "", st ? " " : "", words);
      };
      table.append(el("tr", {}, el("th", { scope: "row" }, el("button", { class: "link-button", onclick: async () => { await openView(a.app); showSection("agents"); } }, a.app)),
        cell(a.openrouter, ""), cell(a.claude, "claude"), cell(a.chatgpt, "chatgpt"), cell(a.agy, "agy")));
    }
    box.append(el("h2", {}, "App keys"), el("div", { class: "matrix-scroll" }, table));
  }
  return box;
}

