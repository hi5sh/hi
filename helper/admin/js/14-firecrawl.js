// ---- Firecrawl: the apps' web reads (server_firecrawl.go). The key, what
// Firecrawl says is left, when the ops channels hear, the apps' defaults,
// and each app's country, credits, and robots.txt exceptions.
let firecrawlView = null;
const canFirecrawl = () => !!(state && state.me && state.me.machine);
const canFirecrawlKey = () => !!(state && state.me && state.me.org);
async function refreshFirecrawl() {
  try { firecrawlView = await api("/api/firecrawl"); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (orgOpen() && orgSection === "firecrawl" && !typing) renderOrgSection();
}
async function firecrawlDo(body, done) {
  try {
    const answer = await api("/api/firecrawl", body);
    toast(done || firstLine(answer.text) || "Done.", true);
    if (answer.job) followJob(answer.job);
    if (answer.view) firecrawlView = answer.view;
    if (orgOpen() && orgSection === "firecrawl") renderOrgSection();
    return true;
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return false;
  }
}
async function updateWebBox(lv) {
  const ok = await ask({ title: "Update the web box?", text: "hi builds Firecrawl Local " + lv.newest + " with Chromium's newest version (about ten minutes). Until the new box starts, the apps read through Firecrawl Local " + lv.version + ".", ok: "Update" });
  if (ok) firecrawlDo({ what: "local", local: "update" }, "Updating the web box. See Jobs.");
}
function firecrawlCount(n) { return Number(n || 0).toLocaleString("en-GB"); }
function firecrawlBlock() {
  const v = firecrawlView;
  if (!v) return [el("p", { class: "muted" }, "…")];
  const can = canFirecrawl();
  const parts = [el("p", { class: "purpose" }, "The apps read web pages through hi with Firecrawl. hi keeps the key; no app's box sees it.")];

  // The key, and what Firecrawl says is left.
  const keys = el("div", { class: "machine-block" });
  const keyForm = (name) => inlineForm([{ name: "key", type: "password", placeholder: "Firecrawl API key (fc-…)", required: true }], async (values) => {
    try {
      await api("/api/vault", { action: "shared-set", name, secret: values.key });
      toast("hi keeps the new key as shared/" + name + ". The apps use it from their next read.", true);
      await refreshFirecrawl();
      return true;
    } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return false; }
  }, "Save the key");
  if (!v.keys.length) {
    keys.append(el("p", { class: "warn small" }, "No Firecrawl key. Add one, then turn it on for an app below."));
    if (canFirecrawlKey()) {
      const form = keyForm("firecrawl");
      keys.append(el("div", { class: "data-actions" }, el("button", { class: "small primary", onclick: () => { form.hidden = false; } }, "Add a key…")), form);
    }
  }
  for (const k of v.keys) {
    const a = k.account || {};
    let left = el("span", { class: "muted" }, "Firecrawl's count is not known yet.");
    if (a.error) left = el("span", { class: "warn" }, a.error);
    else if (a.remaining != null) {
      const low = v.settings.warn_left && a.remaining < v.settings.warn_left;
      left = el("span", { class: low ? "warn" : "" }, firecrawlCount(a.remaining) + " credits left" + (a.plan != null ? " of " + firecrawlCount(a.plan) : "") + (a.period_end ? ", until " + new Date(a.period_end).toLocaleDateString() : ""));
    }
    const form = keyForm(k.name);
    keys.append(el("p", { class: "small" }, el("code", {}, "shared/" + k.name), ": ", left),
      el("p", { class: "muted small" }, "Used by " + (k.used.length ? k.used.join(", ") : "no app") + (a.at ? ". Asked " + ago(a.at) + "." : ".")),
      canFirecrawlKey() ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => { form.hidden = false; } }, "Replace the key…")) : null, form);
  }
  keys.append(el("ul", { class: "bullets small muted" },
    el("li", {}, "Firecrawl's own count of the account's credits. hi asks every 15 minutes."),
    el("li", {}, "To change the key, make a new one at firecrawl.dev, then Replace the key. The old one stops when you delete it there.")));
  parts.push(card("Key", keys));

  // When the ops channels hear.
  const s = v.settings || {};
  const box = (value, placeholder, label) => input({ value: value ? String(value) : "", class: "small-input", placeholder, inputmode: "numeric", "aria-label": label });
  const appWarn = box(s.app_warn_percent, "80", "An app's warning, in percent");
  const warnCredits = box(s.warn_credits, "off", "All apps' credits this month");
  const warnLeft = box(s.warn_left, "off", "Credits left at Firecrawl");
  const warn = el("div", { class: "machine-block" },
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "An app at"), appWarn, el("span", { class: "muted small" }, "% of its credits")),
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "All apps past"), warnCredits, el("span", { class: "muted small" }, "credits this month")),
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Fewer than"), warnLeft, el("span", { class: "muted small" }, "credits left at Firecrawl")),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "An app's own ops channel hears at its percent, and when its credits run out."),
      el("li", {}, "The server's ops channel hears of all apps together, and of the credits left at Firecrawl."),
      el("li", {}, "Each warning comes once: once a month, or until the credits are above the line again."),
      el("li", {}, "Empty is off (80% for an app).")),
    can ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => firecrawlDo({ what: "settings", app_warn: appWarn.value.trim() || "off", warn_credits: warnCredits.value.trim() || "off", warn_left: warnLeft.value.trim() || "off" }, "The warnings are saved.") }, "Save the warnings")) : null);
  parts.push(card("Warnings", warn));

  // The apps' defaults.
  const country = input({ value: s.country || "", class: "small-input", placeholder: "none", maxlength: "2", "aria-label": "Country" });
  const credits = box(s.monthly_credits, "10000", "Credits for each app a month");
  parts.push(card("Defaults for apps", el("div", { class: "machine-block" },
    el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Read pages from"), country, el("span", { class: "muted small" }, "Credits a month for each app"), credits),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "For an app that has none of its own."),
      el("li", {}, "Country: a two-letter code, such as GB or SE. Shops show prices for the visitor's country. Without one, Firecrawl reads from the US."),
      el("li", {}, "At its credits, an app's reads stop until next month.")),
    can ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => firecrawlDo({ what: "settings", country: country.value.trim() || "off", monthly_credits: credits.value.trim() || "off" }, "The defaults are saved.") }, "Save the defaults")) : null)));

  // Firecrawl Local on this machine.
  const lv = v.local || { on: false, countries: [] };
  const localCountries = input({ value: (lv.countries || []).join(","), class: "small-input", placeholder: "SE", "aria-label": "Countries this machine reads as" });
  const localBox = el("div", { class: "machine-block" });
  if (lv.on) {
    // The version, and the newest on crates.io, as the agents show theirs.
    const newest = lv.update ? el("span", { class: "warn" }, " " + lv.newest + " is out.") : lv.newest ? el("span", { class: "muted" }, " The newest.") : el("span", { class: "muted", title: lv.newest_problem || "" }, " Newest not known.");
    localBox.append(lv.problem ? el("p", { class: "small warn" }, lv.problem)
      : el("p", { class: "small" }, "On: Firecrawl Local " + (lv.version || "") + ".", newest, " " + firecrawlCount(lv.reads) + " reads this month, at no credits."));
  } else {
    localBox.append(el("p", { class: "muted small" }, "Off. Every read goes to Firecrawl Cloud and costs credits."));
  }
  localBox.append(el("div", { class: "data-actions" }, el("span", { class: "muted small" }, "Read locally for apps in"), localCountries),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "A web box on this machine reads pages first, with Chromium. It costs no credits."),
      el("li", {}, "When a site refuses this machine, or a price is not in the page's data, the read goes to Firecrawl Cloud."),
      el("li", {}, "The web box reads from this machine's address. Shops show prices for the visitor's country. Only apps in these countries read locally."),
      el("li", {}, "Turning it on builds the web box once (about ten minutes)."),
      el("li", {}, "An update builds it again, with the newest Firecrawl Local and Chromium. Until the new box starts, the apps read through the old one.")),
    can ? el("div", { class: "data-actions" },
      lv.on && lv.update ? el("button", { class: "small primary", onclick: () => updateWebBox(lv) }, "Update to " + lv.newest) : null,
      lv.on ? el("button", { class: "small", onclick: () => firecrawlDo({ what: "settings", local_countries: localCountries.value.trim() || "off" }, "The countries are saved.") }, "Save the countries") : null,
      lv.on ? el("button", { class: "small danger", onclick: async () => {
        if (await ask({ title: "Turn off the web box?", text: "Every read goes to Firecrawl Cloud and costs credits.", ok: "Turn off" })) firecrawlDo({ what: "local", local: "off" }, "The web box is off.");
      } }, "Turn off") : el("button", { class: "small primary", onclick: () => {
        if (!localCountries.value.trim()) { toast("Say which countries this machine reads as, such as SE.", true); return; }
        firecrawlDo({ what: "local", local: "on", local_countries: localCountries.value.trim() }, "Building and starting the web box. See Jobs.");
      } }, "Turn on")) : null);
  parts.push(card("Local", localBox));

  // The apps.
  const t = el("table", { class: "people-matrix firecrawl-table" });
  t.append(el("tr", {}, el("th", {}, "App"), el("th", {}, "Reads"), el("th", {}, "Country"), el("th", { title: "Credits this month, and reads on this machine" }, "This month"), el("th", {}, "Credits a month"), el("th", {}, "")));
  for (const a of v.apps) {
    const on = !!a.key;
    const cc = input({ value: a.own_country || "", class: "small-input", placeholder: a.country && !a.own_country ? a.country : "none", maxlength: "2", "aria-label": "Country of " + a.name, disabled: !can || !on });
    const lim = input({ value: a.own_limit ? String(a.own_limit) : "", class: "small-input", placeholder: String(a.limit), inputmode: "numeric", "aria-label": "Credits a month of " + a.name, disabled: !can || !on });
    const name = el("th", { scope: "row" }, a.name);
    const exceptions = [];
    for (const r of a.ignore_robots || []) {
      exceptions.push(el("div", { class: "warn small" }, "Ignores the robots.txt of " + r.host + ". " + r.by + ": " + r.why, " ",
        can ? el("button", { class: "link-button small", onclick: async () => {
          if (await ask({ title: "Follow robots.txt again?", text: a.name + " will follow the robots.txt of " + r.host + " again.", ok: "Follow" })) firecrawlDo({ what: "obey", app: a.name, host: r.host }, a.name + " follows " + r.host + "'s robots.txt now.");
        } }, "Follow robots.txt") : ""));
    }
    let reads = el("span", { class: "muted" }, "Off");
    if (on) reads = a.key_problem ? el("span", { class: "warn", title: a.key_problem }, "Key missing") : el("span", {}, a.key);
    const over = on && a.spent >= a.limit;
    const buttons = el("td", { class: "row-buttons" });
    if (can && on) {
      buttons.append(el("button", { class: "small", onclick: () => firecrawlDo({ what: "app", app: a.name, country: cc.value.trim() || "default", monthly_credits: lim.value.trim() || "default" }, a.name + "'s settings are saved.") }, "Save"),
        el("button", { class: "small danger", onclick: async () => {
          if (await ask({ title: "Stop " + a.name + "'s web reads?", text: a.name + " cannot read web pages through hi until you turn it on again. Its settings stay.", ok: "Stop" })) firecrawlDo({ what: "off", app: a.name }, a.name + " reads no web pages now.");
        } }, "Turn off"));
    } else if (can && v.keys.length) {
      buttons.append(el("button", { class: "small", onclick: async () => {
        const answer = await ask({ title: "Let " + a.name + " read web pages?", text: "hi gives " + a.name + " shared/" + v.keys[0].name + ". Its boxes read pages through hi, with its rules.", ok: "Turn on", field: v.settings.country ? "Country (empty: " + v.settings.country + ")" : "Country, such as GB", fieldCheck: (value) => !value && !v.settings.country ? "Say which country, such as GB." : value && !/^[A-Za-z]{2}$/.test(value) ? "A two-letter code, such as GB." : "" });
        if (answer) firecrawlDo({ what: "on", app: a.name, key: v.keys[0].name, country: answer.field }, a.name + " reads web pages through hi now.");
      } }, "Turn on…"));
    }
    t.append(el("tr", {}, name, el("td", {}, reads), el("td", {}, cc),
      el("td", { class: over ? "warn" : "" }, on ? firecrawlCount(a.spent) + (a.local_reads ? " · " + firecrawlCount(a.local_reads) + " local" : "") : "—"), el("td", {}, lim), buttons));
    if (exceptions.length) t.append(el("tr", { class: "firecrawl-robots" }, el("td", { colspan: "6" }, ...exceptions)));
  }
  parts.push(card("Apps", el("p", { class: "small" }, "All apps this month: " + firecrawlCount(v.total) + " credits."), t,
    el("ul", { class: "bullets small muted" },
      el("li", {}, "Empty country or credits: the defaults above."),
      el("li", {}, "An app's owners let it read a site against its robots.txt on the dev page. It shows here, marked, and you can undo it."))));
  return parts;
}
