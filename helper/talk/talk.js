// Talk's bar and its sound, for the chat's page and the dev page: the
// microphone, the voice, and the screen the person shows. It is open while a
// talk is. hi is at the other end (talk_session.go): sound and pictures go
// there as bytes, and the rest as JSON.
//
//   hiTalk.start({ url, mic, known: { model, to }, does: { tell, open, … }, refresh, home, changed, asks, said })
//
// does has what the voice's tools (page_tools.go) ask of the page: each gets
// its arguments, and gives a text or throws. refresh looks again, after a
// tool changed something. home() is where the bar sits; when that isn't on
// the screen, the bar floats in the corner. asks(dialog) says whether the
// voice may press in a dialog that is open, and said() is what the page says
// now of what was done.
(() => {
"use strict";
if (globalThis.hiTalk) return;
const SOUND = 1, PICTURE = 2, VOICE_RATE = 24000, LONGEST = 1280;
const noticeKey = "hi-talk-notice-5"; // 5: on a dev page it looks up who may get in, and changes it when the person says so

const icons = {
  mic: '<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3"/>',
  off: '<path d="M9 9v2a3 3 0 0 0 4.6 2.5M15 11V6a3 3 0 0 0-5.7-1.3M5 11a7 7 0 0 0 11 5.7M19 11a7 7 0 0 1-.6 2.8M12 18v3M4 4l16 16"/>',
  screen: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',
  pause: '<path d="M9 6v12M15 6v12"/>', end: '<path d="M6 6l12 12M18 6 6 18"/>',
};
const icon = (name) => `<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name]}</svg>`;
// The colours are the page's own: the chat's names, or the dev page's.
const css = `
:host { display: block; font: 400 14px/1.4 inherit; color: var(--fg); --t-line: var(--line, var(--border)); --t-raised: var(--raised, var(--surface1)); --t-ground: linear-gradient(var(--t-raised), var(--t-raised)), var(--bg); --t-quiet: var(--muted, var(--fg-muted)); --t-link: var(--link, var(--brand-text)); }
:host(.asks) { padding: 0 1.4rem .8rem; }
:host(.floats) { position: fixed; right: 1rem; bottom: 1rem; z-index: 60; width: min(30rem, calc(100vw - 2rem)); filter: drop-shadow(0 6px 20px rgb(0 0 0 / .25)); }
* { box-sizing: border-box; } [hidden] { display: none !important; }
.room { container-type: inline-size; } .bar { display: flex; align-items: center; gap: .35rem; background: var(--t-ground); border: 1px solid var(--t-line); border-radius: 14px; padding: .35rem .45rem; margin: 0 0 .5rem; min-height: 2.9rem; }
button { font: inherit; color: inherit; background: none; border: 1px solid transparent; border-radius: 999px; min-width: 2.1rem; height: 2.1rem; padding: 0 .5rem; display: inline-flex; align-items: center; justify-content: center; gap: .4rem; cursor: pointer; flex: none; white-space: nowrap; }
button:hover { background: color-mix(in srgb, currentColor 9%, transparent); } button:focus-visible { outline: 2px solid var(--t-link); outline-offset: 2px; }
button.main { background: var(--brand); color: var(--on-brand, var(--on-accent, #fff)); padding: 0 .9rem; } button.main:hover { filter: brightness(1.08); } button.on { color: var(--t-link); border-color: currentColor; }
.mic { position: relative; } .mic::after { content: ""; position: absolute; inset: -1px; border-radius: 999px; border: 2px solid var(--brand); opacity: var(--loud, 0); } .mic.off { color: var(--bad); }
.words { flex: 1; min-width: 0; } .words > * { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .words small { color: var(--t-quiet); font-size: .86em; white-space: normal; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; }
.why b { white-space: normal; font-weight: 400; } .cost { color: var(--t-quiet); font-variant-numeric: tabular-nums; font-size: .86em; }
dialog { border: 1px solid var(--t-line); border-radius: 16px; background: var(--t-ground); color: inherit; width: min(30rem, calc(100vw - 2rem)); padding: 1.3rem 1.4rem; font-size: 15px; line-height: 1.5; } dialog::backdrop { background: rgb(0 0 0 / .4); }
h2 { font-size: 1.15rem; margin: 0 0 .5rem; } ul { padding-left: 1.1rem; margin: .5rem 0 1rem; } li { margin: .35rem 0; } .row { display: flex; justify-content: flex-end; gap: .6rem; } .row button { padding: 0 1rem; border-color: var(--t-line); } .row .main { border-color: transparent; }
@media (max-width: 520px) { .name { display: none; } }
/* What the bar must say has a row of its own where there is little room. */
@container (max-width: 700px) { .bar.tells { flex-wrap: wrap; padding: .6rem .6rem .5rem; } .bar.tells .words { flex: 1 0 100%; } .bar.tells .words > * { white-space: normal; } .bar.tells .words small { -webkit-line-clamp: 4; } .bar.tells .cost { margin-right: auto; } }
@media (prefers-reduced-motion: reduce) { .mic::after { transition: none; } }`;

const money = (usd) => usd < 0.01 ? "" : "$" + usd.toFixed(2);
const base64 = (bytes) => { let text = ""; for (let i = 0; i < bytes.length; i += 32768) text += String.fromCharCode(...bytes.subarray(i, i + 32768)); return btoa(text); };
function micWhy(error) {
  switch (error?.name) {
    case "NotAllowedError": return "The browser doesn't give this page the microphone. Allow it beside the address, and try again.";
    case "NotFoundError": return "This computer has no microphone that the browser can find.";
    case "NotReadableError": return "Another program has the microphone now. Close it there, and try again.";
  }
  return "The microphone doesn't work: " + (error?.message || error);
}

const wait = (ms) => new Promise((done) => setTimeout(done, ms));
let now = null; // the talk that is open

class Talk {
  constructor(opts) {
    this.opts = opts;
    this.state = "calling"; this.why = ""; this.words = ""; this.usd = 0;
    this.muted = false; this.held = false; this.plays = new Set(); this.playAt = 0; this.loud = 0;
    this.cut = ""; this.still = 0; this.dumb = 0; this.wasFree = true;
    this.make();
  }

  // ---- the bar
  make() {
    this.host = document.createElement("div");
    this.host.setAttribute("data-hi-talk", "");
    const root = this.root = this.host.attachShadow({ mode: "open" }), sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    root.adoptedStyleSheets = [sheet];
    root.innerHTML = `<div class="room"><div class="bar" role="region" aria-label="Talk">
      <button type="button" class="mic"></button>
      <span class="words" role="status"><b class="is"></b><small class="said"></small></span>
      <span class="cost" title="What this talk has cost so far"></span>
      <button type="button" class="screen">${icon("screen")}<span class="name"></span></button>
      <button type="button" class="pause" title="Pause: the microphone goes off. The voice still tells you when something is done." aria-label="Pause">${icon("pause")}</button>
      <button type="button" class="take main" title="Talk on here. The other app's sound stops.">Take it back</button>
      <button type="button" class="go main">Go on</button>
      <button type="button" class="end" title="End the talk" aria-label="End the talk">${icon("end")}</button></div></div>`;
    const at = (name) => root.querySelector("." + name);
    this.at = at;
    const mic = at("mic");
    let holds = 0;
    mic.addEventListener("pointerdown", () => { if (this.muted) holds = setTimeout(() => { holds = 0; this.held = true; this.draw(); }, 300); });
    const up = () => { clearTimeout(holds); if (this.held) { this.held = false; this.justHeld = true; setTimeout(() => { this.justHeld = false; }, 50); this.draw(); } };
    mic.addEventListener("pointerup", up); mic.addEventListener("pointerleave", up); mic.addEventListener("pointercancel", up);
    mic.addEventListener("click", () => { if (!this.justHeld) this.mute(!this.muted); });
    at("screen").addEventListener("click", () => this.shows ? this.hideScreen() : this.showScreen());
    at("pause").addEventListener("click", () => this.send({ t: "pause" }));
    at("go").addEventListener("click", () => this.goOn());
    at("take").addEventListener("click", () => this.regain(true));
    at("end").addEventListener("click", () => this.end());
    if (!navigator.mediaDevices?.getDisplayMedia) at("screen").remove();
    this.keys = (event) => { if (event.altKey && event.code === "KeyM" && !event.ctrlKey && !event.metaKey) { event.preventDefault(); this.mute(!this.muted); } };
    document.addEventListener("keydown", this.keys);
    this.place();
    this.tending = setInterval(() => this.tend(), 250);
    this.draw();
  }
  place() {
    // Beside a question that is open nothing else can be pressed, so the bar
    // goes along in it.
    const home = this.opts.home?.(), dialog = asking.open(this.opts), seen = !dialog && home?.isConnected && home.offsetParent !== null;
    const to = dialog || (seen ? home : document.body);
    if (this.host.parentNode !== to) to.append(this.host);
    this.host.classList.toggle("floats", !dialog && !seen);
    this.host.classList.toggle("asks", !!dialog);
  }
  // question is the one of the page that is open, with a name of its own.
  question() {
    const dialog = asking.open(this.opts), of = dialog?.dataset.voice || "";
    if (dialog !== this.asked?.dialog || of !== this.asked?.of) this.asked = { dialog, of, id: dialog ? "q" + ++questions : "" };
    return this.asked;
  }
  // asks tells hi of it, and what is in it: once it stands still, and again
  // when it changes. told is that the voice hears of it in another way.
  asks(told) {
    const now = this.question(), { dialog } = now, text = dialog ? asking.words(dialog) : "", still = now.text === text;
    now.text = text;
    if (!still && !told || now.sent === text || this.ws?.readyState !== 1) return now;
    now.sent = text;
    this.send({ t: "asks", id: now.id, text, on: !!told || dialog?.dataset.voiceTold !== undefined });
    return now;
  }
  // asksNow is a question that a tool has just put there, for its answer.
  async asksNow() {
    let was = null, same = 0;
    for (let i = 0; i < 25 && same < 3; i++) {
      await wait(100);
      const dialog = asking.open(this.opts), text = dialog ? asking.words(dialog) : null;
      same = text !== null && text === was ? same + 1 : 0;
      was = text;
    }
    return was === null ? "" : " It asks: " + this.asks(true).text;
  }
  draw() {
    const { state, at } = this, over = state === "over", rests = state === "paused" || over, cut = rests ? "" : this.cut, hears = state === "on" && !cut && (!this.muted || this.held);
    const mic = at("mic"), off = this.muted && !this.held;
    mic.hidden = rests || !!cut || state === "telling";
    if (mic.dataset.is !== String(off)) { mic.dataset.is = String(off); mic.innerHTML = icon(off ? "off" : "mic"); }
    mic.classList.toggle("off", off);
    mic.setAttribute("aria-pressed", String(!off)); mic.setAttribute("aria-label", "Microphone");
    mic.title = off ? "The microphone is off. Click to turn it on, or hold to talk (Alt+M)" : "Turn the microphone off (Alt+M)";
    const speaks = this.ctx && this.playAt > this.ctx.currentTime;
    const is = over ? this.why || "The talk ended." : state === "paused" ? this.why || "Paused." : state === "calling" ? "Connecting…"
      : this.regaining ? "Takes the sound back…" : cut === "sound" ? "Another app has the sound" : cut ? "The microphone gives no sound"
      : state === "telling" ? "It tells you something. The microphone is off." : speaks ? "Speaks" : off ? "The microphone is off" : "Listens";
    if (at("is").textContent !== is) at("is").textContent = is;
    at("words").classList.toggle("why", rests); at("bar").classList.toggle("tells", !!cut || rests && is.length > 24);
    const said = rests ? "" : this.note || this.words;
    if (at("said").textContent !== said) at("said").textContent = said;
    at("said").hidden = !said;
    at("cost").textContent = money(this.usd);
    const screen = at("screen");
    if (screen) {
      screen.hidden = over; screen.classList.toggle("on", !!this.shows);
      screen.querySelector(".name").textContent = this.shows ? "Shown" : "Show my screen";
      screen.setAttribute("aria-pressed", String(!!this.shows));
      screen.title = this.shows ? "The voice sees what you share. Click to stop." : "Let the voice see a window, a tab, or the screen";
      screen.setAttribute("aria-label", this.shows ? "Stop showing the screen" : "Show my screen");
    }
    at("pause").hidden = rests || state === "telling";
    at("take").hidden = !cut || !!this.regaining;
    at("go").hidden = !(rests || state === "telling" && !cut);
    at("go").textContent = over ? "Talk again" : "Go on";
    mic.style.setProperty("--loud", hears ? Math.min(1, this.loud * 6).toFixed(2) : "0");
  }
  tend() {
    this.place(); if (!this.acts) this.asks(); this.loud *= .7; this.heed(); this.draw();
    if (this.shows && this.state === "on" && Date.now() - (this.lookedAt || 0) > 950) this.look();
  }

  // ---- sound
  async open() {
    const media = navigator.mediaDevices;
    if (!media?.getUserMedia || !globalThis.AudioWorkletNode) throw new Error("This browser gives no microphone to this page. It needs https, and a browser of today.");
    this.ctx ||= new AudioContext({ latencyHint: "interactive" });
    this.ctx.resume();
    this.worklet ||= this.ctx.audioWorklet.addModule(this.opts.mic);
    await Promise.all([this.worklet, this.listen()]);
  }
  // listen opens the microphone; in a pause it is closed, so the browser's
  // own light is off too.
  async listen() {
    if (this.mic || this.opening) return this.opening;
    return this.opening = (async () => {
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } });
        await this.worklet;
        if (this.gone) { for (const track of stream.getTracks()) track.stop(); return; }
        const source = this.ctx.createMediaStreamSource(stream), node = new AudioWorkletNode(this.ctx, "hi-talk-mic", { numberOfOutputs: 0 });
        source.connect(node);
        node.port.onmessage = ({ data }) => this.sound(data);
        stream.getAudioTracks()[0].addEventListener("ended", () => { if (this.mic?.stream !== stream) return; this.deaf(); this.send({ t: "pause" }); });
        this.mic = { stream, source, node };
      } catch (error) { throw new Error(micWhy(error)); } finally { this.opening = null; }
    })();
  }
  deaf() {
    if (!this.mic) return;
    for (const track of this.mic.stream.getTracks()) track.stop();
    this.mic.source.disconnect(); this.mic.node.port.onmessage = null;
    this.mic = null;
  }
  sound(buffer) {
    if (this.state !== "on" && this.state !== "calling") return;
    const samples = new Int16Array(buffer), off = this.muted && !this.held;
    if (off) {
      // A second of silence after the last word, so that the model knows it
      // was the last.
      if (Date.now() - this.offSince > 1000) return;
      samples.fill(0);
    } else {
      this.offSince = Date.now();
      let top = 0;
      for (const v of samples) if (v > top) top = v;
      this.loud = Math.max(this.loud, top / 32768);
    }
    this.bytes(SOUND, new Uint8Array(buffer));
  }
  mute(on) { this.muted = on; this.held = false; this.draw(); }
  play(buffer) {
    const samples = new Int16Array(buffer), ctx = this.ctx;
    if (!ctx || !samples.length || this.cut === "sound") return;
    const piece = ctx.createBuffer(1, samples.length, VOICE_RATE), to = piece.getChannelData(0);
    for (let i = 0; i < samples.length; i++) to[i] = samples[i] / 32768;
    const source = ctx.createBufferSource();
    source.buffer = piece; source.connect(ctx.destination);
    this.playAt = Math.max(this.playAt, ctx.currentTime + .08);
    source.start(this.playAt);
    this.playAt += piece.duration;
    this.plays.add(source);
    source.onended = () => this.plays.delete(source);
  }
  hush() { for (const source of this.plays) { try { source.stop(); } catch { /* it ended */ } } this.plays.clear(); this.playAt = 0; }

  // ---- when another app takes the sound
  // On an iPad or an iPhone one app at a time has the sound. A video that starts
  // there takes it from this page, and the microphone with it. The browser
  // doesn't give it back by itself: the page must ask, and a sound that the
  // browser calls "running" can be silent (WebKit's bug 283419). So the page
  // also looks whether the sound's clock goes on. While the other app has it,
  // only the person's press takes it: that stops the other app.
  heed() {
    const ctx = this.ctx, session = navigator.audioSession;
    if (!ctx || this.regaining || this.state !== "on" && this.state !== "telling") return;
    const free = session?.state !== "interrupted" && ctx.state !== "interrupted", turned = free && !this.wasFree;
    this.wasFree = free;
    this.still = free && ctx.state === "running" && ctx.currentTime !== this.clock ? 0 : this.still + (free ? 1 : 6);
    this.clock = ctx.currentTime;
    this.dumb = this.mic?.stream.getAudioTracks()[0].muted ? this.dumb + 1 : 0;
    const cut = this.still >= 6 ? "sound" : this.dumb >= 6 ? "mic" : "", was = this.cut;
    this.cut = cut;
    if (cut !== was) {
      this.words = cut === "sound" ? "It comes back when that app stops. The button takes it now, and stops that app." : cut ? "Another app may have it, or it is turned off on this computer." : "";
      if (cut === "sound") {
        this.hush();
        // Silence after the last word, so that the model knows it was the last.
        if (this.state === "on") for (let i = 0; i < 25; i++) this.bytes(SOUND, new Uint8Array(1280));
      }
    }
    // Where the browser never says who has the sound, no other app loses it.
    if (cut === "sound" ? turned || free && (ctx.state === "suspended" && !was || !session && this.still % 12 === 0) : cut && turned) this.regain(false);
  }
  async regain(pressed) {
    if (this.regaining || !this.ctx || this.gone) return;
    this.regaining = true; this.draw();
    const soon = (promise) => Promise.race([promise, wait(1200)]).catch(() => {});
    const goes = async () => { const from = this.ctx.currentTime; await wait(300); return this.ctx.state === "running" && this.ctx.currentTime > from; };
    let back = false;
    try {
      await soon(this.ctx.resume());
      back = await goes();
      if (!back) { await soon(this.ctx.suspend()); await soon(this.ctx.resume()); back = await goes(); }
      if (!back && !this.gone) { // a new one, and the microphone goes with it
        this.deaf(); this.hush();
        this.ctx.close().catch(() => {});
        this.ctx = new AudioContext({ latencyHint: "interactive" });
        this.worklet = this.ctx.audioWorklet.addModule(this.opts.mic);
        await soon(this.ctx.resume());
        back = await goes();
      }
      const track = this.mic?.stream.getAudioTracks()[0];
      if (this.state === "on" && !this.gone && (!track || track.muted || track.readyState === "ended")) { this.deaf(); await this.listen(); }
    } catch (error) { if (!this.gone) this.say(error.message); }
    this.regaining = false;
    if (this.gone) { this.deaf(); this.ctx.close().catch(() => {}); return; }
    this.dumb = 0; this.clock = -1;
    if (back) { this.still = 0; this.cut = ""; this.words = ""; }
    else if (pressed) this.say("The other app keeps the sound. Stop it there first.");
    this.draw();
  }

  // ---- the screen
  async showScreen() {
    let stream;
    try {
      // A tab, a window or the whole screen, as the person chooses. Not
      // preferCurrentTab: Chrome then offers this tab and nothing else.
      stream = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: { max: 5 }, displaySurface: "browser" }, audio: false, selfBrowserSurface: "include", surfaceSwitching: "include", monitorTypeSurfaces: "include" });
    } catch (error) { if (error?.name !== "NotAllowedError") this.say("The screen can't be shown: " + error.message); return; }
    if (this.gone) { for (const track of stream.getTracks()) track.stop(); return; }
    this.hideScreen();
    const video = document.createElement("video");
    video.muted = true; video.playsInline = true; video.srcObject = stream;
    this.shows = { stream, video, seen: null, sent: 0 };
    stream.getVideoTracks()[0].addEventListener("ended", () => { if (this.shows?.stream === stream) this.hideScreen(); });
    await video.play().catch(() => {});
    this.send({ t: "screen", on: true });
    this.draw();
  }
  hideScreen() {
    if (!this.shows) return;
    for (const track of this.shows.stream.getTracks()) track.stop();
    this.shows.video.srcObject = null;
    this.shows = null;
    this.send({ t: "screen", on: false });
    this.draw();
  }
  // picture is the screen as it is now, as a JPEG.
  async picture(longest = LONGEST, quality = .72) {
    const video = this.shows?.video, w = video?.videoWidth, h = video?.videoHeight;
    if (!w || !h) return null;
    const scale = Math.min(1, longest / Math.max(w, h)), canvas = document.createElement("canvas");
    canvas.width = Math.round(w * scale); canvas.height = Math.round(h * scale);
    canvas.getContext("2d").drawImage(video, 0, 0, canvas.width, canvas.height);
    const blob = await new Promise((done) => canvas.toBlob(done, "image/jpeg", quality));
    return blob && new Uint8Array(await blob.arrayBuffer());
  }
  // look sends a picture when something moved, and now and then when not.
  async look() {
    const { shows } = this, { video } = shows;
    this.lookedAt = Date.now();
    if (!video.videoWidth) return;
    this.small ||= Object.assign(document.createElement("canvas"), { width: 64, height: 36 }).getContext("2d", { willReadFrequently: true });
    this.small.drawImage(video, 0, 0, 64, 36);
    const { data } = this.small.getImageData(0, 0, 64, 36), before = shows.seen;
    let moved = 0;
    if (before) for (let i = 0; i < data.length; i += 4) if (Math.abs(data[i] - before[i]) + Math.abs(data[i + 1] - before[i + 1]) + Math.abs(data[i + 2] - before[i + 2]) > 12) moved++;
    if (before && !moved && Date.now() - shows.sent < 8000) return;
    const bytes = await this.picture();
    if (!bytes || this.shows !== shows || this.state !== "on") return;
    shows.seen = data; shows.sent = Date.now();
    this.bytes(PICTURE, bytes);
  }

  // ---- hi
  send(message) { if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(message)); }
  bytes(kind, body) {
    if (this.ws?.readyState !== 1 || this.ws.bufferedAmount > 4e6) return; // the line is too slow: what is late is of no use
    const all = new Uint8Array(body.length + 1);
    all[0] = kind; all.set(body, 1);
    this.ws.send(all);
  }
  dial() {
    const ws = this.ws = new WebSocket(this.opts.url());
    ws.binaryType = "arraybuffer";
    ws.onopen = () => { this.asked = null; if (this.shows) this.send({ t: "screen", on: true }); };
    ws.onmessage = ({ data }) => { if (this.ws !== ws) return; if (typeof data !== "string") this.play(data); else this.hear(JSON.parse(data)); };
    let opened = false;
    ws.addEventListener("open", () => { opened = true; });
    ws.onclose = async () => {
      if (this.ws !== ws || this.gone || this.state === "over") return;
      // A page doesn't get to read why a WebSocket was refused: asked as a
      // plain page, hi says it.
      let why = "";
      if (!opened) why = await fetch(this.opts.url().replace(/^ws/, "http"), { credentials: "same-origin" }).then((answer) => answer.json()).then((body) => body.error, () => "");
      if (this.ws === ws && !this.gone && this.state !== "over") this.become("over", why ? why[0].toUpperCase() + why.slice(1).replace(/\.?$/, ".") : opened ? "The connection to hi ended." : "hi can't be reached now.");
    };
  }
  hear(message) {
    switch (message.t) {
      case "state": this.become(message.state, message.why || ""); break;
      case "heard": this.words = "“" + message.text + "”"; this.draw(); break;
      case "said": this.words = message.text; this.draw(); break;
      case "hush": this.hush(); break;
      case "cost": this.usd = (this.before || 0) + (message.usd || 0); break;
      case "call": this.does(message); break;
      case "changed": this.opts.refresh?.(); break;
      case "halt": turns("the person said stop"); break;
    }
  }
  async does({ id, name, args }) {
    let text = "", error = "";
    // What comes of these two tells of the question too.
    const asks = name === "ask_for" || name === "press_button";
    if (asks) this.acts = (this.acts || 0) + 1;
    try {
      const act = name === "press_button" ? () => asking.press(args || {}, this) : this.opts.does[name];
      if (!act) throw new Error("the page has no " + name);
      text = String(await act(args || {}, this) ?? "");
      if (name === "ask_for") text += await this.asksNow();
    } catch (e) { error = e?.message || String(e); }
    if (asks) this.acts--;
    this.send({ t: "result", id, text, error });
  }
  become(state, why) {
    this.state = state; this.why = why;
    if (state === "on") { this.listen().catch((error) => { this.send({ t: "pause" }); this.say(error.message); }); if (this.shows) this.shows.sent = 0, this.shows.seen = null; }
    if (state === "paused" || state === "telling" || state === "over") this.deaf();
    if (state === "paused" || state === "over") turns("the person paused or ended the talk");
    if (state === "over") { this.hideScreen(); this.hush(); }
    this.draw();
    this.opts.changed?.(this);
  }
  // say has the page tell something, in the bar for some seconds.
  say(text) { this.note = text; this.draw(); clearTimeout(this.noteTimer); this.noteTimer = setTimeout(() => { this.note = ""; this.draw(); }, 7000); }
  async goOn() {
    if (this.state !== "over") {
      this.ctx.resume().catch(() => {});
      try { await this.listen(); } catch (error) { this.why = error.message; this.draw(); return; }
      this.send({ t: "go" });
      return;
    }
    this.before = this.usd; this.words = "";
    await this.begin();
  }
  async begin() {
    this.become("calling", "");
    try { await this.open(); } catch (error) { this.become("over", error.message); return; }
    if (!this.gone) this.dial();
  }
  end() {
    if (this.gone) return;
    this.gone = true;
    clearInterval(this.tending); clearTimeout(this.noteTimer);
    document.removeEventListener("keydown", this.keys);
    this.hideScreen(); this.deaf(); this.hush();
    this.ws?.close(1000); this.ctx?.close().catch(() => {});
    this.host.remove();
    if (now === this) now = null;
    this.opts.changed?.(null);
  }
  // shot is the picture that goes with a message: a larger one, for the
  // model that does the work.
  async shot() { const bytes = await this.picture(1920, .85); return bytes && { name: "screen-" + Math.random().toString(16).slice(2, 8) + ".jpg", bytes, base64: base64(bytes) }; }
}

// notice says once, in this browser, where the sound goes.
function notice(opts) {
  try { if (localStorage.getItem(noticeKey) === opts.known.to) return Promise.resolve(true); } catch { /* it asks each time */ }
  return new Promise((done) => {
    const host = document.createElement("div"), root = host.attachShadow({ mode: "open" }), sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    root.adoptedStyleSheets = [sheet];
    root.innerHTML = `<dialog aria-labelledby="t"><h2 id="t">Talk, and show your screen</h2><ul></ul><div class="row"><button type="button" class="no">Not now</button><button type="button" class="main yes">Start to talk</button></div></dialog>`;
    for (const line of [
      "You speak, and the voice does what you ask for on this page. What it passes on shows here as a message.",
      "Your voice goes to " + opts.known.to + ", through OpenRouter. So does your screen, while you show it.",
      ...(opts.goes || []),
      "hi keeps no sound and no pictures. Only a message that says so has a picture with it.",
      "When you say so, the voice presses a button for you, for example Allow, Publish or Change it. It asks you first.",
      "The microphone hears others in the room too. Tell them.",
      "hi can't check sound or pictures for secrets. Don't show passwords or keys.",
      ...(opts.notes || []),
    ]) { const li = document.createElement("li"); li.textContent = line; root.querySelector("ul").append(li); }
    const dialog = root.querySelector("dialog"), close = (yes) => { host.remove(); done(yes); };
    root.querySelector(".no").onclick = () => close(false);
    root.querySelector(".yes").onclick = () => { try { localStorage.setItem(noticeKey, opts.known.to); } catch { /* it asks each time */ } close(true); };
    dialog.addEventListener("cancel", (event) => { event.preventDefault(); close(false); });
    document.body.append(host);
    dialog.showModal();
  });
}

// ---- what the page asks the person, in a dialog of its own: may the app reach
// a site, is this to be deleted. The voice tells it, and presses a button there
// when the person says which one; hi lets it only when they have spoken since
// the question came (talk_asks.go). A dialog has data-voice for that, with
// another value for each question. What is in data-unsaid stays on the page.
let questions = 0;
const seen = (el) => el.checkVisibility ? el.checkVisibility({ visibilityProperty: true }) : el.getClientRects().length > 0, flat = (text) => String(text || "").replace(/\s+/g, " ").trim();
const FIELDS = "input:not([type=checkbox], [type=radio]), textarea, select", PARTS = "button, input, textarea, select";
const asking = {
  open: (opts) => [...document.querySelectorAll("dialog[open][data-voice]")].filter((dialog) => opts.asks?.(dialog) ?? true).pop() || null,
  parts: (dialog) => [...dialog.querySelectorAll(PARTS)].filter((el) => seen(el) && !el.closest("[data-hi-talk]")),
  named: (el) => flat(el.getAttribute("aria-label") || (el.matches("button") ? el.innerText : el.labels?.[0] ? asking.said(el.labels[0]) : el.placeholder || el.title)),
  // said are the words in it, without those on what can be used.
  said(from) {
    const words = [], walk = document.createTreeWalker(from, NodeFilter.SHOW_TEXT);
    for (let node; (node = walk.nextNode());) { const at = node.parentElement; if (at && !at.closest(PARTS + ", [data-unsaid], [data-hi-talk], script, style") && seen(at) && flat(node.data)) words.push(flat(node.data)); }
    return words.join(" ");
  },
  words(dialog) {
    const part = (el) => { const name = "«" + asking.named(el).slice(0, 120) + "»", value = el.closest("[data-unsaid]") ? "" : flat(el.matches("select") ? el.selectedOptions[0]?.textContent : el.value).slice(0, 500); return el.matches("button") ? "button " + name : el.matches("[type=checkbox], [type=radio]") ? "choice " + name + (el.checked ? ", chosen" : "") : "field " + name + (value ? " with «" + value + "»" : ""); };
    const lacks = asking.lacks(dialog);
    return "«" + asking.said(dialog).slice(0, 1500) + "» In it: " + asking.parts(dialog).filter((el) => !el.matches("header button")).map((el) => part(el) + (el.matches(":disabled") ? ", greyed out" : "")).join("; ") + "." + (lacks ? " Still needed from the person: " + lacks + "." : "");
  },
  // lacks is what the browser wants filled in or chosen before it sends a form.
  // It says so to the person alone, and the page stays as it was.
  lacks(from) {
    const lines = new Set();
    for (const el of from.querySelectorAll("input:invalid, textarea:invalid, select:invalid")) {
      if (!seen(el) || el.closest("[data-hi-talk]")) continue;
      if (el.type !== "radio") { lines.add("«" + asking.named(el).slice(0, 120) + "»" + (el.validity.valueMissing ? "" : ", written another way" + (el.title ? " (" + flat(el.title) + ")" : ""))); continue; }
      const group = [...(el.form || from).querySelectorAll("input[type=radio]")].filter((one) => one.name === el.name), about = flat(el.closest("fieldset")?.querySelector("legend")?.textContent);
      lines.add((about ? "«" + about + "», " : "") + "one of " + group.map((one) => "«" + asking.named(one).slice(0, 120) + "»").join(", "));
    }
    return [...lines].join("; ");
  },
  find(dialog, on) {
    const parts = asking.parts(dialog), like = flat(on).replace(/^(the )?(button|choice|field) /i, "").replace(/[«»"“”]/g, "").toLowerCase(), names = parts.map((el) => asking.named(el).toLowerCase());
    for (const fits of [(name) => name === like, (name) => name.startsWith(like), (name) => name.includes(like)]) {
      const all = parts.filter((_, i) => like && fits(names[i])), works = all.filter((el) => !el.matches(":disabled")), found = works.length ? works : all;
      if (found.length === 1) return found[0];
      if (found.length) throw new Error("more than one part of the question is called that: " + found.map((el) => "«" + asking.named(el) + "»").join(", ") + ". Ask the person which one");
    }
    throw new Error("the question has nothing called that. " + asking.words(dialog));
  },
  async press({ on, text, question }, talk) {
    const dialog = asking.open(talk.opts), gone = "that question isn't open any more";
    if (!dialog || talk.question().id !== question) throw new Error(gone);
    const el = asking.find(dialog, on), name = "«" + asking.named(el) + "»", before = asking.words(dialog), said = talk.opts.said?.();
    if (el.matches(":disabled")) throw new Error("nothing was pressed: " + name + " is greyed out now. " + before);
    // The person sees which one it is, before it is pressed.
    el.scrollIntoView({ block: "nearest" });
    el.animate([{ outline: "3px solid var(--link, var(--brand-text))", outlineOffset: "2px" }, { outline: "3px solid var(--link, var(--brand-text))", outlineOffset: "2px" }], 700);
    await wait(500);
    if (!el.isConnected || talk.question().id !== question || asking.open(talk.opts) !== dialog) throw new Error(gone);
    const lacks = el.matches("button") && el.type === "submit" && el.form && !el.form.noValidate && !el.formNoValidate ? asking.lacks(el.form) : "";
    if (el.matches(FIELDS)) {
      let value = String(text ?? "");
      if (el.matches("select")) { const option = [...el.options].find((o) => !o.disabled && flat(o.textContent).toLowerCase() === flat(value).toLowerCase()); if (!option) throw new Error("that list has: " + [...el.options].filter((o) => !o.disabled).map((o) => "«" + flat(o.textContent) + "»").join(", ")); value = option.value; }
      // As typed: a page that keeps the value itself hears it only this way.
      Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, value);
      el.dispatchEvent(new Event("input", { bubbles: true })); el.dispatchEvent(new Event("change", { bubbles: true }));
    } else el.click(); // with something lacking, the browser shows the person where
    if (lacks) throw new Error("nothing was done: " + name + " works only when nothing is lacking. Still needed from the person: " + lacks + ". Tell them, and ask. Press what they choose, and then " + name + " again");
    // What came of it: the question goes, or another comes, or the page says
    // why not.
    let now = dialog, words = before, news = "";
    for (let i = 0; i < 40 && now === dialog && words === before && !news; i++) {
      await wait(100);
      now = asking.open(talk.opts); words = now ? asking.words(now) : "";
      const says = talk.opts.said?.(); if (says && says !== said) news = says;
    }
    if (now) { await wait(300); now = asking.open(talk.opts); if (now) words = talk.asks(true).text; }
    return (el.matches(FIELDS) ? name + " has it now." : "Pressed " + name + ".") + (news ? " The page says: «" + flat(news).slice(0, 400) + "»" : "") + (!now ? " The question is gone from the page." : words === before ? " The question is still there, as it was." : " The page asks now: " + words);
  },
};

// ---- an app in a frame of the page, which the voice reads and uses through
// hi's script in it (helper/hands.js). at gives its window and its origin, once
// the page around it is ready: only that one is asked, and only it is heard.
let asks = 0;
function heard(at, fits, ms, ask) {
  return new Promise((done) => {
    const end = (what) => { clearTimeout(timer); removeEventListener("message", hear); done(what); };
    const hear = (event) => { if (event.source === at.window && event.origin === at.origin && typeof event.data?.hi === "string" && fits(event.data)) end(event.data); };
    const timer = setTimeout(() => end(null), ms);
    addEventListener("message", hear);
    if (ask) at.window.postMessage(ask, at.origin);
  });
}
const NO_ANSWER = "the app's page doesn't answer. It may be busy, or from before hi was updated: load it again, or have the person do it";
// A model asks for several steps at once. They wait for each other, and what
// was planned before a step failed, or before another page came, isn't done.
// The numbers of the parts go on from page to page (after), so that one from
// the page before means nothing on the next.
let line = Promise.resolve(), turned = 0, turn = "", after = 0;
const inTurn = (work) => { const mine = line.then(work); line = mine.catch(() => {}); return mine; };
const counted = (text) => { for (const [, n] of String(text || "").matchAll(/\[p(\d+) /g)) after = Math.max(after, Number(n)); };
const turns = (why) => { turned++; turn = why; };
const inApp = {
  // read gives { url, title, text }: the words in view, and the parts to use.
  read: (at) => inTurn(async () => {
    const id = "v" + ++asks, got = await heard(await at(), (data) => data.id === id, 6000, { hi: "read", id, after });
    if (!got) throw new Error(NO_ANSWER);
    if (got.error) throw new Error(got.error);
    counted(got.text);
    return got;
  }),
  // use does one step there, and says what came of it, also when the step
  // went to another page of the app.
  use(at, args) {
    const planned = turned, since = Date.now();
    return inTurn(async () => {
      // hi waits 70 seconds for a step (talk_places.go), and then says that it
      // failed: one that would end after that isn't begun.
      if (planned === turned && Date.now() - since > 15000) turns("the ones before it took too long");
      if (planned !== turned) throw new Error("this step wasn't done, because " + turn + ". See with page how it stands, and go on from there");
      try { const text = await this.step(await at(), args); counted(text); return text; } catch (error) { turns("the one before it failed"); throw error; }
    });
  },
  async step(at, args) {
    const id = "v" + ++asks; let did = "";
    const first = await heard(at, (data) => { if (data.id === id && data.text) did = data.text; return data.id === id && data.hi === "used" || data.hi === "ready"; }, 24000, { hi: "use", id, after, do: args.do, on: args.on, text: args.text, to: args.to, at: args.at });
    if (!first) throw new Error(NO_ANSWER);
    if (first.error) throw new Error(first.error);
    if (first.id && !first.left) return first.text;
    turns("the one before it led to another page");
    if (first.left && !await heard(at, (data) => data.hi === "ready", 10000)) throw new Error(did + " Then the app went to a page that doesn't answer: it may still be loading, show an error, ask for a sign-in, or be outside of the app");
    const next = "v" + ++asks, there = await heard(at, (data) => data.id === next, 9000, { hi: "use", id: next, after, do: "arrive" });
    if (!there || there.error) throw new Error(did + " Then " + (there?.error || NO_ANSWER));
    return did + " " + there.text;
  },
};

globalThis.hiTalk = {
  get now() { return now; },
  inApp,
  async start(opts) {
    if (now) { now.end(); return null; }
    if (!await notice(opts) || now) return null;
    now = new Talk(opts);
    opts.changed?.(now);
    await now.begin();
    return now;
  },
  // news and working are for a page that knows what happens in it.
  news(text) { now?.send({ t: "news", text }); },
  working(on) { now?.send({ t: "working", on: !!on }); },
  // at is what is open on the page now: a workspace, or a chat.
  at(here) { now?.send({ t: "at", here }); },
};
})();
