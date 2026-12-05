// ---- Developer cost (app_devcost.go): the hourly cost of the people who
// build the apps, how hi counts their time on the dev pages, and each
// app's hours. The machine's admins change it; each app's dev page shows
// its own, in Developer cost.
let devCostView = null;
const canDevCost = () => !!(state && state.me && state.me.machine);
async function refreshDevCostAdmin() {
  try { devCostView = await api("/api/devcost"); } catch (e) { if (!(e instanceof SignIn)) toast(e.message, true); return; }
  const typing = document.activeElement && $("orgview").contains(document.activeElement) && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (orgOpen() && orgSection === "devcost" && !typing) renderOrgSection();
}
async function devCostDo(body, done) {
  try {
    const answer = await api("/api/devcost", body);
    toast(done, true);
    if (answer.view) devCostView = answer.view;
    if (orgOpen() && orgSection === "devcost") renderOrgSection();
    return true;
  } catch (e) {
    if (!(e instanceof SignIn)) toast(e.message, true);
    return false;
  }
}
function devCostMoney(amount, currency) {
  try { return new Intl.NumberFormat(undefined, { style: "currency", currency, minimumFractionDigits: 0, maximumFractionDigits: 0 }).format(amount || 0); }
  catch (e) { return Math.round(amount || 0) + " " + currency; }
}
function devCostHours(h) { h = h || 0; return (h >= 100 ? Math.round(h) : Math.round(h * 10) / 10) + " h"; }
function devCostTime(minutes) {
  const h = Math.floor(minutes / 60), m = Math.round(minutes % 60);
  return h ? h + " h" + (m ? " " + m + " min" : "") : m + " min";
}
// devCostCount is the minutes one person's visits to one app count, as
// app_devcost.go counts them; visits are [start, end] in minutes.
function devCostCount(visits, r) {
  let total = 0, last = -Infinity;
  const flush = (s, e, on) => {
    if (on <= 0 || on < r.shortest) return;
    let length = Math.max(e - s, r.minimum);
    if (r.round > 0) length = Math.ceil(length / r.round) * r.round;
    const end = s + length;
    total += Math.max(0, end - Math.max(s, last));
    last = Math.max(last, end);
  };
  let [s, e] = visits[0], on = e - s;
  for (const [vs, ve] of visits.slice(1)) {
    if (vs - e <= r.pause) { on += Math.max(0, ve - Math.max(vs, e)); e = Math.max(e, ve); continue; }
    flush(s, e, on);
    [s, e] = [vs, ve];
    on = ve - vs;
  }
  flush(s, e, on);
  return r.daily > 0 ? Math.min(total, r.daily * 60) : total;
}
const DEVCOST_CURRENCIES = ["USD", "EUR", "SEK", "NOK", "DKK", "GBP", "CHF", "PLN", "CAD", "AUD", "JPY", "INR"];
function devCostBlock() {
  const v = devCostView;
  if (!v) return [el("p", { class: "muted" }, "…")];
  const can = canDevCost(), r = v.rules, d = v.defaults;
  const parts = [el("p", { class: "purpose" }, "What the people who build the apps cost: their time on the dev pages, at an hourly cost. Each app's dev page shows its own, in Developer cost.")];
  if (!can) parts.push(el("p", { class: "note muted small" }, "The machine's admins change these."));

  // The hourly cost.
  const rate = input({ value: String(r.rate), class: "small-input", inputmode: "decimal", "aria-label": "The cost of an hour", disabled: !can });
  const currency = input({ value: r.currency, class: "small-input", maxlength: "3", list: "devcost-currencies", "aria-label": "Currency", disabled: !can });
  const currencies = el("datalist", { id: "devcost-currencies" }, ...DEVCOST_CURRENCIES.map((c) => el("option", { value: c })));
  parts.push(card("Hourly cost", el("div", { class: "machine-block" },
    el("div", { class: "data-actions" }, rate, currency, currencies, el("span", { class: "muted small" }, "an hour")),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "The cost of one hour of a person who builds an app."),
      el("li", {}, "Currency: a three-letter code, such as USD, EUR or SEK. Pick one, or type it."),
      el("li", {}, "hi's default is " + d.rate + " " + d.currency + " an hour.")))));

  // How hi counts the time.
  const box = (value, label) => input({ value: value ? String(value) : "", class: "small-input", placeholder: "off", inputmode: "numeric", "aria-label": label, disabled: !can });
  const pause = box(r.pause_minutes, "A pause that still counts, in minutes");
  const minimum = box(r.minimum_minutes, "The least a session counts, in minutes");
  const round = el("select", { "aria-label": "Round each session up to", disabled: !can },
    ...[0, 5, 10, 15, 30, 60].map((m) => { const o = el("option", { value: String(m) }, m ? devCostTime(m) : "off"); o.selected = m === r.round_minutes; return o; }));
  const shortest = box(r.shortest_minutes, "Visits shorter than this do not count, in minutes");
  const daily = box(r.daily_hours, "The most hours a person counts in a day");
  const row = (label, control, unit) => el("div", { class: "data-actions" }, el("span", { class: "muted small devcost-label" }, label), control, unit ? el("span", { class: "muted small" }, unit) : null);
  const examples = el("ul", { class: "bullets small" });
  const rules = () => {
    const n = (field) => Math.max(0, Number(field.value) || 0);
    return { pause: n(pause), minimum: n(minimum), round: Number(round.value) || 0, shortest: n(shortest), daily: n(daily) };
  };
  const drawExamples = () => {
    const rr = rules();
    const line = (text, visits) => el("li", {}, text + ": ", el("strong", {}, devCostTime(devCostCount(visits, rr))));
    examples.replaceChildren(
      line("One visit of 5 min", [[0, 5]]),
      line("Two visits of 20 min, 20 min apart", [[0, 20], [40, 60]]),
      line("Six visits of 5 min, one each hour", [0, 1, 2, 3, 4, 5].map((h) => [h * 60, h * 60 + 5])),
      line("A morning of 3 h 30 min, with a break of 40 min", [[0, 100], [140, 210]]));
  };
  for (const field of [pause, minimum, round, shortest, daily]) field.addEventListener("input", drawExamples);
  drawExamples();
  parts.push(card("How hi counts the time", el("div", { class: "machine-block" },
    row("A pause that still counts", pause, "min"),
    row("A session counts at least", minimum, "min"),
    row("Round each session up to", round),
    row("Visits shorter than this do not count", shortest, "min"),
    row("The most a person counts in a day", daily, "h"),
    el("p", { class: "small" }, "With these rules:"), examples,
    el("ul", { class: "bullets small muted" },
      el("li", {}, "hi counts the time a person uses a dev page: it is open and shown, and they typed, clicked or scrolled in the last 3 minutes."),
      el("li", {}, "People think, test and talk about the app away from the page. The pause and the least time count that work."),
      el("li", {}, "Many short visits each count the least time. That can count too much. A longer pause joins them into one session."),
      el("li", {}, "Time on two apps at the same time counts once. Each app gets half."),
      el("li", {}, "Empty is off. A change applies to all the history, on every app."),
      el("li", {}, "hi's defaults: a pause of " + d.pause_minutes + " min, at least " + d.minimum_minutes + " min, rounded up to " + d.round_minutes + " min, visits from " + d.shortest_minutes + " min, at most " + d.daily_hours + " h a day.")),
    can ? el("div", { class: "data-actions" },
      el("button", { class: "small primary", onclick: () => devCostDo({ rate: rate.value.trim(), currency: currency.value.trim(), pause: pause.value.trim() || "off", minimum: minimum.value.trim() || "off",
        round: round.value || "off", shortest: shortest.value.trim() || "off", daily: daily.value.trim() || "off" }, "The developer cost is saved.") }, "Save"),
      el("button", { class: "small", onclick: async () => {
        if (await ask({ title: "Use hi's defaults?", text: "The hourly cost goes back to " + d.rate + " " + d.currency + ", and the rules to hi's. This applies to all the history.", ok: "Use the defaults" })) devCostDo({ defaults: true }, "The developer cost uses hi's defaults.");
      } }, "Use hi's defaults")) : null)));

  // Each app's hours.
  const t = el("table", { class: "people-matrix spend-table" });
  t.append(el("tr", {}, el("th", {}, "App"), el("th", {}, "This month"), el("th", {}, "Last 12 months"), el("th", {}, "In all")));
  const cell = (s) => el("td", { title: devCostHours(s.active_hours) + " on the page" }, devCostMoney(s.cost, r.currency), el("span", { class: "muted small" }, " · " + devCostHours(s.hours)));
  for (const a of v.apps) t.append(el("tr", {}, el("th", { scope: "row" }, a.name), cell(a.month), cell(a.year), cell(a.total)));
  if (v.apps.length > 1) t.append(el("tr", {}, el("th", { scope: "row" }, "All"), cell(v.all.month), cell(v.all.year), cell(v.all.total)));
  parts.push(card("Apps", el("div", { class: "matrix-scroll" }, t),
    el("ul", { class: "bullets small muted" },
      el("li", {}, "The cost, and the hours that count. Point at a number to see the time on the page, without the rules."),
      el("li", {}, "hi counts from hi 2.6.420. Time before that is not here."))));
  return parts;
}
