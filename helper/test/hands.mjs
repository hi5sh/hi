// The voice's hands (helper/hands.js) in a real browser: an app of its own in
// a frame, on another origin than the page around it, used as the pages of hi
// use it.
//   node helper/test/hands.mjs <chromium> [folder for pictures]
// HANDS_BROWSER=webkit or firefox runs it in Playwright's own build of those.
// playwright-core is the chat's.
import { createRequire } from "node:module";
import http from "node:http";
import fs from "node:fs";
import path from "node:path";
import assert from "node:assert/strict";
const kinds = createRequire(new URL("../chat/package.json", import.meta.url))("playwright-core"), kind = kinds[process.env.HANDS_BROWSER || "chromium"];
const [executablePath, shots] = process.argv.slice(2), here = (file) => fs.readFileSync(new URL("../../" + file, import.meta.url), "utf8");

const APP = `<!doctype html><title>The shop</title><style>body{font:15px system-ui;margin:16px} .col{min-height:90px;width:160px;border:1px solid #999;display:inline-block;vertical-align:top;padding:4px;margin:4px} .card{border:1px solid #ccc;padding:6px;margin:3px;background:#fff} #far{margin-top:1400px} .shut{max-height:0;overflow:hidden} #slide{width:200px;height:14px;background:#ddd;position:relative} #knob{position:absolute;left:0;width:14px;height:14px;background:#06c} .sr{position:absolute;opacity:0;width:18px;height:18px}</style>
<h1>Orders</h1>
<nav><a href="/two">Reports</a> <a href="https://elsewhere.example/x">The supplier</a> <a href="/two?tab" target="_blank">Reports beside</a> <a href="#part">A place here</a></nav>
<form id="f"><label for="where">Where are you eating?</label> <input id="where" name="where" autocomplete="off"> <input type="email" placeholder="Your email" required name="mail">
<select id="km" aria-label="Radius"><option value="1">1 km</option><option value="5" selected>5 km</option><option value="10">10 km</option></select>
<label><input type="checkbox" name="open"> Open now</label> <input type="date" aria-label="Day"> <input type="range" aria-label="Spice" min="0" max="10" value="2">
<input type="password" placeholder="Password"> <button>Search</button></form>
<ul id="found"></ul><p id="said" role="status"></p>
<label class="own"><input type="checkbox" class="sr" id="hid"><span>☐</span> Only vegan</label>
<ul id="rows"><li>Milk 2 l <button class="rm">Remove</button></li><li>Oat flour <button class="rm">Remove</button></li></ul>
<div class="col" id="todo"><b>To do</b><div class="card" draggable="true" id="c1">Bake bread</div></div><div class="col" id="done"><b>Finished</b></div>
<div id="slide"><div id="knob" aria-label="Volume knob" role="slider" aria-valuenow="0"></div></div>
<canvas id="map" width="300" height="120" aria-label="Map"></canvas>
<div contenteditable="true" id="note" aria-label="Note" style="border:1px solid #999;min-height:24px">Old words</div>
<button id="broken">Print the list</button> <button id="off" disabled>Pay</button> <button id="slow">Load more</button> <button id="modal">Settings</button> <button id="ask">Empty the cart</button> <button id="dead">Nothing</button> <button id="icon"><svg class="lucide lucide-trash-2" width="16" height="16"><rect width="16" height="16"/></svg></button>
<div class="shut">A secret fold <button>Folded</button></div>
<table><tr><td>7</td><td><button>15</button></td></tr></table>
<dialog id="d"><h2>Settings here</h2><label>Name <input id="nm"></label><button id="close">Close it</button></dialog>
<p id="far">The end of the page <button id="last">The last one</button></p>
<script>
const $ = (id) => document.getElementById(id), log = window.log = [];
for (const t of ["pointerdown","mousedown","pointerup","mouseup","click","dblclick","contextmenu","keydown","input","change"]) addEventListener(t, (e) => log.push(t + ":" + (e.target.id || e.target.tagName)), true);
$("where").addEventListener("input", (e) => { $("said").textContent = "Suggests " + e.target.value; });
$("f").addEventListener("submit", (e) => { e.preventDefault(); const f = new FormData(e.target); $("found").innerHTML = "<li>Pizzeria Roma, " + f.get("where") + "</li><li>Café Two</li>"; $("said").textContent = "Two places within " + $("km").value + " km" + (f.get("open") ? ", open" : ""); });
$("hid").addEventListener("change", (e) => { $("said").textContent = "Vegan " + e.target.checked; });
document.querySelectorAll(".rm").forEach((b) => b.addEventListener("click", () => b.parentElement.remove()));
$("c1").addEventListener("dragstart", (e) => { e.dataTransfer.setData("text/plain", "c1"); });
$("done").addEventListener("dragover", (e) => e.preventDefault()); $("done").addEventListener("drop", (e) => { e.preventDefault(); $("done").append($(e.dataTransfer.getData("text/plain"))); $("said").textContent = "Moved to finished"; });
$("knob").addEventListener("pointerdown", (e) => { $("knob").setPointerCapture(e.pointerId); $("knob").dataset.on = 1; });
$("knob").addEventListener("pointermove", (e) => { if ($("knob").dataset.on && $("knob").hasPointerCapture(e.pointerId)) { const x = Math.max(0, Math.min(186, e.clientX - $("slide").getBoundingClientRect().left)); $("knob").style.left = x + "px"; $("knob").setAttribute("aria-valuenow", Math.round(x / 1.86)); } });
$("knob").addEventListener("lostpointercapture", () => { delete $("knob").dataset.on; $("said").textContent = "Volume " + $("knob").getAttribute("aria-valuenow"); });
$("map").addEventListener("click", (e) => { $("said").textContent = "Pin at " + Math.round(e.offsetX) + "," + Math.round(e.offsetY); });
$("map").addEventListener("wheel", (e) => { e.preventDefault(); $("said").textContent = "Zoom " + (window.zoom = (window.zoom || 0) + 1); }, { passive: false });
$("broken").onclick = () => { fetch("/api/print"); null.x; };
$("slow").onclick = async () => { await new Promise((r) => setTimeout(r, 100)); const a = await (await fetch("/api/slow")).text(); $("said").textContent = a; };
$("modal").onclick = () => $("d").showModal(); $("close").onclick = () => $("d").close();
$("ask").onclick = () => { $("said").textContent = confirm("Really empty it?") ? "Emptied" : "Kept"; };
$("icon").onclick = () => { $("said").textContent = "Binned"; };
$("last").ondblclick = () => { $("said").textContent = "Twice"; document.querySelector("h1").textContent = "Orders, twice"; };
</script><script src="/__hi/helper.js" data-hi-frame></script>`;
const TWO = `<!doctype html><title>Reports</title><h1>Reports of the month</h1><p>Sold: 42</p><a href="/">Back to orders</a><script src="/__hi/helper.js" data-hi-frame></script>`;
const serve = (routes) => new Promise((done) => { const s = http.createServer((q, r) => routes(new URL(q.url, "http://x"), r, q)); s.listen(0, "127.0.0.1", () => done(s)); });
const js = (r, text) => { r.setHeader("Content-Type", "text/javascript"); r.end(text); }, html = (r, text) => { r.setHeader("Content-Type", "text/html; charset=utf-8"); r.end(text); };
let around = "", uses = true;
const extra = process.env.HANDS_PAGES || ""; // a folder with more pages, by hand
const app = await serve((url, r) => {
  if (url.pathname === "/__hi/helper.js" && url.searchParams.has("hands")) return js(r, `const USES = ${uses};\n` + here("helper/hands.js"));
  if (url.pathname === "/__hi/helper.js") return js(r, `(() => {\n"use strict";\nconst DEV_PAGES = ${JSON.stringify([around])};\n${here("third_party/finder/finder.js").replace(/^export /gm, "")}\n${here("helper/helper.js")}\n})();`);
  if (url.pathname === "/api/slow") return setTimeout(() => r.end("Came late"), 900);
  if (url.pathname === "/api/print") { r.statusCode = 500; return r.end("no"); }
  if (url.pathname === "/two") return html(r, TWO);
  if (extra && url.pathname.startsWith("/x/")) { const file = path.join(extra, path.basename(url.pathname)); return /\.js$/.test(file) ? js(r, fs.readFileSync(file)) : html(r, fs.readFileSync(file, "utf8")); }
  return html(r, APP);
});
const page0 = await serve((url, r) => url.pathname === "/talk.js" ? js(r, here("helper/talk/talk.js")) : html(r, `<!doctype html><title>hi</title><style>body{margin:0;display:flex}iframe{width:900px;height:700px;border:0;border-left:1px solid #999}aside{width:300px}</style><aside><textarea id="t"></textarea><button id="allow" onclick="window.pressed=1">Allow</button></aside><iframe sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-popups" src="http://localhost:${app.address().port}${process.env.HANDS_AT || "/"}"></iframe><script src="/talk.js"></script>`));
around = "http://127.0.0.1:" + page0.address().port;

const browser = await kind.launch({ ...(executablePath ? { executablePath } : {}), headless: !process.env.HEADED }), page = await browser.newPage({ viewport: { width: 1200, height: 700 } }), logs = [];
page.on("pageerror", (e) => logs.push(e.message));
let step = ""; const say = (what) => { step = what; console.log("· " + what); };
const at = `() => ({ window: document.querySelector("iframe").contentWindow, origin: "http://localhost:${app.address().port}" })`;
const read = () => page.evaluate(`hiTalk.inApp.read(${at}).then((got) => got.text)`);
const use = async (args, want) => {
  const began = Date.now(), came = await page.evaluate(`hiTalk.inApp.use(${at}, ${JSON.stringify(args)}).catch((e) => "NO: " + e.message)`);
  if (process.env.TALKS) console.log("   " + JSON.stringify(args) + " (" + (Date.now() - began) + " ms)\n      " + came.replace(/\n/g, "\n      "));
  if (want) assert.match(came, want, JSON.stringify(args) + ": " + came);
  return came;
};
const shot = async (name) => { if (shots) await page.screenshot({ path: path.join(shots, name + ".png") }); };
const frame = page.frameLocator("iframe"), inside = () => page.frames().find((f) => f.url().includes("localhost"));
if (extra) { globalThis.bench = { page, use, read, frame, inside, shot, at }; await page.goto(around); await page.waitForTimeout(800); try { await import(path.join(extra, "walk.mjs")); } catch (e) { console.log("✗", e.message); process.exitCode = 1; } await browser.close(); app.close(); page0.close(); process.exit(); }
try {
  await page.goto(around); await frame.locator("#last").waitFor(); await page.waitForTimeout(300);

  say("it reads the words in view, and the parts with their numbers");
  let text = await read();
  if (process.env.TALKS) console.log(text);
  assert.match(text, /\[p\d+ link «Reports»\]/); assert.match(text, /\[p\d+ field «Where are you eating\?», empty\]/); assert.match(text, /list «Radius»: 5 km \(its choices: 1 km, 5 km, 10 km\)/);
  assert.match(text, /checkbox «Open now», off/); assert.match(text, /checkbox «☐ Only vegan», off\]\n/); assert.match(text, /button «Pay», switched off/); assert.match(text, /can be dragged/); assert.match(text, /button «picture trash-2»/);
  assert.match(text, /password or a card, «Password»/); assert.doesNotMatch(text, /secret fold|Folded/); assert.match(text, /Out of view, to scroll to: .*The last one/);

  say("it types, chooses, ticks and sends a form, and tells what came");
  await use({ do: "type", on: "Where are you eating?", text: "Göteborg" }, /Typed «Göteborg» in field «Where are you eating\?»\.[^]*Suggests Göteborg/);
  await use({ do: "click", on: "Search" }, /The browser holds the form back, at «Your email»/);
  await use({ do: "type", on: "Your email", text: "a@example.com" }, /Your email»: a@example.com/);
  await use({ do: "type", on: "Radius", text: "10 km" }, /Chose «10 km»/);
  await use({ do: "click", on: "Open now" }, /checkbox «Open now», on/);
  await use({ do: "click", on: "Search" }, /Pizzeria Roma, Göteborg[^]*Two places within 10 km, open/); await shot("hands-form");
  await use({ do: "type", on: "Where are you eating?", text: "Malmö" }, /Suggests Malmö/); assert.equal(await frame.locator("#where").inputValue(), "Malmö");
  await use({ do: "press", text: "Enter" }, /Pizzeria Roma, Malmö/);
  await use({ do: "type", on: "Day", text: "2026-12-31" }, /Set field «Day» to 2026-12-31/); await use({ do: "type", on: "Day", text: "tomorrow" }, /NO: .*written as 2026-12-31/);
  await use({ do: "type", on: "Spice", text: "7" }, /to 7/); await use({ do: "drag", on: "Spice", to: "100%,50%" }, /to 10/);
  await use({ do: "type", on: "Note", text: "New words" }, /New words/); assert.equal((await frame.locator("#note").innerText()).trim(), "New words");
  await use({ do: "click", on: "Only vegan" }, /Vegan true/);
  await use({ do: "type", on: "Password", text: "x" }, /NO: /); assert.equal(await frame.locator("[type=password]").inputValue(), "");

  say("a click is what a real one is");
  await inside().evaluate(() => { log.length = 0; });
  await use({ do: "click", on: "Nothing" }, /Clicked button «Nothing»\. (Nothing changed on the page|The words on the page are as before)/);
  assert.deepEqual((await inside().evaluate(() => log)).filter((one) => one.endsWith(":dead")), ["pointerdown:dead", "mousedown:dead", "pointerup:dead", "mouseup:dead", "click:dead"]);
  await use({ do: "double_click", on: "The last one" }, /Double clicked[^]*Orders, twice/);
  await use({ do: "scroll", to: "top" }, /Scrolled top/);

  say("which one is meant");
  await use({ do: "click", on: "Remove" }, /NO: 2 parts fit «Remove»: \[p\d+ button «Remove»\] by «Milk 2 l.*Oat flour/);
  text = await read(); const oat = /Oat flour[^\n]*?\[(p\d+) button «Remove»/.exec(text)[1];
  await use({ do: "click", on: oat }, /Gone: .*Oat flour/); assert.equal(await frame.locator("#rows li").count(), 1);
  await use({ do: "click", on: oat }, /NO: p\d+ isn't on the page any more/); assert.equal(await frame.locator("#rows li").count(), 1);
  await use({ do: "click", on: "15" }, /Clicked button «15»/); await use({ do: "click", on: "Buy a boat" }, /NO: nothing on the page is called «Buy a boat»\. There is: /);

  say("it drags: cards the browser drags, and knobs the app drags");
  await use({ do: "drag", on: "Bake bread", to: "Finished" }, /Moved to finished/); assert.equal(await frame.locator("#done #c1").count(), 1);
  await use({ do: "drag", on: "Bake bread", to: "To do" }, /takes nothing there/);
  await use({ do: "drag", on: "Volume knob", to: "right 93" }, /Volume 5\d/);
  await use({ do: "click", on: "Map", at: "50%,25%" }, /Pin at 150,30/); await use({ do: "scroll", on: "Map", to: "up" }, /Turned the wheel up[^]*Zoom 4/); await shot("hands-map");

  say("what goes wrong is told");
  await use({ do: "click", on: "Print the list" }, /Errors: [^]*null[^]*GET \/api\/print answered 500|Errors: [^]*GET \/api\/print answered 500[^]*null/);
  await use({ do: "click", on: "Pay" }, /NO: button «Pay» is switched off now/);
  await use({ do: "click", on: "Load more" }, /Came late/);
  await use({ do: "click", on: "Empty the cart" }, /asked «Really empty it\?», and got Cancel\. To say OK[^]*Kept/); await use({ do: "click", on: "Empty the cart", text: "ok" }, /got OK\.[^]*Emptied/);

  say("a dialog lies over the rest");
  await use({ do: "click", on: "Settings" }, /Settings here/); await shot("hands-dialog");
  await use({ do: "click", on: "Search" }, /NO: something lies over button «Search», so it can't be reached: «Settings here/);
  await use({ do: "type", on: "Name", text: "Bo" }, /field «Name»: Bo/); await use({ do: "press", text: "Escape" }, /Gone: .*Settings here/);

  say("only the app: a link out of it isn't followed, and no history but its own");
  await use({ do: "click", on: "The supplier" }, /leads out of the app, to «https:\/\/elsewhere.example\/x», so it wasn't followed/);
  await use({ do: "go", text: "https://elsewhere.example/" }, /NO: that is outside of the app/); await use({ do: "go", text: "back" }, /NO: the app has no page to go back to/);
  await use({ do: "click", on: "Allow" }, /NO: nothing on the page is called «Allow»/); assert.equal(await page.evaluate(() => window.pressed), undefined);

  say("another page of the app, there and back");
  await use({ do: "click", on: "Reports" }, /Clicked link «Reports»\. The page is \/two, «Reports»\. In view:[^]*Sold: 42/);
  const back = await use({ do: "go", text: "back" }); if (/no page to go back to/.test(back)) await use({ do: "go", text: "/" }, /The page is \/,/); else assert.match(back, /Went back\. The page is \/, «The shop»/);
  await use({ do: "click", on: "Reports beside" }, /The page is \/two\?tab/); await use({ do: "go", text: "/" }, /The page is \/,/);
  await use({ do: "press", text: "Tab" }, /\w/); await use({ do: "hover", on: "Search" }, /Pointed at button «Search»/);
  const late = use({ do: "wait", text: "came in" }, /«came in» is there, after [\d.]+ s\.[^]*A word came in/);
  await inside().evaluate(() => { setTimeout(() => { document.getElementById("said").textContent = "A word came in"; }, 900); }); await late;

  say("steps planned at once wait for each other, and stop when one fails or the page is another");
  const all = (list) => page.evaluate(`Promise.all(${JSON.stringify(list)}.map((args) => hiTalk.inApp.use(${at}, args).catch((e) => "NO: " + e.message)))`);
  let came = await all([{ do: "type", on: "Where are you eating?", text: "Lund" }, { do: "press", text: "Control+A" }, { do: "press", text: "Backspace" }]);
  assert.match(came.join("\n"), /»: Lund\][^]*Pressed Control\+A[^]*»?, empty\]/); assert.equal(await frame.locator("#where").inputValue(), "");
  came = await all([{ do: "click", on: "Buy a boat" }, { do: "click", on: "Remove" }]); assert.match(came[1], /NO: this step wasn't done, because the one before it failed/); assert.equal(await frame.locator("#rows li").count(), 2);
  const old = /\[(p\d+) button «Search»/.exec(await read())[1];
  came = await all([{ do: "click", on: "Reports" }, { do: "click", on: "p1" }]); assert.match(came[0], /The page is \/two/); assert.match(came[1], /NO: this step wasn't done, because the one before it led to another page/);
  await use({ do: "click", on: old }, /NO: p\d+ isn't on the page any more/); await use({ do: "go", text: "/" }, /The page is \/,/);

  await use({ do: "go", text: "/__hi/dev/" }, /NO: that address is hi's own/);

  say("the person's own hand goes first");
  const typed = use({ do: "type", on: "Where are you eating?", text: "A long line of words, for time to take over" });
  await page.waitForTimeout(350); await inside().locator("h1").click({ force: true, noWaitAfter: true }); assert.match(await typed, /NO: the person took the mouse/);

  say("another page can't ask, and production is only read");
  uses = false; await use({ do: "go", text: "/" }); await use({ do: "click", on: "Search" }, /NO: this is the app in production/); assert.match(await read(), /button «Search»/);
  assert.deepEqual(logs.filter((one) => !/reading 'x'|"x" of null|null is not an object/.test(one)), []);
  console.log("hands ok");
} catch (error) { console.log("✗ " + step + "\n" + error.message); await shot("hands-failed"); process.exitCode = 1; }
await browser.close(); app.close(); page0.close();
