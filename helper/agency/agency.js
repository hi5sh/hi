// The agencies' page: the list, and one agency with its picture, its work and
// what waits for people. Every text is put in as text, never as HTML: a role
// wrote it, and maybe with a stranger's words.
(function () {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const main = $("ag-main"), side = $("ag-side"), nav = $("ag-nav");

  // h makes an element. on* are handlers, and key keeps its place and what
  // was typed when the page is drawn again.
  function h(tag, props, ...children) {
    const el = document.createElement(tag);
    for (const [name, value] of Object.entries(props || {})) {
      if (value === undefined || value === null || value === false) continue;
      if (name.startsWith("on")) el.addEventListener(name.slice(2), value);
      else if (name === "class") el.className = value;
      else if (name === "key") el.dataset.key = value;
      else if (name === "value") el.value = value;
      else if (name === "checked") el.checked = value;
      else if (name === "style") Object.assign(el.style, value);
      else el.setAttribute(name, value === true ? "" : value);
    }
    for (const child of children.flat(Infinity)) if (child !== null && child !== undefined && child !== false && child !== "") el.append(child);
    return el;
  }
  const drafts = new Map(), opened = new Set();
  const draft = (key, start) => (drafts.has(key) ? drafts.get(key) : start);
  const forget = (start) => { for (const key of [...drafts.keys()]) if (key.startsWith(start)) drafts.delete(key); };
  function field(tag, key, start, props) {
    return h(tag, { key, value: draft(key, start ?? ""), oninput: (e) => { drafts.set(key, e.target.value); if (props && props.then) props.then(); }, ...Object.fromEntries(Object.entries(props || {}).filter(([k]) => k !== "then")) });
  }
  function choose(key, start, choices, props) {
    const now = draft(key, start ?? "");
    const el = h("select", { key, onchange: (e) => { drafts.set(key, e.target.value); if (props && props.then) props.then(); }, "aria-label": props && props.label }, choices.map(([value, text]) => h("option", { value, selected: value === now }, text)));
    el.value = now;
    return el;
  }
  function tick(key, start, text, then) {
    return h("label", { class: "ag-check all" }, h("input", { type: "checkbox", key, checked: draft(key, !!start), onchange: (e) => { drafts.set(key, e.target.checked); if (then) then(); } }), h("span", null, text));
  }
  function more(key, summary, ...children) {
    return h("details", { open: opened.has(key), ontoggle: (e) => { if (e.target.open) opened.add(key); else opened.delete(key); } }, h("summary", null, summary), children);
  }
  const labelled = (text, el, all) => h("label", { class: all ? "all" : "" }, h("span", null, text), el);
  const notes = (...lines) => h("ul", { class: "ag-notes" }, lines.filter(Boolean).map((line) => h("li", null, line)));

  // draw puts new content in a place. What is typed in stays, with the cursor.
  function draw(place, ...content) {
    const active = document.activeElement;
    const key = active && place.contains(active) && active.dataset.key;
    let at = null;
    try { if (key) at = [active.selectionStart, active.selectionEnd]; } catch (e) { /* not a text */ }
    const top = place.scrollTop;
    place.replaceChildren(...content.flat(Infinity).filter(Boolean));
    place.scrollTop = top;
    if (!key) return;
    const again = place.querySelector('[data-key="' + CSS.escape(key) + '"]');
    if (!again) return;
    again.focus({ preventScroll: true });
    try { if (at) again.setSelectionRange(at[0], at[1]); } catch (e) { /* not a text */ }
  }

  // ---- words
  const dollars = (n) => "$" + (n > 0 && n < 0.01 ? "0.01" : (n || 0).toFixed(n >= 100 ? 0 : 2));
  const count = (n, one, many) => n + " " + (n === 1 ? one : many || one + "s");
  function when(text) {
    const at = new Date(text);
    if (!text || isNaN(at)) return "";
    const today = new Date().toDateString() === at.toDateString();
    return at.toLocaleString("en-GB", today ? { hour: "2-digit", minute: "2-digit" } : { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  }
  const since = (text) => { const m = Math.max(0, Math.round((Date.now() - new Date(text)) / 60000)); return m < 1 ? "just now" : m < 60 ? m + " min" : m < 2880 ? Math.round(m / 60) + " h" : Math.round(m / 1440) + " days"; };
  const states = { draft: "Draft", running: "Running", paused: "Paused", ended: "Ended" };
  const levels = { do: "does it alone", ask: "asks first", draft: "only prepares" };

  // md shows the few marks that models write, and nothing else.
  function md(text) {
    const box = h("div", { class: "ag-md" });
    // A link whose words look like an address says where it really goes.
    const linked = (words, to) => {
      const host = (() => { try { return new URL(to).host; } catch { return to; } })();
      const a = h("a", { href: to, title: to, target: "_blank", rel: "noopener noreferrer nofollow" }, words);
      return /[\w-]\.[a-z]{2,}/i.test(words) && !words.includes(host) ? h("span", null, a, " (" + host + ")") : a;
    };
    const inline = (line) => {
      const out = [];
      let rest = line;
      const mark = /\*\*([^*]+)\*\*|`([^`]+)`|(https?:\/\/[^\s)>\]]+)|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/;
      for (let m; (m = mark.exec(rest)); rest = rest.slice(m.index + m[0].length)) {
        out.push(rest.slice(0, m.index));
        if (m[1]) out.push(h("strong", null, m[1]));
        else if (m[2]) out.push(h("code", null, m[2]));
        else if (m[4]) out.push(linked(m[4], m[5]));
        else out.push(h("a", { href: m[3], target: "_blank", rel: "noopener noreferrer nofollow" }, m[3]));
      }
      out.push(rest);
      return out;
    };
    const lines = String(text || "").split("\n");
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      if (/^\s*```/.test(line)) {
        const code = [];
        for (i++; i < lines.length && !/^\s*```/.test(lines[i]); i++) code.push(lines[i]);
        box.append(h("pre", null, h("code", null, code.join("\n"))));
      } else if (/^\s*\|.*\|\s*$/.test(line)) {
        const rows = [];
        for (; i < lines.length && /^\s*\|.*\|\s*$/.test(lines[i]); i++) if (!/^[\s|:-]+$/.test(lines[i])) rows.push(lines[i].trim().slice(1, -1).split("|"));
        i--;
        box.append(h("div", { class: "ag-scroll" }, h("table", { class: "ag-table" }, rows.map((row, r) => h("tr", null, row.map((cell) => h(r ? "td" : "th", null, inline(cell.trim()))))))));
      } else if (/^\s*([-*]|\d+[.)])\s+/.test(line)) {
        const list = h(/^\s*\d/.test(line) ? "ol" : "ul");
        for (; i < lines.length && /^\s*([-*]|\d+[.)])\s+/.test(lines[i]); i++) list.append(h("li", null, inline(lines[i].replace(/^\s*([-*]|\d+[.)])\s+/, ""))));
        i--;
        box.append(list);
      } else if (/^#{1,6}\s/.test(line)) box.append(h("h3", null, inline(line.replace(/^#+\s*/, ""))));
      else if (line.trim()) {
        const part = [line];
        while (i + 1 < lines.length && lines[i + 1].trim() && !/^\s*([-*]\s|\d+[.)]\s|#|```|\|)/.test(lines[i + 1])) part.push(lines[++i]);
        box.append(h("p", null, inline(part.join(" "))));
      }
    }
    return box;
  }

  // ---- asking hi
  let saidTimer = 0;
  function say(text, good) {
    const el = $("ag-said");
    el.textContent = text;
    el.hidden = !text;
    el.classList.toggle("good", !!good);
    clearTimeout(saidTimer);
    if (good) saidTimer = setTimeout(() => { el.hidden = true; }, 4000);
  }
  async function api(path, body) {
    let response;
    try {
      response = await fetch(path, body === undefined ? { cache: "no-store" } : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    } catch (e) { throw new Error("No connection to the page's server now."); }
    const answer = await response.json().catch(() => ({}));
    if (response.status === 401 && answer.signin) { signedOut(); throw new Error("Sign in first."); }
    if (!response.ok) throw new Error(answer.error && answer.error.message || answer.error || "The server answered " + response.status + ".");
    return answer;
  }
  // press does one thing for a button, once, and shows what came of it.
  async function press(button, body, then) {
    if (button) button.disabled = true;
    try {
      const answer = await api("/api/a/" + at.name, body);
      say("");
      if (then) then(answer);
      await look(true);
      return answer;
    } catch (e) {
      say(e.message);
      if (button) button.disabled = false;
      return null;
    }
  }
  const button = (text, body, props) => h("button", { type: "button", ...props, onclick: (e) => press(e.currentTarget, typeof body === "function" ? body() : body, props && props.then) }, text);

  // ---- where we are: /<name>#<part>/<item or role>
  let at = { name: "", part: "now", kind: "", id: "" };
  let data = null, home = null, detail = null, extra = {}, shown = "", timer = 0, out = false;
  function where() {
    const [part, kind, ...id] = decodeURIComponent(location.hash.slice(1)).split("/");
    return { name: location.pathname.slice(1), part: part || "", kind: kind || "", id: id.join("/") };
  }
  const go = (part, kind, id) => { location.hash = [part, kind, id].filter(Boolean).join("/"); };
  const openItem = (n) => go(at.part || "now", "item", n);
  const openRole = (name) => go(at.part || "now", "role", name);

  // ---- signing in
  function signedOut() {
    out = true;
    clearTimeout(timer);
    nav.hidden = side.hidden = $("ag-out").hidden = true;
    $("ag-title").replaceChildren();
    $("ag-do").replaceChildren();
    signin();
  }
  let signing = { request: "", via: "email", text: "" };
  async function signin() {
    const ways = await fetch("/api/email", { cache: "no-store" }).then((r) => r.json()).catch(() => ({}));
    const show = (text) => {
      const ask = async (via) => {
        const email = draft("signin.email", "").trim();
        if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return show("Write your email address.");
        try {
          const answer = await api("/api/email", { email, via });
          signing = { request: answer.request, via };
          show(answer.text);
        } catch (e) { show(e.message); }
      };
      const code = async () => {
        try {
          await api("/api/email/code", { request: signing.request, code: draft("signin.code", "").replace(/\s/g, "") });
          forget("signin.");
          location.reload();
        } catch (e) { show(e.message); }
      };
      draw(main, h("div", { class: "ag-signin ag-card ag-stack" }, h("h1", null, "Agencies"),
        h("form", { class: "ag-stack", onsubmit: (e) => { e.preventDefault(); ask(ways.email ? "email" : "slack"); } },
          h("label", { class: "ag-field" }, h("span", null, "Your email"), field("input", "signin.email", "", { type: "email", autocomplete: "email", placeholder: "you@corp.example" })),
          h("div", { class: "ag-row" }, ways.email && h("button", { class: "primary" }, "Email me a code"), ways.slack && h("button", { type: ways.email ? "button" : "submit", class: ways.email ? "" : "primary", onclick: ways.email ? () => ask("slack") : null }, "Send it to my Slack"))),
        signing.request && h("form", { class: "ag-stack", onsubmit: (e) => { e.preventDefault(); code(); } },
          h("label", { class: "ag-field" }, h("span", null, "The six digits"), field("input", "signin.code", "", { inputmode: "numeric", maxlength: 7, autocomplete: "one-time-code" })),
          h("div", null, h("button", { class: "primary" }, "Sign in"))),
        text && h("p", { class: "ag-muted", role: "status" }, text),
        !ways.email && !ways.slack && h("p", { class: "ag-muted" }, "This machine sends no email and has no Slack app. An admin can sign in with hi agency open.")));
    };
    show("");
  }

  // ---- the list
  const starts = [
    ["Competitor watch", "Each Monday, look at what our competitors did: new products, prices and news. Write one page that people can read in two minutes. Our competitors are: "],
    ["Choose a supplier", "We need to choose a supplier for: . Find at least six, compare price, terms and how reliable they are, and recommend one with reasons. It ends when we have chosen."],
    ["A weekly report", "Each Friday, read what happened in our app this week, and write a short report: what went well, what needs attention, and what to do about it."],
  ];
  function drawHome() {
    const s = home.settings;
    document.title = "Agencies";
    $("ag-title").replaceChildren();
    $("ag-do").replaceChildren();
    nav.hidden = side.hidden = true;
    const make = async (e) => {
      e.preventDefault();
      try {
        const name = draft("new.name", "").trim();
        await api("/api/new", { name, title: draft("new.title", ""), about: draft("new.about", ""), owner: draft("new.owner", ""), zone: Intl.DateTimeFormat().resolvedOptions().timeZone });
        forget("new.");
        location.href = "/" + name + "#builder";
      } catch (x) { say(x.message); }
    };
    draw(main, h("div", { class: "ag-stack" },
      h("div", { class: "ag-gap" }, h("h1", null, "Agencies"), h("p", { class: "ag-muted" }, "Organisations of AI agents that do work for you, day and night.")),
      home.paused && h("div", { class: "ag-card warn" }, "An admin paused all agencies. Nothing runs and nothing leaves."),
      home.agencies.length > 0 && h("div", { class: "ag-grid" }, home.agencies.map((a) => h("a", { class: "ag-card", href: "/" + a.name },
        h("div", { class: "ag-row" }, h("span", { class: "ag-dot " + a.state }), h("h2", null, a.title), a.needs > 0 && h("span", { class: "ag-count" }, a.needs + " for you")),
        a.about && h("p", { class: "ag-muted ag-small" }, a.about.length > 160 ? a.about.slice(0, 160) + "…" : a.about),
        h("p", { class: "ag-small" }, states[a.state] + " · " + count(a.roles, "role") + (a.running ? " · " + a.running + " at work" : "") + (a.by ? " · until " + a.by : "")),
        h("p", { class: "ag-small ag-muted" }, dollars(a.usd) + " of " + dollars(a.most) + " this month")))),
      !home.agencies.length && h("p", null, s ? "There are none yet. Make the first one below." : "There is no agency with you in it yet."),
      s && h("form", { class: "ag-card ag-stack", onsubmit: make }, h("h2", null, "A new agency"),
        h("div", { class: "ag-row" }, starts.map(([name, text]) => h("button", { type: "button", onclick: () => { drafts.set("new.about", text); drafts.set("new.title", name); drafts.set("new.name", name.toLowerCase().replace(/^a /, "").replace(/ a /g, " ").replace(/[^a-z]+/g, "-").slice(0, 20)); drawHome(); } }, name))),
        h("label", { class: "ag-field" }, h("span", null, "What it is for"), field("textarea", "new.about", "", { placeholder: "Write it as you would tell a colleague. What should come out of it, how often, and until when?" })),
        h("div", { class: "ag-form" },
          labelled("Name in the address", field("input", "new.name", "", { placeholder: "shop-office", required: true, pattern: "[a-z][a-z0-9\\-]{1,19}" })),
          labelled("Title", field("input", "new.title", "", { placeholder: "Shop office" })),
          !home.me.email && !home.me.slack && labelled("Its owner's email", field("input", "new.owner", "", { type: "email", required: true }))),
        h("div", null, h("button", { class: "primary" }, "Go to the Builder")),
        notes("The Builder proposes an organisation. You change it in words.", "Nothing runs until you have tried it in a rehearsal and press Start.")),
      s && more("server", "For all agencies on this server", h("div", { class: "ag-card ag-stack" },
        h("p", null, "All together: " + dollars(s.usd) + " this month."),
        h("div", { class: "ag-form" },
          labelled("Dollars a month for all, 0 is no limit", field("input", "s.month", String(s.month_usd || 0), { inputmode: "decimal" })),
          labelled("Highest amount a rule may let go, 0 is none", field("input", "s.most", String(s.most || 0), { inputmode: "decimal" })),
          labelled("The Builder's model", field("input", "s.builder", s.builder))),
        h("div", { class: "ag-row" },
          h("button", { type: "button", onclick: () => set({ month_usd: +draft("s.month", s.month_usd), most: +draft("s.most", s.most), builder: draft("s.builder", s.builder) }) }, "Save"),
          h("button", { type: "button", class: home.paused ? "primary" : "danger", onclick: () => set({ paused: !home.paused }) }, home.paused ? "Let all agencies go on" : "Pause all agencies"))))));
  }
  async function set(body) {
    try { await api("/api/settings", body); forget("s."); say("Saved.", true); look(true); } catch (e) { say(e.message); }
  }

  // ---- the picture
  function picture(roles, edges, click) {
    const W = 230, H = 108, GX = 84, GY = 26;
    const level = new Map(roles.map((r) => [r.name, 0]));
    for (let round = 0; round < roles.length; round++) for (const [a, b] of edges) if (level.has(b) && level.get(b) <= level.get(a) && level.get(a) + 1 < roles.length && !reaches(b, a)) level.set(b, level.get(a) + 1);
    function reaches(from, to, seen = new Set()) {
      if (from === to) return true;
      if (seen.has(from)) return false;
      seen.add(from);
      return edges.some(([a, b]) => a === from && reaches(b, to, seen));
    }
    const columns = [], place = new Map();
    for (const r of roles) { const c = level.get(r.name); (columns[c] = columns[c] || []).push(r); }
    const kept = columns.filter(Boolean), tall = Math.max(1, ...kept.map((c) => c.length));
    kept.forEach((col, c) => col.forEach((r, i) => place.set(r.name, { x: c * (W + GX), y: (i + (tall - col.length) / 2) * (H + GY) })));
    const NS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(NS, "svg");
    const width = kept.length * (W + GX) - GX, height = tall * (H + GY) - GY;
    svg.setAttribute("width", width); svg.setAttribute("height", height); svg.setAttribute("aria-hidden", "true");
    const defs = document.createElementNS(NS, "defs"), marker = document.createElementNS(NS, "marker"), tip = document.createElementNS(NS, "path");
    for (const [k, v] of Object.entries({ id: "tip", viewBox: "0 0 8 8", refX: 7, refY: 4, markerWidth: 7, markerHeight: 7, orient: "auto-start-reverse" })) marker.setAttribute(k, v);
    tip.setAttribute("d", "M0 0 L8 4 L0 8 z"); marker.append(tip); defs.append(marker); svg.append(defs);
    for (const [a, b] of edges) {
      const p = place.get(a), q = place.get(b);
      if (!p || !q) continue;
      const line = document.createElementNS(NS, "path");
      const ahead = q.x > p.x, same = q.x === p.x;
      const x1 = p.x + (ahead ? W : same ? W : 0), y1 = p.y + H / 2 + (ahead ? -8 : 12), x2 = q.x + (ahead ? -4 : W + 4), y2 = q.y + H / 2 + (ahead ? -8 : 12);
      const bend = same ? 40 : Math.max(30, Math.abs(x2 - x1) / 2);
      if (ahead && q.x - p.x > W + GX + 1) {
        // One that passes a column goes under it, and not behind a role.
        const low = height + 10, turn = GX / 2;
        line.setAttribute("d", `M${x1} ${y1} C${x1 + turn} ${y1} ${x1} ${low} ${x1 + turn} ${low} L${x2 - turn} ${low} C${x2} ${low} ${x2 - turn} ${y2} ${x2} ${y2}`);
      } else line.setAttribute("d", `M${x1} ${y1} C${x1 + (ahead || same ? bend : -bend)} ${y1} ${x2 + (ahead ? -bend : bend)} ${y2} ${x2} ${y2}`);
      line.setAttribute("marker-end", "url(#tip)");
      svg.append(line);
    }
    return h("div", { class: "ag-pic" }, h("div", { class: "ag-pic-in", style: { width: width + "px", height: height + "px" } }, svg, roles.map((r) => {
      const p = place.get(r.name);
      return h("button", { type: "button", class: "ag-node " + (r.now || ""), key: "node." + r.name, style: { left: p.x + "px", top: p.y + "px" }, onclick: () => click && click(r.name) },
        h("span", { class: "ag-name" }, h("span", { class: "ag-dot " + (r.now || "") }), r.label || r.title || r.name), h("span", { class: "ag-does" }, r.does), h("span", { class: "ag-line" }, r.line || ""));
    })));
  }
  const edgesOf = (roles) => roles.flatMap((r) => (r.hands_to || []).map((to) => [r.name, to]));

  // ---- parts of an agency
  const canAnswer = () => data.part !== "viewer", owns = () => data.part === "owner";
  const mine = () => data.needs.filter((n) => n.mine);
  const roleLabel = (name) => (data.roles.find((r) => r.name === name) || { label: name }).label;
  const actionLabel = (name) => (data.actions.find((a) => a.name === name) || { label: data.kinds[name] || name }).label;

  function itemRow(i) {
    return h("button", { type: "button", class: "ag-item", "aria-expanded": at.kind === "item" && +at.id === i.n ? "true" : null, onclick: () => openItem(i.n) },
      h("span", { class: "n" }, i.n), h("span", { class: "t" }, i.title), h("span", { class: "c" }, dollars(i.usd)),
      h("span", { class: "s" }, h("span", { class: "ag-dot " + (i.working ? "works" : i.holder && i.holder.kind === "person" ? "waits" : "") }), " ",
        i.working ? roleLabel(i.working) + " works on it, " + since(i.began) + ", " + count(i.calls, "call") : i.stands + (i.closed ? " " + when(i.ended) : ""),
        i.rehearsal && " · rehearsal", i.marked && " · has words from outside", i.judged && (i.judged.good ? " · as you wanted" : " · look: " + i.judged.text)));
  }
  const list = (items, none) => (items.length ? h("div", { class: "ag-list" }, items.map(itemRow)) : h("p", { class: "ag-muted" }, none));

  function partNow() {
    const c = data.config;
    const roles = data.roles.map((r) => {
      const item = data.items.find((i) => i.working === r.name);
      const line = r.now === "works" && item ? "Now: " + item.title : r.now === "waits" ? "Waits for people" : r.now === "down" ? "Its model is down" : r.now === "paused" ? "Paused" : r.next ? "Next " + r.next : "Waits for work";
      return { ...r, line };
    });
    const open = data.items.filter((i) => !i.closed && (!i.rehearsal || c.state === "draft"));
    return [steps(), h("div", { class: "ag-stack ag-wide" },
      c.goal && c.goal.text && h("p", null, h("strong", null, "Goal: "), c.goal.text, c.goal.by && h("span", { class: "ag-muted" }, " Last day " + c.goal.by + ".")),
      roles.length ? picture(roles, edgesOf(data.roles), openRole) : h("p", { class: "ag-muted" }, "It has no roles yet. The Builder makes them with you."),
      tellForm(),
      h("h2", null, "Open work"), list(open, "Nothing is open."))];
  }
  // steps is what is left to do before the first start.
  function steps() {
    const c = data.config;
    if (c.state !== "draft") return null;
    const tries = data.items.filter((i) => i.rehearsal && i.closed === "done"), tried = tries.length > 0, looked = !!c.looked;
    const last = tries.reduce((a, b) => (a && a.n > b.n ? a : b), null);
    const line = (done, text, act) => h("div", { class: "ag-row" }, h("span", { class: "ag-tag " + (done ? "good" : "") }, done ? "Done" : "To do"), h("span", null, text), !done && act);
    return h("div", { class: "ag-card ag-stack", style: { marginBottom: "16px" } }, h("h2", null, "Before it starts"),
      line(data.roles.length > 0, "Make the organisation with the Builder", h("button", { type: "button", onclick: () => go("builder") }, "Open the Builder")),
      line(tried, "Try it: give a role some work below, as a rehearsal. Nothing leaves."),
      line(looked, "Read the result, and say that you did", tried && h("span", { class: "ag-row" }, h("button", { type: "button", onclick: () => openItem(last.n) }, "Open the result"), owns() && button("I looked at it", { do: "looked" }))),
      owns() && h("div", null, button("Start", { do: "start" }, { class: "primary", disabled: !looked || !data.roles.length })));
  }
  function tellForm() {
    const c = data.config;
    if (!canAnswer() || !data.roles.length || c.state === "ended") return null;
    const live = c.state !== "draft";
    const role = draft("tell.role", data.roles[0].name);
    const send = (what) => (e) => { e.preventDefault(); press(e.currentTarget, { do: what, role: draft("tell.role", role), text: draft("tell.text", "") }, (a) => { forget("tell.text"); openItem(a.item); }); };
    return h("form", { class: "ag-card ag-stack", onsubmit: (e) => e.preventDefault() },
      h("div", { class: "ag-row" }, h("h3", null, "Give work to"), choose("tell.role", role, data.roles.map((r) => [r.name, r.label]), { label: "The role" })),
      field("textarea", "tell.text", "", { placeholder: "What should it do? The first line is the title.", "aria-label": "The work" }),
      h("div", { class: "ag-row" }, live && h("button", { type: "button", class: "primary", onclick: send("tell") }, "Give it"), h("button", { type: "button", class: live ? "" : "primary", onclick: send("rehearse") }, "Rehearse it"), h("span", { class: "ag-muted ag-small" }, "In a rehearsal it works, and nothing leaves.")));
  }

  // What waits for a person.
  function needCard(n) {
    const key = "need." + n.id + ".", a = n.action, role = roleLabel(n.role);
    const answer = (sayIt, extraText) => () => ({ do: "answer", item: n.item, answer: { need: n.id, say: sayIt, text: (extraText !== undefined ? extraText : draft(key + "text", "")).trim(), change: opened.has(key + "change") ? draft(key + "change", a ? a.text : "") : "", role: draft(key + "role", "") } });
    const then = () => forget(key);
    const heads = { act: () => role + " wants to " + n.label, question: () => role + " asks", proposal: () => role + " proposes: " + n.text, stuck: () => "This stopped", unsure: () => "Was this done?" };
    const body = [];
    if (a) {
      if (a.to && a.to.name) body.push(h("p", null, h("strong", null, "To: "), a.to.name, a.to.account && " · account " + a.to.account));
      if (a.usd) body.push(h("p", null, h("strong", null, "Amount: "), dollars(a.usd)));
      if (a.title) body.push(h("p", null, h("strong", null, a.title)));
      body.push(opened.has(key + "change") ? field("textarea", key + "change", a.text, { "aria-label": "The text as you want it", rows: 8 }) : h("div", { class: "ag-quote" }, a.text));
      if (a.why) body.push(h("p", { class: "ag-muted ag-small" }, "Why: " + a.why));
    } else if (n.kind === "proposal" && n.change) {
      if (n.before) body.push(more(key + "before", "As it is now", h("div", { class: "ag-quote ag-was" }, n.before)));
      body.push(h("div", { class: "ag-quote" }, n.change.kind === "site" ? "Its programs would reach " + n.change.name + "." : n.change.text));
    } else if (n.kind !== "proposal") body.push(md(n.text));
    const acts = [], words = (place) => field("textarea", key + "text", "", { placeholder: place, "aria-label": place });
    if (n.mine) {
      if (n.kind === "question") acts.push(words("Your answer"), h("div", null, button("Answer", answer("text"), { class: "primary", then })));
      else if (n.kind === "stuck") acts.push(words("What should happen now?"), h("div", { class: "ag-row" }, button("Go on", answer("yes"), { class: "primary", then }), choose(key + "role", "", [["", "with the same role"], ...data.roles.map((r) => [r.name, "with " + r.label])], { label: "Who goes on" }), button("Close it", answer("no"), { then })));
      else if (n.kind === "unsure") acts.push(h("div", { class: "ag-row" }, button("Yes, it was done", answer("yes"), { then }), button("No, it wasn't", answer("no"), { then })));
      else {
        const person = a && (a.action === "person.do" || a.action === "person.pay");
        acts.push(n.how === "written" && h("p", { class: "ag-small" }, "This needs your approval in writing" + (a && a.usd ? ", with the amount " + a.usd.toFixed(2) : "") + "."),
          words(n.how === "written" ? "I approve " + (a && a.usd ? a.usd.toFixed(2) + " dollars for …" : "…") : "A word to the role, if you want. For No: why not"),
          h("div", { class: "ag-row" }, button(person ? "I did it" : "Yes", answer("yes"), { class: "primary", then }), button("No", answer("no"), { then }),
            a && !a.usd && !person && !n.both && h("button", { type: "button", onclick: () => { if (!opened.delete(key + "change")) opened.add(key + "change"); render(true); } }, opened.has(key + "change") ? "Leave it as it was" : "Change it"),
            a && owns() && !person && h("button", { type: "button", class: "link", onclick: () => { newRule({ role: n.role, what: a.action, when: "above", day: 1 }); } }, "Make a rule for this")));
      }
    } else acts.push(h("p", { class: "ag-muted ag-small" }, n.yes && n.yes.length ? "One of two people said yes." : "This asks " + ((n.who || []).join(", ") || "the owners") + "."));
    return h("div", { class: "ag-card ag-stack" },
      h("div", { class: "ag-head" }, h("h2", null, heads[n.kind]()), h("span", { class: "ag-muted ag-small" }, "since " + when(n.at))),
      h("div", { class: "ag-row" }, h("button", { type: "button", class: "link", onclick: () => openItem(n.item) }, "Item " + n.item + ": " + n.title), n.marked && h("span", { class: "ag-tag warn", title: "It may have read text that strangers wrote. Read before you say yes." }, "has words from outside"), n.rehearsal && h("span", { class: "ag-tag" }, "rehearsal")),
      body, acts);
  }
  function partNeeds() {
    const all = mine(), others = data.needs.filter((n) => !n.mine);
    const alike = new Map();
    for (const n of all) if (n.kind === "act" && n.how !== "written" && !n.both && !/^person\./.test(n.action.action)) { const k = n.role + " " + n.action.action; alike.set(k, [...(alike.get(k) || []), n]); }
    return h("div", { class: "ag-stack" }, h("h1", null, "Needs you"),
      notes("Nothing is done until somebody answers. No answer is never a yes.", "The text that you see is the text that goes out."),
      [...alike.values()].filter((l) => l.length > 2).map((l) => h("div", { class: "ag-card ag-row" }, h("span", null, l.length + " times " + roleLabel(l[0].role) + " wants to " + l[0].label + ". Read them below."), h("button", { type: "button", onclick: async (e) => {
        if (!confirm("Say yes to all " + l.length + "?")) return;
        e.currentTarget.disabled = true;
        try { for (const n of l) await api("/api/a/" + at.name, { do: "answer", item: n.item, answer: { need: n.id, say: "yes" } }); } catch (x) { say(x.message); }
        look(true);
      } }, "Yes to all " + l.length))),
      all.length ? all.map(needCard) : h("p", { class: "ag-muted" }, "Nothing waits for you."),
      others.length > 0 && more("others", "Waits for others (" + others.length + ")", h("div", { class: "ag-stack" }, others.map(needCard))));
  }

  function partWork() {
    const show = draft("work.show", "open");
    const filter = { open: (i) => !i.closed, closed: (i) => i.closed && !i.rehearsal, try: (i) => i.rehearsal, all: () => true };
    return h("div", { class: "ag-stack" }, h("div", { class: "ag-head" }, h("h1", null, "Work"), h("div", { class: "ag-row" }, choose("work.show", show, [["open", "Open"], ["closed", "Closed"], ["try", "Rehearsals"], ["all", "All"]], { label: "Which work", then: () => render(true) }),
      owns() && data.cases > 0 && button("Run the " + count(data.cases, "case") + " again", { do: "cases" }, { then: () => { drafts.set("work.show", "try"); } }))),
      list(data.items.filter(filter[show]), "Nothing here."),
      notes("A case is work that you corrected once. After a change of a role, run the cases again: hi compares the results with what you wanted."));
  }
  function partResults() {
    const done = data.items.filter((i) => i.closed === "done" && !i.rehearsal);
    return h("div", { class: "ag-stack" }, h("h1", null, "Results"), list(done, "No work is done yet."));
  }

  function meter(now, most) {
    const share = most > 0 ? now / most : 0;
    return h("div", { class: "ag-meter" + (share >= 1 ? " full" : share >= 0.8 ? " high" : "") }, h("i", { style: { width: Math.min(100, share * 100) + "%" } }));
  }
  function partMoney() {
    const m = extra.money;
    if (!m) { load("money", "/money" + (draft("money.month", "") ? "?month=" + draft("money.month", "") : "")); return h("p", { class: "ag-muted" }, "One moment…"); }
    const table = (title, rows, name) => h("div", { class: "ag-gap" }, h("h2", null, title), h("div", { class: "ag-scroll" }, h("table", { class: "ag-table" }, h("tr", null, h("th", null, ""), h("th", { class: "num" }, "Calls"), h("th", { class: "num" }, "Tokens read"), h("th", { class: "num" }, "From the cache"), h("th", { class: "num" }, "Cost")),
      rows.map((r) => h("tr", null, h("td", null, name ? name(r.name) : r.name), h("td", { class: "num" }, r.calls), h("td", { class: "num" }, Math.round(r.in / 1000).toLocaleString("en") + "k"), h("td", { class: "num" }, r.in ? Math.round(100 * r.cached / r.in) + "%" : ""), h("td", { class: "num" }, dollars(r.usd)))))));
    const days = Object.entries(m.days).sort(), most = Math.max(0.01, ...days.map((d) => d[1]));
    const done = data.items.filter((i) => i.closed === "done" && !i.rehearsal && i.ended.startsWith(m.month)).length;
    return h("div", { class: "ag-stack" }, h("div", { class: "ag-head" }, h("h1", null, "Money"), m.months.length > 1 && choose("money.month", m.month, m.months.map((x) => [x, x]), { label: "Month", then: () => { extra.money = null; render(true); } })),
      h("p", null, dollars(m.usd) + " of " + dollars(data.limits.month_usd) + " in " + m.month + (done ? ", for " + count(done, "finished item") + "." : ".")), meter(m.usd, data.limits.month_usd),
      days.length > 1 && h("div", { class: "ag-days", role: "img", "aria-label": "Cost for each day" }, days.map(([d, usd]) => h("i", { title: d + ": " + dollars(usd), style: { height: 100 * usd / most + "%" } }))),
      table("By role", m.roles, roleLabel), table("By model", m.models),
      notes("These are the agents' costs at OpenRouter. The organisation's own models cost nothing for a call.", "At 80% of the limit the owners are told. At the limit no work begins."));
  }

  // Approvals: rules that people set, as sentences.
  const amount = (kind, n) => (kind === "money" ? "$" + n : n + (n === 1 ? " time" : " times"));
  function ruleKind(what) { const a = data.actions.find((x) => x.name === what); return a ? a.kind : what; }
  function ruleWords(r) {
    const kind = ruleKind(r.what), who = (r.who || []).length ? r.who.join(r.both ? " and " : " or ") : "the owners";
    const limits = [["each", " each"], ["day", " a day"], ["week", " a week"], ["month", " a month"]].filter(([k]) => r[k] > 0).map(([k, t]) => (k === "each" && kind !== "money" ? "" : amount(kind, r[k]) + t)).filter(Boolean);
    const to = (r.to || []).length ? " to " + r.to.map((t) => t.name + (t.account ? " (" + t.account + ")" : "")).join(", ") : "";
    const what = "“" + actionLabel(r.what) + "”" + to + (r.role ? ", by " + roleLabel(r.role) : "");
    const ask = "ask " + who + (r.both ? ", both of them" : "") + (r.how === "written" || !r.how && kind === "money" ? ", in writing" : "");
    let text;
    if (r.when === "each") text = ask + " each time for " + what;
    else if (r.when === "first") text = ask + " the first time for each receiver for " + what + ", and then not again";
    else if (r.when === "never") text = "don't ask for " + what;
    else text = "don't ask for " + what + " up to " + (limits.join(" and ") || "…") + "; above that, " + ask;
    return text[0].toUpperCase() + text.slice(1) + (r.until ? ", until " + r.until : "") + "." + (r.outside ? " Also for work with words from outside." : "") + (r.first ? " This rule goes before the others." : "");
  }
  let preview = { key: "", text: "" }, previewTimer = 0;
  function newRule(r) {
    forget("rule.");
    for (const [k, v] of Object.entries(r)) drafts.set("rule." + k, Array.isArray(v) ? (k === "to" ? v.map((t) => t.name + (t.account ? " | " + t.account : "")).join("\n") : v.join(", ")) : typeof v === "number" ? String(v || "") : v);
    drafts.set("rule.open", true);
    preview = { key: "", text: "" };
    if (at.part === "approvals" && !at.kind) render(true); else go("approvals");
  }
  function ruleDraft() {
    const num = (k) => Math.max(0, parseFloat(String(draft("rule." + k, "")).replace(",", ".")) || 0);
    const r = { id: draft("rule.id", ""), role: draft("rule.role", ""), what: draft("rule.what", "slack.post"), when: draft("rule.when", "each"), how: draft("rule.how", ""), until: draft("rule.until", ""), both: !!draft("rule.both", false), outside: !!draft("rule.outside", false), first: !!draft("rule.first", false),
      who: draft("rule.who", "").split(/[,\s]+/).filter(Boolean), to: draft("rule.to", "").split("\n").map((l) => l.split("|").map((x) => x.trim())).filter((l) => l[0]).map(([name, account]) => ({ name, account: account || "" })) };
    if (r.when === "above") for (const k of ["each", "day", "week", "month"]) r[k] = num(k);
    return r;
  }
  function ruleForm() {
    const r = ruleDraft(), money = ruleKind(r.what) === "money";
    const again = () => render(true);
    const key = JSON.stringify(r);
    if (preview.key !== key) {
      preview = { key, text: preview.text };
      clearTimeout(previewTimer);
      previewTimer = setTimeout(async () => {
        try {
          const p = await api("/api/a/" + at.name, { do: "preview", rule: r });
          preview = { key, text: p.all ? "With this, " + p.free + " of the " + p.all + " in the last 30 days would have gone without asking" + (p.usd ? ", " + dollars(p.usd) + " in all" : "") + "." : "There was none of these in the last 30 days." };
        } catch (e) { preview = { key, text: e.message }; }
        render(true);
      }, 400);
    }
    const kinds = Object.entries(data.kinds).map(([k, v]) => [k, "all " + v]);
    return h("form", { class: "ag-card ag-stack", onsubmit: (e) => { e.preventDefault(); press(e.submitter, { do: "rule", rule: r }, () => { forget("rule."); }); } },
      h("h2", null, r.id ? "Change the rule" : "A new rule"),
      h("div", { class: "ag-form" },
        labelled("What", choose("rule.what", r.what, [...data.actions.filter((a) => a.kind !== "read").map((a) => [a.name, a.label]), ...kinds], { then: again })),
        labelled("By", choose("rule.role", r.role, [["", "every role"], ...data.roles.map((x) => [x.name, x.label])], { then: again })),
        labelled("Ask", choose("rule.when", r.when, [["each", "each time"], ["first", "the first time for each receiver"], ["above", "only above a limit"], ["never", "never"]], { then: again })),
        r.when === "above" && [money && ["each", "Dollars each time"], ["day", money ? "Dollars a day" : "Times a day"], ["week", money ? "Dollars a week" : "Times a week"], ["month", money ? "Dollars a month" : "Times a month"]].filter(Boolean).map(([k, t]) => labelled(t, field("input", "rule." + k, "", { inputmode: "decimal", then: again }))),
        labelled("Who is asked (emails; empty is the owners)", field("input", "rule.who", "", { then: again })),
        labelled("How", choose("rule.how", r.how, [["", money ? "in writing (usual for money)" : "with a press (usual)"], ["press", "with a press"], ["written", "in writing"]], { then: again })),
        labelled("Until (empty: until you change it)", field("input", "rule.until", "", { type: "date", then: again })),
        money && labelled("Only to these, one on each line: name | account", field("textarea", "rule.to", "", { then: again }), true),
        tick("rule.both", false, "Two people have to say yes", again),
        tick("rule.outside", false, "Also for work with words from outside. Strangers can then get this done without a person looking.", again),
        tick("rule.first", false, "This rule goes before more careful ones", again)),
      h("p", null, h("strong", null, ruleWords(r))), preview.text && h("p", { class: "ag-muted", role: "status" }, preview.text),
      h("div", { class: "ag-row" }, h("button", { class: "primary" }, "Save the rule"), h("button", { type: "button", onclick: () => { forget("rule."); render(true); } }, "Leave it")));
  }
  function partApprovals() {
    return h("div", { class: "ag-stack" }, h("div", { class: "ag-head" }, h("h1", null, "Approvals"), owns() && !draft("rule.open", false) && h("button", { type: "button", class: "primary", onclick: () => newRule({ what: "slack.post", when: "each" }) }, "New rule")),
      data.earned.map((e) => h("div", { class: "ag-card ag-row" }, h("span", null, "You said yes 20 times in a row, with nothing changed: " + e.label + "."), owns() && h("button", { type: "button", onclick: () => newRule({ role: e.role, what: e.action, when: "above", day: 3 }) }, "Make a freer rule"))),
      draft("rule.open", false) && owns() && ruleForm(),
      data.rules.length ? data.rules.map((r) => {
        const kind = ruleKind(r.what);
        return h("div", { class: "ag-card ag-stack" }, h("p", null, ruleWords(r)),
          [["day", "used_day", "today"], ["week", "used_week", "this week"], ["month", "used_month", "this month"]].filter(([k]) => r[k] > 0).map(([k, u, t]) => h("div", { class: "ag-row" }, h("span", { class: "ag-small" }, (kind === "money" ? dollars(r[u]) : r[u]) + " of " + amount(kind, r[k]) + " " + t), meter(r[u], r[k]))),
          h("div", { class: "ag-row" }, h("span", { class: "ag-muted ag-small" }, "Set by " + r.by + ", " + when(r.at)), owns() && h("button", { type: "button", onclick: () => newRule(r) }, "Change"), owns() && button("Stop it", { do: "rule-drop", id: r.id }, { class: "danger" })));
      }) : h("p", null, "There are no rules yet. So each thing that others notice asks the owners first, and each payment asks in writing."),
      notes("Without a rule, a role does what its own level says. You see the levels when you open a role.", "When two rules fit, the more careful one counts.", "A rule that lets money go is your approval in writing. hi can't pay by itself yet: today a person pays, so a rule for payments says who approves and how.", data.most > 0 && "An admin has set a highest amount without asking: " + dollars(data.most) + "."));
  }

  function partRecord() {
    if (!extra.history) load("history", "/history");
    const words = { waits: "waits for a yes", begun: "is being done", done: "done", failed: "not done", unsure: "not sure if it was done", no: "no", shown: "only shown" };
    return h("div", { class: "ag-stack" }, h("h1", null, "Record"), h("h2", null, "What it did outside"),
      data.acts.length ? h("div", { class: "ag-list" }, data.acts.map((a) => h("button", { type: "button", class: "ag-item", onclick: () => openItem(a.item) }, h("span", { class: "n" }, a.item), h("span", { class: "t" }, roleLabel(a.role) + ": " + actionLabel(a.action) + (a.title ? ". " + a.title : "")), h("span", { class: "c" }, when(a.at)),
        h("span", { class: "s" }, words[a.state] + (a.by ? ", by " + a.by : a.rule ? ", by a rule" : "") + (a.rehearsal ? " · rehearsal" : "") + (a.usd ? " · " + dollars(a.usd) : ""))))) : h("p", { class: "ag-muted" }, "Nothing yet."),
      h("h2", null, "Changes of the organisation"),
      extra.history && (extra.history.history.length ? h("div", { class: "ag-scroll" }, h("table", { class: "ag-table" }, extra.history.history.map((x) => h("tr", null, h("td", { class: "ag-muted" }, when(x.at)), h("td", null, x.by), h("td", null, x.what))))) : h("p", { class: "ag-muted" }, "None.")));
  }

  // The Builder.
  function partBuilder() {
    const b = data.build, plan = b.plan;
    const planKey = plan ? JSON.stringify(plan) : "now";
    if (extra.costsFor !== planKey) { extra.costsFor = planKey; extra.costs = null; load("costs", "/costs"); }
    const costs = extra.costs, sum = costs ? costs.roles.reduce((n, r) => n + r.usd, 0) : 0;
    const roles = (plan ? plan.roles : data.roles).map((r) => {
      const cost = costs && costs.roles.find((x) => x.role === r.name);
      return { ...r, label: r.title || r.name, now: "", line: cost ? (cost.runs ? "about " + Math.max(1, Math.round(cost.runs)) + " runs a month, " + dollars(cost.usd) : "when there is work") : "" };
    });
    const talk = h("div", { class: "ag-stack" }, h("div", { class: "ag-says" }, b.says.slice(-40).map((s) => (s.by ? h("div", { class: "ag-say me" }, s.text) : h("div", { class: "ag-say it" }, md(s.text)))),
      b.busy && h("div", { class: "ag-row ag-muted" }, h("span", { class: "ag-dot works" }), "The Builder " + (b.step || "thinks") + "…"), b.error && h("p", { class: "ag-tag bad", style: { whiteSpace: "normal" } }, b.error)),
      owns() && h("form", { class: "ag-stack", onsubmit: (e) => { e.preventDefault(); send(e.submitter); } },
        field("textarea", "build.text", "", { placeholder: b.says.length ? "Change something, or ask why something happened" : "What should this organisation do for you?", "aria-label": "To the Builder", onkeydown: (e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing && matchMedia("(pointer: fine)").matches) { e.preventDefault(); send(null); } } }),
        h("div", null, h("button", { class: "primary", disabled: b.busy }, "Send"))));
    const send = (btn) => { if (!b.busy) press(btn, { do: "say", text: draft("build.text", "") }, () => forget("build.")); };
    const right = h("div", { class: "ag-stack" }, roles.length > 0 && h("h2", null, plan ? "Proposed" : "As it is now"), roles.length > 0 && picture(roles, edgesOf(roles), plan ? (name) => { opened.add("plan." + name); render(true); } : openRole),
      costs && roles.length > 0 && h("p", null, "About " + dollars(sum) + " a month, by how often the roles wake. ", h("span", { class: "ag-muted" }, costs.roles.some((r) => r.measured) ? "From its own runs." : "An estimate, until there are real runs.")),
      plan && plan.missing && plan.missing.length > 0 && h("div", { class: "ag-card warn ag-gap" }, h("h3", null, "What is missing"), notes(...plan.missing)),
      plan && b.diff && h("div", { class: "ag-card ag-stack" },
        b.diff.more.length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "It may do more than before"), h("ul", { class: "ag-notes", style: { color: "var(--text)" } }, b.diff.more.map((x) => h("li", null, x)))),
        b.diff.other.length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "Other changes"), notes(...b.diff.other)),
        plan.roles.map((r) => more("plan." + r.name, (r.title || r.name) + ": what it is told", h("div", { class: "ag-stack" }, h("p", { class: "ag-small ag-muted" }, "Thinks with " + r.model + ". " + (r.why || "")), h("div", { class: "ag-quote" }, md(r.instructions)), (r.procedures || []).map((p) => h("div", { class: "ag-gap" }, h("h3", null, p.name), h("div", { class: "ag-quote" }, md(p.text))))))),
        owns() && h("div", { class: "ag-row" }, button("Take it over", { do: "take" }, { class: "primary", disabled: b.busy, then: () => say("It is the organisation now.", true) }), button("Leave it", { do: "leave" }))));
    return [h("h1", { class: "ag-wide", style: { marginBottom: "14px" } }, "Builder"), h("div", { class: "ag-talk ag-wide" }, talk, right)];
  }

  function partSettings() {
    const c = data.config, l = data.limits;
    const save = (set) => button("Save", () => ({ do: "set", set: set() }), { then: () => { forget("set."); say("Saved.", true); } });
    const people = (k) => draft("set." + k, (c[k] || []).join("\n")).split(/[\s,]+/).filter(Boolean);
    const num = (k) => parseFloat(draft("set." + k, l[k])) || 0;
    const area = (k, text) => labelled(text, field("textarea", "set." + k, (c[k] || []).join("\n")));
    return h("div", { class: "ag-stack" }, h("h1", null, "People and settings"),
      h("fieldset", { disabled: !owns(), style: { border: 0, padding: 0, margin: 0, minWidth: 0 } }, h("div", { class: "ag-stack" },
        h("div", { class: "ag-card ag-stack" }, h("h2", null, "People"), h("div", { class: "ag-form" }, area("owners", "Owners"), area("members", "Members"), area("viewers", "Viewers")),
          owns() && h("div", null, save(() => ({ owners: people("owners"), members: people("members"), viewers: people("viewers") }))),
          notes("One email or Slack member ID on each line.", "Owners change the agency. Members answer what needs a yes. Viewers look.")),
        h("div", { class: "ag-card ag-stack" }, h("h2", null, "About it"), h("div", { class: "ag-form" }, labelled("Title", field("input", "set.title", c.title)), labelled("Last day (empty: it goes on)", field("input", "set.by", c.goal ? c.goal.by : "", { type: "date" })), labelled("Time zone", field("input", "set.zone", c.zone)),
          labelled("Its Slack channel's ID", field("input", "set.channel", c.channel, { placeholder: "C0123ABCD" })), labelled("What it is for. Each role reads this", field("textarea", "set.about", c.about), true), labelled("The goal", field("input", "set.goal", c.goal ? c.goal.text : ""), true)),
          tick("set.own", c.own_models_only, "Ask only the organisation's own models. Nothing then goes to another company's model."),
          owns() && h("div", null, save(() => ({ title: draft("set.title", c.title || ""), zone: draft("set.zone", c.zone || ""), channel: draft("set.channel", c.channel || ""), about: draft("set.about", c.about || ""), goal: { text: draft("set.goal", c.goal ? c.goal.text || "" : ""), by: draft("set.by", c.goal ? c.goal.by || "" : "") }, own_models_only: draft("set.own", !!c.own_models_only) }))),
          notes("Invite hi's Slack app to the channel, so that it can post there.")),
        h("div", { class: "ag-card ag-stack" }, h("h2", null, "Limits"), h("div", { class: "ag-form" }, [["month_usd", "Dollars a month"], ["item_usd", "Dollars for an item"], ["run_usd", "Dollars for a run"], ["run_minutes", "Minutes for a run"], ["runs", "Runs at once"], ["hands", "Hand-overs of an item"], ["coders", "Coders at once"], ["posts", "Posts a day"]].map(([k, t]) => labelled(t, field("input", "set." + k, String(l[k]), { inputmode: "decimal" })))),
          owns() && h("div", null, save(() => ({ limits: Object.fromEntries(["month_usd", "item_usd", "run_usd", "run_minutes", "runs", "hands", "coders", "posts"].map((k) => [k, num(k)])) })))))),
      owns() && h("div", { class: "ag-card ag-stack" }, h("h2", null, "The end"),
        c.state !== "ended" && h("div", { class: "ag-row" }, h("button", { type: "button", class: "danger", onclick: (e) => { if (confirm("End this agency? Its open work is closed. What it made is kept.")) press(e.currentTarget, { do: "end" }); } }, "End this agency"), h("span", { class: "ag-muted ag-small" }, "It can't be started again.")),
        (c.state === "ended" || c.state === "draft") && h("div", { class: "ag-row" }, field("input", "set.sure", "", { placeholder: c.name, "aria-label": "Its name, to delete it" }), h("button", { type: "button", class: "danger", onclick: async (e) => {
          const b = e.currentTarget; b.disabled = true;
          try { await api("/api/a/" + at.name, { do: "remove", name: draft("set.sure", "") }); location.href = "/"; } catch (x) { say(x.message); b.disabled = false; }
        } }, "Delete it"), h("span", { class: "ag-muted ag-small" }, "Write its name first. Everything that it made goes too."))));
  }

  // ---- the side: a role, or an item
  async function load(what, path) {
    const name = at.name;
    try { const got = await api("/api/a/" + name + path); if (name === at.name) { extra[what] = got; render(true); } } catch (e) { say(e.message); }
  }
  const closeSide = () => go(at.part);
  function sideHead(title, ...more) {
    return h("div", { class: "ag-side-head" }, h("div", { class: "ag-gap" }, h("h1", null, title), h("div", { class: "ag-row" }, more)), h("button", { type: "button", class: "icon", "aria-label": "Close", title: "Close", onclick: closeSide }, "×"));
  }
  function sideItem() {
    const d = detail, i = d.item, key = "item." + i.n + ".";
    const files = (i.files || []).map((f) => h("li", null, h("a", { href: "/api/a/" + at.name + "/file/" + i.n + "/" + encodeURIComponent(f) }, f)));
    const needs = data.needs.filter((n) => n.item === i.n);
    return h("div", { class: "ag-stack" }, sideHead(i.title, h("span", { class: "ag-tag" }, "Item " + i.n), h("span", { class: "ag-tag" }, d.stands), h("span", { class: "ag-tag" }, dollars(i.usd) + " of " + dollars(d.most)), i.marked && h("span", { class: "ag-tag warn" }, "has words from outside"), i.rehearsal && h("span", { class: "ag-tag" }, "rehearsal")),
      needs.map(needCard),
      i.result && h("div", { class: "ag-gap" }, h("h2", null, "Result"), h("div", { class: "ag-quote", style: { whiteSpace: "normal", maxHeight: "none" } }, md(i.result))),
      files.length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "Files"), h("ul", { class: "ag-notes" }, files)),
      d.case && h("div", { class: "ag-card ag-gap" }, h("h3", null, "You wanted"), h("p", null, d.case.want), i.judged && h("p", { class: "ag-tag " + (i.judged.good ? "good" : "warn"), style: { whiteSpace: "normal" } }, i.judged.text), more(key + "then", "The result before", h("div", { class: "ag-quote" }, md(d.case.result)))),
      i.text && more(key + "text", "The work as it was given", h("div", { class: "ag-quote" }, i.text)),
      h("h2", null, "What happened"), h("ul", { class: "ag-events" }, (i.events || []).map((e) => h("li", null, h("div", { class: "ag-small" }, h("span", { class: "ag-muted" }, when(e.at) + " "), h("strong", null, roleLabel(e.by)), " " + e.what), e.text && e.text !== i.result && h("div", { class: "ag-quote", style: { marginTop: "4px" } }, e.text)))),
      d.acts.length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "Toward the outside"), d.acts.map((a) => h("div", { class: "ag-small" }, a.label + ": " + a.words + (a.said ? ". “" + a.said + "”" : "")))),
      d.children.length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "Work that came of it"), list(d.children, "")),
      (i.runs || []).length > 0 && more(key + "runs", count(i.runs.length, "run"), h("div", { class: "ag-scroll" }, h("table", { class: "ag-table" }, i.runs.map((r) => h("tr", null, h("td", null, roleLabel(r.role)), h("td", null, r.model), h("td", { class: "num" }, r.calls || 0, " calls"), h("td", { class: "num" }, dollars(r.usd)), h("td", null, r.error || "")))))),
      canAnswer() && h("div", { class: "ag-card ag-stack" }, field("textarea", key + "word", "", { placeholder: i.closed ? "What should have been different?" : "A word to the role, for its next run", "aria-label": "Your words" }),
        h("div", { class: "ag-row" }, !i.closed && button("Add it", () => ({ do: "note", item: i.n, text: draft(key + "word", "") }), { then: () => forget(key) }), (i.runs || []).length > 0 && button("Keep as a correction", () => ({ do: "case", item: i.n, text: draft(key + "word", "") }), { then: () => { forget(key); say("It is a case now. Tell the Builder too, if the role should change.", true); } }),
          !i.closed && button("Close this item", () => ({ do: "drop", item: i.n, why: draft(key + "word", "") }), { class: "danger", then: () => forget(key) }))));
  }
  function sideRole() {
    const d = detail, r = data.roles.find((x) => x.name === at.id) || d.role, key = "role." + r.name + ".";
    const models = extra.models || [];
    if (!extra.models) { extra.models = []; api("/api/a/" + at.name + "/costs").then((c) => { extra.models = c.models; render(true); }).catch(() => {}); }
    const actions = data.actions.filter((a) => !a.by_person);
    const edited = () => {
      const may = {};
      for (const a of actions) { const v = draft(key + "may." + a.name, (d.role.may || {})[a.name] || ""); if (v) may[a.name] = v; }
      for (const [k, v] of Object.entries(d.role.may || {})) if (!actions.some((a) => a.name === k)) may[k] = v;
      return { do: "set", set: { role: { ...d.role, model: draft(key + "model", d.role.model), effort: draft(key + "effort", d.role.effort || ""), if_down: draft(key + "ifdown", d.role.if_down || ""), day_usd: parseFloat(draft(key + "day", d.role.day_usd || 0)) || 0, memory: draft(key + "memory", d.role.memory || ""), sites: draft(key + "sites", (d.role.sites || []).join(" ")).split(/[\s,]+/).filter(Boolean),
        coders: ["claude", "codex"].filter((a) => draft(key + "coder." + a, (d.role.coders || []).some((c) => c.agent === a))).map((a) => (d.role.coders || []).find((c) => c.agent === a) || { agent: a }), may } } };
    };
    const saved = () => { forget(key); say("Saved.", true); refreshSide(); };
    const editing = opened.has(key + "edit");
    return h("div", { class: "ag-stack" }, sideHead(r.label || r.title || r.name, h("span", { class: "ag-tag" }, r.now === "works" ? "at work" : r.now), h("span", { class: "ag-tag" }, r.own ? "own model" : "OpenRouter"), r.usd > 0 && h("span", { class: "ag-tag" }, dollars(r.usd) + " this month"), r.outside && h("span", { class: "ag-tag warn", title: "It reads text that strangers can write. So what it sends out asks a person, unless a rule says else." }, "reads from outside")),
      h("p", null, r.does), r.now_text && h("p", { class: "ag-tag bad" }, r.now_text),
      (r.wake_words || []).length > 0 && h("div", { class: "ag-gap" }, h("h3", null, "It wakes"), notes(...r.wake_words), r.next && h("p", { class: "ag-small ag-muted" }, "Next: " + r.next)),
      owns() && h("div", { class: "ag-row" }, button(r.paused ? "Let it work" : "Pause it", { do: "role-pause", role: r.name, yes: !r.paused }), h("button", { type: "button", onclick: () => go("builder") }, "Change it with the Builder")),
      h("div", { class: "ag-head" }, h("h2", null, "What it is told"), owns() && h("button", { type: "button", class: "link", onclick: () => { if (!opened.delete(key + "edit")) opened.add(key + "edit"); render(true); } }, editing ? "Leave it" : "Edit")),
      editing ? h("div", { class: "ag-stack" }, field("textarea", key + "text", d.instructions, { rows: 16, "aria-label": "Instructions" }), h("div", null, button("Save", () => ({ do: "instructions", role: r.name, text: draft(key + "text", d.instructions) }), { class: "primary", then: () => { opened.delete(key + "edit"); saved(); } }))) : h("div", { class: "ag-quote" }, md(d.instructions)),
      d.procedures.map((p) => more(key + "p." + p.name, "Procedure: " + p.name, h("div", { class: "ag-quote" }, md(p.text)))),
      more(key + "may", "What it may do, its model and its limits", h("fieldset", { disabled: !owns(), style: { border: 0, padding: 0, margin: 0, minWidth: 0 } }, h("div", { class: "ag-stack" }, h("div", { class: "ag-form" }, actions.map((a) => labelled(a.label[0].toUpperCase() + a.label.slice(1), choose(key + "may." + a.name, (d.role.may || {})[a.name], a.kind === "read" ? [["", "no"], ["do", "yes"]] : [["", "no"], ...Object.entries(levels)]))),
        labelled("Model", h("span", null, field("input", key + "model", d.role.model, { list: "ag-models" }), h("datalist", { id: "ag-models" }, models.map((m) => h("option", { value: m.id }, m.cost))))), labelled("How hard it thinks", choose(key + "effort", d.role.effort, [["", "the model's own way"], ["low", "low"], ["medium", "medium"], ["high", "high"]])),
        labelled("When its own model is down", field("input", key + "ifdown", d.role.if_down, { placeholder: "wait", list: "ag-models" })), labelled("Dollars a day, 0 is no limit", field("input", key + "day", String(d.role.day_usd || 0), { inputmode: "decimal" })), labelled("Memory", choose(key + "memory", d.role.memory, [["", "shared with the others"], ["own", "its own"], ["off", "none"]])),
        labelled("Sites that its programs reach", field("input", key + "sites", (d.role.sites || []).join(" "), { placeholder: "none" })), tick(key + "coder.claude", (d.role.coders || []).some((c) => c.agent === "claude"), "Give large pieces to Claude Code"), tick(key + "coder.codex", (d.role.coders || []).some((c) => c.agent === "codex"), "Give large pieces to Codex")),
        owns() && h("div", null, button("Save", edited, { class: "primary", then: saved }))))),
      d.cases.length > 0 && more(key + "cases", count(d.cases.length, "case"), h("div", { class: "ag-stack" }, d.cases.map((c) => h("div", { class: "ag-card ag-gap" }, h("strong", null, c.title), h("p", { class: "ag-small" }, c.want), owns() && h("div", null, button("Drop it", { do: "case-drop", id: c.id }, { then: refreshSide })))), owns() && h("div", null, button("Run them again", { do: "cases", role: r.name }, { then: () => { drafts.set("work.show", "try"); go("work"); } })))),
      canAnswer() && (d.role.memory || "") !== "off" && more(key + "memory", "What it remembers", h("form", { class: "ag-stack", onsubmit: async (e) => { e.preventDefault(); try { extra.recall = { role: r.name, found: await api("/api/a/" + at.name + "/memory?role=" + r.name + "&q=" + encodeURIComponent(draft(key + "q", ""))) }; render(true); } catch (x) { say(x.message); } } }, h("div", { class: "ag-row" }, field("input", key + "q", "", { placeholder: "About what?", "aria-label": "About what" }), h("button", null, "Look"))),
        extra.recall && extra.recall.role === r.name && Object.entries(extra.recall.found).map(([bank, texts]) => h("div", { class: "ag-gap" }, h("h3", null, bank === "ours" ? "From your people and its own work" : "From outside"), texts.length ? notes(...texts) : h("p", { class: "ag-muted ag-small" }, "Nothing.")))),
      h("h2", null, "Its work"), list(data.items.filter((i) => i.working === r.name || i.holder && i.holder.role === r.name || i.from === r.name).slice(0, 15), "Nothing open."));
  }
  let sideKey = "";
  async function refreshSide() {
    if (!at.kind) { side.hidden = true; detail = null; sideKey = ""; return; }
    const key = at.name + "/" + at.kind + "/" + at.id;
    try {
      const got = await api("/api/a/" + encodeURIComponent(at.name) + "/" + (at.kind === "role" ? "role" : "item") + "/" + encodeURIComponent(at.id));
      if (key !== at.name + "/" + at.kind + "/" + at.id) return;
      detail = got;
      if (sideKey !== key) side.scrollTop = 0;
      sideKey = key;
    } catch (e) { detail = null; say(e.message); if (at.kind) closeSide(); }
  }

  // ---- drawing
  const parts = [["now", "Now", partNow], ["needs", "Needs you", partNeeds], ["work", "Work", partWork], ["results", "Results", partResults], ["money", "Money", partMoney], ["approvals", "Approvals", partApprovals], ["record", "Record", partRecord], ["builder", "Builder", partBuilder], ["settings", "People and settings", partSettings]];
  function render(force) {
    if (out) return;
    if (!at.name) { const now = JSON.stringify(home); if (force || now !== shown) { shown = now; drawHome(); } return; }
    if (!data) return;
    const now = JSON.stringify([{ ...data, now: 0 }, detail, at]);
    if (!force && now === shown) return;
    shown = now;
    const c = data.config, waiting = mine().length;
    document.title = (waiting ? "(" + waiting + ") " : "") + data.label;
    draw($("ag-title"), h("span", { class: "ag-dot " + c.state }), h("strong", null, data.label), h("span", { class: "ag-tag" }, states[c.state]), h("span", { class: "ag-money ag-small" }, dollars(data.usd) + " of " + dollars(data.limits.month_usd) + " this month"));
    draw($("ag-do"), canAnswer() && c.state === "running" && button("Pause", { do: "pause" }), owns() && c.state === "paused" && button("Resume", { do: "resume" }, { class: "primary" }));
    nav.hidden = false;
    draw(nav, parts.map(([id, text]) => h("button", { type: "button", key: "nav." + id, "aria-current": at.part === id ? "page" : null, onclick: () => go(id) }, text, id === "needs" && waiting > 0 && h("span", { class: "ag-count" }, waiting))));
    const part = parts.find(([id]) => id === at.part) || parts[0];
    draw(main, data.paused && h("div", { class: "ag-card warn", style: { marginBottom: "14px" } }, "An admin paused all agencies. Nothing runs and nothing leaves."),
      (c.state === "paused" || c.state === "ended") && c.why && h("div", { class: "ag-card warn", style: { marginBottom: "14px" } }, c.why), data.trouble && h("div", { class: "ag-card warn", style: { marginBottom: "14px" } }, "hi can't read all of its work: " + data.trouble), part[2]());
    side.hidden = !(at.kind && detail);
    if (!side.hidden) draw(side, at.kind === "role" ? sideRole() : sideItem());
  }
  async function look(force) {
    clearTimeout(timer);
    const name = at.name;
    try {
      if (!name) home = await api("/api/home");
      else {
        const got = await api("/api/a/" + encodeURIComponent(name));
        if (name !== at.name) return;
        data = got;
        if (!at.part) { at.part = mine().length ? "needs" : data.roles.length ? "now" : "builder"; }
        if (at.part === "money" || at.part === "record") { if (force) extra.money = extra.history = null; }
        // A page that somebody writes in isn't drawn again under them for
        // nothing; what changed is drawn with their words in it.
        if (at.kind) await refreshSide();
      }
      if ($("ag-said").dataset.lost) { delete $("ag-said").dataset.lost; say(""); }
      $("ag-out").hidden = false;
      render(force);
    } catch (e) {
      if (out) return;
      say(e.message);
      $("ag-said").dataset.lost = "1";
      if (!data && !home) draw(main, h("p", { class: "ag-muted" }, e.message));
    }
    timer = setTimeout(look, document.hidden ? 20000 : data && data.build && data.build.busy ? 1500 : 4000);
  }
  async function moved() {
    const was = at;
    at = where();
    if (was.part !== at.part) { main.scrollTop = 0; extra.money = extra.history = null; }
    if (!at.part && data) at.part = was.part || "now";
    if (at.kind) await refreshSide(); else detail = null;
    render(true);
  }
  addEventListener("hashchange", moved);
  addEventListener("keydown", (e) => { if (e.key === "Escape" && !side.hidden && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)) closeSide(); });
  document.addEventListener("visibilitychange", () => { if (!document.hidden && !out) look(); });
  $("ag-out").addEventListener("click", async () => { try { await api("/api/signout", {}); } catch (e) { /* out anyway */ } signedOut(); });

  (async () => {
    const ticket = /^#ticket=(.+)$/.exec(location.hash);
    if (ticket) {
      history.replaceState(null, "", location.pathname);
      try { await api("/api/ticket", { ticket: decodeURIComponent(ticket[1]) }); } catch (e) { say(e.message); }
    }
    at = where();
    look(true);
  })();
})();
