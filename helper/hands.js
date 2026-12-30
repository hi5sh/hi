// The voice's eyes and hands in an app's page (docs/specs/approved/hi_live.md,
// "The voice uses the app"). helper.js loads this the first time the
// voice asks for something, and passes on what hi's page around the app asks:
// nobody else can. It reaches this page and nothing around it, so hi's own
// buttons are never within reach.
//
// Each part of the page that can be used has a number, as p7, which it keeps
// as long as it is there. USES, which hi puts before this, is whether the
// page may be used, or only read.

export function hands({ host, mount, parentOf }) {
  const tidy = (text, most = 1e9) => { text = String(text ?? "").replace(/\s+/g, " ").trim(); return text.length > most ? text.slice(0, most - 1).trim() + "…" : text; };
  const quote = (text, most = 80) => "«" + tidy(text, most) + "»";
  const FIELDS = /^(INPUT|TEXTAREA|SELECT)$/, SKIPS = /^(SCRIPT|STYLE|NOSCRIPT|TEMPLATE|OPTION|DATALIST)$/;
  const onPress = 'a[href], button, input, select, textarea, summary, [contenteditable=""], [contenteditable="true"], [role="button"], [role="link"], [role="checkbox"], [role="switch"], [role="menuitem"], [role="option"], [role="tab"]';
  const real = (ms) => new Promise((done) => setTimeout(done, ms));

  // ---------------------------------------------------------------------
  // what is on the page

  const numbers = new WeakMap(), byNumber = new Map();
  let highest = 0;
  function numberOf(el, key) {
    let n = numbers.get(el);
    if (!n) { numbers.set(el, n = ++highest); byNumber.set(n, {}); }
    Object.assign(byNumber.get(n), { el: new WeakRef(el), key, alone: true });
    return n;
  }

  // The nodes as they are drawn: through open shadow roots and their slots.
  function drawn(node) {
    if (node.shadowRoot) return node.shadowRoot.childNodes;
    if (node.tagName === "SLOT") { const given = node.assignedNodes({ flatten: true }); if (given.length) return given; }
    return node.childNodes;
  }
  const visible = (el) => el.checkVisibility ? el.checkVisibility({ opacityProperty: true, visibilityProperty: true, checkOpacity: true, checkVisibilityCSS: true }) : el.getClientRects().length > 0;
  // A box that is ticked is often drawn by something else, over a field that
  // can't be seen itself.
  const shown = (el) => visible(el) || el.tagName === "INPUT" && /^(checkbox|radio|file|range)$/.test(el.type) && el.offsetWidth > 7 && !!parentOf(el) && visible(parentOf(el));
  const secret = (el) => el.tagName === "INPUT" && (el.type === "password" || /\bcc-|one-time-code|(new|current)-password/.test(el.autocomplete || ""));

  // ownWords are an element's words without what is in the fields in it.
  function ownWords(el) {
    let text = "";
    (function walk(node) {
      for (const child of drawn(node)) {
        if (child.nodeType === 3) text += child.data;
        else if (child.nodeType === 1 && !FIELDS.test(child.tagName) && !SKIPS.test(child.tagName)) { walk(child); text += " "; }
      }
    })(el);
    return tidy(text);
  }
  function wordsBefore(el) { // what stands right before a field without a name
    for (let node = el, up = 0; node && up < 3; node = parentOf(node), up++) {
      for (let before = node.previousSibling, back = 0; before && back < 3; before = before.previousSibling, back++) {
        if (before.nodeType === 1 && (before.matches(onPress) || before.querySelector(onPress))) return ""; // those words are another part's
        const text = before.nodeType === 3 ? tidy(before.data) : before.nodeType === 1 && !SKIPS.test(before.tagName) && before.getAttribute("aria-hidden") !== "true" ? ownWords(before) : "";
        if (text) return text.length > 80 ? "" : text;
      }
    }
    return "";
  }
  function iconOf(el) { // a button that is only a picture
    const icon = el.querySelector?.("svg, i, [data-icon], img");
    if (!icon) return "";
    const from = icon.getAttribute("data-icon") || icon.querySelector?.("use")?.getAttribute("href")?.split("#").pop() || /(?:lucide|icon|fa|bi|ti)-([a-z][a-z0-9-]+)/.exec(icon.getAttribute("class") || "")?.[1] || (icon.getAttribute("src") || "").split("/").pop()?.replace(/\.\w+$/, "");
    return from ? "picture " + from : "";
  }
  function nameOf(el) {
    const root = el.getRootNode(), attr = (name) => tidy(el.getAttribute(name));
    const by = attr("aria-labelledby").split(" ").map((id) => id && root.getElementById?.(id) ? ownWords(root.getElementById(id)) : "").join(" ").trim();
    if (by || attr("aria-label")) return by || attr("aria-label");
    const label = el.labels?.[0] ? ownWords(el.labels[0]) : "", inner = tidy(el.innerText);
    if (FIELDS.test(el.tagName) || el.isContentEditable) {
      if (/^(submit|button|reset)$/.test(el.type)) return tidy(el.value) || (el.type === "reset" ? "Reset" : "Submit");
      return label || attr("placeholder") || attr("data-placeholder") || attr("title") || (el.isContentEditable && el.parentElement?.getAttribute("aria-label")) || wordsBefore(el) || attr("name") || attr("id");
    }
    if (label && /^(checkbox|switch|radio|combobox)$/.test(attr("role"))) return label;
    return inner || label || tidy(el.querySelector?.("img[alt], svg title, [aria-label]")?.getAttribute?.("alt") || el.querySelector?.("svg title")?.textContent || el.querySelector?.("[aria-label]")?.getAttribute("aria-label")) || attr("title") || attr("alt") || iconOf(el) || attr("data-testid") || attr("id");
  }

  const ROLES = { button: "button", link: "link", tab: "tab", menuitem: "choice", menuitemcheckbox: "choice", menuitemradio: "choice", option: "choice", checkbox: "checkbox", switch: "switch", radio: "choice", slider: "slider", combobox: "list", textbox: "field", searchbox: "field", spinbutton: "field", treeitem: "row" };
  function kindOf(el, style) {
    const role = ROLES[el.getAttribute("role")];
    switch (el.tagName) {
      case "INPUT": return el.type === "hidden" ? "" : { checkbox: role || "checkbox", radio: "choice", range: "slider", submit: "button", button: "button", reset: "button", image: "button", file: "file field" }[el.type] || "field";
      case "TEXTAREA": return "field";
      case "SELECT": return "list";
      case "BUTTON": case "SUMMARY": return role || "button";
      case "CANVAS": return "drawing";
      case "VIDEO": case "AUDIO": return "player";
      case "LABEL": { const of = el.control; return of && !shown(of) && of.type !== "hidden" ? kindOf(of) : ""; } // it stands for a field that isn't seen
      case "A": if (el.href) return role || "link";
    }
    if (role) return role;
    if (el.isContentEditable && !parentOf(el)?.isContentEditable) return "field";
    if (el.draggable === true && !/^(IMG|A)$/.test(el.tagName)) return "part";
    const points = style.cursor === "pointer" && !!parentOf(el) && getComputedStyle(parentOf(el)).cursor !== "pointer" && !el.closest("label");
    if (!points && !(el.onclick || el._vei?.onClick || el.__click)) return "";
    // Something large, or that only passes on what is pressed in it, is no
    // part of its own.
    return el.offsetWidth * el.offsetHeight > innerWidth * innerHeight * .4 || el.querySelector(onPress) && (!points || !ownWords(el)) ? "" : "part";
  }
  function stateOf(el, kind) {
    const says = [], attr = (name) => el.getAttribute(name);
    const box = el.tagName === "LABEL" && el.control || el;
    if (/checkbox|switch/.test(kind) || box.type === "radio") says.push(box.checked ?? attr("aria-checked") === "true" ? "on" : "off");
    else if ([attr("aria-selected"), attr("aria-pressed"), attr("aria-checked")].includes("true") || attr("aria-current") && attr("aria-current") !== "false") says.push("chosen");
    if (attr("aria-expanded") === "true" || el.tagName === "SUMMARY" && el.parentElement?.open) says.push("open");
    if (box.disabled || attr("aria-disabled") === "true" || el.matches(":disabled")) says.push("switched off");
    if (attr("aria-invalid") === "true") says.push("marked as wrong");
    if (el.tagName === "VIDEO" || el.tagName === "AUDIO") says.push(el.paused ? "paused" : "playing");
    if (el.draggable === true && !/^(IMG|A)$/.test(el.tagName) || /drag|sort/i.test(attr("aria-roledescription") || "")) says.push("can be dragged");
    return says.map((one) => ", " + one).join("");
  }
  function valueOf(el, kind) {
    if (el.tagName === "SELECT") {
      const all = [...el.options].map((one) => tidy(one.text)), some = all.slice(0, 12).join(", ");
      return ": " + ([...el.selectedOptions].map((one) => tidy(one.text)).join(", ") || "nothing") + " (its choices: " + tidy(some, 240) + (all.length > 12 ? " and " + (all.length - 12) + " more" : "") + ")";
    }
    if (kind === "file field") return ": " + ([...el.files || []].map((file) => file.name).join(", ") || "no file");
    if (kind === "list") return tidy(el.innerText) ? ": " + tidy(el.innerText, 80) : "";
    if (/^(field|slider)$/.test(kind)) {
      const value = tidy(el.value ?? el.getAttribute("aria-valuetext") ?? el.getAttribute("aria-valuenow") ?? el.innerText, 300);
      return value ? ": " + value : ", empty";
    }
    return "";
  }

  // look reads the whole page, piece by piece: its words, and its parts.
  // What is cut away, as in a closed fold, isn't there; what can be scrolled
  // to is, out of view.
  function look() {
    const pieces = [], range = document.createRange(), clips = new Map(), none = { l: -1e9, t: -1e9, r: 1e9, b: 1e9 };
    const all = { l: 0, t: 0, r: innerWidth, b: innerHeight };
    function clipOf(el) {
      if (!el || el === document.body || el === document.documentElement) return { hard: none, view: all };
      let clip = clips.get(el);
      if (clip) return clip;
      const style = getComputedStyle(el), up = style.position === "fixed" ? null : style.position === "absolute" ? el.offsetParent || parentOf(el) : parentOf(el);
      clip = clipOf(up);
      if (style.overflowX !== "visible" || style.overflowY !== "visible") {
        const r = el.getBoundingClientRect(), cut = (of, x, y) => ({ l: x ? Math.max(of.l, r.left) : of.l, r: x ? Math.min(of.r, r.right) : of.r, t: y ? Math.max(of.t, r.top) : of.t, b: y ? Math.min(of.b, r.bottom) : of.b });
        const hard = (way) => way === "hidden" || way === "clip";
        clip = { hard: cut(clip.hard, hard(style.overflowX), hard(style.overflowY)), view: cut(clip.view, style.overflowX !== "visible", style.overflowY !== "visible") };
      }
      clips.set(el, clip);
      return clip;
    }
    const meets = (r, c) => r.right > c.l && r.left < c.r && r.bottom > c.t && r.top < c.b && Math.min(r.right, c.r) - Math.max(r.left, c.l) > 1 && Math.min(r.bottom, c.b) - Math.max(r.top, c.t) > 1;
    function add(el, box, key, kind) {
      if (!box.width || !box.height) return;
      const clip = clipOf(el);
      if (!meets(box, clip.hard)) return;
      pieces.push({ el, key, kind, text: kind ? "[p" + numberOf(el, key) + " " + key + "]" : key, top: box.top, bottom: box.bottom, left: box.left, right: box.right, inView: meets(box, clip.view) });
    }
    (function walk(node, within, named) { // named: these words are a field's name, and told with it
      for (const child of drawn(node)) {
        if (pieces.length > 5000) return;
        if (child.nodeType === 3) {
          const text = tidy(child.data, 500), el = child.parentElement || within;
          if (!text || named || !visible(el)) continue;
          range.selectNodeContents(child);
          add(el, range.getBoundingClientRect(), text, "");
          continue;
        }
        if (child.nodeType !== 1 || child === host || SKIPS.test(child.tagName)) continue;
        const style = getComputedStyle(child);
        if (style.display === "none") continue;
        if (child.tagName === "IFRAME") { if (visible(child)) add(child, child.getBoundingClientRect(), "a page of another place is in here" + (child.title ? ", " + quote(child.title) : ""), ""); continue; }
        const kind = kindOf(child, style), field = FIELDS.test(child.tagName);
        if (kind && !secret(child) && (kind === "part" ? visible(child) : shown(child))) {
          const box = child.getBoundingClientRect(), words = field ? "" : tidy(child.innerText);
          // What holds a lot, or other parts, is marked and then read.
          if (!field && kind !== "field" && (words.length > 100 || child.querySelector(onPress))) add(child, box, kind + stateOf(child, kind) + ", with:", kind);
          else { add(child, box, kind + " " + quote(nameOf(child), 100) + stateOf(child, kind) + valueOf(child, kind), kind); continue; }
        } else if (field) {
          if (secret(child) && visible(child)) add(child, child.getBoundingClientRect(), "a field for a password or a card, " + quote(nameOf(child)) + ": the person's to fill in", "");
          continue;
        }
        if (child.tagName !== "svg") walk(child, child, named || child.tagName === "LABEL" && !!child.control && shown(child.control) && !secret(child.control));
      }
    })(document.body, document.body, false);
    // A part that is drawn anew is known again by its words, if it was the
    // only one with them.
    const same = new Map();
    for (const one of pieces) if (one.kind) { const other = same.get(one.key); if (other) byNumber.get(numbers.get(one.el)).alone = byNumber.get(numbers.get(other.el)).alone = false; else same.set(one.key, one); }
    return pieces;
  }
  // inLines puts pieces beside each other in one line, as in a table's row.
  function inLines(pieces, most) {
    const lines = [];
    let line = null, size = 0;
    for (const piece of pieces) {
      const middle = (piece.top + piece.bottom) / 2;
      if (line && middle > line.top && middle < line.bottom) line.text += " | " + piece.text;
      else lines.push(line = { text: piece.text, top: piece.top, bottom: / with:\]$/.test(piece.text) ? piece.top : piece.bottom });
      if ((size += piece.text.length + 3) > most) { line.text += " …"; break; }
    }
    return lines.map((one) => one.text).join("\n");
  }
  const address = () => tidy(location.pathname + location.search + location.hash, 200);

  // seen is what is in view, and which parts are elsewhere on the page.
  function seen(pieces, most = 6000) {
    const out = inLines(pieces.filter((one) => one.inView), most) || "nothing with words";
    const rest = pieces.filter((one) => one.kind && !one.inView);
    let more = "";
    for (const one of rest.slice(0, 15)) if (more.length < 700) more += (more ? ", " : "") + one.text;
    return out + (rest.length ? "\nOut of view, to scroll to: " + more + (rest.length > 15 ? " and " + (rest.length - 15) + " more" : "") : "");
  }
  const read = () => ({ url: location.href, title: document.title, text: seen(look()) });

  // ---------------------------------------------------------------------
  // which part is meant: its number, or its words

  const plain = (text) => tidy(text).toLowerCase().normalize("NFKD").replace(/[\u0300-\u036f]/g, "").replace(/[^\p{L}\p{N}]+/gu, " ").trim();
  function fits(name, said) {
    if (!name || !said) return 0;
    if (name === said) return 100;
    if (said.length < 3) return (" " + name + " ").includes(" " + said + " ") ? 45 : 0;
    if ((" " + name + " ").includes(" " + said + " ")) return name.startsWith(said) ? 80 : 70;
    if (name.length > 2 && (" " + said + " ").includes(" " + name + " ")) return 55 + 10 * name.length / said.length;
    if (said.length > 3 && name.includes(said)) return 50;
    const words = said.split(" "), has = new Set(name.split(" ")), shared = words.filter((word) => has.has(word)).length;
    return shared * 2 > words.length ? 40 * shared / words.length : 0;
  }
  const modalOf = (el) => { for (let node = el; node; node = parentOf(node)) if (node.getAttribute?.("aria-modal") === "true" || node.tagName === "DIALOG" && node.open) return node; return null; };
  // near says where a part is, when several have the same name.
  function near(el) {
    const own = plain(el.innerText || nameOf(el));
    for (let node = parentOf(el), up = 0; node && up < 5 && node !== document.body; node = parentOf(node), up++) {
      const words = ownWords(node);
      if (plain(words).length > own.length + 2) return " by " + quote(words, 60);
    }
    return "";
  }
  function find(said, pieces, forWhat) {
    said = String(said ?? "").trim();
    const number = /^\[?\s*p\s?(\d+)\b/i.exec(said);
    if (number) {
      const was = byNumber.get(Number(number[1])), el = was?.el.deref();
      if (el?.isConnected) return { el, piece: pieces.find((one) => one.el === el && one.kind) || null };
      // The page may have drawn the same part anew.
      const same = was?.alone ? pieces.filter((one) => one.kind && one.key === was.key) : [];
      if (same.length === 1) return { el: same[0].el, piece: same[0] };
      throw new Error("p" + number[1] + " isn't on the page any more. " + whatIs(pieces));
    }
    const words = plain(said), without = plain(said.replace(/\b(button|field|link|tab|checkbox|list|menu|icon|the)\b/gi, " "));
    if (!words) throw new Error("say which part of the page, by its number or its words");
    const from = pieces.some((one) => modalOf(one.el)), scored = [];
    for (const piece of pieces) {
      if (!piece.kind) continue;
      // By its name, or not as well by its other words, and what is in it.
      const names = [nameOf(piece.el), piece.el.placeholder, piece.el.title, piece.el.name, tidy(piece.el.value ?? piece.el.innerText, 200)].map(plain);
      const best = Math.max(...names.map((name, i) => Math.max(fits(name, words), without && without !== words ? fits(name, without) - 2 : 0) * (i > 1 ? .7 : 1)));
      if (best) scored.push({ piece, score: best + (piece.inView ? 3 : 0) + (from && modalOf(piece.el) ? 6 : 0) + (forWhat === "type" && /field|list|slider/.test(piece.kind) ? 12 : 0) });
    }
    scored.sort((a, b) => b.score - a.score);
    let top = scored.filter((one) => one.score > scored[0].score - 1);
    // One inside the other, as a button in a card, is the inner one.
    top = top.filter((one) => !top.some((other) => other !== one && one.piece.el.contains(other.piece.el)));
    // Any words on the page can be pressed too, or dropped on.
    const texts = pieces.filter((one) => !one.kind && fits(plain(one.key), words) >= 70), exact = texts.filter((one) => plain(one.key) === words);
    if (!top.length || top[0].score < 65 && texts.length || forWhat === "to" && exact.length === 1 && top[0].score < 100) {
      const some = exact.length ? exact : texts;
      if (some.length === 1 || some.length > 1 && some.every((one) => one.el === some[0].el)) return { el: some[0].el, piece: some[0] };
      if (some.length) throw new Error(quote(said) + " is " + some.length + " times on the page" + some.slice(0, 6).map((one) => ", " + quote(one.key, 40) + near(one.el)).join("") + ". Say it with more of its words");
    }
    if (!top.length) throw new Error("nothing on the page is called " + quote(said) + ". " + whatIs(pieces));
    if (top.length > 1) throw new Error(top.length + " parts fit " + quote(said) + ": " + top.slice(0, 8).map((one) => one.piece.text + near(one.piece.el)).join("; ") + ". Say which, by its number");
    return { el: top[0].piece.el, piece: top[0].piece };
  }
  function whatIs(pieces) {
    const parts = pieces.filter((one) => one.kind && one.inView), some = parts.length ? parts : pieces.filter((one) => one.kind);
    return some.length ? "There is: " + tidy(some.slice(0, 20).map((one) => one.text).join(", "), 900) : "It has no parts to use";
  }
  const called = (el, piece) => piece?.kind && !nameOf(el) && piece.kind !== "part" ? "the " + piece.kind + " with " + quote(el.value ?? el.innerText, 40) : piece?.kind ? piece.kind.replace(/^part$/, "") + (piece.kind === "part" ? "" : " ") + quote(nameOf(el) || piece.key, 60) : quote(piece?.key || nameOf(el) || el.tagName.toLowerCase(), 60);

  // ---------------------------------------------------------------------
  // what happens meanwhile: errors, calls that failed, the browser's boxes

  const during = { on: false, until: 0, errors: [], says: [], answer: "", calls: 0, moved: 0, moves: 0, taken: false };
  const busy = () => during.on || performance.now() < during.until;
  const wrong = (text) => { text = tidy(text, 260); if (busy() && text && during.errors.length < 4 && !during.errors.includes(text)) during.errors.push(text); };
  const say = (text) => { if (during.says.length < 5 && !during.says.includes(text)) during.says.push(text); };
  const path = (url) => { try { const at = new URL(url, location.href); return tidy(at.origin === location.origin ? at.pathname + at.search : at.href, 120); } catch { return tidy(url, 120); } };
  addEventListener("error", (event) => { if (event.target === window || !event.target?.tagName) wrong(event.message || event.error); }, true);
  addEventListener("unhandledrejection", (event) => wrong(event.reason?.message ? (event.reason.name || "Error") + ": " + event.reason.message : event.reason));
  addEventListener("invalid", (event) => { if (busy()) say("The browser holds the form back, at " + quote(nameOf(event.target), 50) + ": " + quote(event.target.validationMessage, 120) + "."); }, true);
  // Choosing a file needs a real press.
  addEventListener("click", (event) => { if (busy() && event.composedPath()[0]?.type === "file") say("It opens the computer's window to choose a file, which only the person can do: ask them for it."); }, true);
  for (const type of ["pointerdown", "keydown"]) addEventListener(type, (event) => { if (event.isTrusted && during.on) during.taken = true; }, true);
  const saysError = console.error;
  console.error = function (...args) { wrong(args.map((one) => one instanceof Error ? one.name + ": " + one.message : typeof one === "object" ? "" : String(one)).join(" ").replace(/%[sdioOc]/g, "")); return saysError.apply(this, args); };
  const asks = window.fetch;
  window.fetch = async function (what, how) {
    const call = (how?.method || what?.method || "GET").toUpperCase() + " " + path(what?.url || what);
    during.calls++;
    try {
      const answer = await asks.apply(this, arguments);
      if (answer.status >= 400) wrong(call + " answered " + answer.status);
      return answer;
    } catch (error) { if (error?.name !== "AbortError") wrong(call + " failed: " + error?.message); throw error; }
    finally { during.calls--; }
  };
  const opens = XMLHttpRequest.prototype.open, sends = XMLHttpRequest.prototype.send, calls = new WeakMap();
  XMLHttpRequest.prototype.open = function (method, url) { calls.set(this, String(method).toUpperCase() + " " + path(url)); return opens.apply(this, arguments); };
  XMLHttpRequest.prototype.send = function () {
    during.calls++;
    this.addEventListener("loadend", () => { during.calls--; if (this.status >= 400) wrong(calls.get(this) + " answered " + this.status); }, { once: true });
    try { return sends.apply(this, arguments); } catch (error) { during.calls--; throw error; }
  };
  // The browser's own boxes would hold the page still, and the voice with it.
  const boxes = { alert: window.alert, confirm: window.confirm, prompt: window.prompt, print: window.print, open: window.open };
  const refuses = () => /^(|cancel|no|nej|avbryt|false)$/i.test(during.answer.trim());
  window.alert = function (text) { if (!busy()) return boxes.alert.apply(window, arguments); say("The browser's box said " + quote(text, 300) + "."); };
  window.confirm = function (text) {
    if (!busy()) return boxes.confirm.apply(window, arguments);
    say("The browser's box asked " + quote(text, 300) + ", and got " + (refuses() ? during.answer ? "Cancel." : "Cancel. To say OK, do the same again with the text ok: when it deletes or sends something, first ask the person." : "OK."));
    return !refuses();
  };
  window.prompt = function (text) {
    if (!busy()) return boxes.prompt.apply(window, arguments);
    say("The browser's box asked for words, " + quote(text, 300) + ", and got " + (during.answer ? quote(during.answer) + "." : "none. To answer, do the same again with the words as text."));
    return during.answer || null;
  };
  window.print = function () { if (!busy()) return boxes.print.apply(window, arguments); say("It opens the browser's window to print, which was left closed."); };
  window.open = function (url) { if (busy() && url) say("It opens " + path(url) + " in a new tab, which you can't see" + (new URL(url, location.href).origin === location.origin ? ": use go to see it here." : ".")); return boxes.open.apply(window, arguments); };

  const watch = new MutationObserver((list) => { during.moved = performance.now(); during.moves += list.length; });
  function watchAll() {
    const how = { subtree: true, childList: true, characterData: true, attributes: true };
    watch.disconnect();
    watch.observe(document.documentElement, how);
    (function into(root) { for (const el of root.querySelectorAll("*")) if (el.shadowRoot && el !== host) { watch.observe(el.shadowRoot, how); into(el.shadowRoot); } })(document);
  }
  // still waits until the page has done what it does: nothing moves, and no
  // call is under way. What never rests, as a clock, isn't waited for.
  async function still(most = 4000, least = 400) {
    const began = performance.now();
    for (;;) {
      await real(50);
      const now = performance.now(), gone = now - began;
      if (gone > most) return;
      const plays = (document.getAnimations?.() || []).some((one) => one.playState === "running" && one.effect?.getComputedTiming().endTime !== Infinity);
      const quiet = now - Math.max(during.moved, began - 100) > 300 && !plays || gone > 1600;
      if (gone > least && quiet && during.calls <= 0) return;
    }
  }

  // ---------------------------------------------------------------------
  // the hand, as the person sees it

  let board = null, away = 0;
  const calm = matchMedia("(prefers-reduced-motion: reduce)");
  // pause is for the eye: a page nobody looks at goes on at once.
  async function pause(ms) {
    if (!document.hidden) await real(calm.matches ? Math.min(ms, 30) : ms);
    if (during.taken) throw new Error("the person took the mouse or the keyboard in the app themselves, so this stopped halfway. See with page how it stands");
  }
  function draw() {
    mount();
    if (!board) {
      board = document.createElement("div");
      board.popover = "manual";
      board.style.cssText = "position:fixed;inset:0;width:auto;height:auto;margin:0;border:0;padding:0;background:none;overflow:hidden;pointer-events:none;color:#fff";
      board.innerHTML = `<div class="on" style="position:absolute;border:2px solid #8b5cf6;border-radius:6px;background:rgb(139 92 246 / .12);opacity:0;transition:opacity .15s"></div>
        <div class="tip" style="position:absolute;font:600 12px/1.3 system-ui,sans-serif;background:#6d28d9;color:#fff;border-radius:6px;padding:3px 7px;max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;opacity:0;transition:opacity .15s"></div>
        <svg class="arrow" viewBox="0 0 24 24" width="26" height="26" style="position:absolute;left:-3px;top:-2px;opacity:0;filter:drop-shadow(0 1px 3px rgb(0 0 0 / .5))"><path d="M4 2.5 20 12l-7 1.6L9.4 20z" fill="#8b5cf6" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/></svg>`;
      host.shadowRoot.append(board);
    }
    // Over the app's own dialogs: the last one opened is on top.
    try { if (board.matches(":popover-open")) board.hidePopover(); board.showPopover(); } catch { board.style.display = "block"; }
    clearTimeout(away);
    return { on: board.querySelector(".on"), tip: board.querySelector(".tip"), arrow: board.querySelector(".arrow") };
  }
  function outline(el, words) {
    const { on, tip } = draw(), r = el.getBoundingClientRect();
    Object.assign(on.style, { left: r.left - 3 + "px", top: r.top - 3 + "px", width: r.width + 2 + "px", height: r.height + 2 + "px", opacity: 1 });
    tip.textContent = words;
    Object.assign(tip.style, { left: Math.max(4, Math.min(r.left, innerWidth - 270)) + "px", top: (r.top > 30 ? r.top - 27 : Math.min(r.bottom + 6, innerHeight - 26)) + "px", opacity: 1 });
  }
  function rest() { // it goes away by itself
    clearTimeout(away);
    away = setTimeout(() => { if (board) { for (const one of board.children) one.style.opacity = 0; away = setTimeout(() => { try { board.hidePopover(); } catch { board.style.display = "none"; } }, 200); } }, 1500);
  }

  // ---------------------------------------------------------------------
  // the hand, as the app gets it

  const hand = { x: innerWidth / 2, y: innerHeight / 2, over: null, down: false, holds: null };
  function under(x, y) {
    let el = document.elementFromPoint(x, y);
    while (el?.shadowRoot) { const inner = el.shadowRoot.elementFromPoint(x, y); if (!inner || inner === el) break; el = inner; }
    return el;
  }
  const line = (el) => { const all = []; for (let node = el; node; node = parentOf(node)) all.push(node); return all; };
  const within = (el, of) => line(el).includes(of);
  function fire(el, type, more = {}) {
    if (!el) return true;
    const goes = !/enter$|leave$/.test(type) || /^drag/.test(type), init = { bubbles: goes, cancelable: goes && !/cancel$|capture$/.test(type), composed: true, view: window, clientX: hand.x, clientY: hand.y, screenX: hand.x + screenX, screenY: hand.y + screenY, button: 0, buttons: hand.down ? 1 : 0, ...more };
    if (/^drag|^drop/.test(type)) return el.dispatchEvent(new DragEvent(type, init));
    if (/^pointer|^(got|lost)pointer|^(click|contextmenu|auxclick)$/.test(type)) return el.dispatchEvent(new PointerEvent(type, { ...init, pointerId: 1, pointerType: "mouse", isPrimary: true, pressure: hand.down ? .5 : 0, ...(/move|over|out|enter|leave/.test(type) ? { button: -1 } : {}) }));
    return el.dispatchEvent(new MouseEvent(type, init));
  }
  // An app that drags holds on to the pointer, which the browser only gives
  // it for a real one.
  const capture = Element.prototype.setPointerCapture, release = Element.prototype.releasePointerCapture, has = Element.prototype.hasPointerCapture;
  Element.prototype.setPointerCapture = function (id) { if (!hand.down || id !== 1) return capture.apply(this, arguments); if (hand.holds !== this) { hand.holds = this; fire(this, "gotpointercapture"); } };
  Element.prototype.releasePointerCapture = function (id) { if (!hand.holds || id !== 1) return release.apply(this, arguments); if (hand.holds === this) letGo(); };
  Element.prototype.hasPointerCapture = function (id) { return hand.holds && id === 1 ? hand.holds === this : has.apply(this, arguments); };
  function letGo() { const held = hand.holds; hand.holds = null; if (held) fire(held, "lostpointercapture"); }

  function hover(x, y) {
    hand.x = x; hand.y = y;
    const to = hand.holds || under(x, y) || document.documentElement, from = hand.over?.isConnected ? hand.over : null;
    if (to !== from) {
      const old = line(from), next = line(to);
      for (const kind of ["pointer", "mouse"]) {
        if (from) { fire(from, kind + "out", { relatedTarget: to }); for (const el of old) if (!next.includes(el)) fire(el, kind + "leave", { relatedTarget: to }); }
        fire(to, kind + "over", { relatedTarget: from });
        for (const el of next.slice().reverse()) if (!old.includes(el)) fire(el, kind + "enter", { relatedTarget: from });
      }
      hand.over = to;
    }
    fire(to, "pointermove"); fire(to, "mousemove");
    return to;
  }
  async function moveTo(x, y) {
    const { arrow } = draw(), far = Math.hypot(x - hand.x, y - hand.y), ms = Math.min(380, 130 + far * .4);
    if (arrow.style.opacity === "0") arrow.style.transform = `translate(${hand.x}px, ${hand.y}px)`;
    arrow.getBoundingClientRect();
    Object.assign(arrow.style, { opacity: 1, transition: `transform ${calm.matches ? 0 : ms}ms ease-in-out`, transform: `translate(${x}px, ${y}px)` });
    await pause(ms);
    return hover(x, y);
  }
  const takesKeys = 'a[href], button, input:not([type="hidden"]), select, textarea, summary, [tabindex], [contenteditable=""], [contenteditable="true"], audio[controls], video[controls]';
  function focusFrom(el) {
    const to = line(el).find((one) => one.matches?.(takesKeys) && !one.disabled);
    if (to) { if (deep() !== to) to.focus({ preventScroll: true }); } else if (deep() !== document.body) deep()?.blur?.();
  }
  function deep() { let el = document.activeElement; while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement; return el; }
  function down(more) {
    hand.down = true;
    const at = under(hand.x, hand.y), mouse = fire(at, "pointerdown", more), kept = mouse && fire(at, "mousedown", more);
    if (kept || !mouse) focusFrom(at);
    return { at, mouse, kept };
  }
  function up({ at, mouse }, more = {}, clicks = true) {
    const to = hand.holds || under(hand.x, hand.y);
    hand.down = false;
    fire(to, "pointerup", more); if (mouse) fire(to, "mouseup", more);
    letGo();
    const both = clicks && at?.isConnected && line(at).find((one) => within(to, one));
    if (both) fire(both, "click", { ...more, buttons: 0 });
  }

  const inView = (el) => { const r = el.getBoundingClientRect(); return r.top >= 0 && r.left >= 0 && r.bottom <= innerHeight && r.right <= innerWidth && within(under((r.left + r.right) / 2, (r.top + r.bottom) / 2), el); };
  const POINT = /^\s*(\d+(?:\.\d+)?)\s*%\s*[,; ]\s*(\d+(?:\.\d+)?)\s*%\s*$/;
  // spot is where in a part to press: where it can be reached. Something
  // over it is something a person would run into too.
  async function spot(el, piece, at) {
    if (!inView(el)) { el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" }); await real(60); }
    const r = el.getBoundingClientRect(), point = POINT.exec(at || "");
    if (at && !point) throw new Error("a point is in per cent from the left and the top of the part, as 25%,60%");
    if (!r.width || !r.height) throw new Error(called(el, piece) + " isn't shown now");
    if (point) return { x: r.left + Math.min(r.width - 1, r.width * point[1] / 100), y: r.top + Math.min(r.height - 1, r.height * point[2] / 100) };
    const first = [...el.getClientRects()].find((one) => one.width > 2 && one.height > 2) || r, label = el.labels?.[0];
    let over = null;
    for (const [fx, fy] of [[.5, .5], [.5, .25], [.25, .5], [.75, .5], [.08, .5], [.5, .8]]) {
      const x = first.left + first.width * fx, y = first.top + first.height * fy, top = under(x, y);
      if (top && (within(top, el) || label && within(top, label))) return { x, y };
      over = over || top;
    }
    if (getComputedStyle(el).pointerEvents === "none") {
      const open = [...document.querySelectorAll('dialog[open], [role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"]')].filter((one) => visible(one) && !one.contains(el)).pop();
      throw new Error(called(el, piece) + " takes no clicks now: " + (open ? "what is open must be closed first, " + quote(ownWords(open), 100) : "the app has switched it off"));
    }
    if (!over) throw new Error(called(el, piece) + " is outside what can be seen, and can't be scrolled to");
    if (within(el, over)) return { x: first.left + first.width / 2, y: first.top + first.height / 2 }; // words, in something bigger
    const what = modalOf(over) || line(over).find((one) => ownWords(one)) || over;
    throw new Error("something lies over " + called(el, piece) + ", so it can't be reached: " + quote(ownWords(what) || what.id || what.className || what.tagName.toLowerCase(), 100));
  }
  function usable(el, piece) {
    const box = el.tagName === "LABEL" && el.control || el;
    if (box.matches(":disabled") || el.getAttribute("aria-disabled") === "true") throw new Error(called(el, piece) + " is switched off now, so it can't be used");
  }

  async function click({ el, piece }, { at, how }) {
    usable(el, piece);
    if (el.tagName === "SELECT") throw new Error("this is a list: use type, with one of its choices" + valueOf(el, "list").replace(/^[^(]*/, " "));
    const link = line(el).find((one) => one.tagName === "A" && one.href), to = await spot(el, piece, at);
    outline(el, { double_click: "Double click", right_click: "Right click" }[how] || "Click");
    await moveTo(to.x, to.y);
    // Only the app: a link that leads out of it isn't followed.
    let led = "";
    const after = (event) => {
      if (!link || event.defaultPrevented || link.hasAttribute("download")) return;
      const url = new URL(link.href), out = url.origin !== location.origin, tab = link.target && link.target !== "_self";
      if (!/^https?:$/.test(url.protocol)) led = "The link starts another program (" + url.protocol + "), so it was left alone.";
      else if (out) led = "The link leads out of the app, to " + quote(url.origin + url.pathname, 100) + ", so it wasn't followed.";
      else if (tab) { led = "The link opens a new tab for the person. Here it opened in the same place."; setTimeout(() => location.assign(link.href), 0); }
      else return;
      event.preventDefault();
    };
    addEventListener("click", after);
    try {
      if (how === "right_click") {
        const press = down({ button: 2, buttons: 2 }), on = under(hand.x, hand.y);
        fire(on, "contextmenu", { button: 2 });
        up(press, { button: 2 }, false);
      } else {
        const first = down({ detail: 1 });
        await pause(50);
        up(first, { detail: 1 });
        if (how === "double_click") { const second = down({ detail: 2 }); up(second, { detail: 2 }); fire(under(hand.x, hand.y), "dblclick", { detail: 2 }); }
      }
    } finally { removeEventListener("click", after); }
    if (led) say(led);
    return { double_click: "Double clicked ", right_click: "Right clicked ", click: "Clicked " }[how] + called(el, piece) + ".";
  }

  // ---- keys and words
  const editable = (el) => !!el && (el.isContentEditable || el.tagName === "TEXTAREA" || el.tagName === "INPUT" && !/^(checkbox|radio|button|submit|reset|file|image|range|color|hidden)$/.test(el.type));
  function setValue(el, value) {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, value);
    el.dispatchEvent(new InputEvent("input", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }
  function key(type, el, name, more = {}) {
    const letter = name.length === 1, code = letter ? /[a-z]/i.test(name) ? "Key" + name.toUpperCase() : /\d/.test(name) ? "Digit" + name : name === " " ? "Space" : "" : name;
    const codes = { Enter: 13, Escape: 27, Tab: 9, Backspace: 8, Delete: 46, " ": 32, ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40, Home: 36, End: 35, PageUp: 33, PageDown: 34 };
    const event = new KeyboardEvent(type, { key: name, code, bubbles: true, cancelable: true, composed: true, view: window, ...more });
    const number = codes[name] || (letter ? name.toUpperCase().charCodeAt(0) : 0);
    for (const old of ["keyCode", "which"]) Object.defineProperty(event, old, { value: number });
    return el.dispatchEvent(event);
  }
  function put(text) { // as if typed, where the cursor is
    const el = deep();
    if (document.execCommand("insertText", false, text)) return;
    if (el?.isContentEditable) { el.append(text); el.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: "insertText" })); return; }
    let from = el.value.length, to = from;
    try { from = el.selectionStart ?? from; to = el.selectionEnd ?? to; } catch { /* a kind of field that doesn't tell */ }
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, el.value.slice(0, from) + text + el.value.slice(to));
    el.dispatchEvent(new InputEvent("input", { bubbles: true, composed: true, data: text, inputType: "insertText" }));
  }
  async function type(on, text) {
    text = String(text ?? "");
    if (!on) {
      const el = deep();
      if (!editable(el)) throw new Error("the cursor is in no field: say which field, as on");
      if (secret(el)) throw new Error("this field is for a password or a card: the person fills it in themselves");
      await letters(text);
      return "Typed " + quote(text, 60) + ".";
    }
    let { el, piece } = on;
    if (el.tagName === "LABEL" && el.control) el = el.control;
    usable(el, piece);
    if (secret(el)) throw new Error("this field is for a password or a card: the person fills it in themselves");
    if (el.readOnly) throw new Error(called(el, piece) + " can only be read");
    if (el.tagName === "SELECT") {
      const options = [...el.options].filter((one) => !one.disabled), scored = options.map((one) => ({ one, score: Math.max(fits(plain(one.text), plain(text)), one.value === text ? 99 : 0) })).sort((a, b) => b.score - a.score);
      if (!scored[0]?.score || scored[1]?.score === scored[0].score && scored[0].one.text !== scored[1].one.text) throw new Error(called(el, piece) + " has no one choice " + quote(text) + valueOf(el, "list").replace(/^[^(]*/, " "));
      const to = await spot(el, piece);
      outline(el, "Choose");
      await moveTo(to.x, to.y);
      el.focus({ preventScroll: true });
      if (el.multiple) { scored[0].one.selected = true; el.dispatchEvent(new Event("input", { bubbles: true })); el.dispatchEvent(new Event("change", { bubbles: true })); } else setValue(el, scored[0].one.value);
      return "Chose " + quote(scored[0].one.text) + " in " + called(el, piece) + ".";
    }
    if (el.type === "file") throw new Error("only the person can choose a file: ask them for it");
    if (/^(checkbox|radio)$/.test(el.type)) throw new Error(called(el, piece) + " is turned on and off with click");
    const to = await spot(el, piece);
    outline(el, "Type");
    await moveTo(to.x, to.y);
    up(down({ detail: 1 }), { detail: 1 });
    await pause(40);
    // What was pressed may have opened the field that takes the words.
    let field = editable(el) ? el : deep();
    if (field === el && !within(deep(), el)) el.focus({ preventScroll: true });
    if (/^(date|time|datetime-local|month|week|color|range)$/.test(el.type)) {
      setValue(el, text.trim());
      const want = { date: "2026-12-31", time: "14:30", "datetime-local": "2026-12-31T14:30", month: "2026-12", week: "2026-W52", color: "#336699", range: "a number from " + (el.min || 0) + " to " + (el.max || 100) }[el.type];
      if (!el.value && text.trim()) throw new Error(called(el, piece) + " takes a value written as " + want);
      return "Set " + called(el, piece) + " to " + el.value + ".";
    }
    if (!editable(field)) throw new Error(called(el, piece) + " isn't a field to type in. Click it, look what comes, and type there");
    if (field.isContentEditable) document.execCommand("selectAll"); else field.select?.();
    const has = field.value ?? field.innerText;
    if (tidy(has) && !text) document.execCommand("delete");
    else await letters(text);
    return "Typed " + quote(text, 60) + " in " + called(el, piece) + ".";
  }
  async function letters(text) {
    const many = [...text];
    if (many.length > 60 && !/\n/.test(text)) { put(text); return; }
    for (const one of many) {
      const el = deep();
      if (one === "\n") { await press("Enter"); continue; }
      if (!editable(el)) throw new Error("the app took the cursor away in the middle of the words");
      if (key("keydown", el, one)) put(one);
      key("keyup", el, one);
      await pause(many.length > 25 ? 8 : 18);
    }
  }
  const NAMES = { esc: "Escape", return: "Enter", space: " ", spacebar: " ", up: "ArrowUp", down: "ArrowDown", left: "ArrowLeft", right: "ArrowRight", del: "Delete", ctrl: "Control", cmd: "Meta", command: "Meta", option: "Alt", pgup: "PageUp", pgdn: "PageDown", pagedown: "PageDown", pageup: "PageUp", arrowup: "ArrowUp", arrowdown: "ArrowDown", arrowleft: "ArrowLeft", arrowright: "ArrowRight" };
  async function press(keys) {
    const names = (keys === "+" || keys === " " ? [keys] : String(keys ?? "").split(/\s*\+\s*/)).map((one) => NAMES[one.toLowerCase()] || (one.length === 1 ? one : one[0]?.toUpperCase() + one.slice(1)));
    const name = names.pop(), held = { ctrlKey: names.includes("Control"), metaKey: names.includes("Meta"), shiftKey: names.includes("Shift"), altKey: names.includes("Alt") };
    if (!name || name.length > 1 && !/^(Enter|Escape|Tab|Backspace|Delete|Home|End|Page(Up|Down)|Arrow(Up|Down|Left|Right)|F\d{1,2}|Insert)$/.test(name)) throw new Error("no key is called " + quote(keys) + ". A key is as Enter, Tab, Escape, ArrowDown, Backspace, a letter, or Control+A");
    const el = deep() || document.body, ctrl = held.ctrlKey || held.metaKey;
    if (name.length === 1 && !ctrl && secret(el)) throw new Error("this field is for a password or a card: the person fills it in themselves");
    if (key("keydown", el, name, held)) {
      if (ctrl && /^a$/i.test(name)) editable(el) && !el.isContentEditable ? el.select?.() : document.execCommand("selectAll");
      else if (ctrl && /^[zy]$/i.test(name)) document.execCommand(/^y$/i.test(name) || held.shiftKey ? "redo" : "undo");
      else if (ctrl && /^[cvx]$/i.test(name)) say("The clipboard is the person's: copying and pasting with keys does nothing here.");
      else if (!ctrl && !held.altKey) await byItself(el, name, held);
    }
    key("keyup", deep() || document.body, name, held);
    return "Pressed " + tidy(keys) + ".";
  }
  // byItself is what a browser does with a key that the app leaves to it.
  async function byItself(el, name, { shiftKey }) {
    const field = editable(el), many = el.tagName === "TEXTAREA" || el.isContentEditable;
    switch (name) {
      case "Enter":
        if (many) { if (!document.execCommand(el.isContentEditable && !shiftKey ? "insertParagraph" : "insertLineBreak")) put("\n"); } else if (el.form && (field || /^(checkbox|radio)$/.test(el.type))) {
          el.dispatchEvent(new Event("change", { bubbles: true }));
          const button = [...el.form.elements].find((one) => /^(submit|image)$/.test(one.type));
          if (button) { if (!button.disabled) button.click(); } else if (el.form.querySelectorAll("input:not([type=hidden])").length === 1) el.form.requestSubmit();
        } else if (/^(A|BUTTON|SUMMARY)$/.test(el.tagName)) el.click();
        return;
      case " ":
        if (field) put(" "); else if (/^(BUTTON|SUMMARY)$/.test(el.tagName) || /^(checkbox|radio|button|submit)$/.test(el.type)) el.click(); else scrollerAt(null).scrollBy(0, innerHeight * .8);
        return;
      case "Tab": {
        const root = modalOf(el) || document, all = [...root.querySelectorAll(takesKeys)].filter((one) => one.tabIndex >= 0 && !one.disabled && visible(one)), at = all.indexOf(el);
        if (all.length) all[(at + (shiftKey ? -1 : 1) + all.length) % all.length].focus();
        return;
      }
      case "Escape": {
        const top = [...document.querySelectorAll("dialog[open]")].filter((one) => { try { return one.matches(":modal"); } catch { return true; } }).pop(), pop = [...document.querySelectorAll("[popover]")].filter((one) => { try { return one.matches(":popover-open"); } catch { return false; } }).pop();
        if (pop) pop.hidePopover(); else if (top && top.dispatchEvent(new Event("cancel", { cancelable: true }))) top.close();
        return;
      }
      case "Backspace": if (field) document.execCommand("delete"); return;
      case "Delete": if (field) document.execCommand("forwardDelete"); return;
      case "ArrowDown": case "ArrowRight": case "ArrowUp": case "ArrowLeft": {
        const on = /Down|Right/.test(name) ? 1 : -1;
        if (el.type === "radio") { const all = [...document.querySelectorAll('input[type="radio"]')].filter((one) => one.name === el.name && one.form === el.form && !one.disabled), next = all[(all.indexOf(el) + on + all.length) % all.length]; next.focus(); next.click(); } else if (el.tagName === "SELECT") { const next = el.options[el.selectedIndex + on]; if (next) setValue(el, next.value); } else if (/^(number|range)$/.test(el.type)) { const was = el.value; /Up|Right/.test(name) ? el.stepUp() : el.stepDown(); if (el.value !== was) setValue(el, el.value); } else if (field) getSelection().modify?.("move", on > 0 ? "forward" : "backward", /Up|Down/.test(name) ? "line" : "character"); else scrollerAt(null).scrollBy(/Left|Right/.test(name) ? on * 60 : 0, /Up|Down/.test(name) ? on * 60 : 0);
        return;
      }
      case "PageDown": case "PageUp": scrollerAt(null).scrollBy(0, (name === "PageDown" ? 1 : -1) * innerHeight * .8); return;
      case "Home": case "End": if (!field) scrollerAt(null).scrollTo(0, name === "Home" ? 0 : 1e9); return;
      default: if (name.length === 1 && field) put(name);
    }
  }

  // ---- dragging
  async function drag(from, { at, to, pieces }) {
    let { el, piece } = from;
    usable(el, piece);
    if (!to) throw new Error("say where to, as to: a part, a point as 70%,20%, or a way and how far, as right 120");
    const start = await spot(el, piece, at), way = /^\s*(right|left|up|down)\s+(\d+)/i.exec(to), point = POINT.test(to);
    const target = way || point ? null : find(to, pieces, "to");
    if (target?.el === el) throw new Error("it is dropped on itself: say another part to drop it on");
    const box = () => {
      if (way) { const far = Number(way[2]); return { x: start.x + (/right/i.test(way[1]) ? far : /left/i.test(way[1]) ? -far : 0), y: start.y + (/down/i.test(way[1]) ? far : /up/i.test(way[1]) ? -far : 0) }; }
      const r = (target?.el || el).getBoundingClientRect(), p = POINT.exec(point ? to : "50%,50%");
      return { x: r.left + r.width * p[1] / 100, y: r.top + r.height * p[2] / 100 };
    };
    const where = target ? " to " + called(target.el, target.piece) : way ? " " + way[1].toLowerCase() + " by " + way[2] : " to " + tidy(to);
    outline(el, "Drag");
    await moveTo(start.x, start.y);
    if (el.type === "range") { // the browser's own slider
      const r = el.getBoundingClientRect(), min = Number(el.min || 0), max = Number(el.max || 100), part = Math.min(1, Math.max(0, (box().x - r.left) / r.width));
      await moveTo(box().x, start.y);
      setValue(el, min + (max - min) * part);
      return "Dragged " + called(el, piece) + " to " + el.value + ".";
    }
    const pressed = down({ detail: 1 });
    await pause(140); // some apps wait for a longer press
    const r0 = target?.el.getBoundingClientRect();
    if (r0 && (r0.top < 0 || r0.bottom > innerHeight || r0.left < 0 || r0.right > innerWidth)) { target.el.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "instant" }); await real(60); }
    const { arrow } = draw();
    arrow.style.transition = "none";
    const path = async (goal, each) => {
      const x = hand.x, y = hand.y, steps = Math.max(8, Math.min(24, Math.round(Math.hypot(goal.x - x, goal.y - y) / 25)));
      for (let i = 1; i <= steps; i++) {
        const part = i / steps, soft = part * part * (3 - 2 * part), now = { x: x + (goal.x - x) * soft, y: y + (goal.y - y) * soft };
        arrow.style.transform = `translate(${now.x}px, ${now.y}px)`;
        each(now.x, now.y);
        await pause(18);
      }
    };
    // Two ways to drag: the browser's own, for what is marked as draggable,
    // and the app's, which follows the pointer.
    const item = pressed.kept && line(pressed.at).find((one) => one.draggable === true);
    const nudge = { x: hand.x + Math.sign(box().x - hand.x) * 6, y: hand.y + Math.sign(box().y - hand.y) * 6 };
    if (item) {
      hover(nudge.x, nudge.y);
      const data = new DataTransfer();
      if (fire(item, "dragstart", { dataTransfer: data })) {
        fire(hand.holds || item, "pointercancel"); letGo();
        let over = null, takes = false;
        const pull = (x, y) => {
          hand.x = x; hand.y = y;
          const next = under(x, y);
          fire(item, "drag", { dataTransfer: data });
          if (next !== over) { if (next) fire(next, "dragenter", { dataTransfer: data, relatedTarget: over }); if (over?.isConnected) fire(over, "dragleave", { dataTransfer: data, relatedTarget: next }); over = next; }
          takes = !!over && !fire(over, "dragover", { dataTransfer: data });
        };
        try {
          await path(box(), pull);
          // The words of a place needn't be where it takes things.
          for (let place = target && parentOf(target.el), n = 0; !takes && place && n < 2; place = parentOf(place), n++) {
            const r = place.getBoundingClientRect();
            if (r.width * r.height > innerWidth * innerHeight * .6) break;
            await path({ x: r.left + r.width / 2, y: Math.min(r.top + r.height / 2, innerHeight - 5) }, pull);
          }
          await pause(80); if (over?.isConnected) pull(hand.x, hand.y);
        } finally {
          hand.down = false;
          if (takes && over?.isConnected && !during.taken) fire(over, "drop", { dataTransfer: data }); else if (over?.isConnected) fire(over, "dragleave", { dataTransfer: data });
          fire(item.isConnected ? item : document.body, "dragend", { dataTransfer: data });
          hand.over = null;
        }
        return "Dragged " + called(el, piece) + where + "." + (takes ? "" : " The app takes nothing there, so it went back.");
      }
    }
    try {
      hover(nudge.x, nudge.y); await pause(30);
      await path(box(), hover);
      await pause(60);
      await pause(120);
    } finally { up(pressed, { detail: 1 }); }
    return "Dragged " + called(el, piece) + where + ".";
  }

  // ---- moving over the page
  function scrollerAt(el) {
    const can = (one) => { const style = getComputedStyle(one); return /auto|scroll|overlay/.test(style.overflowY + style.overflowX) && (one.scrollHeight > one.clientHeight + 4 || one.scrollWidth > one.clientWidth + 4); };
    if (el) { const own = line(el).find((one) => one !== document.body && one !== document.documentElement && can(one)); if (own) return own; }
    const page = document.scrollingElement || document.documentElement;
    if (page.scrollHeight > innerHeight + 4) return page;
    const from = modalOf(under(innerWidth / 2, innerHeight / 2)) || document.body;
    let best = null, size = 0;
    for (const one of from.querySelectorAll("*")) if (one.clientHeight * one.clientWidth > size && one.scrollHeight > one.clientHeight + 4 && can(one) && visible(one)) { best = one; size = one.clientHeight * one.clientWidth; }
    return best || page;
  }
  async function scroll(on, to) {
    to = String(to || "").trim().toLowerCase();
    if (on && !to) { on.el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" }); outline(on.el, "Here"); return "Scrolled to " + called(on.el, on.piece) + "."; }
    if (!/^(up|down|left|right|top|bottom)$/.test(to || "down")) throw new Error("scroll goes up, down, left, right, to the top or to the bottom");
    const box = scrollerAt(on?.el), r = box === document.scrollingElement ? { left: 0, top: 0, width: innerWidth, height: innerHeight } : box.getBoundingClientRect();
    const middle = on ? await spot(on.el, on.piece, "50%,50%") : { x: r.left + r.width / 2, y: r.top + r.height / 2 };
    await moveTo(middle.x, middle.y);
    const way = { up: [0, -1], down: [0, 1], left: [-1, 0], right: [1, 0], top: [0, -1], bottom: [0, 1] }[to || "down"], wheel = () => fire2(way);
    // A map or a drawing does something else with the wheel.
    if (!wheel()) { for (let i = 0; i < 3; i++) { await pause(60); wheel(); } return "Turned the wheel " + (to || "down") + "."; }
    const was = [box.scrollLeft, box.scrollTop];
    if (to === "top" || to === "bottom") box.scrollTo({ top: to === "top" ? 0 : box.scrollHeight, behavior: "instant" });
    else box.scrollBy({ left: way[0] * r.width * .8, top: way[1] * r.height * .8, behavior: "instant" });
    await real(80);
    return Math.abs(box.scrollLeft - was[0]) + Math.abs(box.scrollTop - was[1]) < 2 ? "It can't be scrolled further that way." : "Scrolled " + (to || "down") + ".";
  }
  function fire2([x, y]) {
    return (under(hand.x, hand.y) || document.body).dispatchEvent(new WheelEvent("wheel", { bubbles: true, cancelable: true, composed: true, view: window, clientX: hand.x, clientY: hand.y, deltaX: x * 120, deltaY: y * 120 }));
  }
  function go(where) {
    where = String(where ?? "").trim();
    const own = window.navigation;
    switch (where.toLowerCase()) {
      case "": throw new Error("say where to: an address in the app, as /orders, or back, forward or reload");
      case "reload": setTimeout(() => location.reload(), 0); return "Loaded the page again.";
      // Never history.back(): it would take hi's page around the app back too.
      case "back": case "forward": {
        const on = where.toLowerCase() === "back" ? -1 : 1, next = own?.entries?.()[(own.currentEntry?.index ?? -1) + on];
        if (!next?.url) throw new Error("the app has no page to go " + where.toLowerCase() + " to: give its address");
        // Safari would take hi's page around the app along: there by its address.
        if (/^Apple/.test(navigator.vendor)) setTimeout(() => location.assign(next.url), 0);
        else { const went = on < 0 ? own.back() : own.forward(); went.finished?.catch(() => {}); went.committed?.catch(() => {}); }
        return "Went " + where.toLowerCase() + ".";
      }
    }
    let url;
    try { url = new URL(where, location.href); } catch { throw new Error(quote(where) + " isn't an address"); }
    if (url.origin !== location.origin) throw new Error("that is outside of the app: only its own addresses, as /orders");
    if (url.pathname.startsWith("/__hi/")) throw new Error("that address is hi's own, not the app's");
    setTimeout(() => location.assign(url.href), 0);
    return "Went to " + path(url.href) + ".";
  }

  // ---------------------------------------------------------------------
  // one step, and what came of it

  let turn = Promise.resolve(), last = null;
  function report(did, before, was) {
    const now = look(), out = [did], had = new Map(), count = (list, by) => { for (const one of list) by.set(one.key, (by.get(one.key) || 0) + 1); };
    if (location.href !== was) out.push("The address is " + address() + " now.");
    out.push(...during.says);
    count(before, had);
    const fresh = now.filter((one) => { const n = had.get(one.key) || 0; if (n) had.set(one.key, n - 1); return !n; });
    const other = new Set(fresh.map((one) => one.el)), gone = before.filter((one) => { const n = had.get(one.key) || 0; if (n) had.set(one.key, n - 1); return n > 0 && !(one.kind && other.has(one.el)); });
    last = now;
    if (fresh.length > 12 && fresh.length > now.length * .6) out.push("The page is another one now. In view:\n" + seen(now, 2500));
    else {
      const near = fresh.filter((one) => one.inView), far = fresh.filter((one) => !one.inView);
      if (near.length) out.push("New on the page:\n" + inLines(near, 1500));
      if (far.length) out.push("New, out of view: " + tidy(far.slice(0, 12).map((one) => one.text).join(" | "), 500));
      if (gone.length) out.push("\nGone: " + tidy(gone.map((one) => one.key).join(" | "), 300));
      if (!fresh.length && !gone.length) out.push(during.moves ? "The words on the page are as before, but something moved or changed its look." : "Nothing changed on the page.");
    }
    if (during.errors.length) out.push("\nErrors: " + during.errors.map((one) => quote(one, 260)).join(", "));
    if (during.calls > 0) out.push("It is still loading: use wait to see what comes.");
    return out.join(" ").replace(/ ?\n ?/g, "\n");
  }
  async function step(ask, tells) {
    const how = String(ask.do || "").trim().toLowerCase().replace(/[ -]/g, "_"), was = location.href;
    Object.assign(during, { on: true, until: 0, says: [], answer: String(ask.text ?? ""), moves: 0, moved: 0, taken: false });
    if (performance.now() - during.ended > 5000) during.errors = []; // what came right after the last step is told with this one
    // The page may go away in the middle of it: what was done is told at once.
    let did = "";
    const doing = (text) => { did = text; tells({ hi: "doing", text }); }, off = () => tells({ hi: "used", text: did, left: true });
    addEventListener("pagehide", off, { once: true });
    try {
      if (how === "arrive") { await still(5000, 400); const now = last = look(); return "The page is " + address() + (document.title ? ", " + quote(document.title) : "") + ". In view:\n" + seen(now, 2500) + (during.errors.length ? "\nErrors: " + during.errors.map((one) => quote(one, 260)).join(", ") : ""); }
      const before = look(), on = ask.on ? find(ask.on, before, how) : null;
      watchAll();
      const need = () => { if (!on) throw new Error("say which part of the page, as on"); return on; };
      switch (how) {
        case "click": case "double_click": case "right_click": doing("Clicked " + called(need().el, on.piece) + "."); did = await click(on, { at: ask.at, how }); break;
        case "hover": { const to = await spot(need().el, on.piece, ask.at); outline(on.el, "Point"); await moveTo(to.x, to.y); did = "Pointed at " + called(on.el, on.piece) + "."; break; }
        case "type": doing("Typed " + quote(ask.text, 60) + "."); did = await type(on, ask.text); break;
        case "press": if (on) { const to = await spot(on.el, on.piece); outline(on.el, "Press " + tidy(ask.text, 20)); await moveTo(to.x, to.y); on.el.focus({ preventScroll: true }); } doing("Pressed " + tidy(ask.text) + "."); did = await press(ask.text); break;
        case "drag": doing("Dragged " + called(need().el, on.piece) + "."); did = await drag(need(), { at: ask.at, to: ask.to, pieces: before }); break;
        case "scroll": did = await scroll(on, ask.to || (/^(up|down|left|right|top|bottom)$/i.test(ask.text || "") ? ask.text : "")); await still(1500); { const now = last = look(); return did + " In view:\n" + seen(now, 2500); }
        case "go": doing(go(ask.text || ask.to)); break;
        case "wait": {
          const want = plain(ask.text), began = performance.now(), had = last || before;
          for (;;) {
            const now = look();
            if (want ? now.some((one) => plain(one.key).includes(want)) : during.calls <= 0 && performance.now() - during.moved > 500 && performance.now() - began > 700) { did = want ? quote(ask.text) + " is there, after " + ((performance.now() - began) / 1000).toFixed(1) + " s." : "Waited."; break; }
            if (performance.now() - began > 9000) { did = want ? quote(ask.text) + " didn't come within 9 seconds." : "It still loads, after 9 seconds."; break; }
            await real(200);
          }
          return report(did, had, was);
        }
        default: throw new Error("the hand can click, double_click, right_click, hover, type, press, drag, scroll, go and wait");
      }
      await still(4000, how === "type" ? 700 : 400); // a search waits a little for more letters
      return report(did, before, was);
    } catch (error) {
      if (during.errors.length) error.message += ". Errors in the app: " + during.errors.map((one) => quote(one, 260)).join(", ");
      throw error;
    } finally {
      during.on = false; during.errors = []; during.ended = performance.now(); during.until = during.ended + 3000;
      hand.down = false; hand.holds = null;
      watch.disconnect();
      removeEventListener("pagehide", off);
      if (board) rest();
    }
  }
  // Only one at a time. tells hears of a step meanwhile, and the numbers go on
  // from after, the highest on the page before this one.
  function inTurn(ask, work) {
    const mine = turn.then(() => { highest = Math.max(highest, Number(ask.after) || 0); return work(); });
    turn = mine.catch(() => {});
    return mine;
  }
  return {
    read: (ask) => inTurn(ask, read),
    async use(ask, tells) {
      if (!USES) throw new Error("this is the app in production: it is only read here. The preview can be used");
      return { text: await inTurn(ask, () => step(ask, tells)) };
    },
  };
}
