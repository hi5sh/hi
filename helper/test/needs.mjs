// What waits for the person on the dev page comes up in front of it, and the
// voice presses there. In a real browser, with a stand-in for the server:
//   node helper/test/needs.mjs [chromium] [folder for pictures]
import { createServer } from "node:http";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import path from "node:path";

const helper = path.join(import.meta.dirname, ".."), root = path.join(helper, "..");
const { chromium } = createRequire(path.join(helper, "chat/package.json"))("playwright-core");
const [executablePath, shots] = process.argv.slice(2);

const files = { "": ["dev/page.html", "text/html; charset=utf-8"], "dev.js": ["dev/dev.js", "text/javascript"], "dev.css": ["dev/dev.css", "text/css"], "presence.js": ["dev/presence.js", "text/javascript"], "canvas.js": ["dev/canvas.js", "text/javascript"], "canvas.css": ["dev/canvas.css", "text/css"], "talk.js": ["talk/talk.js", "text/javascript"], "talk-mic.js": ["talk/talk-mic.js", "text/javascript"], "theme.js": ["dev/theme.js", "text/javascript"], "reveal.js": ["dev/reveal.js", "text/javascript"], "xterm.js": ["../third_party/xterm/xterm.js", "text/javascript"], "xterm-addons.js": [["unicode11", "web-links", "image", "search", "webgl"].map((name) => "../third_party/xterm/addon-" + name + ".js"), "text/javascript"], "addon-fit.js": ["../third_party/xterm/addon-fit.js", "text/javascript"], "xterm.css": ["../third_party/xterm/xterm.css", "text/css"] };
const world = { level: "owner", asks: [], wishes: [], ask: null, screen: "", posts: [], refuse: "", signin: { preview: { who: "off" }, production: { who: "off" }, command: "/hi demo" } };
const state = () => ({ team: "demo", you: "olga@example.com", level: world.level, talk: { model: "A voice", to: "Google" }, workspaces: [{ id: "w1", label: "A chart for sales", branch: "chart", path: "/work/chart", agent: "claude", status: world.ask ? "blocked" : "idle" }], agents: [], status: { production: 3, preview: "chart" }, changes: [{ title: "A chart for sales", tickets: [] }], access: { asks: world.asks }, wishes: world.wishes, tasks: [] });
const chat = () => ({ session: "s1", session_agent: "claude", offset: 1, entries: [], turns: "t", agent: { running: true, agent: "claude", status: world.ask || world.screen ? "blocked" : "idle" }, ask: world.ask, screen: world.screen });
const server = createServer(async (q, r) => {
  const at = new URL(q.url, "http://x").pathname.replace("/__hi/dev/", ""), json = (value, code = 200) => { r.writeHead(code, { "Content-Type": "application/json" }); r.end(JSON.stringify(value)); };
  if (files[at]) {
    r.writeHead(200, { "Content-Type": files[at][1], ...(at ? {} : { "Content-Security-Policy": "default-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self' wss: ws:; img-src 'self' data: blob:; frame-ancestors 'none'" }) });
    return r.end([files[at][0]].flat().map((file) => readFileSync(path.join(helper, file), "utf8")).join("\n"));
  }
  let body = ""; for await (const part of q) body += part;
  if (q.method === "POST") {
    const sent = JSON.parse(body || "{}"); world.posts.push([at, sent]);
    if (at === "api/site") { if (world.refuse) return json({ error: world.refuse }, 409); world.asks = world.asks.filter((a) => a.host !== sent.host); }
    if (at === "api/doors/wish") world.wishes = world.wishes.filter((w) => w.id !== sent.id);
    if (at === "api/chat/answer") world.ask = null;
    if (at === "api/signin") { if (world.refuse && sent.slot === "production") return json({ error: world.refuse }, 409); world.signin[sent.slot] = { who: sent.who }; return json({ message: (sent.slot === "preview" ? "Stage" : "Production") + ": changed.", view: world.signin }); }
    return json({});
  }
  if (at === "api/state") return json(state());
  if (at === "api/chat") return json(chat());
  if (at === "api/signin") return json(world.signin);
  if (at === "api/people") return json({ people: [{ id: "U1", name: "Ari Ek", level: "contributor", in_channel: true }] });
  if (at === "api/tickets") return json({ tickets: [] });
  if (at.startsWith("api/")) return json({});
  r.writeHead(404); r.end();
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));
const url = "http://127.0.0.1:" + server.address().port + "/__hi/dev/";

const browser = await chromium.launch({ ...(executablePath ? { executablePath } : { channel: "chrome" }), args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--autoplay-policy=no-user-gesture-required"] });
const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ["microphone"] }), page = await context.newPage(), errors = [];
page.on("pageerror", (e) => errors.push(e.message));
let step = ""; const say = (what) => { step = what; console.log("· " + what); };
const shot = async (name) => { if (shots) await page.screenshot({ path: path.join(shots, "dev-" + name + ".png") }); };
const up = page.locator("#needs-dialog"), site = (host, more) => ({ host, why: "to read the prices", work: "chart", at: "2026-12-30T08:00:00Z", ...more });
const look = () => page.evaluate(() => { document.dispatchEvent(new Event("visibilitychange")); window.dispatchEvent(new Event("focus")); });
const gone = () => up.waitFor({ state: "hidden", timeout: 15000 }), ready = () => page.waitForTimeout(600);
const posted = async (at) => { for (let i = 0; i < 40; i++) { const found = world.posts.find(([where]) => where === at); if (found) return found[1]; await page.waitForTimeout(100); } assert.fail("nothing came to " + at); };

// The voice: this test is hi's end of its line.
let line, sent = [];
await page.routeWebSocket(/api\/talk/, (ws) => { line = ws; ws.onMessage((m) => { if (typeof m === "string") sent.push(JSON.parse(m)); }); setTimeout(() => ws.send(JSON.stringify({ t: "state", state: "on" })), 50); });
const heard = async (t, what = () => true) => { for (let i = 0; i < 100; i++) { const found = sent.find((m) => m.t === t && what(m)); if (found) return found; await page.waitForTimeout(100); } assert.fail("the page didn't say " + t + ": " + JSON.stringify(sent.slice(-6))); };
let calls = 0;
const use = async (name, args) => { const id = "c" + ++calls; line.send(JSON.stringify({ t: "call", id, name, args })); const m = await heard("result", (m) => m.id === id); return m.text || m.why || JSON.stringify(m); };
const question = async (what) => (await heard("asks", (m) => m.id && what.test(m.text))).id;

try {
  say("a site that the dev box asks for comes up, and Later puts it off");
  world.asks = [site("prices.example", { found: "it is two days old" })];
  await page.goto(url); await up.getByText("prices.example").waitFor({ timeout: 15000 }); await ready(); await shot("site");
  assert.match(await up.innerText(), /to read the prices[^]*two days old/);
  await page.keyboard.press("Enter"); await page.keyboard.press("Space"); await page.mouse.click(4, 4); assert.ok(await up.isVisible()); assert.deepEqual(world.posts.filter(([at]) => at === "api/site"), []);
  await up.getByRole("button", { name: "Later" }).click(); await gone();
  await page.reload(); await page.locator("#chat-sites").getByText("prices.example").waitFor({ timeout: 15000 }); await page.waitForTimeout(1500); assert.ok(!await up.isVisible(), "put off, also when the page is loaded again");
  world.asks = [site("prices.example"), site("maps.example")]; await look(); await up.getByText("maps.example").waitFor({ timeout: 15000 }); await ready(); await shot("sites");
  await up.getByRole("button", { name: "Allow maps.example" }).click(); assert.deepEqual(await posted("api/site"), { host: "maps.example", allow: true });
  await gone();

  say("a question of the coder, and it is back in the chat after it");
  world.posts = []; world.asks = []; world.ask = { question: "Which chart is it to be?", text: ["Which chart is it to be?"], options: [{ key: "1", label: "Bars", detail: "one for each month" }, { key: "2", label: "A line" }] };
  await up.getByText("Which chart is it to be?").first().waitFor({ timeout: 15000 }); await ready(); await shot("asks");
  await up.getByRole("button", { name: "Later" }).click(); await gone(); await page.locator("#chat-log #chat-ask").getByText("Which chart").first().waitFor(); await page.waitForTimeout(2000); assert.ok(!await up.isVisible());
  world.ask = null; await page.waitForTimeout(2200);
  world.ask = { question: "And in which colour?", text: ["And in which colour?"], options: [{ key: "1", label: "Green" }, { key: "2", label: "Blue" }] };
  await up.getByText("And in which colour?").first().waitFor({ timeout: 15000 }); await ready();
  await up.getByRole("button", { name: /Green/ }).click(); assert.equal((await posted("api/chat/answer")).option, 0); await gone();
  world.screen = "Trust this folder?\n1. Yes\n2. No"; await up.getByText("Trust this folder?").waitFor({ timeout: 15000 }); await shot("terminal"); world.screen = ""; await gone();
  assert.ok(await page.evaluate(() => document.querySelector("#chat-log #chat-ask") && document.querySelector(".chat-bottom > #chat-waiting")));

  say("what another program asks for");
  world.wishes = [{ id: "d1", from: "Claude Code", words: "publish the preview", args: { what: "publish" } }]; await look(); await up.getByText("asks you to publish the preview").waitFor({ timeout: 15000 }); await ready(); await shot("wish");
  await up.getByRole("button", { name: "Look at it" }).click(); await page.locator("#release-dialog").waitFor(); assert.equal((await posted("api/doors/wish")).state, "seen"); await page.waitForTimeout(900); assert.ok(!await up.isVisible());
  await page.keyboard.press("Escape"); world.posts = [];

  say("the voice tells what the page asks, and presses it");
  await page.locator("#chat-talk").click(); await page.getByRole("button", { name: "Start to talk" }).click(); await page.locator("#chat-talk[aria-pressed=true]").waitFor();
  world.asks = [site("prices.example", { at: "2026-12-30T09:00:00Z" })]; await look();
  let id = await question(/prices\.example/); await ready(); await shot("voice");
  assert.ok(sent.find((m) => m.id === id).text.includes("button «Allow prices.example»") || /button «Allow»/.test(sent.find((m) => m.id === id).text), sent.find((m) => m.id === id).text);
  assert.match(await use("press_button", { on: "Allow", question: "q0" }), /isn't open|another question|gone/i); assert.deepEqual(world.posts.filter(([at]) => at === "api/site"), []);
  world.refuse = "The proxy doesn't answer."; assert.match(await use("press_button", { on: "Allow", question: id }), /Pressed «Allow[^]*The proxy doesn't answer/); world.refuse = "";
  await page.waitForTimeout(5200); world.posts = [];
  assert.match(await use("press_button", { on: "Allow", question: id }), /Pressed «Allow[^]*gone/); assert.equal((await posted("api/site")).allow, true); await gone();

  say("publish: the voice has the page ask, writes the notes, and publishes");
  world.posts = []; const asked = await use("ask_for", { what: "publish" }); assert.match(asked, /or tell you to[^]*It asks: «Publish v4[^]*field «What changes»/); id = await question(/Publish v4/);
  assert.match(await use("press_button", { on: "What changes", text: "- A chart for sales, in green", question: id }), /has it now/); await shot("publish");
  assert.match(await use("press_button", { on: "Publish", question: id }), /Pressed «Publish/); assert.equal((await posted("api/release")).notes, "- A chart for sales, in green");

  say("who may open the app: the voice has the page ask, with what it is and what it becomes");
  await page.keyboard.press("Escape"); await page.waitForTimeout(5200); world.posts = [];
  const box = page.locator("#ask-dialog"), offText = "No sign-in: everyone who can reach it gets in", stage = { slot: "preview", label: "Stage", now: offText, then: "Sign-in, for owners, and @sales and Anna Berg", who: "chosen", chosen: ["@sales", "U2"] }, live = { slot: "production", label: "Production", now: offText, then: "Sign-in, for owners, and the app's Slack channel", who: "channel", chosen: [] };
  assert.match(await use("ask_for", { what: "sign_in", addresses: [stage, live], note: "" }), /Change who can open Stage and Production\?[^]*Now: No sign-in[^]*New: Sign-in, for owners, and @sales and Anna Berg[^]*button «Cancel»; button «Change it»/);
  id = await question(/Change who can open Stage and Production/); await shot("sign-in"); assert.deepEqual(world.posts, []);
  await page.keyboard.press("Enter"); await box.waitFor({ state: "hidden" }); await page.waitForTimeout(300); assert.deepEqual(world.posts, [], "a key that was meant for the page changes nothing");
  sent = []; await use("ask_for", { what: "sign_in", addresses: [stage, live], note: "" }); id = await question(/Change who can open/);
  assert.match(await use("press_button", { on: "Cancel", question: id }), /gone/); await page.waitForTimeout(300); assert.deepEqual(world.posts, []);
  sent = []; await use("ask_for", { what: "sign_in", addresses: [stage, live], note: "" }); id = await question(/Change who can open/);
  assert.match(await use("press_button", { on: "Change it", question: id }), /Pressed «Change it»[^]*Stage: changed\. Production: changed\./);
  assert.deepEqual(world.posts.filter(([at]) => at === "api/signin").map(([, sent]) => sent), [{ slot: "preview", who: "chosen", chosen: ["@sales", "U2"] }, { slot: "production", who: "channel", chosen: [] }]);
  await page.waitForTimeout(5200); world.posts = []; sent = []; world.refuse = "Slack doesn't answer.";
  await use("ask_for", { what: "sign_in", addresses: [{ ...stage, then: offText, who: "off", chosen: [] }, live], note: "The app also has a public address." }); assert.match(await box.innerText(), /ops channel[^]*public address/);
  await box.getByRole("button", { name: "Change it" }).click(); await heard("news", (m) => /Stage: changed\. That didn't work: Slack doesn't answer/.test(m.text)); world.refuse = "";

  say("and what somebody may do in it");
  await page.waitForTimeout(5200); world.posts = []; sent = [];
  assert.match(await use("ask_for", { what: "user_level", id: "U1", name: "Ari Ek", level: "contributor", to: "developer", data: true }), /what Ari Ek may do in the app\?[^]*Now: Contributor New: Developer They can use Chat[^]*copy of the data in production/);
  id = await question(/Ari Ek/); await shot("level"); assert.deepEqual(world.posts, []);
  assert.match(await use("press_button", { on: "Change it", question: id }), /Ari Ek: Developer/); assert.deepEqual(await posted("api/people"), { user: "U1", level: "developer" });
  assert.match(await use("open", { what: "panel", name: "sign-in" }), /shows it/); await page.locator("#side-signin").waitFor(); assert.match(await use("open", { what: "panel", name: "users" }), /shows it/);

  say("what the person changes in the panel themselves asks as before, and isn't the voice's");
  await page.waitForTimeout(5200); await page.locator("#people").getByRole("radio", { name: "Ari Ek: developer" }).click(); await box.getByText("Make Ari Ek a developer?").waitFor(); assert.ok(!await page.locator("#ask-more").isVisible()); assert.equal(await page.locator("#ask-ok").innerText(), "OK");
  sent = []; await page.waitForTimeout(1000); assert.ok(!sent.some((m) => m.t === "asks" && m.id)); await box.getByRole("button", { name: "Cancel" }).click();

  say("a question of the page's own isn't the voice's, and a developer is asked for no site");
  await page.keyboard.press("Escape"); world.level = "developer"; world.asks = [site("more.example")]; await look(); await page.waitForTimeout(3000); assert.ok(!await up.isVisible());
  world.level = "owner";

  say("on a tablet, and in the light");
  await page.emulateMedia({ colorScheme: "light" }); await page.setViewportSize({ width: 820, height: 1100 }); await look(); await up.getByText("more.example").waitFor({ timeout: 15000 }); await ready(); await shot("tablet");
  assert.deepEqual(errors, []); console.log("everything works");
} catch (e) {
  console.log("FAILED at: " + step + "\n" + e.stack + "\n" + errors.join("\n")); await shot("failed"); process.exitCode = 1;
} finally { await browser.close(); server.close(); server.closeAllConnections(); }
