// ---- Chat (chat_admin.go): who may use the org's chat, its limits, its
// models and suppliers, the org's own words, and what was used, in
// numbers. No chat can be read here, and there is no button for it.
let chatView = null, talkView = null, chatMonthShown = "";
async function refreshChatAdmin() {
  const month = chatMonthShown ? "?month=" + chatMonthShown : "";
  try { [chatView, talkView] = await Promise.all([api("/api/chat" + month), api("/api/talk" + month)]); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (orgOpen() && orgSection === "chat" && !typing) renderOrgSection();
}
async function chatDo(body) {
  try {
    const answer = await api("/api/chat", body);
    toast(answer.text || "Done.", true);
    if (answer.view) { chatView = answer.view; chatMonthShown = ""; }
    if (orgOpen() && orgSection === "chat") renderOrgSection();
    return true;
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return false;
  }
}
const chatMoney = (n) => "$" + (n > 0 && n < 0.01 ? n.toFixed(4) : (n || 0).toFixed(2));
const chatCount = (n) => n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e4 ? Math.round(n / 1e3) + "k" : String(n || 0);
const chatDay = (at) => at ? new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "short" }) : "";
const chatTable = (heads, rows) => el("div", { class: "table-scroll" }, el("table", { class: "boxes-table spend-table" }, el("thead", {}, el("tr", {}, ...heads.map((h) => el("th", {}, h)))), el("tbody", {}, ...rows)));
const chatBullets = (...lines) => el("ul", { class: "bullets small muted" }, ...lines.map((line) => el("li", {}, line)));
function chatChoose(value, choices, label, disabled) {
  const select = el("select", { "aria-label": label, disabled });
  for (const [id, name] of choices) { const o = el("option", { value: id }, name); o.selected = id === value; select.append(o); }
  return select;
}
const chatLimitText = (n) => n > 0 ? String(n) : "off";

// chatAppsCard is apps in the chat: a switch, who, the coders and who pays
// them, limits and numbers. No app's name, and nothing of what is in one.
function chatAppsCard(v, can) {
  const a = v.apps, off = !can, box = el("div", { class: "machine-block" });
  box.append(el("p", { class: "small" }, "People ask for an app in a chat. A coder, Claude Code or Codex, builds it in a closed box, and it runs for that person alone."));
  if (a.problem) box.append(el("p", { class: a.on ? "warn small" : "muted small" }, a.problem));
  const who = chatChoose(a.who, [["admins", "The server's owner and admins (to try it)"], ["all", "Everyone who has Chat"]], "Who may have apps", off);
  if (can) box.append(el("div", { class: "data-actions chat-row" }, who, a.on ? el("button", { class: "small", onclick: () => chatDo({ what: "apps", apps: { who: who.value } }) }, "Save who") : null,
    el("button", { class: a.on ? "small" : "small primary", onclick: async () => {
      if (a.on && !(await ask({ title: "Turn apps off?", text: "Every app stops, and every coder. The apps and what is in them are kept until they are on again.", ok: "Turn them off" }))) return;
      chatDo({ what: "apps", apps: { switch: a.on ? "off" : "on", who: who.value } });
    } }, a.on ? "Turn off" : "Turn on")));
  else box.append(el("p", { class: "small" }, a.on ? "On, for " + a.who_text + "." : "Off."));
  if (a.on && a.domain) box.append(el("p", { class: "muted small" }, "Each app has an address of its own: <app>." + a.domain));

  // The coders: the fields of an app's role, and what people may choose.
  for (const c of a.coders) {
    const f = memberFields(c, ""), efforts = ["low", "medium", "high", "xhigh", "max"].map((e) => { const b = el("input", { type: "checkbox", disabled: off }); b.checked = c.efforts.includes(e); b.value = e; return b; });
    const models = input({ value: c.models.join(", "), placeholder: "none: they get the model above", "aria-label": c.role + ": models people may choose", disabled: off });
    const waits = el("input", { type: "checkbox", disabled: off }); waits.checked = !!c.no_fallback;
    const from = chatChoose(a.from || "machine", [["machine", "this machine's sign-in"], ...v.shared.map((name) => ["shared/" + name, "shared/" + name])], "The Claude plan's token", off);
    const save = () => {
      const member = f.changed(), body = { coder: c.agent, member };
      const list = models.value.split(/[\s,]+/).filter(Boolean), chosen = efforts.filter((b) => b.checked).map((b) => b.value);
      if (list.join() !== c.models.join() && !(member.provider && list.join() === c.models.join())) body.models = list;
      if (chosen.join() !== c.efforts.join()) body.efforts = chosen;
      if (waits.checked !== !!c.no_fallback) body.no_fallback = waits.checked;
      if (c.agent === "claude" && from.value !== (a.from || "machine")) body.from = from.value;
      chatDo({ what: "apps-coder", apps: body });
    };
    const plan = c.provider !== "openrouter";
    box.append(el("details", { class: "chat-coder" }, el("summary", {}, el("b", {}, c.role), el("span", { class: "muted small" }, " " + (c.off ? "off" : c.text.replace(c.role + " runs", "runs")))), f.fields,
      el("div", { class: "policy-fields" }, field("Models people may choose", models), c.agent === "claude" && plan ? field("The plan's token", from) : null),
      el("div", { class: "data-actions chat-row" }, el("span", { class: "small muted" }, "Efforts people may choose"), ...efforts.map((b) => el("label", { class: "check small" }, b, " " + b.value))),
      plan ? el("label", { class: "check small" }, waits, " When the plan is used up, builds wait, and don't go on with OpenRouter") : null,
      can ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: save }, "Save"), c.first || c.off ? null : el("button", { class: "small", onclick: () => chatDo({ what: "apps-coder", apps: { coder: c.agent, first: true } }) }, "Make it the first choice"),
        el("button", { class: "small", onclick: () => chatDo({ what: "apps-coder", apps: { coder: c.agent, switch: c.off ? "on" : "off" } }) }, c.off ? "Turn on" : "Turn off")) : null));
  }
  // AI models in apps.
  if (a.on) box.append(el("div", { class: "data-actions chat-row" }, el("span", { class: "small" }, a.ai ? "Apps may use AI models, when their person allows it." : "Apps can't use AI models."), can ? el("button", { class: "small", onclick: async () => {
    if (a.ai && !(await ask({ title: "Turn AI in apps off?", text: "Apps that use AI models say that it is off. The rest of each app works.", ok: "Turn it off" }))) return;
    chatDo({ what: "apps-ai", apps: { switch: a.ai ? "off" : "on" } });
  } }, a.ai ? "Turn AI off" : "Turn AI on") : null));
  // The limits.
  const names = [["apps", "Apps, a person"], ["awake", "Awake at once, a person"], ["awake_all", "Awake at once, all"], ["builds", "Builds at once, a person"], ["builds_all", "Builds at once, all"], ["usd", "Dollars, a build"], ["ai", "Dollars, an app's AI a month"], ["minutes", "Minutes, a build"], ["plan", "A plan's week builds may use, %"], ["memory_mb", "Memory of an app, MB"], ["data_mb", "What an app keeps, MB"]];
  const boxes = names.map(([key]) => input({ value: String(a.limits[key]), inputmode: "decimal", "aria-label": names.find((n) => n[0] === key)[1], disabled: off }));
  box.append(el("details", { class: "chat-coder" }, el("summary", {}, el("b", {}, "Limits"), el("span", { class: "muted small" }, " " + a.limits.apps + " apps a person, " + a.limits.builds_all + " builds at once, " + chatMoney(a.limits.usd) + " and " + a.limits.minutes + " minutes a build")),
    el("div", { class: "policy-fields" }, ...names.map(([, text], i) => field(text, boxes[i]))),
    can ? el("div", { class: "data-actions" }, el("button", { class: "small", onclick: () => {
      const limits = {};
      for (const [i, [key, text]] of names.entries()) { const n = Number(boxes[i].value.trim().replace(",", ".")); if (!(n > 0) || (key !== "usd" && key !== "ai" && n % 1)) { toast(text + ": give a number above 0.", true); return; } limits[key] = n; }
      chatDo({ what: "apps-limits", apps: { limits } });
    } }, "Save the limits")) : null));
  // The numbers.
  if (a.apps) box.append(el("p", { class: "small" }, a.apps + (a.apps === 1 ? " app, " : " apps, ") + a.awake + " awake, " + (a.shared ? a.shared + " shared by a link, " : "") + a.working + " being built. This month: " + a.built + " built" + (a.seconds ? ", " + Math.max(1, Math.round(a.seconds / 60)) + " min each" : "") + (a.failed ? ", " + a.failed + " failed" : "") + (a.stopped ? ", " + a.stopped + " stopped" : "") + ", " + chatMoney(a.usd) + "." + (a.ai ? " AI in apps: " + a.with_ai + (a.with_ai === 1 ? " app uses it, " : " apps use it, ") + chatMoney(a.ai_usd) + " this month." : "")),
    chatTable(["Who", "Apps", "Awake", "Keeps", "Cost", ""], a.people.map((p) => el("tr", {}, el("td", {}, p.name), el("td", {}, String(p.apps)), el("td", {}, String(p.awake)), el("td", {}, p.mb + " MB"), el("td", {}, chatMoney(p.usd)),
      el("td", {}, can ? el("button", { class: "small", onclick: async () => { if (await ask({ title: "Delete " + p.name + "'s apps?", text: "All their apps are deleted, with everything in them. Nobody can bring them back.", ok: "Delete them" })) chatDo({ what: "apps-rm", person: p.id }); } }, "Delete…") : null)))));
  box.append(chatBullets("Use a plan only if its terms allow it for these people. A plan of one person is for that person.", "On OpenRouter a build counts in the person's month. On a plan it costs them nothing, except for what it makes with AI.", "An app reaches only the sites its person allows. A coder has only what it needs to build.", "AI in an app: its person allows it, and it stops at the limit above, or theirs. It counts in the person's month. They are told in the chat and in Slack.", "Whoever runs this machine can read an app's code and data. The chats stay encrypted."));
  return card("Apps", box);
}

// talkCard is the voice (talk.go), in the chat and on the apps' dev pages.
async function talkDo(body) {
  try {
    const answer = await api("/api/talk", body);
    toast(answer.text || "Done.", true);
    talkView = answer.view;
    if (orgOpen() && orgSection === "chat") renderOrgSection();
  } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); }
}
function talkCard(can) {
  const v = talkView, off = !can, box = el("div", { class: "machine-block" }), on = v.who !== "off";
  box.append(el("p", { class: "small" }, "A person speaks with a chat, or with the coder on an app's dev page, and can show it their screen. The voice passes on what they ask for."));
  const who = chatChoose(on ? v.who : "admins", [["admins", "The server's owner and admins (to try it)"], ["all", "Everyone who has Chat or a dev page"]], "Who may talk", off);
  if (can) box.append(el("div", { class: "data-actions chat-row" }, who, on ? el("button", { class: "small", onclick: () => talkDo({ who: who.value }) }, "Save who") : null,
    el("button", { class: on ? "small" : "small primary", onclick: async () => {
      if (!on && !(await ask({ title: "Turn Talk on?", text: "What people say, and their screen when they show it, goes to OpenRouter and to " + v.to + ". The page tells them before the first time.", ok: "Turn it on" }))) return;
      talkDo({ who: on ? "off" : who.value });
    } }, on ? "Turn off" : "Turn on")));
  else box.append(el("p", { class: "small" }, "Talk is " + v.who_text + "."));
  const model = chatChoose(v.model, v.models.map((m) => [m.id, m.name]), "The live model", off), most = input({ value: chatLimitText(v.most), class: "small-input", "aria-label": "Talk on the dev pages, dollars a month for each person", disabled: off });
  box.append(el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, "The model"), model, can ? el("button", { class: "small", onclick: () => talkDo({ model: model.value }) }, "Save") : null),
    el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, "On the dev pages"), el("span", { class: "muted small" }, "each person, a month, $"), most, can ? el("button", { class: "small", onclick: () => talkDo({ most: most.value.trim() || "off" }) }, "Save") : null));
  if (v.people.length) box.append(chatTable(["Who", "Where", "Minutes", "Cost", "Last"], v.people.map((p) => el("tr", {}, el("td", {}, p.name), el("td", {}, p.place === "chat" ? "Chat" : p.place.replace(/^app:/, "")), el("td", {}, String(p.minutes)), el("td", {}, chatMoney(p.usd)), el("td", { class: "nowrap" }, p.last)))));
  else box.append(el("p", { class: "muted small" }, "Nobody has talked this month."));
  box.append(chatBullets("It costs about a dollar an hour.", "In Chat it counts in the person's month, with the chat's limits. On a dev page the app's OpenRouter key pays, and the limit here counts.", "hi keeps no sound, no pictures and no words of a talk. What the voice passes on is a message like any other."));
  return card("Talk", box);
}

function chatBlock() {
  const v = chatView;
  if (!v) return [el("p", { class: "muted" }, "…")];
  const can = orgCanChange(), off = !can;
  const parts = [el("p", { class: "purpose" }, "The org's chat: everyone talks to models at one address. The chats are encrypted on this server's disk. You see numbers here, and never a chat.")];

  // On, where, and who.
  const people = [["admins", "The server's owner and admins (to try it)"], ["team", "The people in hi people"], ["workspace", "Everyone in the Slack workspace, but no guests"], ["channel", "The members of one Slack channel"]];
  const who = chatChoose(v.has ? v.who : "admins", people, "Who may use it", off);
  const channel = input({ value: v.channel || "", placeholder: "Channel ID (C0123…)", class: "small-input", "aria-label": "The Slack channel's ID", disabled: off });
  channel.hidden = who.value !== "channel";
  who.addEventListener("change", () => { channel.hidden = who.value !== "channel"; });
  const state = el("div", { class: "machine-block" });
  if (v.on) {
    state.append(el("p", {}, el("a", { href: v.url, target: "_blank", rel: "noopener" }, v.url), el("span", { class: "muted small" }, " · for " + v.who_text)));
    if (v.problem) state.append(el("p", { class: "warn small" }, v.problem));
    if (v.key_problem) state.append(el("p", { class: "warn small" }, "OpenRouter's models are off: " + v.key_problem));
  } else state.append(el("p", {}, v.has ? "Off. Everyone's chats are kept." : "Chat isn't on yet. Its address will be https://" + v.name + "." + (v.domain || "<the machine's domain>") + "/."));
  if (can) {
    state.append(el("div", { class: "data-actions chat-row" }, who, channel, v.on
      ? el("button", { class: "small", onclick: () => chatDo({ what: "who", who: who.value, channel: channel.value.trim() }) }, "Save who")
      : el("button", { class: "small primary", onclick: async () => {
        if (await ask({ title: "Turn Chat on?", text: "Tell people before they start: IT sees who used which model, when, how many tokens, and what it cost. IT can't read a chat. The page tells them too.", ok: "Turn it on" })) chatDo({ what: "on", who: who.value, channel: channel.value.trim() });
      } }, "Turn on"),
    v.on ? el("button", { class: "small", onclick: async () => { if (await ask({ title: "Turn Chat off?", text: "Nobody can open it until it is on again. The chats are kept. Jobs don't run.", ok: "Turn it off" })) chatDo({ what: "off" }); } }, "Turn off") : null));
  }
  parts.push(card("Chat", state));
  if (talkView) parts.push(talkCard(can));
  if (!v.has) return parts;

  // The limits, which stop what costs money.
  const pair = (warn, stop, person) => {
    const w = input({ value: warn, class: "small-input", "aria-label": "Warn at, dollars a month", disabled: off }), s = input({ value: stop, class: "small-input", "aria-label": "Stop at, dollars a month", disabled: off });
    return [el("span", { class: "muted small" }, "warn at $"), w, el("span", { class: "muted small" }, "stop at $"), s, can ? el("button", { class: "small", onclick: () => chatDo({ what: "limit", person, warn: w.value.trim() || "off", stop: s.value.trim() || "off" }) }, "Save") : null];
  };
  const tokens = input({ value: v.own_tokens ? String(v.own_tokens) : "off", class: "small-input", "aria-label": "Tokens a day on the org's own models", disabled: off });
  parts.push(card("Limits, a month", el("div", { class: "machine-block" },
    el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, "Each person"), ...pair(chatLimitText(v.warn), chatLimitText(v.stop), "")),
    el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, "All together"), ...pair(chatLimitText(v.warn_all), chatLimitText(v.stop_all), "all")),
    el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, "The org's own models"), tokens, el("span", { class: "muted small" }, "tokens a day for each person"), can ? el("button", { class: "small", onclick: () => chatDo({ what: "tokens", value: tokens.value.trim() }) }, "Save") : null),
    chatBullets("A warning is a Slack message to the person, once a month. A stop turns the models that cost money off for them until the month ends, or until you raise it.", "The org's own models answer after a stop too. They cost nothing.", "“off” is no limit. A person's own limit is in the table below.", "An answer that has begun is finished, so a person can pass their stop by a little."))));

  // What was used.
  const month = input({ type: "month", value: v.month, "aria-label": "Month", class: "chat-month" });
  month.addEventListener("change", () => { chatMonthShown = month.value; month.blur(); refreshChatAdmin(); });
  const by = chatChoose("day", [["day", "by day"], ["week", "by week"]], "How the days are shown");
  const days = el("div");
  const showDays = () => {
    let list = v.days;
    if (by.value === "week") {
      const weeks = new Map();
      for (const d of v.days) {
        const at = new Date(d.day + "T00:00:00Z"); at.setUTCDate(at.getUTCDate() - (at.getUTCDay() + 6) % 7);
        const name = "week of " + at.toISOString().slice(0, 10), w = weeks.get(name) || { day: name, calls: 0, tokens: 0, usd: 0, people: 0 };
        w.calls += d.calls; w.tokens += d.tokens; w.usd += d.usd; w.people = Math.max(w.people, d.people);
        weeks.set(name, w);
      }
      list = [...weeks.values()];
    }
    days.replaceChildren(list.length ? chatTable(["When", by.value === "week" ? "People, most in a day" : "People", "Calls", "Tokens", "Cost"], list.slice().reverse().map((d) => el("tr", {}, el("td", { class: "nowrap" }, d.day), el("td", {}, String(d.people)), el("td", {}, String(d.calls)), el("td", {}, chatCount(d.tokens)), el("td", {}, chatMoney(d.usd))))) : el("p", { class: "muted small" }, "Nothing was used this month."));
  };
  by.addEventListener("change", showDays);
  showDays();
  const seconds = (ms) => ms ? (ms / 1000).toFixed(1) + " s" : "";
  parts.push(card("Used", el("div", { class: "machine-block" }, el("div", { class: "data-actions chat-row" }, month, by, el("span", {}, v.used + (v.used === 1 ? " person, " : " people, ") + v.calls + " calls, " + chatMoney(v.usd))), days,
    v.models.length ? chatTable(["Model", "People", "Calls", "Tokens", "Cost", "Wait for a place", "First word"], v.models.map((m) => el("tr", {}, el("td", {}, m.model.replace(/^[a-z]+:/, "")), el("td", {}, String(m.people || 0)), el("td", {}, String(m.calls)), el("td", {}, chatCount(m.in + m.out)), el("td", {}, m.own ? "own" : chatMoney(m.usd)), el("td", {}, seconds(m.wait)), el("td", {}, seconds(m.first))))) : null)));

  // The people.
  const rows = v.people.map((p) => {
    const cell = el("td", { class: "nowrap" }), limits = chatMoney(p.warn).replace("$0.00", "no warning") + " · " + chatMoney(p.stop).replace("$0.00", "no stop");
    const show = () => cell.replaceChildren(el("span", { class: p.own ? "" : "muted" }, limits), can ? el("button", { class: "small", onclick: () => {
      cell.replaceChildren(el("div", { class: "data-actions chat-row" }, ...pair(chatLimitText(p.warn), chatLimitText(p.stop), p.id), p.own ? el("button", { class: "small", onclick: () => chatDo({ what: "limit", person: p.id, warn: "default", stop: "default" }) }, "As everyone") : null));
    } }, "Change") : null);
    show();
    return el("tr", {}, el("td", {}, p.name), el("td", {}, String(p.calls)), el("td", {}, chatCount(p.tokens)), el("td", { class: p.stop > 0 && p.usd >= p.stop ? "bad" : p.warn > 0 && p.usd >= p.warn ? "warn" : "" }, chatMoney(p.usd)), el("td", { class: "nowrap" }, chatDay(p.last)), cell,
      el("td", {}, can ? el("button", { class: "small", onclick: async () => { if (await ask({ title: "Delete " + p.name + "'s chats?", text: "For someone who left. All their chats, files and jobs are deleted, and nobody can bring them back. What they used stays in the numbers.", ok: "Delete them" })) chatDo({ what: "rm", person: p.id }); } }, "Delete…") : null));
  });
  parts.push(card("People", rows.length ? chatTable(["Who", "Calls", "Tokens", "Cost", "Last", "Warn · stop", ""], rows) : el("p", { class: "muted small" }, "Nobody has opened Chat yet.")));

  // The models, and who else gets the text.
  const picked = el("textarea", { rows: "4", class: "chat-list", "aria-label": "OpenRouter's models, one in a line", placeholder: "hi's own pick: the newest of each well-known family", disabled: off });
  picked.value = v.picked.join("\n");
  const add = input({ placeholder: "Find a model to add", list: "chat-catalog", "aria-label": "Find a model to add", disabled: off });
  add.addEventListener("change", () => { if (v.catalog.some((m) => m.id === add.value)) { picked.value = (picked.value.trim() + "\n" + add.value).trim(); add.value = ""; } });
  const first = chatChoose(v.default || "", [["", "the first of the list"], ...v.list.map((m) => [m.id, m.name])], "The model a new person starts with", off);
  const vault = (none) => [["", none], ...v.shared.map((name) => [name, "shared/" + name])];
  const key = chatChoose(v.key || "", vault("the server's own key"), "The key OpenRouter is paid with", off), search = chatChoose(v.search || "", vault("through OpenRouter"), "How the web is searched", off);
  const row = (label, control, save) => el("div", { class: "data-actions chat-row" }, el("b", { class: "small" }, label), control, can ? el("button", { class: "small", onclick: save }, "Save") : null);
  // Said beside what it is about: the list, and the key.
  const why = () => v.key_problem ? el("p", { class: "warn small" }, "People don't see OpenRouter's models now. " + v.key_problem + ".") : null;
  const lost = v.catalog.length ? v.picked.filter((id) => !id.includes(":") && !v.catalog.some((m) => m.id === id)) : [];
  parts.push(card("Models", el("div", { class: "machine-block" }, why(),
    chatTable(["Model", "Who gets the text", "A question"], v.list.map((m) => el("tr", {}, el("td", {}, m.name), el("td", {}, m.group === "own" ? "the org's own server" + (m.down ? " — down: " + m.down : "") : m.to), el("td", {}, m.group === "own" ? "costs nothing" : m.about ? "about " + chatMoney(m.about) : "")))),
    el("p", { class: "small" }, el("b", {}, "OpenRouter's models"), el("span", { class: "muted" }, " one in a line; empty is hi's own pick")), picked, el("div", { class: "data-actions chat-row" }, add, el("datalist", { id: "chat-catalog" }, ...v.catalog.map((m) => el("option", { value: m.id }, m.name + (m.note ? ", " + m.note : "")))), can ? el("button", { class: "small", onclick: () => chatDo({ what: "models", models: picked.value.split("\n").map((x) => x.trim()).filter(Boolean) }) }, "Save the list") : null), lost.length ? el("p", { class: "warn small" }, "OpenRouter doesn't have these any more, so people don't see them: " + lost.join(", ") + ".") : null,
    row("New people start with", first, () => chatDo({ what: "default", value: first.value })),
    row("OpenRouter is paid with", key, () => chatDo({ what: "key", value: key.value })), why(),
    row("The web is searched", search, () => chatDo({ what: "search", value: search.value })),
    chatBullets("The org's own models are those on the Models page.", "Every model outside gets the whole chat with each question. hi asks OpenRouter only for companies that say they don't keep or train on it.", "One of the org's own that is down is never replaced by itself: the person chooses."))));

  // Other suppliers.
  const supplier = inlineForm([{ name: "name", placeholder: "Name, as people see it", required: true, list: "chat-suppliers" }, { name: "url", placeholder: "Address of its OpenAI-compatible API (https://…/v1)", required: true, type: "url" }, { name: "shared", placeholder: "Its key's name in the vault (shared/…)", required: true }, { name: "models", placeholder: "Models: id = dollars in / dollars out per million tokens; …", required: true, max: "4000" }], async (values) => {
    const models = [];
    for (const part of values.models.split(/[;\n]/).map((x) => x.trim()).filter(Boolean)) {
      const m = part.match(/^(\S+)\s*=\s*([\d.]+)\s*\/\s*([\d.]+)$/);
      if (!m) { toast("“" + part + "” isn't: id = 3 / 15", true); return false; }
      models.push({ id: m[1], in: Number(m[2]), out: Number(m[3]) });
    }
    return chatDo({ what: "supplier", supplier: { name: values.name, url: values.url, shared: values.shared, models } });
  }, "Save the supplier");
  supplier.elements[0].addEventListener("change", () => { const known = v.known_suppliers.find((k) => k.name === supplier.elements[0].value); if (known && !supplier.elements[1].value) supplier.elements[1].value = known.url; });
  parts.push(card("Other suppliers", el("div", { class: "machine-block" }, ...v.suppliers.map((s) => el("div", { class: "data-actions chat-row" }, el("b", {}, s.name), el("span", { class: "muted small grow" }, s.url + " · shared/" + s.shared + " · " + (s.models || []).map((m) => m.id).join(", ")), can ? el("button", { class: "small", onclick: () => chatDo({ what: "supplier-remove", value: s.name }) }, "Remove") : null)),
    v.suppliers.length ? null : el("p", { class: "muted small" }, "None. Models come from OpenRouter and the org's own servers."),
    can ? el("button", { class: "small", onclick: () => { supplier.hidden = !supplier.hidden; } }, "Add a supplier…") : null, supplier, el("datalist", { id: "chat-suppliers" }, ...v.known_suppliers.map((k) => el("option", { value: k.name }))))));

  // The org's own words, and what was found.
  const rule = inlineForm([{ name: "name", placeholder: "Name, which the writer sees", required: true, max: "60" }, { name: "words", placeholder: "Words, with commas", max: "2000" }, { name: "pattern", placeholder: "Or a pattern (a regular expression)", max: "500" }, { name: "stop", type: "checkbox", label: "Stop the message. Else the writer is asked, and may send it." }], (values) => chatDo({ what: "rule", rule: { name: values.name, words: values.words.split(",").map((w) => w.trim()).filter(Boolean), pattern: values.pattern, stop: values.stop } }), "Save the rule");
  const code = chatChoose(v.no_code ? "off" : "on", [["on", "on"], ["off", "off"]], "Code", off);
  parts.push(card("What may leave", el("div", { class: "machine-block" }, el("p", { class: "small" }, "Keys and passwords of the usual kinds are stopped always. These are the org's own words:"),
    ...v.rules.map((r) => el("div", { class: "data-actions chat-row" }, el("b", {}, r.name), el("span", { class: "muted small grow" }, (r.stop ? "stops" : "asks first") + " · " + [...(r.words || []), r.pattern || ""].filter(Boolean).join(", ")), can ? el("button", { class: "small", onclick: () => chatDo({ what: "rule-remove", value: r.name }) }, "Remove") : null)),
    can ? el("button", { class: "small", onclick: () => { rule.hidden = !rule.hidden; } }, "Add a rule…") : null, rule,
    v.matches.length ? el("details", {}, el("summary", { class: "small" }, "Found this month: " + v.matches.length), chatTable(["When", "Who", "What", ""], v.matches.map((m) => el("tr", {}, el("td", { class: "nowrap" }, new Date(m.at).toLocaleString()), el("td", {}, m.name), el("td", {}, m.rule), el("td", {}, m.did))))) : null,
    row("Code that a model writes", code, () => chatDo({ what: "code", value: code.value })),
    chatBullets("The rules count for models outside the org only.", "You see that a rule found something, for whom, and when. You never see the text.", "Code runs in a closed box on this machine, without a network, one for each chat."))));

  if (v.apps) parts.push(chatAppsCard(v, can));

  if (v.keys.length) parts.push(card("People's own keys", chatTable(["Whose", "Made", "Ends", "Last used", "Cost"], v.keys.map((k) => el("tr", {}, el("td", {}, k.name), el("td", {}, chatDay(k.made)), el("td", {}, chatDay(k.ends)), el("td", {}, k.used ? chatDay(k.used) : "not yet"), el("td", {}, chatMoney(k.usd) + " of " + chatMoney(k.most)))))));
  if (v.programs?.length) parts.push(card("People's own programs", el("p", { class: "small" }, "Programs such as Claude Code or Codex that use a person's chats with a key, for that person. What they read leaves the org."),
    chatTable(["Whose", "It can", "In", "Made", "Ends", "Last used"], v.programs.map((k) => el("tr", {}, el("td", {}, k.name), el("td", {}, k.looks ? "look" : "look and work"), el("td", {}, k.one ? "one chat" : "all chats"), el("td", {}, chatDay(k.made)), el("td", {}, k.ends ? chatDay(k.ends) : "never"), el("td", {}, k.used ? chatDay(k.used) : "not yet"))))));
  return parts;
}
