// Canvas, the dev page's third mode (docs/specs/approved/hi_app_dev_canvas.md):
// a board where people draw the app as parts, join some with lines, and
// build from it. Loaded by dev.js when someone picks it; it uses only
// window.hiDev of that page.
//
// The board is one shared document (app_devcanvas.go). What a part is now,
// an idea, being built, on Stage or live, isn't kept: it is worked out
// here from the tasks, the workspaces, the changes and the releases, so
// the board can't say something hi doesn't know.
(function () {
  "use strict";
  var hi = window.hiDev, el = hi.el, api = hi.api, toast = hi.toast;
  var NS = "http://www.w3.org/2000/svg";
  // Each kind's name, and how wide and high it is (app_devcanvas.go has the same).
  var KINDS = { page: ["Page", 252, 184], data: ["Data", 226, 142], job: ["Job", 256, 118], outside: ["Outside service", 256, 118], part: ["Part", 230, 124] };
  var NOTE_W = 176, NEAR = 70, MOST_AGENTS = 3; // at work at once, as in app_devcanvas_build.go
  var ICONS = {
    move: "M5 3l13 8-6 1.5L9 19z", part: "M4 6h16v12H4zM12 9.5v5M9.5 12h5", note: "M5 4h14v10l-5 5H5zM14 19v-5h5", pen: "M4 20l1-4L16.5 4.5l3 3L8 19zM14.5 6.5l3 3",
    send: "M12 19V5M5 12l7-7 7 7", list: "M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01", board: "M3.5 5h17v14h-17zM7 8.5h4.5v3.5H7zM13.5 12.5H17V16h-3.5z", clock: "M12 4a8 8 0 1 0 0 16a8 8 0 0 0 0-16M12 8v4.5l3 2", undo: "M9 7L4 12l5 5M4 12h11a5 5 0 0 1 0 10h-2", redo: "M15 7l5 5-5 5M20 12H9a5 5 0 0 0 0 10h2", clip: "M20.5 11.5l-8.4 8.4a5.4 5.4 0 0 1-7.6-7.6l8.4-8.4a3.6 3.6 0 0 1 5.1 5.1l-8.3 8.3a1.8 1.8 0 0 1-2.6-2.6l7.7-7.6",
  };
  function sv(tag, attrs) {
    var node = document.createElementNS(NS, tag);
    for (var key in attrs || {}) if (attrs[key] != null) node.setAttribute(key, attrs[key]);
    return node;
  }
  function icon(name) {
    var svg = sv("svg", { viewBox: "0 0 24 24", width: 20, height: 20, "aria-hidden": "true" });
    svg.appendChild(sv("path", { d: ICONS[name] }));
    return svg;
  }
  function plural(n, one, many) { return n + " " + (n === 1 ? one : many || one + "s"); }

  // ---- the page's pieces
  var world = el("div", { id: "cv-world" }), lines = sv("svg", { id: "cv-lines", "aria-hidden": "true" });
  world.appendChild(lines);
  var board = el("div", { id: "cv-board", "data-tool": "move", role: "application", "aria-label": "The board. Tab goes from part to part, Enter picks one, and the arrow keys move it." }, [world]);
  var acts = el("div", { id: "cv-acts" });
  var tools = el("div", { id: "cv-tools", role: "toolbar", "aria-label": "Tools" });
  var edit = el("div", { id: "cv-text", class: "pic-edit", contenteditable: "true", role: "textbox", "aria-multiline": "true", autocomplete: "off" });
  var shown = el("div", { class: "pic-previews", hidden: "" });
  var files = el("input", { type: "file", multiple: "", hidden: "" });
  var clip = el("label", { class: "composer-icon", title: "Attach pictures or files. You can also paste or drop them.", "aria-label": "Attach" }, [files, icon("clip")]);
  var agentPick = agentSelect();
  var sendButton = el("button", { type: "button", id: "cv-send", title: "Send (Enter)", "aria-label": "Send", onclick: function () { send(); } }, [icon("send")]);
  var atOnce = el("button", { type: "button", id: "cv-once", text: "Build at once", title: "No drawing first: an agent starts on it now, as one part", onclick: function () { send(true); } });
  var to = el("div", { id: "cv-to", hidden: "" }), sayError = el("p", { id: "cv-error", role: "alert" });
  var dock = el("div", { id: "cv-dock" }, [to, el("div", { id: "cv-say" }, [tools, el("div", { class: "pic-box" }, [edit, shown]), el("div", { id: "cv-end" }, [agentPick, clip, atOnce, sendButton])]), sayError]);
  var pct = el("button", { type: "button", class: "pct", title: "Show everything (Shift+1)", onclick: function () { fit(); } });
  var zoomBar = el("div", { id: "cv-zoom", class: "cv-bar" }, [
    el("button", { type: "button", class: "cv-sq", text: "−", "aria-label": "Zoom out", onclick: function () { step(1 / 1.35); } }), pct,
    el("button", { type: "button", class: "cv-sq", text: "+", "aria-label": "Zoom in", onclick: function () { step(1.35); } })]);
  var tray = el("div", { id: "cv-tray", hidden: "" });
  var trayButton = el("button", { type: "button", "aria-expanded": "false", onclick: function () { tray.hidden = !tray.hidden; drawTray(); } });
  var loose = el("div", { id: "cv-loose", class: "cv-bar", hidden: "" }, [trayButton, tray]);
  var menu = el("div", { id: "cv-menu", hidden: "" });
  var menuButton = el("button", { type: "button", class: "cv-sq", title: "Earlier boards, and a check of this one", "aria-label": "Earlier boards, and a check of this one", "aria-expanded": "false", onclick: function () { menu.hidden = !menu.hidden; drawMenu(); } }, [icon("clock")]);
  var clock = el("div", { id: "cv-clock", class: "cv-bar", hidden: "" }, [menuButton, menu]);
  var seeButton = el("button", { type: "button", class: "cv-sq", onclick: function () { see(!listed); } });
  var seeBar = el("div", { id: "cv-see", class: "cv-bar", hidden: "" }, [seeButton]);
  var list = el("div", { id: "cv-list", hidden: "", role: "region", "aria-label": "The parts of the app" });
  var news = el("p", { id: "cv-news", role: "status" }); // for a screen reader: what changed
  var pastBar = el("div", { id: "cv-past", role: "status" });
  var hello = el("div", { id: "cv-hello" });
  var root = el("section", { id: "canvas", class: "cv", "aria-label": "The board" }, [board, list, hello, acts, news, el("div", { id: "cv-foot" }, [el("div", { id: "cv-row" }, [el("div", { id: "cv-low" }, [seeBar, zoomBar, clock, loose]), dock, pastBar])])]);
  var mini = null; // what to do with what's picked, on the board itself
  var head = el("div", { id: "cv-head", class: "cv" }), form = el("div", { id: "cv-form", class: "cv" });
  document.querySelector(".code-body").appendChild(root);
  var panel = document.querySelector(".code-views");
  panel.insertBefore(form, panel.firstChild);
  panel.insertBefore(head, form);

  // ---- the shared document, and what this page changed in it
  var doc = { parts: {}, lines: {}, notes: {}, ink: {} }, rev = -1, live = {}, runs = {}, missing = {}, waits = {}, boards = [], loaded = false;
  var earlier = null; // the board of today, kept while an earlier one is on the page
  var outbox = [], flying = null, posts = 0, saveTimer = 0, unsaved = false;
  var past = [], future = [];
  var EMPTY = { brief: "", path: "", from: "", branch: "", files: [], given: [], tasks: [] };

  function lineEnds(id) { return Object.keys(doc.lines).filter(function (l) { return doc.lines[l].from === id || doc.lines[l].to === id; }); }
  function applyOps(where, ops) {
    ops.forEach(function (op) {
      if (op.op === "task") {
        var part = where.parts[op.id];
        if (!part) return;
        if (op.n && (part.tasks || []).indexOf(op.n) < 0) part.tasks = (part.tasks || []).concat(op.n);
        if (op.branch) part.branch = op.branch;
        return;
      }
      var all = where[op.on];
      if (op.op === "rm") {
        delete all[op.id];
        if (op.on === "parts") Object.keys(where.lines).forEach(function (l) { if (where.lines[l].from === op.id || where.lines[l].to === op.id) delete where.lines[l]; });
      } else if (op.op === "add" || all[op.id]) all[op.id] = Object.assign({}, all[op.id], op.v);
    });
  }
  // back is what undoes a change, from the document as it is before it.
  function back(op) {
    var was = op.on && doc[op.on][op.id];
    if (op.op === "rm") {
      if (!was) return [];
      return [{ op: "add", on: op.on, id: op.id, v: was }].concat(op.on === "parts" ? lineEnds(op.id).map(function (l) { return { op: "add", on: "lines", id: l, v: doc.lines[l] }; }) : []);
    }
    if (op.op === "add" && !was) return [{ op: "rm", on: op.on, id: op.id }];
    if (!was) return [];
    var v = {};
    Object.keys(op.v).forEach(function (key) { v[key] = was[key] != null ? was[key] : EMPTY[key] != null ? EMPTY[key] : null; });
    return [{ op: "set", on: op.on, id: op.id, v: v }];
  }
  // change makes changes here at once, and sends them. how: quiet, not one
  // to undo; join, a name for changes that undo as one, as typed letters.
  function change(ops, how) {
    if (earlier) return; // an earlier board is to look at
    how = how || {};
    var undo = [];
    ops.forEach(function (op) {
      if (!how.quiet) undo = back(op).concat(undo);
      applyOps(doc, [op]);
    });
    if (!how.quiet) {
      var last = past[past.length - 1];
      if (how.join && last && last.join === how.join) { last.ops = last.ops.concat(ops); last.back = undo.concat(last.back); }
      else past.push({ ops: ops, back: undo, join: how.join || "" });
      if (past.length > 100) past.shift();
      future = [];
    }
    outbox = outbox.concat(ops);
    clearTimeout(saveTimer);
    saveTimer = setTimeout(save, 250);
    draw();
  }
  function walk(from, onto, key) {
    var last = from[from.length - 1];
    if (!last) return;
    var kept = last[key].filter(function (op) { return op.op === "rm" && op.on === "parts" && ((doc.parts[op.id] || {}).tasks || []).length; })[0];
    if (kept) { toast("“" + nameOf(kept.id) + "” has a task now, so undo leaves it. To take it off the board, pick it."); return; }
    from.pop();
    onto.push(last);
    last.join = "";
    change(last[key], { quiet: true });
    pick(sel.filter(thing));
  }
  function undo() { walk(past, future, "back"); }
  function redo() { walk(future, past, "ops"); }
  function save() {
    clearTimeout(saveTimer);
    if (flying || !outbox.length) return;
    flying = outbox.splice(0, 500);
    posts++;
    api("POST", "canvas", { since: rev, ops: flying }).then(function (answer) {
      flying = null;
      unsaved = false;
      took(answer);
      if (outbox.length) save();
    }).catch(function (error) {
      if (error.data && error.data.error) {
        // hi said no: the board as hi has it, without them.
        flying = null;
        toast(error.message);
        rev = -1;
        load();
        return;
      }
      outbox = flying.concat(outbox); // no answer: again with the next look
      flying = null;
      unsaved = true;
      draw();
    });
  }
  function took(answer) {
    if (earlier) return; // asked before someone looked back: the next answer has it all
    var since = rev, was = doc, seenAll = true;
    rev = answer.rev;
    boards = answer.past || [];
    onStage = {};
    Object.keys(away).forEach(function (id) { if (away[id].put) delete away[id]; }); // where it was put, the board says now
    tookWaits(answer.waits || {});
    live = answer.live || {};
    runs = answer.runs || {};
    missing = answer.missing || {};
    if (answer.canvas) {
      doc = answer.canvas;
      ["parts", "lines", "notes", "ink"].forEach(function (on) { doc[on] = doc[on] || {}; });
      applyOps(doc, flying || []);
      applyOps(doc, outbox);
      if (loaded) seenAll = !drew(was, since);
    }
    var first = !loaded;
    loaded = true;
    draw();
    if (first && !empty() && !keptView()) fit(true);
    else if (!seenAll) fit();
    if (newest > rev) { newest = 0; load(); } // changed again meanwhile
  }
  // tookWaits takes in what waits. A part that waits no more has a
  // workspace: until the page has asked for it, hi starts it.
  function tookWaits(now) {
    var began = Object.keys(waits).filter(function (id) { return !waits[id].error && !now[id] && doc.parts[id]; });
    waits = now;
    if (!began.length) return;
    began.forEach(function (id) { making[id] = "hi starts it…"; });
    function end() { began.forEach(function (id) { delete making[id]; }); draw(); }
    settle().then(end, end);
  }
  // drew takes in what an agent drew since the board this page had: its
  // parts come one by one, and one undo takes back the whole drawing. It
  // says whether something of it is out of sight.
  var turn = 0; // counts what people asked the agent that draws
  function drew(was, since) {
    var ops = [], undo = [], fresh = [];
    ["parts", "notes", "lines"].forEach(function (on) {
      Object.keys(doc[on]).forEach(function (id) {
        var now = doc[on][id], old = was[on][id];
        if (!(now.drawn > since)) return;
        if (!old) {
          if (on === "parts") fresh.push(id);
          ops.push({ op: "add", on: on, id: id, v: now });
          undo.unshift({ op: "rm", on: on, id: id });
          return;
        }
        var v = {}, before = {}, some = false;
        ["kind", "name", "brief", "path", "from", "files", "text"].forEach(function (key) {
          if (JSON.stringify(now[key]) === JSON.stringify(old[key])) return;
          some = true;
          v[key] = now[key] != null ? now[key] : EMPTY[key];
          before[key] = old[key] != null ? old[key] : EMPTY[key];
        });
        if (some) { ops.push({ op: "set", on: on, id: id, v: v }); undo.unshift({ op: "set", on: on, id: id, v: before }); }
      });
    });
    fresh.sort(function (a, b) { return doc.parts[a].x - doc.parts[b].x || doc.parts[a].y - doc.parts[b].y; }).forEach(function (id, i) { born[id] = 1 + i * 260; });
    ops.forEach(function (op) { if (op.op === "add" && op.on === "notes") born[op.id] = 500 + fresh.length * 260; });
    if (ops.length) {
      var last = past[past.length - 1], join = "drawing " + turn;
      if (last && last.join === join) { last.ops = last.ops.concat(ops); last.back = undo.concat(last.back); }
      else past.push({ ops: ops, back: undo, join: join });
      future = [];
    }
    return fresh.some(function (id) { return !seen(id); });
  }
  // One look at a time: of two, the older answer could come last.
  var looking = false, again = false;
  function load() {
    if (flying || earlier) return;
    if (outbox.length) { save(); return; } // its answer says what is new, too
    if (looking) { again = true; return; }
    var asked = posts;
    looking = true;
    api("GET", "canvas?since=" + rev).then(function (answer) {
      looking = false;
      if (asked === posts) took(answer); // else what was sent since is newer
      if (again) { again = false; load(); }
    }).catch(function (error) {
      looking = again = false;
      if (!loaded) toast(error.message);
    });
  }
  function newId(kind) { return kind + "-" + Date.now().toString(36).slice(-5) + Math.random().toString(36).slice(2, 7); }
  function thing(id) { return doc.parts[id] || doc.notes[id] || doc.ink[id] || doc.lines[id] || null; }
  function on(id) { return doc.parts[id] ? "parts" : doc.notes[id] ? "notes" : doc.ink[id] ? "ink" : "lines"; }
  function empty() { return !Object.keys(doc.parts).length && !Object.keys(doc.notes).length && !Object.keys(doc.ink).length; }
  function nameOf(id) { return (doc.parts[id] || {}).name || "this part"; }

  // ---- what each part is now
  var F = null; // the facts, once for each drawing
  var named = {}; // the tasks a workspace's commits name, by its id
  // onStage are the tasks seen on Stage since the board's last answer: one
  // that is released leaves Stage a moment before that says it is live.
  var onStage = {};
  var making = {}; // the parts hi starts now, and what it does for them
  function facts() {
    var state = hi.state() || {}, f = { open: {}, staged: {}, spaceOf: {}, todo: {}, done: {}, partOf: {}, status: {}, trouble: {} };
    if (earlier) return f; // nothing of today
    hi.openTickets().forEach(function (ticket) { f.open[ticket.number] = ticket; });
    (state.changes || []).forEach(function (c) { (c.tickets || []).forEach(function (n) { f.staged[n] = onStage[n] = true; }); });
    Object.keys(doc.parts).forEach(function (id) { (doc.parts[id].tasks || []).forEach(function (n) { f.partOf[n] = id; }); });
    Object.keys(f.open).map(Number).sort(function (a, b) { return a - b; }).forEach(function (n) {
      if (f.staged[n] || live[n]) return;
      var space = hi.spaceFor({ number: n });
      if (!space) return;
      f.spaceOf[n] = space;
      var said = (named[space.id] || {}).numbers || [];
      // Done: its commits name it; or it is this workspace's own task, and
      // the agent stopped with commits that name none.
      var built = said.indexOf(n) >= 0 || (!said.length && space.ahead > 0 && !busy(space) && (space.branch || "").indexOf(n + "-") === 0);
      var into = built ? f.done : f.todo;
      (into[space.id] = into[space.id] || []).push(n);
    });
    // An open incident is at the part that has its task, or its job.
    (state.incidents || []).forEach(function (incident) {
      var ids = (incident.tasks || []).map(function (task) { return f.partOf[task.number]; }).filter(Boolean);
      if (incident.job) Object.keys(runs).forEach(function (id) { if (runs[id].job === incident.job && doc.parts[id]) ids.push(id); });
      ids.forEach(function (id) { f.trouble[id] = f.trouble[id] || incident; });
    });
    return f;
  }
  function busy(space) { return space.status === "working" || space.status === "blocked"; }
  // RANK is which of a part's tasks says what the part is.
  var RANK = { asks: 6, building: 5, idle: 4, queued: 3, filed: 2, ready: 1 };
  function statusOf(id) {
    if (F.status[id]) return F.status[id];
    var part = doc.parts[id], out = { state: "idea", real: false, words: "", task: 0, space: null, version: 0 }, staged = false, todo = [];
    (part.tasks || []).forEach(function (n) {
      if (live[n]) out.version = Math.max(out.version, live[n]);
      else if (F.staged[n] || onStage[n]) staged = true;
      else if (F.open[n]) todo.push(n);
    });
    out.real = staged || out.version > 0 || part.from === "code";
    todo.forEach(function (n) {
      var now = { state: "filed", words: "Task #" + n + ", not started" }, space = F.spaceOf[n];
      if (space) {
        var first = (F.todo[space.id] || [])[0];
        if ((F.done[space.id] || []).indexOf(n) >= 0) now = { state: "ready", words: "Done. Not on Stage yet" };
        else if (first !== n) now = { state: "queued", words: "Waits: " + (F.partOf[first] ? nameOf(F.partOf[first]) : "#" + first + " " + (F.open[first] || {}).title) };
        else if (space.status === "blocked") now = { state: "asks", words: "Asks you something" };
        else if (space.status === "working") now = { state: "building", words: space.note || hi.hookLine(space) || hi.agentName(space.agent) + " works on it" };
        else now = { state: "idle", words: space.agent ? hi.agentName(space.agent) + " stopped. See its chat." : "No agent runs. See its chat." };
      }
      if (!out.task || RANK[now.state] > RANK[out.state]) { out.state = now.state; out.words = now.words; out.task = n; out.space = space || null; }
    });
    if (!todo.length) {
      if (staged) { out.state = "stage"; out.words = "On Stage, to try"; }
      else if (out.version) { out.state = "live"; out.words = "Live in v" + out.version; }
      else if (part.from === "code") { out.state = "live"; out.words = "In the app"; }
      // What it does now says more than which version it is.
      if (out.real && F.trouble[id]) { out.words = F.trouble[id].title; out.trouble = true; }
      else if (out.real && missing[id]) { out.words = "Needs " + hi.andList(missing[id]); out.lacks = true; }
      else if (out.real && runs[id]) { out.words = runWords(runs[id]); out.trouble = runs[id].late || runs[id].state === "failed" || runs[id].state === "blocked"; }
    }
    var wait = waits[id];
    if (wait && !out.space) {
      out.waits = !wait.error;
      out.failed = wait.error || "";
      out.state = wait.error ? "filed" : "queued";
      out.words = wait.error ? "It didn't start. See why" : wait.starting ? "hi starts it…" : wait.after ? "Waits: " + nameOf(wait.after) : wait.turn === 1 ? "The next to be built" : "Waits for its turn";
    }
    if (earlier && out.version === earlier.version) out.words = "New or changed in v" + out.version;
    if (making[id]) { out.state = "queued"; out.words = making[id]; }
    F.status[id] = out;
    return out;
  }
  // runWords is a job's last run, short.
  function runWords(run) {
    var at = new Date(run.at), day = new Date().toDateString() === at.toDateString(), count = run.done ? (run.total && run.state !== "done" ? run.done + " of " + run.total : String(run.done)) + (run.unit ? " " + run.unit : "") : "";
    var when = (day ? "" : at.toLocaleDateString([], { day: "numeric", month: "short" }) + " ") + at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    if (run.state === "failed" || run.state === "blocked") return "Stopped: " + (run.error || run.item || "see its error");
    if (run.late) return "Silent since " + when;
    return (run.state === "running" ? "Runs now" : "Ran " + when) + (count ? ", " + count : "");
  }
  // The workspace a part's talk is in: its task's, else the one its last
  // task went to, when that is still open.
  function spaceOf(id) {
    return statusOf(id).space || branchSpace((doc.parts[id] || {}).branch);
  }
  // shared says other parts are in the same workspace, with the same agent.
  function shared(id, space) {
    return Object.keys(doc.parts).some(function (other) { var s = other !== id && spaceOf(other); return s && s.id === space.id; });
  }
  function branchSpace(branch) {
    return branch ? hi.spaces().filter(function (space) { return space.branch === branch && hi.takesTasks(space); })[0] || null : null;
  }
  // askNamed asks which tasks the commits of the board's workspaces name,
  // only where there are new ones.
  function askNamed() {
    if (!F) return;
    hi.spaces().forEach(function (space) {
      var mine = (F.todo[space.id] || []).concat(F.done[space.id] || []).some(function (n) { return F.partOf[n]; });
      if (!mine) return;
      if (!space.ahead) { delete named[space.id]; return; }
      var known = named[space.id];
      if (known && known.commit === space.commit) return;
      named[space.id] = { commit: space.commit, numbers: known ? known.numbers : [] };
      api("GET", "ship/tasks?workspace=" + encodeURIComponent(space.id)).then(function (found) {
        named[space.id].numbers = (found.named || []).map(function (t) { return t.number; });
        draw();
      }).catch(function () { if (named[space.id]) named[space.id].commit = ""; });
    });
  }

  // ---- the pencil: two passes with a small shake, whose corners cross as
  // a draughtsman's lines do. A part's seed gives it the same line always.
  function dice(seed) {
    return function () {
      seed = seed + 0x6D2B79F5 | 0;
      var t = Math.imul(seed ^ seed >>> 15, 1 | seed);
      t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t;
      return ((t ^ t >>> 14) >>> 0) / 4294967296;
    };
  }
  function n1(n) { return n.toFixed(1); }
  function seg(a, b, c, d, r, over) {
    if (over == null) over = 6;
    var long = Math.hypot(c - a, d - b) || 1, u = (c - a) / long, v = (d - b) / long, o1 = over * (.4 + r()), o2 = over * (.4 + r());
    function j(k) { return (r() - .5) * k; }
    return "M" + n1(a - u * o1 + j(2)) + " " + n1(b - v * o1 + j(2)) + "Q" + n1((a + c) / 2 + j(2 + long / 60)) + " " + n1((b + d) / 2 + j(2 + long / 60)) + " " + n1(c + u * o2 + j(2)) + " " + n1(d + v * o2 + j(2));
  }
  function curve(points) {
    var d = "M" + n1(points[0][0]) + " " + n1(points[0][1]), last = points[points.length - 1];
    for (var i = 1; i < points.length - 1; i++) d += "Q" + n1(points[i][0]) + " " + n1(points[i][1]) + " " + n1((points[i][0] + points[i + 1][0]) / 2) + " " + n1((points[i][1] + points[i + 1][1]) / 2);
    return d + "L" + n1(last[0]) + " " + n1(last[1]);
  }
  function arc(cx, cy, rx, ry, from, till, r, shake) {
    var points = [];
    for (var i = 0; i <= 16; i++) {
      var a = from + (till - from) * i / 16;
      points.push([cx + rx * Math.cos(a) + (r() - .5) * (shake || 1.6), cy + ry * Math.sin(a) + (r() - .5) * (shake || 1.6)]);
    }
    return curve(points);
  }
  function around(points, r) {
    return points.map(function (p, i) { var q = points[(i + 1) % points.length]; return seg(p[0], p[1], q[0], q[1], r); }).join("");
  }
  // shape is a kind's outline: in pencil (one, two), in ink (out, and in it
  // extra), the lines a page not drawn yet has (scrib), and the red ring.
  function shape(kind, w, h, seed) {
    var r = dice(seed * 7919 + 13), P = Math.PI, half = h / 2, e = 15, c = 5;
    var rect = [[0, 0], [w, 0], [w, h], [0, h]], hex = [[20, 0], [w - 20, 0], [w, half], [w - 20, h], [20, h], [0, half]];
    function pencil() {
      if (kind === "page") return around(rect, r) + seg(0, 27, w, 27, r) + [14, 25, 36].map(function (x) { return arc(x, 14, 3.2, 3.2, 0, 6.6, r, .8); }).join("");
      if (kind === "data") return arc(w / 2, e, w / 2, e, -.2, 6.6, r) + seg(0, e, 0, h - e, r, 3) + seg(w, e, w, h - e, r, 3) + arc(w / 2, h - e, w / 2, e, -.12, P + .12, r);
      if (kind === "job") return seg(half, 0, w - half, 0, r) + seg(half, h, w - half, h, r) + arc(half, half, half, half, P / 2 - .1, P * 1.5 + .1, r) + arc(w - half, half, half, half, -P / 2 - .1, P / 2 + .1, r);
      return around(kind === "outside" ? hex : rect, r);
    }
    var out = "M" + c + " 0H" + (w - c) + "Q" + w + " 0 " + w + " " + c + "V" + (h - c) + "Q" + w + " " + h + " " + (w - c) + " " + h + "H" + c + "Q0 " + h + " 0 " + (h - c) + "V" + c + "Q0 0 " + c + " 0Z", extra = "", scrib = "";
    if (kind === "data") {
      out = "M0 " + e + "A" + w / 2 + " " + e + " 0 0 1 " + w + " " + e + "V" + (h - e) + "A" + w / 2 + " " + e + " 0 0 1 0 " + (h - e) + "Z";
      extra = "M0 " + e + "A" + w / 2 + " " + e + " 0 0 0 " + w + " " + e;
    } else if (kind === "job") out = "M" + half + " 0H" + (w - half) + "A" + half + " " + half + " 0 0 1 " + (w - half) + " " + h + "H" + half + "A" + half + " " + half + " 0 0 1 " + half + " 0Z";
    else if (kind === "outside") out = "M20 0H" + (w - 20) + "L" + w + " " + half + "L" + (w - 20) + " " + h + "H20L0 " + half + "Z";
    else if (kind === "page") {
      extra = "M0 27H" + w + [14, 25, 36].map(function (x) { return "M" + (x + 3.2) + " 14A3.2 3.2 0 1 1 " + (x - 3.2) + " 14A3.2 3.2 0 1 1 " + (x + 3.2) + " 14"; }).join("");
      scrib = arc(32, h - 58, 13, 13, 0, 6.7, r, 2) + seg(58, h - 64, w - 40, h - 64, r, 2) + seg(58, h - 52, w - 84, h - 52, r, 2) + seg(20, h - 30, w - 22, h - 30, r, 2) + seg(20, h - 17, w - 70, h - 17, r, 2);
    }
    return { one: pencil(), two: pencil(), out: out, extra: extra, scrib: scrib, ring: arc(w / 2, half, w / 2 * 1.13, half * 1.3, -2.2, 4.5, r, 5) };
  }

  // ---- drawing
  var nodes = {}, wires = {}, agents = {}; // the elements, by what they draw
  var sel = [], held = {}; // what's picked; where what's dragged is now
  var born = {}; // parts to draw in, line by line, the first time
  function at(id) { return held[id] || away[id] || thing(id); }
  function box(id) {
    var o = at(id), part = doc.parts[id], w = NOTE_W, h = 84;
    if (part) { w = sizeOf(part)[0]; h = sizeOf(part)[1]; }
    else if (doc.ink[id]) { w = doc.ink[id].w; h = doc.ink[id].h; }
    else if (nodes[id]) h = nodes[id].offsetHeight || h;
    return { x: o.x, y: o.y, w: w, h: h, cx: o.x + w / 2, cy: o.y + h / 2 };
  }
  // sizeOf is how big a part is: one of no kind yet has room for what it shows.
  function sizeOf(part) { return KINDS[part.kind === "part" && (part.given || []).some(function (f) { return isPicture(f) || f.live || f.says; }) ? "page" : part.kind].slice(1); }
  function drawPart(id) {
    var part = doc.parts[id], kind = KINDS[part.kind], node = nodes[id], w = sizeOf(part)[0], h = sizeOf(part)[1];
    if (node && (node.dataset.kind !== part.kind || node.dataset.high !== String(h))) { node.remove(); node = null; }
    if (!node) {
      var s = shape(part.kind, w, h, part.seed || 1), svg = sv("svg", { viewBox: "0 0 " + w + " " + h });
      [["cv-fill", s.out], ["cv-scrib", s.scrib], ["cv-pen", s.one], ["cv-pen two", s.two], ["cv-trace", s.out], ["cv-nib", s.out], ["cv-nib", s.extra], ["cv-ring", s.ring]].forEach(function (p) {
        if (p[1]) svg.appendChild(sv("path", { "class": p[0], d: p[1], pathLength: 100 }));
      });
      node = el("div", { class: "cv-part", tabindex: "0", role: "button", "data-id": id, "data-kind": part.kind, "data-high": h, style: "width:" + w + "px;height:" + h + "px" }, [svg,
        part.kind === "page" ? el("span", { class: "cv-path" }) : null,
        el("div", { class: "cv-body" }, [el("div", { class: "cv-name", "data-hint": "Name it" }), el("p", { class: "cv-brief" }), el("div", { class: "cv-now" })]),
        el("span", { class: "cv-order" }), el("button", { type: "button", class: "cv-grip", tabindex: "-1", title: "Drag to the part it uses", "aria-label": "Draw a line from here" })]);
      if (born[id]) {
        node.classList.add("draw");
        node.style.setProperty("--wait", born[id] + "ms");
        setTimeout(function () { node.classList.remove("draw"); delete born[id]; }, 1300 + born[id]);
      }
      nodes[id] = node;
      world.appendChild(node);
    }
    var now = statusOf(id), changing = now.real && now.state !== "stage" && now.state !== "live";
    node.dataset.state = now.state;
    node.classList.toggle("real", changing);
    node.classList.toggle("inked", changing || ["idea", "queued", "filed"].indexOf(now.state) < 0);
    node.classList.toggle("sel", sel.indexOf(id) >= 0);
    node.classList.toggle("trouble", !!now.trouble);
    node.classList.toggle("lacks", !!now.lacks || !!now.failed);
    if (part.kind === "page") drawPage(id, node);
    drawUse(id, node);
    drawGiven(id, node, now);
    var name = node.querySelector(".cv-name");
    if (!name.classList.contains("editing") && (name.textContent !== (part.name || "") || !name.firstChild)) {
      name.textContent = "";
      if (part.name) name.appendChild(el("span", { text: part.name }));
    }
    node.classList.toggle("long", (part.name || "").length > 20);
    node.classList.toggle("wordy", (part.brief || "").length > 60);
    setText(node.querySelector(".cv-brief"), part.brief || "");
    setText(node.querySelector(".cv-now"), now.words);
    node.querySelector(".cv-now").title = now.words;
    if (part.kind === "page") setText(node.querySelector(".cv-path"), part.path || "");
    node.setAttribute("aria-label", kind[0] + ": " + (part.name || "no name") + ". " + (now.words || "An idea, not built") + (part.given || []).map(function (f, i) { return (i ? ", " : ". With ") + f.name; }).join(""));
    spot(id);
  }
  function setText(node, text) { if (node.textContent !== text) node.textContent = text; }
  function spot(id) {
    var o = at(id);
    if (doc.ink[id]) { wires[id].setAttribute("transform", "translate(" + o.x + " " + o.y + ")"); return; }
    nodes[id].style.left = o.x + "px";
    nodes[id].style.top = o.y + "px";
  }
  function drawNote(id) {
    var node = nodes[id];
    if (!node) {
      node = nodes[id] = el("div", { class: "cv-note", tabindex: "0", role: "note", "data-id": id, "data-hint": "Write a note" });
      if (born[id]) { node.style.setProperty("--wait", born[id] + "ms"); node.classList.add("draw"); delete born[id]; }
      world.appendChild(node);
    }
    node.classList.toggle("sel", sel.indexOf(id) >= 0);
    if (!node.classList.contains("editing")) setText(node, doc.notes[id].text || "");
    spot(id);
  }
  // route is a line's way between two boxes: from side to side, or from
  // top to bottom when they lie over each other; with its arrow's head.
  // hi places parts by the same rule (appCanvasRoute).
  function route(a, b) {
    var dx = b.cx - a.cx, dy = b.cy - a.cy, gapX = Math.abs(dx) - (a.w + b.w) / 2, gapY = Math.abs(dy) - (a.h + b.h) / 2, p;
    if ((gapX >= 40 && gapX * 7 > gapY) || gapY < 20) {
      var s = Math.sign(dx) || 1, x1 = a.cx + s * (a.w / 2 + 4), x2 = b.cx - s * (b.w / 2 + 9), k = Math.max(36, Math.abs(x2 - x1) * .45);
      p = [x1, a.cy, x1 + s * k, a.cy, x2 - s * k, b.cy, x2, b.cy];
    } else {
      var t = Math.sign(dy) || 1, y1 = a.cy + t * (a.h / 2 + 4), y2 = b.cy - t * (b.h / 2 + 9), q = Math.max(36, Math.abs(y2 - y1) * .45);
      p = [a.cx, y1, a.cx, y1 + t * q, b.cx, y2 - t * q, b.cx, y2];
    }
    var turn = Math.atan2(p[7] - p[5], p[6] - p[4]);
    function tip(o) { return n1(p[6] - 11 * Math.cos(turn + o)) + " " + n1(p[7] - 11 * Math.sin(turn + o)); }
    return { p: p, d: "M" + n1(p[0]) + " " + n1(p[1]) + "C" + p.slice(2).map(n1).join(" "), head: "M" + tip(.45) + "L" + n1(p[6]) + " " + n1(p[7]) + "L" + tip(-.45) };
  }
  function seedOf(id) { for (var n = 7, i = 0; i < id.length; i++) n = n * 31 + id.charCodeAt(i) | 0; return n; }
  function drawLine(id) {
    var line = doc.lines[id], g = wires[id];
    if (!g) {
      g = wires[id] = sv("g", { "class": "cv-wire", "data-id": id });
      ["cv-hit", "p", "p", "k"].forEach(function (c) { g.appendChild(sv("path", { "class": c })); });
      g.children[2].setAttribute("opacity", ".5");
      lines.insertBefore(g, lines.firstChild);
      var wait = Math.max(born[line.from] || 0, born[line.to] || 0); // after its parts
      if (wait) { g.style.setProperty("--wait", wait + 500 + "ms"); g.classList.add("draw"); g.dataset.draw = "1"; setTimeout(function () { delete g.dataset.draw; g.classList.remove("draw"); }, wait + 1200); }
    }
    var way = route(box(line.from), box(line.to)), r = dice(seedOf(id)), shaken = way.p.map(function (n) { return n1(n + (r() - .5) * 5); });
    g.children[0].setAttribute("d", way.d);
    g.children[1].setAttribute("d", way.d + way.head);
    g.children[2].setAttribute("d", "M" + shaken.slice(0, 2).join(" ") + "C" + shaken.slice(2).join(" "));
    g.children[3].setAttribute("d", way.d + way.head);
    var solid = [line.from, line.to].every(function (end) { var now = statusOf(end); return now.real || now.state === "ready"; });
    g.setAttribute("class", "cv-wire" + (g.dataset.draw ? " draw" : "") + (solid ? " real" : "") + (sel.indexOf(id) >= 0 ? " sel" : ""));
  }
  function drawInk(id) {
    var ink = doc.ink[id], g = wires[id];
    if (!g) {
      g = wires[id] = sv("g", { "data-id": id });
      ["cv-hit", ""].forEach(function (c) { g.appendChild(sv("path", { "class": c || null, d: ink.d })); });
      lines.appendChild(g);
    }
    g.setAttribute("class", "cv-ink" + (sel.indexOf(id) >= 0 ? " sel" : ""));
    spot(id);
  }
  var shownNow = false; // Canvas is the mode, and its files are here
  function draw() {
    if (!shownNow || !loaded) return;
    sel = sel.filter(thing); // someone else can have deleted it
    F = facts();
    Object.keys(nodes).forEach(function (id) { if (!doc.parts[id] && !doc.notes[id]) { nodes[id].remove(); delete nodes[id]; } });
    Object.keys(wires).forEach(function (id) { if (!doc.lines[id] && !doc.ink[id]) { wires[id].remove(); delete wires[id]; } });
    Object.keys(doc.parts).forEach(drawPart);
    Object.keys(doc.notes).forEach(drawNote);
    Object.keys(doc.lines).forEach(drawLine);
    Object.keys(doc.ink).forEach(drawInk);
    root.classList.toggle("start", empty());
    drawHello();
    drawAgents();
    drawActs();
    drawPanel();
    drawTray();
    drawMenu();
    drawMini();
    drawAsks();
    drawPeers();
    drawList();
    tellNews();
    aim();
    tellOthers();
    if (!takeShots.timer) takeShots.timer = setTimeout(takeShots, 900);
    smallPages();
  }
  // drawHello is the empty board's words: what to do, or that it is being
  // drawn.
  function drawHello() {
    var artist = planner(), busyNow = !!artist && artist.status === "working", state = hi.state() || {}, has = !busyNow && (((state.status || {}).production || 0) > 0 || (state.changes || []).length > 0);
    var sig = [empty(), busyNow, has].join();
    if (hello.dataset.sig === sig) return;
    hello.dataset.sig = sig;
    hello.textContent = "";
    if (!empty() || earlier) return;
    hello.appendChild(el("h1", { text: busyNow ? "Drawing it…" : "What do you want to make?" }));
    hello.appendChild(el("p", { text: busyNow ? "The parts appear here. Nothing is built until you press Build." : "Write it, and an agent draws it as parts. Or double-click anywhere and draw them yourself. You can also start from what you have: paste a screenshot, a link or a text here, or drop a file." }));
    if (has) hello.appendChild(el("p", {}, [el("button", { type: "button", class: "cv-do", text: "Draw this app", title: "An agent draws what the app has already, from its map and its code", onclick: drawApp })]));
  }
  function drawApp() {
    turn++;
    toast("An agent reads the app, then draws it here.", true);
    return api("POST", "canvas/sketch", { app: true, agent: agentPick.value || "claude" }).then(settle).catch(function (error) { toast(error.message); });
  }
  // An agent is at the part it works on.
  function drawAgents() {
    var here = {}, crowd = {};
    hi.spaces().forEach(function (space) {
      var id = F.partOf[(F.todo[space.id] || [])[0]];
      if (!id || !space.agent || !busy(space)) return;
      here[space.id] = true;
      id = partWith(space.file, id);
      stand(space, id, crowd[id] = (crowd[id] || 0) + 1);
    });
    var artist = !earlier && planner(), last = "";
    if (artist && artist.status === "working") {
      Object.keys(doc.parts).forEach(function (id) { if (doc.parts[id].drawn && (!last || doc.parts[id].drawn > doc.parts[last].drawn || (doc.parts[id].drawn === doc.parts[last].drawn && doc.parts[id].x > doc.parts[last].x))) last = id; });
      if (last && !here[artist.id]) { here[artist.id] = true; stand(artist, last, (crowd[last] || 0) + 1); }
    }
    Object.keys(agents).forEach(function (id) { if (!here[id]) { agents[id].remove(); delete agents[id]; } });
  }
  // partWith is the part whose code a file is: mine, when it is one of its
  // own or of no part.
  function partWith(file, mine) {
    if (!file) return mine;
    var with_ = Object.keys(doc.parts).filter(function (id) { return (doc.parts[id].files || []).some(function (f) { return f === file || file.indexOf(f.replace(/\/+$/, "") + "/") === 0; }); });
    if (!with_.length || with_.indexOf(mine) >= 0) return mine;
    return with_.sort(function (a, b) { return doc.parts[a].files.length - doc.parts[b].files.length; })[0];
  }
  function stand(space, id, place) {
    var node = agents[space.id];
    if (!node) {
      var svg = sv("svg", { viewBox: "0 0 24 24" });
      svg.appendChild(sv("path", { d: "M3 3l17 7-7 3-3 7z" }));
      node = agents[space.id] = el("div", { class: "cv-agent", "aria-hidden": "true" }, [svg, el("b")]);
      world.appendChild(node);
    }
    var file = (space.file || "").split("/").pop();
    setText(node.lastChild, hi.agentName(space.agent) + (file && busy(space) ? " · " + short(file, 24) : ""));
    var b = box(id);
    node.style.left = b.x + b.w - 74 + "px";
    node.style.top = b.y + b.h - 6 + (place - 1) * 28 + "px"; // under the one that is there
  }
  // ---- the others who look at the board now: their pointers, and what they
  // hold. They come over the page's presence (presence.js), and stay out of
  // the board's file.
  var peers = {}, away = {}, newest = 0; // by window; what others drag; the count hi said last
  function hearPeople(said) {
    if (!said) { peers = {}; away = {}; draw(); return; } // the line is down
    if (said.rev > newest) { newest = said.rev; if (newest > rev) load(); }
    var writes = JSON.stringify(writers(sel[0]));
    (said.at || []).forEach(function (one) {
      if (!one.at) { delete peers[one.tab]; return; }
      if (!peers[one.tab]) { sent = ""; tellOthers(); } // they know where this one was, not where it is
      peers[one.tab] = one;
    });
    var now = {}, moved = {};
    each(function (one) { Object.keys(one.at.holds || {}).forEach(function (id) { now[id] = { x: one.at.holds[id][0], y: one.at.holds[id][1] }; moved[id] = true; }); });
    Object.keys(away).forEach(function (id) {
      if (now[id]) return;
      now[id] = away[id]; // they let go: it stays there until the board says so
      if (!now[id].put) setTimeout(function () { if (away[id] && away[id].put) { delete away[id]; draw(); } }, 3000);
      now[id].put = true;
    });
    away = now;
    if (!F || earlier) return;
    moved = Object.keys(moved).filter(function (id) { return thing(id) && (nodes[id] || wires[id]); });
    if (moved.length) redraw(moved); else drawPeers();
    if (listed) drawList();
    if (JSON.stringify(writers(sel[0])) !== writes) drawPanel();
  }
  function each(run) { Object.keys(peers).forEach(function (tab) { run(peers[tab]); }); }
  function writers(id) { var names = []; if (id) each(function (one) { if (one.at.types === id && names.indexOf(one.name) < 0) names.push(one.name); }); return names; }
  function holders(id) { var names = []; each(function (one) { if ((one.at.picks || []).indexOf(id) >= 0 && names.indexOf(one.name) < 0) names.push(one.name); }); return names; }
  var marks = {}; // their pointers and frames, by what they are
  function drawPeers() {
    var here = {};
    function mark(key, make) { here[key] = true; if (!marks[key]) world.appendChild(marks[key] = make()); return marks[key]; }
    if (!earlier) each(function (one) {
      if (!one.at.out) {
        var node = mark("at " + one.tab, function () {
          var svg = sv("svg", { viewBox: "0 0 24 24" });
          svg.appendChild(sv("path", { d: "M3 3l17 7-7 3-3 7z" }));
          return el("div", { class: "cv-peer", "aria-hidden": "true" }, [svg, el("b")]);
        });
        node.style.setProperty("--who", one.color);
        setText(node.lastChild, one.name);
        node.style.left = one.at.x + "px";
        node.style.top = one.at.y + "px";
      }
      (one.at.picks || []).filter(function (id) { return thing(id) && !doc.lines[id]; }).forEach(function (id) {
        var frame = mark("has " + one.tab + " " + id, function () { return el("div", { class: "cv-has", "aria-hidden": "true" }, [el("b")]); }), b = box(id);
        frame.style.cssText = "left:" + (b.x - 7) + "px;top:" + (b.y - 7) + "px;width:" + (b.w + 14) + "px;height:" + (b.h + 14) + "px";
        frame.style.setProperty("--who", one.color);
        setText(frame.firstChild, one.name + (one.at.types === id ? " writes" : ""));
      });
    });
    Object.keys(marks).forEach(function (key) { if (!here[key]) { marks[key].remove(); delete marks[key]; } });
  }
  // tellOthers says where this person is, at most 20 times a second, and
  // only while someone else is on the board.
  var sent = "", mouse = null, tellTimer = 0;
  function whereIAm() {
    if (earlier) return { out: true };
    var r = board.getBoundingClientRect(), ids = Object.keys(held), typed = document.activeElement, out = !mouse || inside || listed || document.hidden;
    var now = { x: out ? 0 : Math.round((mouse.x - r.left - view.x) / view.s), y: out ? 0 : Math.round((mouse.y - r.top - view.y) / view.s), picks: sel.slice(0, 40) };
    if (out) now.out = true;
    if (sel.length === 1 && doc.parts[sel[0]] && typed && ((form.contains(typed) && /^(INPUT|TEXTAREA)$/.test(typed.tagName)) || (typed.isContentEditable && world.contains(typed)))) now.types = sel[0];
    if (ids.length && ids.length <= 40) { now.holds = {}; ids.forEach(function (id) { now.holds[id] = [held[id].x, held[id].y]; }); }
    return now;
  }
  function tellOthers() {
    if (tellTimer || !shownNow || !loaded) return;
    tellTimer = setTimeout(function () {
      tellTimer = 0;
      if (!shownNow) return;
      var now = whereIAm(), text = JSON.stringify(now);
      if (text === sent || (sent && !Object.keys(peers).length)) return;
      sent = text;
      hi.point(now);
    }, 50);
  }
  board.addEventListener("pointermove", function (event) { mouse = { x: event.clientX, y: event.clientY }; tellOthers(); });
  ["pointerleave", "pointercancel"].forEach(function (name) { board.addEventListener(name, function () { mouse = null; tellOthers(); }); });
  board.addEventListener("pointerup", function (event) { if (event.pointerType === "touch") { mouse = null; tellOthers(); } });
  ["focusin", "focusout"].forEach(function (name) { document.addEventListener(name, function () { setTimeout(tellOthers, 0); }); });
  document.addEventListener("visibilitychange", tellOthers);

  // An agent's question stands at its part, with its answers as buttons,
  // when it is one a click answers. The chat has all of it.
  var asks = {}; // by workspace: what the chat's API said, and the card
  function drawAsks() {
    var talk = document.body.classList.contains("cv-open") && !document.body.classList.contains("cv-form") && hi.chatSpace();
    Object.keys(asks).forEach(function (id) {
      var one = asks[id], space = hi.spaces().filter(function (s) { return s.id === id; })[0];
      var part = space && space.status === "blocked" && F.partOf[(F.todo[id] || [])[0]];
      if (!part) { if (one.card) one.card.remove(); delete asks[id]; return; }
      var ask = one.view && one.view.ask, sig = ask ? JSON.stringify([part, ask]) : "";
      if (!ask || (talk && talk.id === id) || one.hid === sig || inside || listed) { if (one.card) { one.card.remove(); one.card = null; } one.sig = ""; return; }
      if (one.sig !== sig || !one.card) {
        if (one.card) one.card.remove();
        one.sig = sig;
        one.card = askCard(space, part, ask, function () { one.hid = sig; drawAsks(); });
        world.appendChild(one.card);
      }
      var b = box(part), right = (b.x + b.w) * view.s + view.x + 330 < room().w;
      one.card.classList.toggle("left", !right);
      one.card.style.left = (right ? b.x + b.w : b.x) + "px";
      one.card.style.top = b.y + "px";
    });
  }
  function askCard(space, part, ask, hide) {
    var card = el("div", { "class": "cv-ask", role: "group", "aria-label": hi.agentName(space.agent) + " asks about " + nameOf(part) });
    var words = ask.question || (ask.text || []).filter(function (line) { return !/^[☐☒✔←]/.test(line); }).join(" "), plain = ask.options.length <= 5 && !ask.options.some(function (o) { return o.box; });
    card.appendChild(el("div", { "class": "cv-who" }, [el("span", { text: hi.agentName(space.agent) + " asks" + (ask.progress ? " · " + ask.progress : "") }), hide ? el("button", { type: "button", "class": "icon", title: "Hide it", "aria-label": "Hide the question", text: "✕", onclick: hide }) : null]));
    card.appendChild(el("p", { text: short(words, 260) }));
    if (plain) ask.options.forEach(function (option, index) {
      if (option.typed || /^chat about this$/i.test(option.label)) return; // the link under them
      card.appendChild(el("button", { type: "button", "class": "cv-answer", onclick: function () {
        card.classList.add("busy");
        api("POST", "chat/answer", { workspace: space.id, text: ask.text, option: index, label: option.label, typed: "" })
          .then(function () { return new Promise(function (ok) { setTimeout(ok, 700); }); })
          .then(function () { return hi.refresh(); }).then(askThem)
          .catch(function (error) { toast(error.message); }).then(function () { card.classList.remove("busy"); });
      } }, [el("b", { text: short(option.title || option.label, 70) }), (option.about || option.detail) ? el("span", { text: short(option.about || option.detail, 90) }) : null]));
    });
    card.appendChild(el("button", { type: "button", "class": "link", text: plain ? "Answer in your own words" : "Answer in its chat", onclick: function () { pick(part, "chat"); } }));
    card.addEventListener("pointerdown", function (event) { event.stopPropagation(); });
    return card;
  }
  // askThem reads the questions of the agents that wait, while they do.
  function askThem() {
    clearTimeout(askThem.timer);
    if (!shownNow || document.hidden || !F) return;
    var waits = hi.spaces().filter(function (space) { return space.status === "blocked" && F.partOf[(F.todo[space.id] || [])[0]]; });
    waits.forEach(function (space) {
      var one = asks[space.id] = asks[space.id] || { view: null }, v = one.view || {};
      if (one.busy) return;
      one.busy = true;
      api("GET", "chat?workspace=" + encodeURIComponent(space.id) + "&offset=" + (v.offset || 0) + "&session=" + encodeURIComponent(v.session || "") + "&turns=" + encodeURIComponent(v.turns || "")).then(function (got) {
        one.view = { ask: got.ask, offset: got.offset, session: got.session, turns: got.turns };
        drawAsks();
        drawList();
      }).catch(function () { /* the next time */ }).then(function () { one.busy = false; });
    });
    if (waits.length) askThem.timer = setTimeout(askThem, 2500);
  }

  // planner is Canvas, the workspace whose agent draws the board.
  function planner() { return hi.spaces().filter(function (space) { return space.branch === "canvas"; })[0] || null; }

  // ---- the app itself on a page's part: a picture of the page, and very
  // near, the page to use. The helper's script, which hi's relay puts in a
  // page in a frame, makes the picture (helper.js, shoot). One frame at a
  // time. The pictures stay in this tab: hi keeps none.
  var PAGE_W = 1280, PAGE_H = 800; // the page in its frame
  var shots = {}, missed = {}, silent = { n: 0 }, camera = null, inside = null, frames = 0;
  // where is the app to look at: Stage when there is one, else production.
  function where() {
    var s = (hi.state() || {}).status || {}, slot = hi.previewSlots()[0];
    return slot ? { url: slot.url, slot: slot.id, label: slot.label, stage: slot.id === "preview", version: slot.id === "preview" ? "stage " + (s.preview_commit || s.preview) : "v" + s.production } : null;
  }
  // pageURL is a page part's address, when it has one page to show.
  function pageURL(id) {
    var part = doc.parts[id], app = where();
    if (earlier || !app || !part || part.kind !== "page" || !/^\/(?!\/)[^\s:*{}<>[\]]*$/.test(part.path || "") || !statusOf(id).real) return "";
    if (!app.stage && !statusOf(id).version && part.from !== "code") return ""; // only on Stage, and there is none now
    try { return new URL(part.path, app.url).href; } catch (e) { return ""; }
  }
  function frameOf(attrs) { return el("iframe", Object.assign({ referrerpolicy: "no-referrer", width: PAGE_W, height: PAGE_H }, attrs)); }
  function tellFrame(one, message) {
    try { if (one.origin) one.frame.contentWindow.postMessage(message, one.origin); } catch (e) { /* it is gone */ }
  }
  function takeShots() {
    clearTimeout(takeShots.timer);
    takeShots.timer = 0;
    if (camera || inside || earlier || listed || document.hidden || !shownNow || view.s < .2) return;
    var app = where();
    if (silent.version === (app || {}).version && silent.n >= 3) return; // it has no helper, or a sign-in page in front
    function misses(one) { return missed[pageURL(one) + " " + app.version] || 0; }
    var id = app && Object.keys(doc.parts).filter(function (one) {
      var url = pageURL(one), b = box(one), x = b.x * view.s + view.x, y = b.y * view.s + view.y;
      return url && !(shots[url] && shots[url].version === app.version) && misses(one) < 2 &&
        x < board.clientWidth && y < board.clientHeight && x + b.w * view.s > 0 && y + b.h * view.s > 0;
    }).sort(function (a, b) { return misses(a) - misses(b); })[0];
    if (!id) return;
    // It can run its scripts, and nothing more: no windows, no forms, no
    // sound. A page that takes the keyboard gives it back, below.
    camera = { url: pageURL(id), version: app.version, id: ++frames, frame: frameOf({ "class": "cv-camera", sandbox: "allow-scripts allow-same-origin", tabindex: "-1", "aria-hidden": "true" }) };
    camera.timer = setTimeout(function () { tookShot(""); }, 15000);
    // The helper answers while the page loads. Loaded, and still no word:
    // the page has none.
    var now = camera;
    camera.frame.addEventListener("load", function () { setTimeout(function () { if (camera === now && !camera.origin) tookShot(""); }, 2500); });
    camera.frame.src = camera.url;
    root.appendChild(camera.frame);
  }
  var typedIn = null; // where the keyboard was
  document.addEventListener("focusin", function (event) { if (event.target.nodeName !== "IFRAME") typedIn = event.target; });
  window.addEventListener("blur", function () {
    setTimeout(function () {
      if (!camera || document.activeElement !== camera.frame) return;
      camera.frame.blur();
      if (typedIn && typedIn.isConnected) typedIn.focus({ preventScroll: true });
    }, 0);
  });
  document.addEventListener("focusout", function () { setTimeout(function () { if (document.activeElement === document.body) typedIn = null; }, 0); });
  function tookShot(image) {
    var was = camera;
    camera = null;
    clearTimeout(was.timer);
    was.frame.remove();
    silent = { version: was.version, n: was.origin || was.stopped ? 0 : (silent.version === was.version ? silent.n : 0) + 1 };
    if (image) shots[was.url] = { image: image, version: was.version };
    else missed[was.url + " " + was.version] = (missed[was.url + " " + was.version] || 0) + 1;
    Object.keys(doc.parts).forEach(function (id) { if (nodes[id] && doc.parts[id].kind === "page") drawPage(id, nodes[id]); });
    takeShots.timer = setTimeout(takeShots, 300);
  }
  function stopCamera() { // it wasn't the page's fault
    if (!camera) return;
    camera.stopped = true;
    missed[camera.url + " " + camera.version] = (missed[camera.url + " " + camera.version] || 0) - 1;
    tookShot("");
  }
  function drawPage(id, node) {
    var url = pageURL(id), shot = shots[url], picture = node.querySelector(".cv-shot");
    if (shot && !picture) { picture = el("img", { "class": "cv-shot", alt: "", draggable: "false" }); node.insertBefore(picture, node.querySelector(".cv-body")); }
    if (picture && !shot) { picture.remove(); picture = null; }
    if (picture && picture.src !== shot.image) picture.src = shot.image;
    node.classList.toggle("shot", !!shot);
  }
  // useOf is the page a part can open: its own in the app, else the one
  // someone put on it. A site that no frame may show opens in a tab.
  function useOf(id) {
    var url = pageURL(id), link = url ? null : linkOf(doc.parts[id]);
    if (url) return { url: url, open: url, slot: where().slot, label: where().label };
    return link && !earlier ? { url: link.live ? liveURL(link) : "", open: link.url, label: siteOf(link), link: true } : null;
  }
  function drawUse(id, node) {
    var use = node.querySelector(".cv-use"), page = useOf(id), words = page ? page.url ? "Use it here" : "↗ Open it" : "";
    if (page && !use) node.appendChild(use = el("button", { type: "button", "class": "cv-use", tabindex: "-1", onclick: function () { enter(id); } }));
    if (!page && use) use.remove();
    if (page) { setText(use, words); use.title = page.url ? "Open the page itself, on the board" : siteOf(page) + " lets no other page show it. It opens in a tab."; }
    if (inside && inside.id === id && inside.url !== (page && page.url)) leave();
  }
  // enter opens the page itself in its part, and the board goes near.
  function enter(id) {
    var page = useOf(id), url = page && page.url, node = nodes[id], b = box(id);
    if (!page || !node) return;
    if (!url || listed || board.clientWidth < 760) { window.open(page.open, "_blank", "noopener"); return; } // no room to use it here
    if (inside) { if (inside.id === id) return; leave(); }
    stopCamera();
    var k = (b.w - 4) / PAGE_W, back = { x: view.x, y: view.y, s: view.s };
    inside = { id: id, url: url, slot: page.slot, tries: 0, label: page.label, frame: frameOf({ title: nameOf(id) + ", the page itself", height: Math.round((b.h - 16) / k), allow: "clipboard-write", style: "transform:scale(" + k + ")" }), back: back, on: false };
    inside.aim = el("button", { type: "button", "aria-pressed": "false", text: "⌖ Point at something", title: "Click something on the page. It goes into what you write.", onclick: aimInside });
    inside.wait = el("div", { "class": "cv-wait", role: "status", hidden: "" });
    inside.box = el("div", { "class": "cv-live" }, [el("div", { "class": "cv-inbar" }, [page.link ? null : inside.aim,
      el("button", { type: "button", text: "↻ Refresh", title: "Load the page again", onclick: function () { inside.tries = 0; loadInside(); } }),
      el("a", { "class": "button", href: page.open, target: "_blank", rel: "noopener", title: "Open it in a tab of its own", text: "↗ Open" }),
      el("button", { type: "button", text: "Back to the board", title: "Esc", onclick: function () { leave(true); } })]), el("div", { "class": "cv-frame" }, [inside.frame, inside.wait])]);
    inside.frame.src = url;
    if (page.slot) watchInside(inside);
    node.appendChild(inside.box);
    node.classList.add("inside");
    root.classList.add("cv-inside");
    drawMini();
    if (sel.length !== 1 || sel[0] !== id) { sel = [id]; bare = null; tab = ""; draw(); }
    var r = room(), s = Math.min((r.w - 32) / b.w, (r.h - r.top - 26) / b.h, 6);
    inside.s = s;
    inside.glide = gliding + 1; // the one that starts now
    glide({ s: s, x: r.w / 2 - b.cx * s, y: r.top + (r.h - r.top) / 2 - b.cy * s });
  }
  // watchInside waits for the page's word each time the frame has loaded.
  // Without it, the page never came and the browser shows a grey one of its
  // own, as while the app restarts; or it has no script of hi's, as an
  // error of the app or a sign-in page. The frame does not say which.
  function watchInside(one) {
    one.frame.addEventListener("load", function () {
      clearTimeout(one.timer);
      one.timer = setTimeout(function () {
        var said = one.said;
        one.said = false;
        if (inside === one && !said && !one.blocked) { one.origin = ""; checkInside(one); }
      }, one.said ? 0 : 2500);
    });
  }
  // checkInside asks hi whether the app answers, and loads the page again
  // when it does. No answer from hi itself is a restart too.
  function checkInside(one) {
    clearTimeout(one.timer);
    function down() {
      if (inside !== one) return;
      one.down = true;
      waitInside("The app does not answer now. It can be restarting. hi loads the page when it answers.");
      one.timer = setTimeout(function () { checkInside(one); }, 2000);
    }
    var at = new URL(one.url);
    api("GET", "canvas/answers?slot=" + one.slot + "&path=" + encodeURIComponent(at.pathname + at.search)).then(function (app) {
      if (inside !== one) return;
      if (one.said) { one.said = false; return; } // it came after all
      if (!app.up) { down(); return; }
      // Once for any page. More only for one that says when it is there,
      // and never under someone who writes in it: a sign-in page.
      var again = one.down || document.activeElement !== one.frame && one.tries < (app.page && at.protocol === "https:" ? 3 : 1);
      if (again) { one.tries++; loadInside(); return; }
      waitInside("");
      if (app.page && at.protocol === "https:") toast("hi cannot tell if the page loaded. If it is empty or grey, click ↻ Refresh.");
    }, function (error) { if (!(error.data && error.data.error)) down(); });
  }
  // loadInside loads the page again. Out of the document and in: the same
  // address with a # in it would load nothing.
  function loadInside() {
    var one = inside, home = one.frame.parentNode;
    clearTimeout(one.timer);
    one.said = one.down = one.blocked = false;
    one.origin = "";
    waitInside("");
    one.frame.remove();
    home.insertBefore(one.frame, home.firstChild);
  }
  function waitInside(words, button) {
    inside.wait.hidden = !words;
    inside.wait.textContent = "";
    if (words) inside.wait.appendChild(el("div", {}, [el("p", { text: words }), button || null]));
  }
  // The dev page's policy stopped the frame. It names the addresses the app
  // had when this page loaded, and no sign-in page in front of them.
  document.addEventListener("securitypolicyviolation", function (event) {
    if (!inside || !inside.slot || !/^(frame|child)-src/.test(event.violatedDirective)) return;
    var to;
    try { to = new URL(event.blockedURI); } catch (e) { return; }
    inside.blocked = true;
    if (to.origin === new URL(inside.url).origin) {
      waitInside("This dev page is older than the app's address. Load the dev page again to use the app here.",
        el("button", { type: "button", "class": "primary", text: "Load the dev page again", onclick: function () { location.reload(); } }));
    } else waitInside("A sign-in page at " + to.host + " is in front of the app. Click ↗ Open and sign in there. Then click ↻ Refresh here.");
  });
  function leave(back) {
    if (!inside) return;
    var was = inside;
    inside = null;
    clearTimeout(was.timer);
    was.box.remove();
    if (nodes[was.id]) nodes[was.id].classList.remove("inside");
    root.classList.remove("cv-inside");
    delete shots[was.url]; // what they did there can show
    if (back) glide(was.back);
    draw();
    takeShots.timer = setTimeout(takeShots, 600);
  }
  function aimInside() {
    if (!inside.origin) { toast("The page does not answer yet. It can still be loading, or a sign-in page can be in front of the app. Click ↻ Refresh to load it again."); return; }
    inside.on = !inside.on;
    tellFrame(inside, { hi: "pick", on: inside.on });
    inside.aim.setAttribute("aria-pressed", String(inside.on));
  }
  // pointed is what someone pointed at, in the words they write: the
  // part's chat when it is open, else the box at the bottom.
  function pointed(data) {
    var item = null;
    if (document.body.classList.contains("cv-open") && !document.body.classList.contains("cv-form")) item = hi.addPick(data, inside.label);
    if (item) { given.push(item); return; }
    item = { n: picked.reduce(function (most, one) { return Math.max(most, one.n); }, 0) + 1, name: hi.pickName(data.ref), ref: data.ref, url: String(data.url || ""), title: String(data.title || ""), shown: inside.label, frameId: data.id, image: "", where: [] };
    picked.push(item);
    edit.appendChild(document.createTextNode((edit.textContent && !/\s$/.test(edit.textContent) ? " " : "") + "[@" + item.n + " " + item.name + "] "));
    edit.dispatchEvent(new Event("input", { bubbles: true }));
  }
  var picked = [], given = []; // what was pointed at for the box here; and for the chat
  // withPicks adds to a message what its [@n …] are, and their pictures.
  function withPicks(text, attached) {
    var used = picked.filter(function (item) { return text.indexOf("[@" + item.n + " " + item.name + "]") >= 0; }).slice(0, 10);
    if (!used.length) return { text: text, files: attached };
    var pictures = hi.pickPictures(used);
    return { text: text + hi.pickNotes(used), files: (attached || []).concat(pictures) };
  }
  window.addEventListener("message", function (event) {
    var data = event.data, from = [camera, inside].filter(function (one) { return one && one.frame.contentWindow === event.source; })[0];
    if (!from || !data || typeof data.hi !== "string" || event.origin !== new URL(from.url).origin) return;
    if (data.hi === "ready") {
      from.origin = event.origin;
      if (from === camera) tellFrame(camera, { hi: "shot", id: camera.id, width: 960 });
      else { from.said = true; from.tries = 0; from.down = false; waitInside(""); tellFrame(from, { hi: "board" }); if (from.on) tellFrame(from, { hi: "pick", on: true }); }
    } else if (from === camera) {
      if (data.hi === "shot" && data.id === camera.id) tookShot(/^data:image\/jpeg;base64,/.test(data.image) && !/(sign|log)-?in\b/i.test(new URL(String(data.url), from.url).pathname) ? data.image : "");
    } else if (data.hi === "key") {
      if (data.key === "Escape") leave(true);
    } else if (data.hi === "pick") {
      from.on = !!data.on;
      from.aim.setAttribute("aria-pressed", String(from.on));
    } else if (data.hi === "picked" && data.ref && typeof data.ref.selector === "string") pointed(data);
    else if (data.hi === "picture" && /^data:image\/(png|jpeg);base64,/.test(data.image)) picked.concat(given).forEach(function (item) { if (item.frameId === data.id && !item.image) item.image = data.image; });
  });

  // ---- where the board is looked at from
  var view = { x: 0, y: 0, s: 1 }, gliding = 0;
  function place() {
    world.style.transform = "translate(" + view.x + "px," + view.y + "px) scale(" + view.s + ")";
    var g = 24 * view.s * (view.s < .5 ? 2 : 1);
    board.style.backgroundSize = g + "px " + g + "px";
    board.style.backgroundPosition = view.x + "px " + view.y + "px";
    root.classList.toggle("cv-far", view.s < .56);
    root.classList.toggle("cv-near", view.s > 1.3);
    world.style.setProperty("--up", Math.min(2, Math.max(1, .8 / view.s)));
    world.style.setProperty("--inv", 1 / view.s);
    if (inside && gliding !== inside.glide && view.s < inside.s * .55) leave(); // they went away from it
    tellOthers();
    clearTimeout(takeShots.timer);
    takeShots.timer = setTimeout(takeShots, 900);
    smallPages();
    setText(pct, Math.round(view.s * 100) + "%");
    clearTimeout(place.timer);
    place.timer = setTimeout(function () { try { localStorage.setItem("hi-dev-canvas-view", JSON.stringify(view)); } catch (e) { /* private window */ } }, 400);
  }
  function keptView() {
    try { var kept = JSON.parse(localStorage.getItem("hi-dev-canvas-view") || "null"); } catch (e) { return false; }
    if (!kept || !(kept.s > .1 && kept.s <= 3) || !isFinite(kept.x) || !isFinite(kept.y)) return false;
    view = { x: kept.x, y: kept.y, s: kept.s };
    place();
    var w = board.clientWidth, h = board.clientHeight;
    return Object.keys(doc.parts).some(function (id) { // else it shows none of it
      var b = box(id), x = b.x * view.s + view.x, y = b.y * view.s + view.y;
      return x < w - 40 && y < h - 40 && x + b.w * view.s > 40 && y + b.h * view.s > 40;
    });
  }
  // room is the part of the board nothing lies over.
  function room() {
    var r = board.getBoundingClientRect(), side = document.body.classList.contains("cv-open") && r.width > 760 ? panel.offsetWidth + 24 : 0;
    var low = document.body.classList.contains("cv-open") && r.width <= 760 ? panel.offsetHeight : 104;
    return { w: r.width - side, h: r.height - low, top: r.width > 760 ? 70 : 120, left: r.left, y: r.top };
  }
  function seen(id) {
    var b = box(id), r = room(), x = b.x * view.s + view.x, y = b.y * view.s + view.y;
    return x > 0 && y > r.top - 20 && x + b.w * view.s < r.w && y + b.h * view.s < r.h;
  }
  var still = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)");
  function glide(toView, ms) {
    var from = view, start = performance.now(), me = ++gliding;
    if ((still && still.matches) || document.hidden) ms = 1;
    (function step(t) {
      if (me !== gliding) return;
      var k = Math.min(1, Math.max(0, (t - start) / (ms || 450))), e = 1 - Math.pow(1 - k, 3);
      view = { x: from.x + (toView.x - from.x) * e, y: from.y + (toView.y - from.y) * e, s: from.s + (toView.s - from.s) * e };
      place();
      if (k < 1) requestAnimationFrame(step);
    })(start);
  }
  function fit(now) {
    var all = Object.keys(doc.parts).concat(Object.keys(doc.notes), Object.keys(doc.ink)).map(box), r = room();
    if (!all.length) { glide({ x: 0, y: 0, s: 1 }, 1); return; }
    var x = Math.min.apply(null, all.map(function (b) { return b.x; })), y = Math.min.apply(null, all.map(function (b) { return b.y; }));
    var right = Math.max.apply(null, all.map(function (b) { return b.x + b.w; })), low = Math.max.apply(null, all.map(function (b) { return b.y + b.h; }));
    var h = r.h - r.top, s = Math.max(.12, Math.min(1.1, (r.w - 90) / (right - x), (h - 40) / (low - y)));
    glide({ s: s, x: r.w / 2 - (x + right) / 2 * s, y: r.top + h / 2 - (y + low) / 2 * s }, now === true ? 1 : 0);
  }
  function show(id) { // brings a part into sight, no further than needed
    if (seen(id)) return;
    var b = box(id), r = room(), s = Math.max(view.s, .45), gap = 28;
    // Bigger, if it was too small to read, round where it is now.
    var x = b.cx * view.s + view.x - b.w / 2 * s, y = b.cy * view.s + view.y - b.h / 2 * s;
    var left = Math.max(gap, Math.min(x, r.w - gap - b.w * s)), top = Math.max(r.top + gap / 2, Math.min(y, r.h - gap - b.h * s));
    glide({ s: s, x: left - b.x * s, y: top - b.y * s });
  }
  function zoomed(k, cx, cy) {
    var s = Math.min(3, Math.max(.12, view.s * k));
    k = s / view.s;
    return { s: s, x: cx - (cx - view.x) * k, y: cy - (cy - view.y) * k };
  }
  function step(k) { var r = room(); glide(zoomed(k, r.w / 2, r.h / 2), 220); }
  function point(event) {
    var r = board.getBoundingClientRect();
    return { x: (event.clientX - r.left - view.x) / view.s, y: (event.clientY - r.top - view.y) / view.s, left: event.clientX - r.left, top: event.clientY - r.top };
  }
  // free is a place for a part where nothing is, near the middle of what's seen.
  function free(kind) {
    var r = room(), w = KINDS[kind][1], h = KINDS[kind][2], cx = (r.w / 2 - view.x) / view.s - w / 2, cy = ((r.top + r.h) / 2 - view.y) / view.s - h / 2;
    var taken = Object.keys(doc.parts).concat(Object.keys(doc.notes)).map(box);
    for (var ring = 0; ring < 40; ring++) {
      for (var i = 0; i < Math.max(1, ring * 8); i++) {
        var a = i / Math.max(1, ring * 8) * Math.PI * 2, x = Math.round(cx + Math.cos(a) * ring * 70), y = Math.round(cy + Math.sin(a) * ring * 50);
        if (!taken.some(function (b) { return x < b.x + b.w + 40 && x + w + 40 > b.x && y < b.y + b.h + 36 && y + h + 36 > b.y; })) return { x: x, y: y };
      }
    }
    return { x: Math.round(cx), y: Math.round(cy) };
  }

  // ---- picking, making, joining
  var tab = "", bare = null; // the picked part's side: chat or about; or a workspace with no part
  function pick(ids, side) {
    ids = [].concat(ids || []);
    var same = ids.length === 1 && sel[0] === ids[0] && sel.length === 1;
    if (inside && ids[0] !== inside.id) leave();
    sel = ids;
    bare = null;
    if (!same || side) tab = side || "";
    if (hi.codeView() !== "chat") hi.setCodeView("chat");
    draw();
    if (ids.length === 1 && doc.parts[ids[0]] && !inside) show(ids[0]);
  }
  function addPart(v, how) {
    var id = newId("p");
    born[id] = 1;
    change([{ op: "add", on: "parts", id: id, v: Object.assign({ kind: "part", name: "", brief: "", seed: 1 + Math.floor(Math.random() * 100000) }, v) }].concat(how && how.also ? how.also(id) : []));
    return id;
  }
  function join(from, till) {
    if (from === till) return;
    var there = Object.keys(doc.lines).filter(function (l) { var line = doc.lines[l]; return (line.from === from && line.to === till) || (line.from === till && line.to === from); })[0];
    if (there) { pick(there); return; }
    change([{ op: "add", on: "lines", id: newId("l"), v: { from: from, to: till } }]);
  }
  function make(kind, p) {
    var id;
    if (kind === "note") {
      id = newId("n");
      change([{ op: "add", on: "notes", id: id, v: { x: Math.round(p.x - 20), y: Math.round(p.y - 20), text: "" } }]);
    } else id = addPart({ x: Math.round(p.x - KINDS.part[1] / 2), y: Math.round(p.y - KINDS.part[2] / 2) });
    setTool("move");
    pick(id, "about");
    setTimeout(function () { write(id); }, 30);
    return id;
  }
  // write lets a part's name, or a note, be written where it is.
  function write(id) {
    var node = nodes[id], note = doc.notes[id];
    if (!node) return;
    var words = note ? node : node.querySelector(".cv-name"), was = note ? note.text : doc.parts[id].name;
    words.textContent = was;
    words.classList.add("editing");
    words.setAttribute("contenteditable", "plaintext-only");
    if (!words.isContentEditable) words.setAttribute("contenteditable", "true");
    words.focus({ preventScroll: true });
    window.getSelection().selectAllChildren(words);
    function done() {
      words.removeEventListener("blur", done);
      words.removeEventListener("keydown", keys);
      words.classList.remove("editing");
      words.removeAttribute("contenteditable");
      var text = words.textContent.trim();
      if (note && !text) { if (doc.notes[id]) { change([{ op: "rm", on: "notes", id: id }]); pick([]); } return; }
      if (text !== was && thing(id)) change([{ op: "set", on: note ? "notes" : "parts", id: id, v: note ? { text: text } : { name: text } }]);
      else draw();
    }
    function keys(event) {
      event.stopPropagation();
      if (event.key === "Escape" || (event.key === "Enter" && !event.shiftKey && !event.isComposing)) { event.preventDefault(); words.blur(); }
    }
    words.addEventListener("blur", done);
    words.addEventListener("keydown", keys);
  }
  function remove(ids) {
    var tasks = [];
    ids.forEach(function (id) { ((doc.parts[id] || {}).tasks || []).forEach(function (n) { if (F.open[n]) tasks.push("#" + n); }); });
    (tasks.length ? hi.ask("Take " + (ids.length === 1 ? "“" + nameOf(ids[0]) + "”" : "these parts") + " off the board? " + (tasks.length === 1 ? "Its task " : "Their tasks ") + hi.andList(tasks) + " and the code stay.") : Promise.resolve("")).then(function (answer) {
      if (answer === null) return;
      change(ids.filter(thing).map(function (id) { return { op: "rm", on: on(id), id: id }; }));
      pick([]);
    });
  }
  // beside are the notes and drawings next to a part, nearer to it than to
  // any other: they are its own, move with it, and go to its agent.
  function beside(id) {
    function gap(b, x, y) { return Math.hypot(Math.max(b.x - x, 0, x - b.x - b.w), Math.max(b.y - y, 0, y - b.y - b.h)); }
    var parts = Object.keys(doc.parts);
    return Object.keys(doc.notes).concat(Object.keys(doc.ink)).filter(function (item) {
      var b = box(item), mine = 1e9, best = "";
      // From its middle, or from its nearest edge, for a wide one.
      parts.forEach(function (p) {
        var pb = box(p), x = Math.max(b.x, Math.min(pb.cx, b.x + b.w)), y = Math.max(b.y, Math.min(pb.cy, b.y + b.h)), d = gap(pb, x, y);
        if (d < mine) { mine = d; best = p; }
      });
      return best === id && mine <= NEAR;
    });
  }

  // ---- the pointer: move, pan, pinch, draw, join, pick many
  var fingers = {}, act = null, tool = "move", space = false;
  function setTool(name) {
    tool = name;
    board.dataset.tool = name;
    [].forEach.call(tools.children, function (button) { button.setAttribute("aria-pressed", String(button.dataset.tool === name)); });
  }
  [["move", "Move (V)"], ["part", "Part (A)"], ["note", "Note (N)"], ["pen", "Pencil (P)"]].forEach(function (t) {
    tools.appendChild(el("button", { type: "button", "data-tool": t[0], title: t[1], "aria-label": t[1], onclick: function () { setTool(t[0]); } }, [icon(t[0])]));
  });
  setTool("move");
  function under(event, not) {
    return document.elementsFromPoint(event.clientX, event.clientY).map(function (node) { return node.closest && node.closest(".cv-part"); })
      .filter(function (node) { return node && node.dataset.id !== not; })[0] || null;
  }
  function over(node) { [].forEach.call(world.querySelectorAll(".over"), function (n) { n.classList.remove("over"); }); if (node) node.classList.add("over"); }
  board.addEventListener("pointerdown", function (event) {
    if (event.target.isContentEditable || event.target.closest("#cv-mini, .cv-live, .cv-use")) return;
    if (document.activeElement && document.activeElement !== document.body) document.activeElement.blur();
    tray.hidden = menu.hidden = true;
    drawMenu();
    fingers[event.pointerId] = event;
    var down = Object.keys(fingers).map(function (id) { return fingers[id]; });
    if (down.length === 2) { release(); act = Object.assign({ what: "pinch" }, spread(down)); return; }
    if (down.length > 2) return;
    try { board.setPointerCapture(event.pointerId); } catch (e) { /* a pointer that went */ }
    gliding++;
    var p = point(event), node = event.target.closest(".cv-part, .cv-note"), line = event.target.closest("[data-id]"), id = node ? node.dataset.id : line ? line.dataset.id : "";
    if (inside && id === inside.id) return; // its own bar: it doesn't move now
    if (event.button === 1 || event.button === 2 || space || earlier) act = { what: "pan", x: event.clientX, y: event.clientY };
    else if (event.target.closest(".cv-grip")) act = { what: "join", from: id };
    else if (tool === "pen") act = { what: "pen", points: [[p.x, p.y]] };
    else if (tool !== "move") { act = null; event.preventDefault(); make(tool, p); }
    else if (id && !doc.lines[id]) {
      if (event.shiftKey) { act = null; pick(sel.indexOf(id) >= 0 ? sel.filter(function (s) { return s !== id; }) : sel.filter(function (s) { return !doc.lines[s]; }).concat(id)); return; }
      act = { what: "move", id: id, ids: sel.indexOf(id) >= 0 && sel.length > 1 ? sel.slice() : [id], x: p.x, y: p.y, sx: event.clientX, sy: event.clientY };
    } else if (id) { act = null; pick(id); }
    else if (event.shiftKey) { act = { what: "many", x: p.x, y: p.y, node: el("div", { id: "cv-marquee" }) }; world.appendChild(act.node); }
    else { act = { what: "pan", x: event.clientX, y: event.clientY, tap: true }; board.classList.add("pan"); }
  });
  function spread(two) {
    return { d: Math.hypot(two[0].clientX - two[1].clientX, two[0].clientY - two[1].clientY) || 1, x: (two[0].clientX + two[1].clientX) / 2, y: (two[0].clientY + two[1].clientY) / 2 };
  }
  function redraw(ids) { // only what is on the move
    ids.forEach(spot);
    Object.keys(doc.lines).forEach(function (l) { if (ids.indexOf(doc.lines[l].from) >= 0 || ids.indexOf(doc.lines[l].to) >= 0) drawLine(l); });
    drawAgents();
    drawMini();
    drawPeers();
    tellOthers();
  }
  board.addEventListener("pointermove", function (event) {
    if (fingers[event.pointerId]) fingers[event.pointerId] = event;
    if (!act) return;
    var p = point(event);
    if (act.what === "pinch") {
      var two = Object.keys(fingers).map(function (id) { return fingers[id]; });
      if (two.length < 2) return;
      var now = spread(two), r = board.getBoundingClientRect();
      view = zoomed(now.d / act.d, act.x - r.left, act.y - r.top);
      view.x += now.x - act.x;
      view.y += now.y - act.y;
      Object.assign(act, now);
      place();
    } else if (act.what === "pan") {
      var mx = event.clientX - act.x, my = event.clientY - act.y;
      if (act.tap && Math.hypot(mx, my) < 4) return;
      act.tap = false;
      view = { s: view.s, x: view.x + mx, y: view.y + my };
      act.x = event.clientX;
      act.y = event.clientY;
      place();
    } else if (act.what === "move") {
      if (!act.on) {
        if (Math.hypot(event.clientX - act.sx, event.clientY - act.sy) < 4) return;
        act.on = true;
        act.ids.slice().forEach(function (id) { if (doc.parts[id]) beside(id).forEach(function (item) { if (act.ids.indexOf(item) < 0) act.ids.push(item); }); });
        act.from = {};
        act.ids.forEach(function (id) { act.from[id] = { x: thing(id).x, y: thing(id).y }; if (nodes[id]) nodes[id].classList.add("held"); });
      }
      act.ids = act.ids.filter(thing); // someone else can delete one meanwhile
      act.ids.forEach(function (id) { held[id] = { x: Math.round(act.from[id].x + p.x - act.x), y: Math.round(act.from[id].y + p.y - act.y) }; });
      redraw(act.ids);
    } else if (act.what === "pen") {
      var last = act.points[act.points.length - 1];
      if (Math.hypot(p.x - last[0], p.y - last[1]) * view.s < 3 || act.points.length > 900) return;
      act.points.push([p.x, p.y]);
      if (!act.node) { act.node = sv("g", { "class": "cv-ink" }); act.node.appendChild(sv("path")); lines.appendChild(act.node); }
      act.node.firstChild.setAttribute("d", curve(act.points));
    } else if (act.what === "join") {
      if (!doc.parts[act.from]) return;
      var way = route(box(act.from), { cx: p.x, cy: p.y, w: 0, h: 0 });
      if (!act.node) lines.appendChild(act.node = sv("path", { id: "cv-pull" }));
      act.node.setAttribute("d", way.d + way.head);
      over(under(event, act.from));
    } else if (act.what === "many") {
      act.b = { x: Math.min(p.x, act.x), y: Math.min(p.y, act.y), w: Math.abs(p.x - act.x), h: Math.abs(p.y - act.y) };
      act.node.style.cssText = "left:" + act.b.x + "px;top:" + act.b.y + "px;width:" + act.b.w + "px;height:" + act.b.h + "px";
    }
  });
  // release ends what the pointer does without doing it.
  function release() {
    if (act && act.node) act.node.remove();
    if (act && act.ids) act.ids.forEach(function (id) { if (nodes[id]) nodes[id].classList.remove("held"); });
    held = {};
    act = null;
    board.classList.remove("pan");
    over(null);
  }
  function up(event) {
    delete fingers[event.pointerId];
    var was = act, moved = held;
    if (was && was.what === "pinch") { if (!Object.keys(fingers).length) act = null; return; }
    release();
    if (!was) return;
    if (event.type === "pointercancel") { draw(); return; }
    var p = point(event);
    if (was.what === "move") {
      if (!was.on) pick(was.id);
      else change(was.ids.filter(thing).map(function (id) { return { op: "set", on: on(id), id: id, v: moved[id] }; }));
    } else if (was.what === "pan" && was.tap) { if (sel.length || bare) pick([]); }
    else if (was.what === "pen" && was.points.length > 2) {
      var xs = was.points.map(function (q) { return q[0]; }), ys = was.points.map(function (q) { return q[1]; }), x = Math.round(Math.min.apply(null, xs)), y = Math.round(Math.min.apply(null, ys));
      change([{ op: "add", on: "ink", id: newId("k"), v: { x: x, y: y, w: Math.ceil(Math.max.apply(null, xs) - x), h: Math.ceil(Math.max.apply(null, ys) - y), d: curve(was.points.map(function (q) { return [q[0] - x, q[1] - y]; })) } }]);
    } else if (was.what === "join" && doc.parts[was.from]) {
      var onto = under(event, was.from);
      if (onto) join(was.from, onto.dataset.id);
      else if (was.node) {
        var id = addPart({ x: Math.round(p.x - KINDS.part[1] / 2), y: Math.round(p.y - KINDS.part[2] / 2) }, { also: function (made) { return [{ op: "add", on: "lines", id: newId("l"), v: { from: was.from, to: made } }]; } });
        pick(id, "about");
        setTimeout(function () { write(id); }, 30);
      }
    } else if (was.what === "many" && was.b) {
      pick(Object.keys(doc.parts).concat(Object.keys(doc.notes), Object.keys(doc.ink)).filter(function (id) { var b = box(id); return b.x < was.b.x + was.b.w && b.x + b.w > was.b.x && b.y < was.b.y + was.b.h && b.y + b.h > was.b.y; }));
    }
  }
  board.addEventListener("pointerup", up);
  board.addEventListener("pointercancel", up);
  board.addEventListener("contextmenu", function (event) { event.preventDefault(); });
  // A double-click goes by what its first press hit. The board holds the
  // pointer, so the event itself always names the board; and the first
  // click can move the board, or open the panel, under the second.
  var presses = [];
  function pressed(event) {
    var at = event.target, node = at.closest("[data-id]"), onBoard = board.contains(at);
    return { board: onBoard, id: onBoard && node ? node.dataset.id : "", makes: onBoard && (tool === "part" || tool === "note"), free: onBoard && tool === "move" && !space && !at.isContentEditable && !at.closest("#cv-mini, .cv-grip, .cv-live, button, a") };
  }
  function strayed(event) { // the second click of one, on what came under it
    return shownNow && event.detail === 2 && presses.length === 2 && presses[0].free && presses[0].id && !presses[1].board;
  }
  document.addEventListener("pointerdown", function (event) { if (shownNow) presses = presses.slice(-1).concat(pressed(event)); }, true);
  ["mousedown", "click"].forEach(function (name) {
    document.addEventListener(name, function (event) { if (strayed(event)) { event.preventDefault(); event.stopPropagation(); } }, true);
  });
  document.addEventListener("dblclick", function (event) {
    var first = presses[0], second = presses[1];
    if (!shownNow || earlier || !second || !(first.free || first.makes) || (second.board && !second.free)) return;
    var id = first.makes ? second.id : first.id; // the first press of a tool made it
    if (first.free && !id && second.board && !second.id) make("part", point(event));
    if (doc.parts[id]) pick(id, "about");
    if (doc.parts[id] || doc.notes[id]) write(id);
  });
  board.addEventListener("wheel", function (event) {
    event.preventDefault();
    gliding++;
    var p = point(event), k = event.deltaMode ? 18 : 1;
    if (event.ctrlKey || event.metaKey) view = zoomed(Math.exp(-event.deltaY * k * .0055), p.left, p.top);
    else view = { s: view.s, x: view.x - (event.shiftKey ? event.deltaY : event.deltaX) * k, y: view.y - (event.shiftKey ? 0 : event.deltaY) * k };
    place();
  }, { passive: false });
  board.addEventListener("focusin", function (event) {
    var node = event.target.closest(".cv-part");
    board.scrollTop = board.scrollLeft = 0;
    if (node && node.matches(":focus-visible")) show(node.dataset.id);
  });
  document.addEventListener("keydown", function (event) {
    if (!shownNow || document.querySelector("dialog[open]")) return;
    var where = event.target, typing = /^(INPUT|TEXTAREA|SELECT)$/.test(where.tagName) || where.isContentEditable;
    if (where !== document.body && !where.closest(".cv")) return;
    if (event.key === "Escape") {
      if (typing) { where.blur(); return; }
      if (act) { release(); draw(); return; }
      if (!menu.hidden) { menu.hidden = true; drawMenu(); menuButton.focus(); return; }
      if (earlier) { lookNow(); return; }
      if (inside) { if (inside.on) aimInside(); else leave(true); return; }
      tray.hidden = true;
      if (tool !== "move") setTool("move"); else if (sel.length || bare) {
        var was = sel[0];
        pick([]);
        if (listed) { var item_ = [].filter.call(list.querySelectorAll("button[data-id]"), function (b) { return b.dataset.id === was; })[0]; if (item_) item_.focus(); }
      }
      return;
    }
    if (typing || (earlier && !/^[-+=]$|^Digit1$/.test(event.key.length === 1 && !event.shiftKey ? event.key : event.code) && event.key !== "+")) return;
    if ((event.ctrlKey || event.metaKey) && !event.altKey && /^[zy]$/i.test(event.key)) {
      event.preventDefault();
      if (event.key.toLowerCase() === "y" || event.shiftKey) redo(); else undo();
      return;
    }
    if (listed && !empty()) { if (event.key === "/" && !event.ctrlKey && !event.metaKey) { event.preventDefault(); edit.focus(); } return; }
    if ((event.ctrlKey || event.metaKey) && event.key === "a") { event.preventDefault(); pick(Object.keys(doc.parts).concat(Object.keys(doc.notes), Object.keys(doc.ink))); return; }
    if (event.ctrlKey || event.metaKey || event.altKey || (where !== document.body && !where.closest("#canvas"))) return;
    var focused = where.dataset ? where.dataset.id : "";
    if (event.key === " ") { if (where.tagName === "BUTTON") return; event.preventDefault(); if (focused) pick(focused); else { space = true; board.style.cursor = "grab"; } return; }
    if (event.key === "Enter" && focused) { event.preventDefault(); pick(focused); return; }
    if ((event.key === "Delete" || event.key === "Backspace") && sel.length) { event.preventDefault(); remove(sel); return; }
    var by = { ArrowLeft: [-24, 0], ArrowRight: [24, 0], ArrowUp: [0, -24], ArrowDown: [0, 24] }[event.key], some = sel.filter(function (id) { return !doc.lines[id]; });
    if (by && some.length) {
      event.preventDefault();
      some.slice().forEach(function (id) { if (doc.parts[id]) beside(id).forEach(function (item) { if (some.indexOf(item) < 0) some.push(item); }); });
      change(some.map(function (id) { return { op: "set", on: on(id), id: id, v: { x: thing(id).x + by[0], y: thing(id).y + by[1] } }; }), { join: "arrows " + sel.join() });
      return;
    }
    if (event.shiftKey && event.code === "Digit1") fit();
    else if (event.key === "+" || event.key === "=") step(1.35);
    else if (event.key === "-") step(1 / 1.35);
    else if (event.key === "/") { event.preventDefault(); edit.focus(); }
    else if ({ v: 1, a: 1, n: 1, p: 1 }[event.key]) setTool({ v: "move", a: "part", n: "note", p: "pen" }[event.key]);
  });
  document.addEventListener("keyup", function (event) { if (event.key === " ") { space = false; board.style.cursor = ""; } });

  // ---- what to do with what's picked, over it, when it isn't one part
  function drawMini() {
    var parts = sel.filter(function (id) { return doc.parts[id]; });
    if (mini) { mini.remove(); mini = null; }
    var raw = sel.length === 1 && parts.length > 0 && !earlier && material(sel[0]) && !root.querySelector(".cv-name.editing");
    if (inside || !sel.length || (sel.length === 1 && parts.length && !raw) || (act && act.on) || root.querySelector(".cv-note.editing")) return;
    var words = "", buttons = [];
    if (raw) {
      words = "Make it a";
      buttons = kindButtons(sel[0]);
    } else if (sel.length === 1 && doc.lines[sel[0]]) {
      var id = sel[0], line = doc.lines[id];
      words = nameOf(line.from) + " uses " + nameOf(line.to);
      buttons.push(el("button", { type: "button", text: "Turn round", onclick: function () { change([{ op: "set", on: "lines", id: id, v: { from: line.to, to: line.from } }]); } }));
    } else if (sel.length > 1) {
      words = parts.length ? plural(parts.length, "part") : plural(sel.length, "thing");
      var ideas = parts.filter(buildable);
      if (ideas.length) buttons.push(el("button", { type: "button", text: "Build " + (ideas.length === 1 ? "it" : "them"), onclick: function () { build(ideas); } }));
    }
    buttons.push(el("button", { type: "button", class: "danger", text: "Delete", onclick: function () { remove(sel); } }));
    var all = sel.map(function (s) {
      if (!doc.lines[s]) return box(s);
      var w = route(box(doc.lines[s].from), box(doc.lines[s].to)).p;
      return { x: (w[0] + w[6]) / 2, y: (w[1] + w[7]) / 2, w: 0, h: 0 };
    });
    var x = Math.min.apply(null, all.map(function (b) { return b.x; })), y = Math.min.apply(null, all.map(function (b) { return b.y; }));
    mini = el("div", { id: "cv-mini", role: "toolbar", "aria-label": "What to do with it" }, [words ? el("span", { text: words, title: words }) : null].concat(buttons));
    mini.classList.toggle("raw", raw);
    mini.style.left = x + "px";
    mini.style.top = y + "px";
    mini.style.transformOrigin = "0 100%";
    mini.style.transform = "translate(0, -100%) scale(" + 1 / view.s + ") translate(0, -12px)";
    world.appendChild(mini);
  }

  // ---- pictures and files on the board: dropped on it or pasted, each is
  // a part of no kind yet, which someone makes a page, or whatever it is.
  // On a part, they are that part's. Its task takes them to its agent.
  var FILE_MOST = 50 << 20;
  function fileURL(file) { return "api/canvas/file?id=" + encodeURIComponent(file.id) + "&name=" + encodeURIComponent(file.name); }
  function isPicture(file) { return /\.(png|jpe?g|gif|webp)$/.test(file.id); }
  function faceOf(part) { return (part.given || []).filter(isPicture)[0] || null; }
  function refer(file) { return "[" + (isPicture(file) ? "image" : "file") + ": " + file.name + "]"; }
  function ending(file) { return (file.name.match(/\.([a-z0-9]{1,5})$/i) || ["", "file"])[1].toUpperCase(); }
  // ownNames is a list of files with a name of its own for each.
  function ownNames(files) {
    var taken = { "board.png": true };
    return files.map(function (file) {
      var parts = file.name.match(/^(.*?)(\.[^.]*)?$/), name = file.name;
      for (var n = 2; taken[name.toLowerCase()]; n++) name = parts[1] + "-" + n + (parts[2] || "");
      taken[name.toLowerCase()] = true;
      return Object.assign({}, file, { name: name });
    });
  }
  // givenTo is what goes to a part's agent: its own, and what is only
  // material and joined to it.
  function givenTo(id) {
    return ownNames(uses(id).concat(usedBy(id)).filter(material).reduce(function (all, other) { return all.concat(doc.parts[other].given); }, (doc.parts[id].given || []).slice()));
  }
  // nameOfFile is a name for a part, from its file's; none from one that
  // says nothing, as a screenshot's.
  function nameOfFile(name) {
    var words = name.replace(/\.[a-z0-9]{1,5}$/i, "").replace(/[-_.\s]+/g, " ").trim();
    return /^(image|img|screen ?shots?|sk\u00e4rm(avbild|bild)|screen recording|clipboard|pasted|photo|picture|unnamed|untitled|download|dsc|pxl)\b/i.test(words) || !/[a-z\u00c0-\uffff]{2}/i.test(words) || /^[0-9a-f ]{16,}$/i.test(words) ? "" : words.slice(0, 80);
  }
  // ---- a web page on the board: files hi read from it, with its address
  function siteOf(link) { try { return new URL(link.url || link.open).hostname.replace(/^www\./, ""); } catch (e) { return ""; } }
  function linkOf(part) { return part ? (part.given || []).filter(function (file) { return file.url; })[0] || null : null; }
  function liveURL(link) { return new URL("api/canvas/live?url=" + encodeURIComponent(link.url), location.href).href; }
  // stacksOf are a part's files as a person sees them: a web page is one,
  // whatever hi made of it.
  function stacksOf(part) {
    var out = [];
    (part.given || []).forEach(function (file) {
      var same = file.url && out.filter(function (one) { return one[0].url === file.url; })[0];
      if (same) same.push(file); else out.push([file]);
    });
    return out;
  }
  function stackName(stack) { return stack[0].url ? siteOf(stack[0]) : stack[0].name; }
  // drawGiven draws what a part has: its picture, else the page itself,
  // small, else how its text begins.
  function drawGiven(id, node, now) {
    var part = doc.parts[id], stacks = stacksOf(part), done = now.state === "live" || now.state === "stage", bare_ = part.kind === "part" || part.kind === "page";
    var shows = bare_ && !done && !node.classList.contains("shot"), face = shows ? faceOf(part) : null, link = done ? null : linkOf(part);
    var small = shows && !face && link && link.live && !earlier, text = shows && !face && !small && !(part.brief || "").trim() ? (part.given || []).filter(function (f) { return f.says; })[0] : null;
    function piece(cls, on, make) {
      var has = node.querySelector("." + cls);
      if (on && !has) node.insertBefore(has = make(), node.querySelector(".cv-body"));
      if (!on && has) has.remove();
      return on ? has : null;
    }
    var img = piece("cv-given", face, function () { return el("img", { "class": "cv-given", alt: "", draggable: "false" }); });
    if (img && img.getAttribute("src") !== fileURL(face)) img.src = fileURL(face);
    var tiny = piece("cv-small", small, function () { return el("div", { "class": "cv-small", inert: "", "aria-hidden": "true" }); });
    if (tiny && tiny.dataset.url !== link.url) { tiny.textContent = ""; tiny.dataset.url = link.url; }
    var says = piece("cv-says", text, function () { return el("p", { "class": "cv-says" }); });
    if (says) setText(says, text.says);
    var site = piece("cv-site", link, function () { return el("span", { "class": "cv-site" }); });
    if (site) { setText(site, siteOf(link)); site.title = link.url; }
    node.classList.toggle("pic", !!(face || small || text));
    var more = stacks.length - (face || small || text || link ? 1 : 0), first = (stacks[0] || [])[0], clips = node.querySelector(".cv-clips");
    var words = done || !stacks.length ? "" : face || small || link ? (more ? "+" + more : "") : text ? (/\.txt$/.test(text.id) ? "" : ending(text)) + (more ? " +" + more : "") : more === 1 ? ending(first) : more + " files";
    if (words && !clips) node.appendChild(clips = el("span", { "class": "cv-clips" }, [icon("clip"), el("b")]));
    if (!words) { if (clips) clips.remove(); return; }
    setText(clips.lastChild, words);
    clips.title = stacks.map(stackName).join(", ");
  }
  // smallPages puts the page itself in the parts that have no picture of
  // it, a few at a time: those that are in view. They can be looked at
  // only, and are gone when they are out of view.
  function smallPages() {
    clearTimeout(smallPages.timer);
    smallPages.timer = setTimeout(function () {
      var room_ = 4;
      [].forEach.call(world.querySelectorAll(".cv-small"), function (piece) {
        var id = piece.parentNode.dataset.id, b = box(id), x = b.x * view.s + view.x, y = b.y * view.s + view.y, frame = piece.firstChild;
        var on = shownNow && !listed && !document.hidden && !(inside && inside.id === id) && view.s > .25 && room_ > 0 &&
          x < board.clientWidth && y < board.clientHeight && x + b.w * view.s > 0 && y + b.h * view.s > 0;
        if (on) room_--;
        if (on && !frame) piece.appendChild(frameOf({ tabindex: "-1", src: liveURL({ url: piece.dataset.url }), height: Math.ceil(piece.clientHeight * PAGE_W / (b.w - 6)), sandbox: "allow-scripts allow-same-origin", style: "transform:scale(" + (b.w - 6) / PAGE_W + ")" }));
        if (!on && frame) frame.remove();
      });
    }, 250);
  }
  // keep sends a file to hi, for the board.
  function keep(file) {
    var name = file.name || "file";
    if (/^image\.[a-z]+$/i.test(name)) name = name.replace(/^image/i, "screenshot");
    if (file.size > FILE_MOST) return Promise.reject(new Error(name + " is larger than " + (FILE_MOST >> 20) + " MB."));
    return fetch("api/canvas/file?name=" + encodeURIComponent(name), { method: "POST", body: file, credentials: "same-origin", headers: { "Content-Type": "application/octet-stream" } }).catch(function () {
      throw new Error(name + " can't be read. Drop files, not a folder, and check the connection.");
    }).then(function (response) {
      return response.json().catch(function () { return {}; }).then(function (data) {
        if (!response.ok) throw new Error(data.error || name + ": " + response.statusText);
        return data;
      });
    });
  }
  function keepAll(files) {
    return Promise.all([].slice.call(files).map(function (file) { return keep(file).catch(function (error) { toast(error.message); return null; }); }))
      .then(function (kept) { return kept.filter(Boolean); });
  }
  // give puts files on a part. One whose task is made already gets them on
  // the task too, where its agent reads.
  function give(id, files) { return keepAll(files).then(function (kept) { return put(id, kept); }).catch(function (error) { toast(error.message); }); }
  function put(id, kept) {
    return Promise.resolve().then(function () {
      var part = doc.parts[id];
      if (!part || !kept.length) return;
      var had = part.given || [], more = kept.filter(function (file) { return !had.some(function (h) { return h.id === file.id; }); });
      if (!more.length) { toast("“" + nameOf(id) + "” has " + (kept.length === 1 ? "it" : "them") + " already."); return; }
      if (had.length + more.length > 20) { toast("A part holds 20 files at most."); return; }
      var all = ownNames(had.concat(more)), task = (part.tasks || []).filter(function (n) { return F.open[n] && !F.staged[n] && !live[n]; }).slice(-1)[0];
      change([{ op: "set", on: "parts", id: id, v: { given: all } }]);
      var one = stacksOf({ given: all.slice(-more.length) }), what = one.length === 1 ? "“" + stackName(one[0]) + "” is" : one.length + " files are";
      if (!task) { toast(what + " on “" + nameOf(id) + "” now."); return; }
      return api("POST", "ticket/note", { number: task, body: "More for this, from the board: " + all.slice(-more.length).map(refer).join(" "), given: all.slice(-more.length) })
        .then(function () { toast(what + " on “" + nameOf(id) + "” and its task #" + task + " now. Tell its agent in the chat to look."); });
    }).catch(function (error) { toast(error.message); });
  }
  // coming shows where things will be, while hi takes them in: in rows of
  // three, from p on.
  function spotOf(i, p) { return { x: Math.round(p.x + i % 3 * (KINDS.page[1] + 36)), y: Math.round(p.y + Math.floor(i / 3) * (KINDS.page[2] + 36)) }; }
  function coming(words, i, p, file) {
    var img = file && /^image\/(png|jpeg|gif|webp)$/.test(file.type) ? el("img", { src: URL.createObjectURL(file), alt: "" }) : null;
    var node = el("div", { "class": "cv-coming" }, [img, el("span", { text: words })]), at_ = spotOf(i, p);
    node.style.left = at_.x + "px";
    node.style.top = at_.y + "px";
    world.appendChild(node);
    if (listed) toast(words);
    return function () { if (img) URL.revokeObjectURL(img.src); node.remove(); };
  }
  // setDown makes parts of no kind yet: each of some files, with a name.
  function setDown(things, p) {
    if (!things.length) return;
    var ids = [];
    change(things.map(function (one, i) {
      var id = newId("p");
      ids.push(id);
      return { op: "add", on: "parts", id: id, v: Object.assign({ kind: "part", name: one.name, brief: "", given: ownNames(one.files), seed: 1 + Math.floor(Math.random() * 100000) }, spotOf(one.at === undefined ? i : one.at, p)) };
    }));
    // Someone who writes meanwhile isn't taken from it.
    var typing = document.activeElement && (document.activeElement.isContentEditable || /^(INPUT|TEXTAREA)$/.test(document.activeElement.tagName));
    if (typing) return;
    pick(ids, ids.length === 1 ? "about" : "");
    if (!listed && ids.length === 1 && !doc.parts[ids[0]].name) setTimeout(function () { write(ids[0]); }, 30);
  }
  // dropAt makes each file a part of its own; together, one of them all.
  function dropAt(files, p, together) {
    files = [].slice.call(files);
    var gone = (together ? files.slice(0, 1) : files).map(function (file, i) { return coming("Adding " + (file.name || "it") + "…", i, p, file); });
    return keepAll(files).then(function (kept) {
      gone.forEach(function (go) { go(); });
      setDown(together && kept.length ? [{ name: kept.map(function (file) { return nameOfFile(file.name); }).filter(Boolean)[0] || "", files: kept }] : kept.map(function (file) { return { name: nameOfFile(file.name), files: [file] }; }), p);
    });
  }
  // readLink has hi read a page: a picture of it, and its text.
  function readLink(url) { return api("POST", "canvas/link", { url: url, page: location.origin }); }
  function site(url) { return siteOf({ url: url }) || url; }
  function unread(link, url) { if (link.why) toast("hi could not read all of " + site(url) + ": " + link.why + "."); }
  // takeLinks puts web pages on the board, or on the part that is picked.
  // Each comes when hi has read it, which takes some seconds.
  function takeLinks(urls, id, p) {
    var now = id && statusOf(id);
    if (now && now.real && !openTask(id)) { // for the change someone writes
      pick(id, "about");
      edit.focus();
      document.getSelection().selectAllChildren(edit);
      document.getSelection().collapseToEnd();
      document.execCommand("insertText", false, (edit.textContent.trim() ? " " : "") + urls.join(" ") + " ");
      return;
    }
    if (id) toast("hi reads " + (urls.length === 1 ? site(urls[0]) : "the " + urls.length + " pages") + "…");
    urls.forEach(function (url, i) {
      var had = id && (doc.parts[id].given || []).some(function (file) { return file.url === url; });
      if (had) { toast("“" + nameOf(id) + "” has " + site(url) + " already."); return; }
      var gone = id ? function () {} : coming("Reading " + site(url) + "…", i, p);
      readLink(url).then(function (link) {
        gone();
        if (id && doc.parts[id]) return put(id, link.files).then(function () { unread(link, url); });
        setDown([{ name: short(link.title || site(url), 80), files: link.files, at: i }], p);
        unread(link, url);
      }).catch(function (error) { gone(); toast(error.message); });
    });
  }
  // linksIn are the addresses in a text that is nothing but addresses.
  function linksIn(text) {
    var rows = text.split(/\s+/).filter(Boolean), links = rows.map(function (row) { return /^www\.[^\s.]+\.\S+$/i.test(row) ? "https://" + row : row; });
    return rows.length <= 9 && links.every(function (row) { return /^https?:\/\/[^\s/]+\S*$/i.test(row); }) ? links.filter(function (row, i) { return links.indexOf(row) === i; }) : [];
  }
  // textFile is a text as a file, called by its first words.
  function textFile(text) {
    var table = text.split("\n").filter(Boolean).every(function (row) { return row.indexOf("\t") > 0; });
    return new File([text], (nameFrom(text.replace(/^[#>*\-\s]+/, "")).replace(/[/\\[\]…]/g, " ").replace(/\./g, " ").replace(/\s+/g, " ").trim() || "text") + (table ? ".tsv" : ".txt"), { type: "text/plain" });
  }
  function takeText(text, id, p) {
    text = text.replace(/\r\n?/g, "\n").trim();
    var links = text ? linksIn(text) : [];
    if (links.length) takeLinks(links, id, p);
    else if (text) takeFiles([textFile(text)], id, p);
  }
  function openTask(id) { return (doc.parts[id].tasks || []).some(function (n) { return F.open[n] && !F.staged[n] && !live[n]; }); }
  // takeFiles is where files go: onto the part under them or picked, to the
  // box when that part is in the app already, else on the board as new.
  function takeFiles(files, id, p, together) {
    if (!files.length || earlier) return;
    if (!id) { dropAt(files, p, together); return; }
    if (statusOf(id).real && !openTask(id)) { pick(id, "about"); say.add(files); toast("Write what to change, and send it with " + (files.length === 1 ? "the file." : "the files.")); return; }
    give(id, files);
    if (sel.length !== 1 || sel[0] !== id) pick(id, "about");
  }
  function placeFor() {
    var r = board.getBoundingClientRect(), b = KINDS.page;
    if (!mouse || listed) return free("page");
    return { x: Math.round((mouse.x - r.left - view.x) / view.s - b[1] / 2), y: Math.round((mouse.y - r.top - view.y) / view.s - b[2] / 2) };
  }
  document.addEventListener("paste", function (event) {
    var files = [].slice.call((event.clipboardData && event.clipboardData.files) || []), target_ = event.target.nodeType === 1 ? event.target : document.body;
    if (!shownNow || !loaded || earlier || inside || event.defaultPrevented || document.querySelector("dialog[open]")) return;
    if (target_ !== document.body && !target_.closest("#cv-board, #cv-list, #cv-form, #cv-head, #cv-low, #cv-acts")) return; // another box's
    var text = event.clipboardData.getData("text/plain"), id = sel.length === 1 && doc.parts[sel[0]] ? sel[0] : "";
    if (/^(INPUT|TEXTAREA|SELECT)$/.test(target_.tagName) && text) return; // from a sheet: its words
    if (!files.length && (target_.isContentEditable || !text.trim())) return;
    event.preventDefault();
    if (target_.isContentEditable) target_.blur(); // the name someone writes stays
    if (!files.length) { takeText(text, id, placeFor()); return; }
    // Cells of a sheet come as a picture and as words: one part has both.
    if (files.length === 1 && /^image\.png$/.test(files[0].name) && /[\t\n]./.test(text.trim())) takeFiles([files[0], textFile(text.trim())], id, placeFor(), true);
    else takeFiles(files, id, placeFor());
  });
  // under finds the part files are held over: on the board, or in the list.
  function overPart(event) {
    if (event.target.closest("#cv-form, #cv-head")) return sel.length === 1 && doc.parts[sel[0]] ? sel[0] : "";
    var node = event.target.closest(".cv-part, .cv-item");
    return node ? node.dataset.id : "";
  }
  function dropping(on) { root.classList.toggle("cv-dropping", !!on); if (!on) over(null); }
  // hasFiles says a drag has something for the board: files, a link, or
  // words from another page. What is dragged on this page is its own.
  var ours = false;
  document.addEventListener("dragstart", function () { ours = true; });
  document.addEventListener("dragend", function () { ours = false; });
  function hasFiles(event) {
    var types = event.dataTransfer ? [].slice.call(event.dataTransfer.types) : [];
    if (!shownNow || !loaded || earlier || inside || event.target.closest("#cv-dock")) return false;
    if (types.indexOf("Files") >= 0) return true;
    return !ours && (types.indexOf("text/uri-list") >= 0 || types.indexOf("text/plain") >= 0) && !event.target.isContentEditable && !/^(INPUT|TEXTAREA)$/.test(event.target.tagName);
  }
  [root, form, head].forEach(function (zone) {
    zone.addEventListener("dragover", function (event) {
      if (!hasFiles(event)) { dropping(false); return; }
      event.preventDefault();
      event.dataTransfer.dropEffect = "copy";
      dropping(true);
      over(nodes[overPart(event)]);
    });
    zone.addEventListener("dragleave", function (event) { if (!event.relatedTarget || !zone.contains(event.relatedTarget)) dropping(false); });
    zone.addEventListener("drop", function (event) {
      dropping(false);
      if (!hasFiles(event)) return;
      event.preventDefault();
      var p = point(event), inPanel = event.target.closest("#cv-list, #cv-form, #cv-head"), moved = event.dataTransfer;
      p = inPanel ? free("page") : { x: Math.round(p.x - KINDS.page[1] / 2), y: Math.round(p.y - KINDS.page[2] / 2) };
      if (moved.files.length) takeFiles([].slice.call(moved.files), overPart(event), p);
      else takeText((moved.getData("text/uri-list") || "").split("\n").filter(function (row) { return row && row[0] !== "#"; }).join("\n") || moved.getData("text/plain"), overPart(event), p);
    });
  });
  // makeIt says what a picture or a file is: from then on it can be built.
  function makeIt(id, kind) {
    change([{ op: "set", on: "parts", id: id, v: { kind: kind } }]);
    pick(id, "about");
    if (!doc.parts[id].name) setTimeout(function () { if (listed) { var name = form.querySelector('[data-key="name"]'); if (name) name.focus(); } else write(id); }, 30);
  }
  function kindButtons(id) {
    return ["page", "data", "job", "outside"].map(function (kind) { return el("button", { type: "button", text: KINDS[kind][0], onclick: function () { makeIt(id, kind); } }); });
  }
  // givenList is a part's pictures and files, in About.
  function givenList(id, now) {
    var given = doc.parts[id].given || [], done = now.state === "live" || now.state === "stage";
    if (done && !given.length) return null;
    var picker = el("input", { type: "file", multiple: "", hidden: "", onchange: function () { give(id, [].slice.call(picker.files)); } });
    return el("div", { "class": "cv-files", role: "group", "aria-label": "Its pictures and files" }, stacksOf(doc.parts[id]).map(function (stack) {
      var file = stack[0], face = stack.filter(isPicture)[0], name = file.url ? short(file.url.replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, ""), 60) : file.name, words = file.url && stack.filter(function (f) { return /\.md$/.test(f.id); })[0];
      return el("span", { "class": "cv-file" }, [
        el("a", { href: file.url || fileURL(file), target: "_blank", rel: "noopener noreferrer", title: "Open " + (file.url || file.name) }, [face ? el("img", { src: fileURL(face), alt: "" }) : el("i", { text: file.url ? "WEB" : ending(file) }), el("span", { text: name })]),
        words ? el("a", { "class": "cv-read", href: fileURL(words), target: "_blank", rel: "noopener", text: "Text", title: "What hi read there, for its agent" }) : null,
        done ? null : el("button", { type: "button", text: "✕", title: "Take it off", "aria-label": "Take off " + name, onclick: function () { change([{ op: "set", on: "parts", id: id, v: { given: given.filter(function (g) { return stack.indexOf(g) < 0; }) } }]); } })]);
    }).concat(done ? [] : [picker, el("button", { type: "button", "class": "cv-add", text: given.length ? "Add more" : "Add pictures or files", title: "What it should look like, or work with. Its agent gets them. You can also drop or paste them, and paste a link or a text.", onclick: function () { picker.click(); } })]));
  }

  // ---- building: joined parts share an agent, one after another; a part
  // with no line gets one of its own (hi_app_dev_canvas.md, "Which agent
  // builds what")
  // material is a picture or a file nobody said anything of yet: it is
  // built when someone says what it is. Till then it goes with the parts
  // that are joined to it.
  function material(id) { var part = doc.parts[id]; return part.kind === "part" && (part.given || []).length > 0 && !(part.brief || "").trim() && !(part.tasks || []).length && part.from !== "code"; }
  function buildable(id) { var now = statusOf(id); return !making[id] && !material(id) && (now.state === "idea" || now.state === "filed") && !!doc.parts[id].name; }
  // groups are the parts joined to each other, directly or through others.
  function groups() {
    var left = {}, out = [];
    Object.keys(doc.parts).forEach(function (id) { left[id] = true; });
    Object.keys(doc.parts).forEach(function (id) {
      if (!left[id]) return;
      var group = [], next = [id];
      delete left[id];
      while (next.length) {
        var one = next.pop();
        group.push(one);
        lineEnds(one).forEach(function (l) {
          var other = doc.lines[l].from === one ? doc.lines[l].to : doc.lines[l].from;
          if (left[other]) { delete left[other]; next.push(other); }
        });
      }
      out.push(group);
    });
    return out.sort(function (a, b) { return b.length - a.length; });
  }
  function uses(id) { return Object.keys(doc.lines).filter(function (l) { return doc.lines[l].from === id; }).map(function (l) { return doc.lines[l].to; }); }
  function usedBy(id) { return Object.keys(doc.lines).filter(function (l) { return doc.lines[l].to === id; }).map(function (l) { return doc.lines[l].from; }); }
  // inOrder puts what is used before what uses it; two that use each other
  // stay as they came.
  function inOrder(ids) {
    var out = [], been = {};
    function go(id) {
      if (been[id]) return;
      been[id] = true;
      uses(id).forEach(go);
      if (ids.indexOf(id) >= 0) out.push(id);
    }
    ids.slice().sort(function (a, b) { return doc.parts[a].x - doc.parts[b].x || doc.parts[a].y - doc.parts[b].y; }).forEach(go);
    return out;
  }
  // needs are the ideas a part uses, and those use: built before it.
  function needs(id) {
    var out = [], been = {};
    (function go(one) { uses(one).forEach(function (other) { if (been[other]) return; been[other] = true; if (other !== id && buildable(other)) out.push(other); go(other); }); })(id);
    return out;
  }
  // target is where a group's work goes: the workspace one of them is in,
  // else Work for joined parts, else a new one.
  function target(ids, group) {
    var open = ids.concat(group).map(spaceOf).filter(function (s) { return s && hi.takesTasks(s); })[0];
    if (open) return { space: open };
    var taken = Object.keys(doc.parts).some(function (id) { var s = statusOf(id).space; return group.indexOf(id) < 0 && s && s.branch === "work"; });
    if (group.filter(function (id) { return !material(id); }).length > 1 && !taken) { var work = branchSpace("work"); return work ? { space: work } : { work: true }; }
    return { own: true };
  }
  // planOf is who builds what: the parts of a group in order, where they
  // go, and all that is joined to them.
  function planOf(ids, own) {
    var work = false; // one group of this plan has Work already
    return groups().map(function (group) {
      var mine = inOrder(ids.filter(function (id) { return group.indexOf(id) >= 0; })), where = own ? { own: true } : mine.length ? target(mine, group) : null;
      if (where && (where.work || (where.space && where.space.branch === "work"))) { if (work) where = { own: true }; work = true; }
      return { ids: mine, target: where, all: group };
    }).filter(function (g) { return g.ids.length; });
  }
  function about(id) {
    var part = doc.parts[id], now = statusOf(id), task = (part.tasks || []).slice(-1)[0];
    return "**" + part.name + "** (" + [KINDS[part.kind][0].toLowerCase(), now.state === "live" ? "in the app" : now.state === "stage" ? "on Stage" : task ? "" : "not built yet", task ? "task #" + task : ""].filter(Boolean).join(", ") + ")";
  }
  // taskText is what a part's task says: its words, its lines, and the
  // notes beside it. Nothing the agent gets isn't on the board.
  function taskText(id, change_) {
    var part = doc.parts[id], text = [];
    if (change_) text.push(change_, "", "A change to " + about(id) + (part.path ? ", at " + part.path : "") + "." + (part.brief ? " What it does:" : ""));
    if (part.brief) text.push((change_ ? "> " + part.brief.replace(/\n/g, "\n> ") : part.brief));
    else if (!change_) text.push(part.name);
    if (!change_ && part.kind !== "part") text.push("", "It is " + { page: "a page" + (part.path ? ", at " + part.path : ""), data: "data the app keeps", job: "a job", outside: "a service outside the app" }[part.kind] + ".");
    var used = uses(id).filter(function (other) { return !material(other); }), given = change_ ? [] : givenTo(id);
    var seen = given.some(isPicture), pages = given.map(function (f) { return f.url; }).filter(function (url, i, all) { return url && all.indexOf(url) === i; });
    if (given.length) text.push("", (given.length === 1 ? (seen ? "This shows what it should be. Look at it first: " : "This goes with it. Read it first: ") : (seen ? "These show what it should be. Look at them first: " : "These go with it. Read them first: ")) + given.map(refer).join(" "));
    if (pages.length) text.push("", (pages.length === 1 ? "A web page is among them, as a picture and a text: " : "Web pages are among them, each as a picture and a text: ") + pages.join(" "));
    if (used.length) text.push("", "Uses: " + used.map(about).join("; ") + ".");
    if (!change_ && usedBy(id).length) text.push("", "Used by: " + usedBy(id).map(about).join("; ") + ".");
    var notes = beside(id).filter(function (n) { return doc.notes[n] && doc.notes[n].text; });
    if (notes.length) text.push("", "Beside it on the board:", notes.map(function (n) { return "- " + doc.notes[n].text.replace(/\n/g, "\n  "); }).join("\n"));
    if ((part.files || []).length) text.push("", "Its code: " + part.files.join(", "));
    text.push("", "This is the part `" + id + "` on the app's board (Canvas, on the dev page): hi dev canvas show " + id + ". When it is built, say where it lives: hi dev canvas set " + id + " --files <a,b>" + ({ page: " --path <address>", job: " --job <the name it reports with>", outside: " --keys <the settings it needs>" }[part.kind] || "") + ".");
    return text.join("\n");
  }
  // picture is what's drawn beside a part, with the part, as a PNG for its
  // task; null when nothing is drawn there.
  function picture(id) {
    var ink = beside(id).filter(function (item) { return doc.ink[item]; });
    if (!ink.length) return null;
    var part = doc.parts[id], items = beside(id), all = items.concat(id).map(box);
    var x = Math.min.apply(null, all.map(function (b) { return b.x; })) - 24, y = Math.min.apply(null, all.map(function (b) { return b.y; })) - 24;
    var w = Math.max.apply(null, all.map(function (b) { return b.x + b.w; })) + 24 - x, h = Math.max.apply(null, all.map(function (b) { return b.y + b.h; })) + 24 - y;
    var k = Math.min(2, 1600 / Math.max(w, h)), canvas = el("canvas", { width: Math.ceil(w * k), height: Math.ceil(h * k) }), c = canvas.getContext("2d");
    function wrapped(text, left, top, wide, line) {
      text.split("\n").forEach(function (para) {
        var row = "";
        para.split(" ").forEach(function (word) {
          if (row && c.measureText(row + " " + word).width > wide) { c.fillText(row, left, top); top += line; row = word; } else row = row ? row + " " + word : word;
        });
        c.fillText(row, left, top);
        top += line;
      });
      return top;
    }
    c.fillStyle = "#fff";
    c.fillRect(0, 0, canvas.width, canvas.height);
    c.scale(k, k);
    c.translate(-x, -y);
    c.lineCap = c.lineJoin = "round";
    var b = box(id), top = part.kind === "page" ? 48 : part.kind === "data" ? 52 : 30;
    c.strokeStyle = "#15191b";
    c.lineWidth = 1.8;
    c.save();
    c.translate(b.x, b.y);
    var outline = shape(part.kind, b.w, b.h, part.seed || 1);
    // What is drawn over its picture means something only with the picture.
    var face = nodes[id] && nodes[id].querySelector(".cv-given");
    if (face && face.complete && face.naturalWidth) {
      var high = part.kind === "page" ? 28 : 0, wide = b.w - 4, tall = b.h - high - 2, z = Math.max(wide / face.naturalWidth, tall / face.naturalHeight);
      c.drawImage(face, (face.naturalWidth - wide / z) / 2, 0, wide / z, tall / z, 2, high || 2, wide, tall);
    }
    c.stroke(new Path2D(outline.out + outline.extra));
    c.fillStyle = "#15191b";
    c.font = "600 16px sans-serif";
    if (face) c.globalAlpha = 0;
    top = wrapped(part.name, 20, top, b.w - 40, 20);
    c.font = "13px sans-serif";
    c.fillStyle = "#5b6361";
    c.beginPath();
    c.rect(0, 0, b.w, b.h);
    c.clip();
    wrapped(part.brief || "", 20, top, b.w - 40, 18);
    c.restore();
    items.forEach(function (item) {
      var o = box(item);
      c.save();
      c.translate(o.x, o.y);
      if (doc.ink[item]) { c.strokeStyle = "#2259a3"; c.lineWidth = 2.4; c.stroke(new Path2D(doc.ink[item].d)); }
      else { c.fillStyle = "#e3edf8"; c.fillRect(0, 0, o.w, o.h); c.fillStyle = "#2259a3"; c.font = "15px sans-serif"; wrapped(doc.notes[item].text, 14, 26, o.w - 28, 20); }
      c.restore();
    });
    return { name: "board.png", data: canvas.toDataURL("image/png").split(",")[1] };
  }
  function firstLine(text) {
    var line = text.replace(/\[(image|file): [^\]]*\]/g, " ").replace(/\[@\d+ ([^\]\n]*)\]/g, "$1").split("\n").map(function (l) { return l.replace(/\s+/g, " ").trim(); }).filter(Boolean)[0] || "";
    return line.length > 70 ? line.slice(0, 70).replace(/\s+\S*$/, "") + "…" : line;
  }
  // nameFrom is a part's name from what someone wrote: its first few words.
  function nameFrom(text) {
    var line = firstLine(text).replace(/[.,:;!]+$/, "");
    return line.length <= 40 ? line : line.slice(0, 38).replace(/\s+\S*$/, "").replace(/[.,:;!]+$/, "") + "…";
  }
  function settle() { return Promise.all([hi.refreshTickets(true), hi.refresh()]); }
  // start starts one task at once: a change to a part that is real.
  function start(id, number, where) {
    var agent = agentPick.value || "claude";
    return (where.own ? api("POST", "start", { ticket: number, agent: agent })
      : api("POST", "send", { numbers: [number], workspace: where.space ? where.space.id : "", agent: agent })).then(function (answer) {
      change([{ op: "task", id: id, branch: answer.branch }], { quiet: true });
      if (answer.warning) toast(answer.warning);
      return answer;
    });
  }
  // build makes a task of each part, what is used first, and gives them to
  // hi, which starts them: three agents at once, and the rest in their
  // turn, with this page closed or not. One group alone starts now.
  function build(ids, own, sure) {
    ids = ids.filter(function (id) { return doc.parts[id] && (buildable(id) || statusOf(id).waits); });
    var plan = planOf(ids, own), failed = [], groups = [];
    if (!plan.length) return;
    if (ids.length > 6 && !sure) {
      hi.ask("Build " + ids.length + " parts? hi makes a task of each. " + (plan.length > MOST_AGENTS ? "Three agents work at a time, and the next starts when one is done. You can close this page." : plural(plan.length, "agent starts", "agents start") + " on them now.")).then(function (yes) { if (yes !== null) build(ids, own, true); });
      return;
    }
    ids.forEach(function (id) { making[id] = "hi makes its task…"; });
    draw();
    // One group after another, as the tasks' numbers are the order.
    plan.reduce(function (before, group) {
      return before.then(function () {
        var items = [];
        return group.ids.reduce(function (chain, id) {
          return chain.then(function () {
            var had = (doc.parts[id].tasks || []).filter(function (n) { return F.open[n] && !F.staged[n] && !live[n]; }).slice(-1)[0];
            if (had) { items.push({ part: id, task: had }); return null; }
            var drawn = picture(id);
            return api("POST", "ticket", { title: doc.parts[id].name, body: taskText(id) + (drawn ? "\n\n[image: board.png]" : ""), given: givenTo(id), files: drawn ? [drawn] : [] }).then(function (ticket) {
              items.push({ part: id, task: ticket.number });
              change([{ op: "task", id: id, n: ticket.number }], { quiet: true });
            });
          });
        }, Promise.resolve()).then(function () {
          var where = group.target;
          groups.push({ items: items, joined: group.all, own: !!where.own, branch: where.space ? where.space.branch : "", agent: agentPick.value || "claude", now: plan.length === 1 });
        });
      }).catch(function (error) { failed.push(error.message); });
    }, Promise.resolve()).then(function () {
      return groups.length ? api("POST", "canvas/build", { groups: groups }) : null;
    }).then(function (answer) {
      if (answer) waits = answer.waits || {};
      return hi.refreshTickets(true);
    }).catch(function (error) { failed.push(error.message); }).then(function () {
      ids.forEach(function (id) { delete making[id]; });
      if (failed.length) toast(failed[0], true);
      else if (groups.length > MOST_AGENTS) toast("hi builds them, three agents at a time. You can close this page.");
      draw();
      save();
      load();
    });
  }
  // together are the parts that wait with one, for the same agent.
  function together(id) { return Object.keys(waits).filter(function (other) { return doc.parts[other] && waits[other].turn === waits[id].turn && !waits[other].error; }); }
  function dontBuild(id) {
    api("POST", "canvas/build", { stop: [id] }).then(function (answer) { waits = answer.waits || {}; draw(); toast("“" + nameOf(id) + "” is not built now. Its task stays."); }).catch(function (error) { toast(error.message); });
  }
  // changeIt makes a task of what should change in a part that is real.
  function changeIt(id, text, attached) {
    var part = doc.parts[id], group = groups().filter(function (g) { return g.indexOf(id) >= 0; })[0], body = taskText(id, text);
    making[id] = "hi makes its task…";
    draw();
    return api("POST", "ticket", { title: part.name + ": " + (firstLine(text) || "a change"), body: body, files: attached }).then(function (ticket) {
      change([{ op: "task", id: id, n: ticket.number }], { quiet: true });
      return start(id, ticket.number, target([id], group));
    }).then(function (answer) {
      return settle().then(function () { delete making[id]; if (answer && answer.text) toast(answer.text); pick(id, "chat"); });
    }).catch(function (error) { delete making[id]; settle(); draw(); throw error; });
  }

  // ---- the buttons at the top right: what comes next
  function drawActs() {
    var parts = Object.keys(doc.parts), state = hi.state() || {}, by = {};
    parts.forEach(function (id) { var s = making[id] ? "building" : statusOf(id).state; (by[s] = by[s] || []).push(id); });
    var artist = planner(), drawAsks = !!artist && artist.status === "blocked";
    var asks = by.asks || [], works = (by.building || []).length, waits = (by.queued || []).length, ideas = parts.filter(buildable), next = ((state.status || {}).production || 0) + 1;
    var ready = hi.spaces().filter(function (s) { return s.ahead > 0 && !busy(s) && (F.todo[s.id] || []).concat(F.done[s.id] || []).some(function (n) { return F.partOf[n]; }); });
    var buttons = [], sig = JSON.stringify([asks, drawAsks, works, waits, ideas, ready.map(function (s) { return [s.id, hi.workName(s)]; }), (state.changes || []).length, next, hi.releasing(), past.length > 0, future.length > 0, unsaved]);
    if (drawActs.sig === sig) return;
    drawActs.sig = sig;
    if (works || waits) buttons.push(["busy", works ? "Building " + works + (waits ? ", " + plural(waits, "waits", "wait") : "") : plural(waits, "waits", "wait"), "Show it", function () { pick((by.building || by.queued)[0]); }]);
    if (ideas.length) buttons.push(["", ideas.length === 1 ? "Build “" + short(nameOf(ideas[0]), 24) + "”" : "Build all " + ideas.length, "Make a task of each part that is an idea, and start agents on them", function () { build(ideas); }, true]);
    if (hi.releasing()) buttons.push(["busy", "Publishing v" + hi.releasing() + "…", "", function () {}]);
    else if ((state.changes || []).length) buttons.push(["pub", "Publish v" + next, "Send what is on Stage to production", hi.openRelease]);
    if (ready.length) buttons.push(["", "Add " + short(hi.workName(ready[0]), 24) + " to Preview", "Put its work on Stage, in the next version", function () { hi.addToPreview(ready[0], ""); }]);
    if (asks.length || drawAsks) buttons.push(["asks", plural(asks.length + (drawAsks ? 1 : 0), "question") + " for you", "Show it", function () { if (asks.length) pick(asks[0], "chat"); else talkTo(artist); }]);
    // The last is the one that matters most: it is the dark one.
    for (var i = buttons.length - 1; i >= 0; i--) if (!buttons[i][0]) { if (i === buttons.length - 1) buttons[i][0] = "main"; break; }
    acts.textContent = "";
    root.classList.remove("cv-plan");
    if (!empty() || past.length || future.length) acts.appendChild(el("div", { class: "cv-bar" }, [
      unsaved ? el("span", { class: "small", style: "padding:0 10px;color:var(--cv-red)", role: "status", text: "Not saved. hi tries again." }) : null,
      square("undo", "Undo (Ctrl+Z)", undo, !past.length), square("redo", "Redo (Ctrl+Shift+Z)", redo, !future.length)]));
    buttons.forEach(function (b) {
      var button = el("button", { type: "button", class: "cv-do " + b[0], text: b[1], title: b[2], onclick: b[3] });
      if (b[4]) {
        ["pointerenter", "focus"].forEach(function (name) { button.addEventListener(name, function () { order(ideas); }); });
        ["pointerleave", "blur"].forEach(function (name) { button.addEventListener(name, function () { root.classList.remove("cv-plan"); }); });
      }
      acts.appendChild(button);
    });
  }
  function square(name, title, run, off) {
    var button = el("button", { type: "button", class: "cv-sq", title: title, "aria-label": title, onclick: run }, [icon(name)]);
    button.disabled = !!off;
    return button;
  }
  function short(text, n) { return text.length > n ? text.slice(0, n - 1).trim() + "…" : text; }
  // order says on each part who builds it, and when, before the click.
  function order(ids) {
    var words = {}, busyNow = hi.spaces().filter(function (s) { return busy(s) && F.partOf[(F.todo[s.id] || [])[0]]; }).length, plan = planOf(ids);
    plan.forEach(function (group, g) {
      group.ids.forEach(function (id, i) {
        words[id] = plan.length > 1 && !(group.target.space && group.target.space.agent) && g + busyNow >= MOST_AGENTS ? "Later" : (group.target.space ? hi.workName(group.target.space) : "Agent " + (g + 1)) + (group.ids.length > 1 ? ", " + (["first", "second", "third", "fourth", "fifth", "sixth"][i] || "number " + (i + 1)) : "");
      });
    });
    Object.keys(doc.parts).forEach(function (id) { nodes[id].querySelector(".cv-order").textContent = words[id] || ""; });
    root.classList.add("cv-plan");
  }

  // ---- the panel: a part's words, or its chat (the page's own)
  var mine = false; // this page chose the chat's workspace, not the person
  function drawPanel() {
    var body = document.body, codeView = hi.codeView(), id = sel.length === 1 && doc.parts[sel[0]] ? sel[0] : "", space = id ? spaceOf(id) : bare && bare.id ? hi.spaces().filter(function (s) { return s.id === bare.id; })[0] : null;
    if (bare && bare.id && !space) bare = null;
    var side = codeView !== "chat" ? "view" : bare ? "chat" : !id ? "" : !space ? "about" : tab || (["idea", "live"].indexOf(statusOf(id).state) >= 0 ? "about" : "chat");
    var opened = !body.classList.contains("cv-open") || body.classList.contains("cv-form") || drawPanel.space !== (space && space.id);
    body.classList.toggle("cv-open", !!side);
    body.classList.toggle("cv-form", side === "about");
    body.classList.toggle("cv-wide", side === "view");
    dock.classList.toggle("tools", side === "chat" || side === "view");
    if (!side) { head.dataset.sig = form.dataset.sig = ""; return; }
    drawHead(side, id, space);
    if (side === "about") drawForm(id);
    if (side === "chat" && space) {
      var chosen = hi.chatSpace();
      if (!chosen || chosen.id !== space.id) { mine = true; hi.chooseChat(space.id); mine = false; }
      if (opened) setTimeout(hi.chatEnd, 0);
    }
    drawPanel.space = space && space.id;
  }
  function drawHead(side, id, space) {
    var now = id ? statusOf(id) : null, title = side === "view" ? { terminal: "Terminal", file: "Files" }[hi.codeView()] || "" : id ? doc.parts[id].name || "A new part" : space ? hi.workName(space) : "Start something new";
    var words = side === "view" ? "" : now ? now.words || "An idea, not built" : space ? hi.hookLine(space) || space.note || (space.branch === "canvas" ? "It draws the board. It builds nothing." : "") : "";
    var also = id && side === "about" ? writers(id) : [];
    if (also.length) words = hi.andList(also) + (also.length === 1 ? " writes" : " write") + " here now. The last words written stay.";
    // Which work it is in, when the talk is about more than this part.
    if (now && side === "chat" && space && shared(id, space)) words += (words ? ". " : "") + "In " + hi.workName(space) + ", with its other parts.";
    var sig = JSON.stringify([side, id, title, words, !!space, now && now.state]);
    if (head.dataset.sig === sig) return;
    head.dataset.sig = sig;
    head.textContent = "";
    head.appendChild(el("div", { class: "cv-title" }, [el("h2", { text: title }), words ? el("p", { class: now && now.state === "asks" ? "asks" : "", text: words }) : null]));
    if (id && space && side !== "view") head.appendChild(el("div", { class: "chips", role: "group", "aria-label": "What to show" }, [["chat", "Chat"], ["about", "About"]].map(function (t) {
      return el("button", { type: "button", "aria-pressed": String(side === t[0]), text: t[1], onclick: function () { tab = t[0]; draw(); } });
    })));
    head.appendChild(el("button", { type: "button", class: "icon", title: "Close (Esc)", "aria-label": "Close", text: "✕", onclick: function () { if (side === "view") hi.setCodeView("chat"); else pick([]); } }));
  }
  function field(id, key, label, node) {
    node.value = doc.parts[id][key] || "";
    node.dataset.key = key;
    node.addEventListener(node.tagName === "SELECT" ? "change" : "input", function () {
      var v = {};
      v[key] = node.value;
      change([{ op: "set", on: "parts", id: id, v: v }], { join: key + " " + id });
    });
    return el("label", { text: label }, [node]);
  }
  function drawForm(id) {
    var page = pageURL(id), part = doc.parts[id], now = statusOf(id), can = buildable(id), first = needs(id), near = beside(id), own = form.dataset.id === id && form.querySelector("input[type=checkbox]:checked");
    var where = can ? (own ? { own: true } : planOf(first.concat(id)).filter(function (g) { return g.ids.indexOf(id) >= 0; })[0].target) : null;
    var sig = JSON.stringify([id, part.kind, now.state, now.words, page, runs[id], missing[id], part.tasks, part.from, first, uses(id).map(nameOf), usedBy(id).map(nameOf), Object.keys(doc.parts).map(nameOf), part.files, part.given, material(id), near.length, can, where && [where.own, where.work, where.space && [where.space.id, hi.workName(where.space)]], (part.tasks || []).map(function (n) { return [live[n], !!F.open[n]]; })]);
    if (form.dataset.sig === sig) {
      // The same form: only what someone else wrote, not under the cursor.
      [].forEach.call(form.querySelectorAll("[data-key]"), function (node) { if (node !== document.activeElement && node.value !== (part[node.dataset.key] || "")) node.value = part[node.dataset.key] || ""; });
      return;
    }
    var focused = document.activeElement && form.contains(document.activeElement) && document.activeElement.dataset.key, from = focused && document.activeElement.selectionStart, scroll = form.dataset.id === id ? form.scrollTop : 0;
    form.dataset.sig = sig;
    form.dataset.id = id;
    form.textContent = "";
    var kinds = el("select", {}, Object.keys(KINDS).map(function (k) { return el("option", { value: k, text: KINDS[k][0] }); }));
    form.appendChild(field(id, "name", "Name", el("input", { type: "text", maxlength: "120", autocomplete: "off" })));
    form.appendChild(field(id, "brief", now.real ? "What it does" : "What it should do", el("textarea", { rows: "4", maxlength: "20000" })));
    var given = givenList(id, now);
    if (given) form.appendChild(given);
    var link = linkOf(part);
    if (link && !faceOf(part) && !now.real) form.appendChild(el("p", { "class": "cv-hint", text: "hi has no picture of " + siteOf(link) + ", so its agent sees only words. Open it, take a screenshot, and paste it here." }));
    if (material(id)) form.appendChild(el("div", { class: "cv-turn", role: "group", "aria-label": "Make it a" }, [el("p", { text: "What is it? Pick one, and it can be built." })].concat(kindButtons(id))));
    else form.appendChild(field(id, "kind", "Kind", kinds));
    if (part.kind === "page") form.appendChild(field(id, "path", "Address in the app", el("input", { type: "text", placeholder: "/prices", autocomplete: "off", spellcheck: "false" })));
    function joined(before, ids) { return ids.length ? el("p", { text: before + " " }, [el("b", { text: hi.andList(ids.map(nameOf)) }), document.createTextNode(".")]) : null; }
    form.appendChild(lineList(id));
    [joined("Used by", usedBy(id))].forEach(function (p) { if (p) form.appendChild(p); });
    if (now.trouble || now.lacks || runs[id]) form.appendChild(reality(id, now));
    if (page) form.appendChild(el("div", { class: "cv-go" }, [el("button", { type: "button", text: "Use it here", title: "Open the page itself, on the board", onclick: function () { enter(id); } }), el("a", { class: "button", href: page, target: "_blank", rel: "noopener", text: "↗ Open it" })]));
    if ((part.files || []).length) form.appendChild(el("p", { text: "Its code: " + hi.andList(part.files) + "." }));
    if (near.length && (can || now.real)) form.appendChild(el("p", { text: plural(near.length, "note or drawing", "notes and drawings") + " beside it " + (near.length === 1 ? "goes" : "go") + " to the agent too." }));
    if (now.failed) form.appendChild(el("div", { class: "cv-real" }, [el("p", { class: "bad", text: "hi could not start it: " + now.failed })]));
    if (can) {
      var words = where.space ? "It goes to " + hi.workName(where.space) + ", to " + (where.space.agent ? hi.agentName(where.space.agent) + " there" : "its agent") + "."
        : where.work ? "Parts that are joined share an agent. It does them one after another, in Work, a workspace that stays."
          : "It gets a workspace and an agent of its own, beside the others.";
      form.appendChild(el("p", { text: words }));
      var check = el("input", { type: "checkbox", onchange: function () { form.dataset.sig = ""; drawForm(id); } });
      check.checked = !!own;
      if (own || !where.own) form.appendChild(el("label", { class: "cv-check" }, [check, document.createTextNode("In a new workspace")]));
      var pickAgent = where.space ? null : agentSelect();
      if (pickAgent) pickAgent.value = agentPick.value;
      form.appendChild(el("div", { class: "cv-go" }, [
        el("button", { type: "button", class: "primary", text: first.length ? "Build it, and " + (first.length === 1 ? "“" + short(nameOf(first[0]), 20) + "”" : "the " + first.length + " parts it uses") : "Build it", onclick: function () { build(first.concat(id), !!own); } }), pickAgent]));
    } else if (now.waits && !waits[id].starting) {
      form.appendChild(el("p", { text: "hi starts it when one of the agents at work is done. You can close this page." }));
      form.appendChild(el("div", { class: "cv-go" }, [
        el("button", { type: "button", class: "primary", text: "Build it now", title: "Do not wait for the others", onclick: function () { build(together(id)); } }),
        el("button", { type: "button", text: "Don't build it", onclick: function () { dontBuild(id); } })]));
    } else if (now.state === "idea" && !material(id)) form.appendChild(el("p", { text: "Give it a name, then build it." }));
    else if (now.state === "live" || now.state === "stage") form.appendChild(el("p", { text: "To change it, write what in the box below. hi makes a task of it." }));
    if ((part.tasks || []).length) form.appendChild(el("ul", { class: "cv-tasks", "aria-label": "Its tasks" }, part.tasks.slice().reverse().map(function (n) {
      var ticket = F.open[n];
      return el("li", {}, [el("button", { type: "button", onclick: function () { hi.openTicket(n); } }, [el("span", { text: "#" + n }), el("span", { text: ticket ? ticket.title : "Open the task" }), el("span", { text: live[n] ? "v" + live[n] : F.staged[n] ? "on Stage" : ticket ? "open" : "closed" })])]);
    })));
    form.appendChild(el("div", { class: "cv-end" }, [
      now.state === "idea" ? el("button", { type: "button", text: "It is built already", title: "The app has it. It gets no task.", onclick: function () { change([{ op: "set", on: "parts", id: id, v: { from: "code" } }]); } }) : null,
      part.from === "code" && !(part.tasks || []).length ? el("button", { type: "button", text: "It isn't built yet", onclick: function () { change([{ op: "set", on: "parts", id: id, v: { from: "" } }]); } }) : null,
      el("button", { type: "button", class: "danger", text: now.state === "idea" ? "Delete the part" : "Take it off the board", onclick: function () { remove([id]); } })]));
    form.scrollTop = scroll;
    var again = focused && form.querySelector('[data-key="' + focused + '"]');
    if (again) { again.focus({ preventScroll: true }); try { if (from != null) again.setSelectionRange(from, from); } catch (e) { /* a select */ } }
  }
  // lineList is what a part uses, to change without drawing a line.
  function lineList(id) {
    var used = Object.keys(doc.lines).filter(function (l) { return doc.lines[l].from === id; }), taken = uses(id).concat(usedBy(id), id);
    var others = Object.keys(doc.parts).filter(function (other) { return taken.indexOf(other) < 0 && doc.parts[other].name; }).sort(function (a, b) { return nameOf(a).localeCompare(nameOf(b)); });
    var box = el("div", { class: "cv-uses", role: "group", "aria-label": "What it uses" }, [used.length ? el("span", { text: "Uses" }) : null].concat(used.map(function (l) {
      var other = nameOf(doc.lines[l].to);
      return el("span", { class: "cv-chip" }, [el("b", { text: other }), el("button", { type: "button", text: "✕", title: "It does not use “" + other + "”", "aria-label": "It does not use " + other, onclick: function () { change([{ op: "rm", on: "lines", id: l }]); } })]);
    })));
    if (others.length) {
      var add = el("select", { "aria-label": "Add a part it uses", onchange: function () { if (add.value) change([{ op: "add", on: "lines", id: newId("l"), v: { from: id, to: add.value } }]); } }, [el("option", { value: "", text: used.length ? "and…" : "It uses…" })].concat(others.map(function (other) { return el("option", { value: other, text: nameOf(other) }); })));
      box.appendChild(add);
    }
    return box;
  }
  // reality is what the part does now, when hi knows: its job's last run,
  // the settings it lacks, its open incident.
  function reality(id, now) {
    var box = el("div", { class: "cv-real" }), run = runs[id], incident = F.trouble[id];
    if (incident) box.appendChild(el("p", { class: "bad", text: incident.title + " " }, [el("button", { type: "button", class: "link", text: "See the incident", onclick: function () { hi.openIncident(incident.id); } })]));
    if (missing[id]) box.appendChild(el("p", { class: "bad", text: "Production does not have " + (missing[id].length === 1 ? "this setting: " : "these settings: ") + hi.andList(missing[id]) + ". An owner adds it in Settings." }));
    if (run) box.appendChild(el("p", { class: run.late || run.state === "failed" || run.state === "blocked" ? "bad" : "", text: runWords(run) + (run.slot === "preview" ? ", on Stage" : "") + "." + (run.item && run.state !== "done" ? " It was at: " + run.item + "." : "") }));
    return box;
  }
  // The agent a new workspace gets, the same choice as the page's Start.
  function agentSelect() {
    var select = el("select", { "aria-label": "The agent", title: "The agent for a new workspace" }, [["claude", "Claude Code"], ["codex", "Codex"], ["agy", "Antigravity"]].map(function (a) { return el("option", { value: a[0], text: a[1], class: a[0] === "agy" ? "agy-only" : null }); }));
    var agy = (hi.state() || {}).agy, last = "claude";
    select.lastChild.hidden = select.lastChild.disabled = !agy;
    try { last = localStorage.getItem("hi-dev-agent") || "claude"; } catch (e) { /* private window */ }
    select.value = last === "codex" || (last === "agy" && agy) ? last : "claude";
    select.addEventListener("change", function () {
      if (agentPick && agentPick !== select) agentPick.value = select.value;
      try { localStorage.setItem("hi-dev-agent", select.value); } catch (e) { /* private window */ }
    });
    return select;
  }

  // ---- the box at the bottom: it talks to what's picked
  var say = hi.pictureBox(edit, shown, files, send);
  // goal is where the words go: start, board, idea, or change.
  function goal() {
    var id = sel.length === 1 && doc.parts[sel[0]] ? sel[0] : "";
    if (!id) return empty() ? "start" : "board";
    return statusOf(id).real ? "change" : "idea";
  }
  function aim() {
    var what = goal(), id = sel[0];
    if (what === "start" || what === "board") aimDrawing();
    else { to.hidden = false; to.dataset.sig = ""; to.className = ""; to.textContent = "To "; to.appendChild(el("b", { text: nameOf(id) })); }
    var hint = { start: "An app that reads our price lists every morning, and tells us when a price goes up…", board: "Add a page for returns…", idea: "Add to what it should do…", change: "Say what to change…" }[what];
    edit.dataset.placeholder = hint;
    edit.setAttribute("aria-label", hint);
    agentPick.hidden = !(what === "start" || (what === "board" && !planner()));
    atOnce.hidden = what !== "start";
    ready();
  }
  // aimDrawing is the line over the box when nothing is picked: what the
  // agent that draws does, asks, or said last.
  var heardNote = "";
  try { heardNote = localStorage.getItem("hi-dev-canvas-note") || ""; } catch (e) { /* private window */ }
  function aimDrawing() {
    var artist = planner(), kind = "", words = "";
    if (artist && artist.status === "working") { kind = "busy"; words = hi.agentName(artist.agent) + " draws. " + (hi.hookLine(artist) || ""); }
    else if (artist && artist.status === "blocked") { kind = "asks"; words = hi.agentName(artist.agent) + " asks you something."; }
    else if (artist && artist.note && artist.note_at !== heardNote) { kind = "said"; words = hi.agentName(artist.agent) + ": " + artist.note; }
    to.hidden = !words;
    var sig = JSON.stringify([kind, words]);
    if (!words || to.dataset.sig === sig) { if (!words) to.dataset.sig = ""; return; }
    to.dataset.sig = sig;
    to.className = kind;
    to.textContent = "";
    to.appendChild(el("span", { text: words, title: words }));
    to.appendChild(el("button", { type: "button", text: kind === "asks" ? "Answer" : "See the talk", onclick: function () { talkTo(planner()); } }));
    if (kind === "said") to.appendChild(el("button", { type: "button", text: "✕", title: "Hide it", "aria-label": "Hide it", onclick: function () {
      heardNote = (planner() || {}).note_at || "";
      try { localStorage.setItem("hi-dev-canvas-note", heardNote); } catch (e) { /* private window */ }
      aim();
    } }));
  }
  function talkTo(space) {
    if (!space) return;
    pick([]);
    bare = { id: space.id };
    draw();
    if (Object.keys(doc.parts).some(function (id) { return !seen(id); })) fit(); // what the panel lies over
  }
  // While it draws, the board is asked for more often: parts come as they
  // are drawn.
  setInterval(function () {
    var artist = shownNow && !document.hidden && planner();
    if ((artist && artist.status === "working") || (shownNow && Object.keys(waits).some(function (id) { return waits[id].starting || waits[id].turn === 1; }))) load();
  }, 1500);
  function ready() {
    var text = say.value();
    sendButton.classList.toggle("ready", !!text);
    dock.classList.toggle("tall", text.length > 60 || /\n/.test(text) || !shown.hidden);
  }
  edit.addEventListener("input", function () { sayError.textContent = ""; ready(); });
  function send(once) {
    var text = say.value(), what = goal(), id = sel[0];
    if (sendButton.disabled) return;
    if (!text) { edit.focus(); return; }
    if (what === "idea") {
      if (say.list().length) give(id, say.list());
      text = text.replace(/\[(image|file): [^\]]*\]/g, " ").replace(/[ \t]+/g, " ").trim();
      if (text) change([{ op: "set", on: "parts", id: id, v: { brief: ((doc.parts[id].brief || "") + "\n" + text).trim() } }]);
      say.clear();
      ready();
      return;
    }
    sendButton.disabled = true;
    var done = say.read().then(function (attached) {
      var all = withPicks(text, attached);
      return what === "change" ? changeIt(id, all.text, all.files) : once === true ? begin(all.text, all.files) : sketch(all.text, all.files);
    });
    done.then(function () { say.clear(); picked = []; sayError.textContent = ""; }).catch(function (error) { sayError.textContent = error.message; }).then(function () { sendButton.disabled = false; ready(); });
  }
  // sketch has the agent of the workspace Canvas draw what was written.
  function sketch(text, attached) {
    turn++;
    return api("POST", "canvas/sketch", { text: text, agent: agentPick.value || "claude", files: attached }).then(function (answer) {
      if (answer.queued) toast("It draws this after what it does now.");
      return settle();
    });
  }
  // begin is Build at once, on an empty board: one part of what was
  // written, and an agent on it, with no drawing first.
  function begin(text, attached) {
    var p = free("part"), agent = agentPick.value || "claude";
    var id = addPart({ x: p.x, y: p.y, name: nameFrom(text), brief: text.replace(/\[(image|file): [^\]]*\]/g, " ").replace(/[ \t]+/g, " ").trim() });
    making[id] = "hi makes its task…";
    pick(id);
    return api("POST", "start-new", { text: text, agent: agent, files: attached }).then(function (answer) {
      change([{ op: "task", id: id, n: answer.ticket, branch: answer.branch }], { quiet: true });
      if (answer.warning) toast(answer.warning, true);
      return settle();
    }).then(function () { delete making[id]; pick(id, "chat"); }, function (error) { delete making[id]; settle(); draw(); throw error; });
  }

  // ---- the board as a list: for a phone, for the keys alone, and for a
  // screen reader. The same parts, by what they need from people, and the
  // same panel beside it.
  var listed = false;
  try { listed = localStorage.getItem("hi-dev-canvas-list") ? localStorage.getItem("hi-dev-canvas-list") === "1" : window.matchMedia("(max-width: 760px)").matches; } catch (e) { /* private window */ }
  var PARTS_OF = [["asks", "Asks you something"], ["bad", "Has a problem"], ["building", "Being built"], ["idle", "The agent stopped"], ["queued", "Waits"], ["ready", "Done, not on Stage yet"], ["stage", "On Stage, to try"], ["idea", "Ideas"], ["live", "In the app"]];
  function see(asList) {
    listed = asList;
    try { localStorage.setItem("hi-dev-canvas-list", asList ? "1" : "0"); } catch (e) { /* private window */ }
    leave();
    draw();
    if (!asList && Object.keys(doc.parts).some(function (id) { return !seen(id); })) fit(true);
    seeButton.focus();
  }
  function drawList() {
    var on = listed && !empty();
    root.classList.toggle("cv-listed", on);
    seeBar.hidden = empty();
    board.inert = on;
    list.hidden = !on;
    var words = on ? "Show the board" : "Show it as a list";
    if (seeButton.title !== words) {
      seeButton.title = words;
      seeButton.setAttribute("aria-label", words);
      seeButton.textContent = "";
      seeButton.appendChild(icon(on ? "board" : "list"));
    }
    if (!on) { if (list.dataset.sig) { list.dataset.sig = ""; list.textContent = ""; } return; }
    var by = {}, near = {}, alone = [];
    inOrder(Object.keys(doc.parts)).forEach(function (id) {
      var now = statusOf(id), at = now.failed || now.trouble || now.lacks ? "bad" : now.state === "filed" ? "idea" : now.state;
      (by[at] = by[at] || []).push(id);
      beside(id).forEach(function (n) { if (doc.notes[n]) near[n] = id; });
    });
    Object.keys(doc.notes).forEach(function (n) { if (doc.notes[n].text && !near[n]) alone.push(n); });
    function question(id) { var space = statusOf(id).space; return space && asks[space.id] && asks[space.id].view && asks[space.id].view.ask; }
    var sig = JSON.stringify([by, near, doc.notes, sel, !!earlier, Object.keys(doc.parts).map(function (id) { var part = doc.parts[id]; return [part.name, part.brief, part.kind, part.path, part.given, statusOf(id).words, uses(id), holders(id), statusOf(id).state === "asks" && question(id)]; })]);
    if (list.dataset.sig === sig) return;
    list.dataset.sig = sig;
    var focused = list.contains(document.activeElement) && document.activeElement.dataset.id, top = list.scrollTop, body = el("div", { class: "cv-inner" });
    if (!earlier) body.appendChild(el("button", { type: "button", class: "cv-more", text: "Add a part", onclick: function () {
      var p = free("part"), id = addPart({ x: p.x, y: p.y });
      pick(id, "about");
      setTimeout(function () { var name = form.querySelector('[data-key="name"]'); if (name) name.focus(); }, 30);
    } }));
    PARTS_OF.forEach(function (group) {
      if (!by[group[0]]) return;
      body.appendChild(el("h2", {}, [document.createTextNode(group[1] + " "), el("span", { text: String(by[group[0]].length) })]));
      body.appendChild(el("ul", {}, by[group[0]].map(function (id) { return item(id, near, question(id)); })));
    });
    if (alone.length) {
      body.appendChild(el("h2", { text: "Notes" }));
      body.appendChild(el("ul", {}, alone.map(function (n) { return el("li", {}, [quote(n)]); })));
    }
    list.textContent = "";
    list.appendChild(body);
    list.scrollTop = top;
    if (focused) { var again = [].filter.call(list.querySelectorAll("button[data-id]"), function (b) { return b.dataset.id === focused; })[0]; if (again) again.focus({ preventScroll: true }); }
  }
  function item(id, near, ask) {
    var part = doc.parts[id], now = statusOf(id), kind = KINDS[part.kind], used = uses(id), who = holders(id), face = faceOf(part), given = stacksOf(part), mark = shape(part.kind, kind[1], kind[2], part.seed || 1);
    var svg = sv("svg", { viewBox: "-8 -8 " + (kind[1] + 16) + " " + (kind[2] + 16), "aria-hidden": "true" });
    svg.appendChild(sv("path", { d: now.real || now.state === "ready" ? mark.out + mark.extra : mark.one }));
    var button = el("button", { type: "button", class: "cv-item", "data-id": id, "data-state": now.state, "aria-pressed": String(sel.indexOf(id) >= 0), onclick: function (event) {
      if (earlier) return;
      pick(id);
      // By the keys: on into the panel. Esc comes back.
      if (!event.detail) setTimeout(function () { var title = head.querySelector("h2"); if (title) { title.tabIndex = -1; title.focus(); } }, 30);
    } }, [face ? el("img", { class: "cv-thumb", src: fileURL(face), alt: "" }) : svg, el("span", { class: "cv-in" }, [
      el("b", { text: part.name || "No name yet" }), el("span", { class: "cv-sort", text: (material(id) ? "Not a part yet" : kind[0]) + (part.path ? " · " + part.path : "") + (given.length ? " · " + (given.length === 1 ? stackName(given[0]) : given.length + " files") : "") + (who.length ? " · " + hi.andList(who) + (who.length === 1 ? " looks at it" : " look at it") : "") }),
      part.brief ? el("span", { class: "cv-does", text: short(part.brief, 160) }) : null,
      used.length ? el("span", { class: "cv-sort", text: "Uses " + hi.andList(used.map(nameOf)) }) : null]),
      now.words && now.words !== "In the app" ? el("span", { class: "cv-is" + (now.state === "asks" || now.trouble || now.lacks || now.failed ? " bad" : ""), text: now.words }) : null]);
    var row = el("li", { class: now.real || now.state === "ready" ? "real" : "" }, [button]);
    if (now.state === "asks" && ask) row.appendChild(askCard(now.space, id, ask, null));
    Object.keys(near).forEach(function (n) { if (near[n] === id && doc.notes[n].text) row.appendChild(quote(n)); });
    return row;
  }
  function quote(n) {
    return el("div", { class: "cv-quote" }, [el("p", { text: doc.notes[n].text }), earlier ? null : el("button", { type: "button", class: "icon", text: "✕", title: "Delete the note", "aria-label": "Delete the note: " + short(doc.notes[n].text, 60), onclick: function () { change([{ op: "rm", on: "notes", id: n }]); } })]);
  }
  // tellNews says to a screen reader what a part became, when that is for
  // a person to know.
  var known = null;
  function tellNews() {
    if (earlier) return;
    var now = {}, words = [];
    Object.keys(doc.parts).forEach(function (id) {
      var is = statusOf(id);
      now[id] = is.failed ? "failed" : is.state;
      if (known && known[id] && known[id] !== now[id] && ["asks", "ready", "stage", "live", "failed", "idle"].indexOf(now[id]) >= 0) words.push(nameOf(id) + ": " + is.words);
    });
    known = now;
    if (words.length) news.textContent = words.join(". ");
  }

  // ---- the board as it was at each release, and whether it is still true
  function drawMenu() {
    var state = hi.state() || {}, has = Object.keys(doc.parts).length > 0 && (((state.status || {}).production || 0) > 0 || (state.changes || []).length > 0);
    clock.hidden = !earlier && !boards.length && !has;
    if (clock.hidden) menu.hidden = true;
    menuButton.setAttribute("aria-expanded", String(!menu.hidden));
    var artist = planner(), working = !!artist && artist.status === "working", sig = JSON.stringify([menu.hidden, boards, has, working, earlier && earlier.version]);
    if (menu.dataset.sig === sig) return;
    menu.dataset.sig = sig;
    menu.textContent = "";
    if (menu.hidden) return;
    if (has || earlier) {
      var check = el("button", { type: "button", class: "cv-check-it", onclick: checkBoard }, [el("b", { text: "Is the board still true?" }), el("span", { text: working ? "The agent that draws is busy now." : "An agent compares it with the app, and puts it right. One Undo takes that back." })]);
      check.disabled = working || !!earlier;
      menu.appendChild(check);
    }
    if (!boards.length) { menu.appendChild(el("p", { text: "hi keeps a copy of the board at each release, from the next one on." })); return; }
    menu.appendChild(el("p", { text: "The board as it was at:" }));
    menu.appendChild(el("ul", {}, [el("li", {}, [el("button", { type: "button", text: "Now", "aria-current": earlier ? null : "true", onclick: lookNow })])].concat(boards.map(function (v) {
      return el("li", {}, [el("button", { type: "button", text: "v" + v, "aria-current": earlier && earlier.version === v ? "true" : null, onclick: function () { lookAt(v); } })]);
    }))));
  }
  function checkBoard() {
    menu.hidden = true;
    turn++;
    toast("An agent compares the board with the app.");
    api("POST", "canvas/sketch", { check: true, agent: agentPick.value || "claude" }).then(settle).catch(function (error) { toast(error.message); });
    drawMenu();
  }
  // lookAt shows the board of a release, to look at only. Today's is kept
  // aside, and nothing is asked of hi or sent to it meanwhile.
  function lookAt(version) {
    if (flying || outbox.length) { save(); setTimeout(function () { if (!unsaved) lookAt(version); }, 400); return; }
    api("GET", "canvas/at?v=" + version).then(function (answer) {
      if (flying || outbox.length) return;
      if (!earlier) {
        leave();
        stopCamera();
        pick([]);
        earlier = { doc: doc, live: live, runs: runs, missing: missing, waits: waits, view: view };
      }
      earlier.version = answer.version;
      doc = answer.canvas;
      live = answer.live || {};
      runs = {};
      missing = {};
      waits = {};
      root.classList.add("cv-looks");
      menu.hidden = true;
      pastBar.textContent = "";
      var i = boards.indexOf(version), when = answer.at ? new Date(answer.at).toLocaleDateString(undefined, { day: "numeric", month: "long", year: "numeric" }) : "";
      function go(to, words) { return to ? el("button", { type: "button", text: words, onclick: function () { lookAt(to); } }) : null; }
      pastBar.appendChild(el("p", {}, [el("b", { text: "The board at v" + version }), when ? el("span", { text: when }) : null]));
      [go(boards[i + 1], "‹ v" + boards[i + 1]), go(boards[i - 1], "v" + boards[i - 1] + " ›")].forEach(function (b) { if (b) pastBar.appendChild(b); });
      pastBar.appendChild(el("button", { type: "button", class: "primary", text: "Back to now", onclick: lookNow }));
      draw();
      fit();
    }).catch(function (error) { toast(error.message); });
  }
  function lookNow() {
    menu.hidden = true;
    if (!earlier) { drawMenu(); return; }
    var was = earlier;
    earlier = null;
    doc = was.doc;
    live = was.live;
    runs = was.runs;
    missing = was.missing;
    waits = was.waits;
    root.classList.remove("cv-looks");
    draw();
    glide(was.view);
    load();
  }

  // ---- not on the board: open tasks and work that belong to no part
  function drawTray() {
    var tasks = hi.openTickets().filter(function (t) { return !F.partOf[t.number]; }).sort(function (a, b) { return b.number - a.number; });
    var branches = {};
    Object.keys(doc.parts).forEach(function (id) { if (doc.parts[id].branch) branches[doc.parts[id].branch] = true; });
    var spaces = hi.spaces().filter(function (s) { return hi.takesTasks(s) && !branches[s.branch] && (s.agent || s.ahead > 0) && !(F.todo[s.id] || []).concat(F.done[s.id] || []).length; });
    // An app that has a version, and nothing of it on the board.
    var undrawn = !empty() && ((hi.state() || {}).status || {}).production > 0 && !Object.keys(doc.parts).some(function (id) { return statusOf(id).real; });
    var n = tasks.length + spaces.length + (undrawn ? 1 : 0);
    loose.hidden = !n;
    if (!n) tray.hidden = true;
    setText(trayButton, "Not on the board (" + n + ")");
    trayButton.setAttribute("aria-expanded", String(!tray.hidden));
    var sig = JSON.stringify([tray.hidden, undrawn, tasks.map(function (t) { return [t.number, t.title]; }), spaces.map(function (s) { return [s.id, hi.workName(s)]; })]);
    if (tray.dataset.sig === sig || tray.hidden) { if (tray.hidden) tray.dataset.sig = ""; return; }
    tray.dataset.sig = sig;
    tray.textContent = "";
    if (tasks.length) tray.appendChild(el("p", { text: "Drag a task onto the board, or onto the part it belongs to." }));
    tray.appendChild(el("ul", {}, (undrawn ? [el("li", {}, [el("span", { text: "What the app has already" }), el("button", { type: "button", text: "Draw it", title: "An agent draws it, from the app's map and its code", onclick: function () { tray.hidden = true; drawApp(); } })])] : []).concat(tasks.map(function (t) {
      var item = el("li", {}, [el("span", { text: "#" + t.number + " " + t.title, title: t.title }), el("button", { type: "button", text: "Open", onclick: function () { hi.openTicket(t.number); } }), el("button", { type: "button", text: "Put here", title: "Make a part of it", onclick: function () { putTask(t, null); } })]);
      drag(item, t);
      return item;
    }), spaces.map(function (s) {
      return el("li", {}, [el("span", { text: hi.workName(s) }), el("button", { type: "button", text: "Open", onclick: function () { tray.hidden = true; pick([]); bare = { id: s.id }; draw(); } })]);
    }))));
  }
  function putTask(ticket, where, onto) {
    var sent = ((hi.tickets() || {}).sent || {})[ticket.number] || "", id = onto;
    if (!onto) {
      var p = where ? { x: Math.round(where.x - KINDS.part[1] / 2), y: Math.round(where.y - 30) } : free("part");
      id = addPart({ x: p.x, y: p.y, name: ticket.title });
    }
    change([{ op: "task", id: id, n: ticket.number, branch: sent }], { quiet: true });
    pick(id, "about");
  }
  function drag(item, ticket) {
    item.addEventListener("pointerdown", function (event) {
      if (event.button || event.target.closest("button")) return;
      event.preventDefault();
      var ghost = null, x = event.clientX, y = event.clientY;
      item.setPointerCapture(event.pointerId);
      function move(e) {
        if (!ghost && Math.hypot(e.clientX - x, e.clientY - y) < 5) return;
        if (!ghost) document.body.appendChild(ghost = el("div", { id: "cv-ghost", class: "cv", text: ticket.title }));
        ghost.style.left = e.clientX + 6 + "px";
        ghost.style.top = e.clientY + 6 + "px";
        over(under(e));
      }
      function end(e) {
        item.removeEventListener("pointermove", move);
        item.removeEventListener("pointerup", end);
        item.removeEventListener("pointercancel", end);
        over(null);
        if (!ghost) return;
        ghost.remove();
        var onto = under(e), there = document.elementFromPoint(e.clientX, e.clientY);
        if (e.type === "pointerup" && there && there.closest("#cv-board")) putTask(ticket, point(e), onto && onto.dataset.id);
      }
      item.addEventListener("pointermove", move);
      item.addEventListener("pointerup", end);
      item.addEventListener("pointercancel", end);
    });
  }

  // ---- what dev.js tells and asks
  document.addEventListener("visibilitychange", function () { if (document.hidden && shownNow) save(); });
  window.hiCanvas = {
    show: function () {
      shownNow = true;
      sent = "";
      document.body.classList.add("canvas-on");
      place();
      load();
      draw();
    },
    hide: function () {
      lookNow();
      leave();
      stopCamera();
      shownNow = false;
      hi.point(null);
      peers = {};
      away = {};
      save();
      release();
      ["canvas-on", "cv-open", "cv-form", "cv-wide"].forEach(function (c) { document.body.classList.remove(c); });
    },
    // heard: state and tickets, after dev.js asked for them; view, when it
    // shows a file or the terminal; chat, when the person opens a piece of
    // work somewhere else on the page (Needs you, Workspaces, a link).
    heard: function (what, value) {
      if (!shownNow) return;
      if (what === "people") { hearPeople(value); return; }
      if (what === "state") { load(); draw(); askNamed(); askThem(); return; }
      if (what === "chat") {
        if (mine) return;
        lookNow();
        if (!loaded || !F) return;
        F = facts();
        var id = value && F.partOf[(F.todo[value] || F.done[value] || [])[0]];
        if (id) { pick(id, "chat"); return; }
        sel = [];
        bare = value ? { id: value } : { fresh: true };
      }
      draw();
    },
    // about is added to a message to an agent that builds several parts:
    // which one was picked.
    about: function (space) {
      var id = sel.length === 1 && doc.parts[sel[0]] ? sel[0] : "";
      if (!id || !F) return "";
      var there = spaceOf(id), task = statusOf(id).task;
      if (!there || there.id !== space || !shared(id, there)) return "";
      return "\n\n(I wrote this at the part “" + nameOf(id) + "” on the board" + (task ? ", task #" + task : "") + ".)";
    },
  };
})();
