// Who's on this page: the admin page's admins, or an app's dev page's
// owners and developers. Each window holds a WebSocket to the page; the
// top bar's #presence shows a quiet pill a person, a dot in their colour
// while they're here, with how many windows they have open, greyed when none of them had
// a key, a click, or a scroll in a few minutes. The page calls
// hiPresence.start() once it's signed in. On the dev page's board (Canvas)
// the same socket says where each person is, and that the board changed:
// point() tells it, and heard, which the page sets, is told.
(function () {
  "use strict";
  var IDLE_AFTER = 3 * 60 * 1000;
  var where = null; // on the board; null while it isn't shown
  var socket = null, started = false, retry = 0, wait = 1000, idle = false, lastInput = Date.now();
  // The colours presence.go gives people, and the ones it gave who is
  // here now, so a name elsewhere on the page has the same colour.
  var COLORS = ["#e5484d", "#3e9bff", "#46a758", "#f5a623", "#a66cff", "#ec5fb0", "#12b5a5"];
  var here = {};
  function colorOf(name) {
    var key = String(name || "").toLowerCase();
    if (here[key]) return here[key];
    var h = 0;
    for (var i = 0; i < key.length; i++) h = (h * 31 + key.charCodeAt(i)) >>> 0;
    return COLORS[h % COLORS.length];
  }

  function box() { return document.getElementById("presence"); }

  function render(people) {
    var el = box();
    if (!el) return;
    el.textContent = "";
    here = {};
    people.forEach(function (p) { here[String(p.name || "").toLowerCase()] = p.color; });
    var shown = people.slice(0, 6);
    shown.forEach(function (p) {
      var pill = document.createElement("span");
      pill.className = "presence-pill" + (p.idle ? " idle" : "") + (p.you ? " you" : "");
      pill.style.setProperty("--who", p.color); // the dot, and a faint tint (dev.css)
      pill.title = p.name + (p.you ? " (you)" : "") + " · " + p.tabs + (p.tabs === 1 ? " window" : " windows") + (p.idle ? " · idle for a few minutes" : "");
      var name = document.createElement("span");
      name.className = "presence-name";
      name.textContent = p.name;
      pill.appendChild(name);
      if (p.tabs > 1) {
        var count = document.createElement("span");
        count.className = "presence-count";
        count.textContent = String(p.tabs);
        pill.appendChild(count);
      }
      el.appendChild(pill);
    });
    if (people.length > shown.length) {
      var more = document.createElement("span");
      more.className = "presence-more muted small";
      more.textContent = "+" + (people.length - shown.length);
      more.title = people.slice(shown.length).map(function (p) { return p.name; }).join(", ");
      el.appendChild(more);
    }
    el.hidden = !people.length;
  }

  // An idle window says how long it was without input, so its time in
  // use (hi's face time, presence.go) leaves that out.
  function send() {
    if (socket && socket.readyState === 1) socket.send(JSON.stringify(idle ? { idle: true, quiet: document.hidden ? 0 : Date.now() - lastInput } : { idle: false }));
  }

  function point(at) {
    where = at;
    if (socket && socket.readyState === 1) socket.send(JSON.stringify({ at: at }));
  }

  function connect() {
    clearTimeout(retry);
    if (socket && socket.readyState <= 1) return;
    var url = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + location.pathname.replace(/[^/]*$/, "") + "api/presence";
    var opened = socket = new WebSocket(url);
    opened.onopen = function () { wait = 1000; if (document.hidden) idle = true; send(); if (where) point(where); };
    opened.onmessage = function (event) {
      var data;
      try { data = JSON.parse(event.data); } catch (e) { return; /* not ours */ }
      if (data.people) render(data.people);
      if (data.board && window.hiPresence.heard) window.hiPresence.heard(data.board);
    };
    opened.onclose = function () {
      if (opened !== socket) return;
      render([]);
      if (window.hiPresence.heard) window.hiPresence.heard(null);
      retry = setTimeout(connect, wait);
      wait = Math.min(wait * 2, 30000);
    };
  }

  // Input marks the window active at once; a check every 15 s marks it
  // idle after IDLE_AFTER without any. A hidden window is idle at once.
  function input() {
    lastInput = Date.now();
    if (idle) { idle = false; send(); }
  }
  document.addEventListener("visibilitychange", function () {
    if (document.hidden) { if (!idle) { idle = true; send(); } }
    else input();
  });
  ["pointerdown", "keydown", "wheel", "touchstart", "focus"].forEach(function (kind) {
    window.addEventListener(kind, input, { passive: true, capture: true });
  });
  var moved = 0;
  window.addEventListener("pointermove", function () {
    if (Date.now() - moved > 5000) { moved = Date.now(); input(); }
  }, { passive: true });
  setInterval(function () {
    var now = document.hidden || Date.now() - lastInput > IDLE_AFTER;
    if (now !== idle) { idle = now; send(); }
  }, 15000);
  // A window that's closed says so at once; the server would also notice
  // when it stops answering pings.
  window.addEventListener("pagehide", function () { if (socket) socket.close(); });
  window.addEventListener("pageshow", function (event) { if (event.persisted && started) connect(); });

  window.hiPresence = {
    colorOf: colorOf,
    point: point,
    heard: null,
    start: function () { if (!started) { started = true; connect(); } },
    stop: function () { started = false; clearTimeout(retry); var s = socket; socket = null; if (s) s.close(); render([]); },
  };
})();
