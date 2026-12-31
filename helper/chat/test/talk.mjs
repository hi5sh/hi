// Talk in a real browser, on the demo chat (TestChatDemo), whose voice is
// made up: it hears one sentence, passes it on, and hums.
//   HI_CHAT_DEMO=8975 go test -run TestChatDemo -timeout 0 ./internal/cli &
//   xvfb-run -a node helper/chat/test/talk.mjs 8975 <chromium> <speech.wav> [folder for pictures]
import { chromium } from "playwright-core";
import path from "node:path";
import assert from "node:assert/strict";

const [port = "8975", executablePath, wav, shots] = process.argv.slice(2);
const demo = "http://127.0.0.1:" + port, ticket = async () => (await fetch(demo + "/ticket")).text(), asked = async () => (await fetch(demo + "/asked")).text();
const browser = await chromium.launch({ executablePath, headless: false, args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--use-file-for-fake-audio-capture=" + wav, "--auto-accept-this-tab-capture", "--autoplay-policy=no-user-gesture-required"] });
const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ["microphone"] });
// An iPad's sound, as WebKit has it: another app can take it, and what then
// helps differs. __sound.taken() and free() play the other app.
await context.addInitScript(() => {
  const session = { state: "active" }, sound = window.__sound = { session, made: [], tracks: [], resumes: 0 };
  Object.defineProperty(navigator, "audioSession", { value: session });
  const Real = window.AudioContext, now = () => sound.made.at(-1);
  window.AudioContext = class extends Real {
    constructor(options) { super(options); sound.made.push(this); }
    get state() { return this.says || super.state; }
    get currentTime() { return this.stuck ?? super.currentTime; }
    resume() {
      sound.resumes++;
      if (this.needs === "new" || this.needs === "suspend") return new Promise(() => {});
      this.says = this.stuck = undefined; session.state = "active";
      return super.resume();
    }
    suspend() { if (this.needs === "suspend") this.needs = ""; return super.suspend(); }
  };
  const show = navigator.mediaDevices.getDisplayMedia.bind(navigator.mediaDevices);
  navigator.mediaDevices.getDisplayMedia = (want) => { sound.asked = want; return show(want); };
  const ask = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
  navigator.mediaDevices.getUserMedia = async (want) => { const stream = await ask(want); sound.tracks.push(stream.getAudioTracks()[0]); return stream; };
  sound.taken = ({ says = "interrupted", needs = "" } = {}) => {
    const ctx = now(); ctx.stuck = ctx.currentTime; ctx.says = says; ctx.needs = needs; session.state = "interrupted"; sound.resumes = 0;
    Object.defineProperty(sound.tracks.at(-1), "muted", { value: true, configurable: true });
  };
  sound.free = () => { const ctx = now(); if (ctx.says === "interrupted") ctx.says = "suspended"; session.state = "active"; };
});
const page = await context.newPage(), logs = [];
page.on("pageerror", (e) => logs.push("ERROR " + e.message));
page.on("console", (m) => { if (["error", "warning"].includes(m.type())) logs.push(m.text().slice(0, 300)); });
let step = ""; const say = (what) => { step = what; console.log("· " + what); };
// use has the voice use one of its tools, and gives what came of it.
const use = async (tool, args, want) => {
  const answer = await (await fetch(demo + "/voice?tool=" + tool, { method: "POST", body: JSON.stringify(args) })).text();
  assert.match(answer, want, tool + " " + JSON.stringify(args) + ": " + answer);
};
// says has the person say something: the voice presses nothing before that.
const says = async (words) => { await page.waitForTimeout(3200); assert.equal(await (await fetch(demo + "/voice?hears=" + encodeURIComponent(words), { method: "POST" })).text(), "heard"); };
const shot = async (name) => { if (shots) await page.screenshot({ path: path.join(shots, name + ".png") }); };
const bar = page.locator("[data-hi-talk]");
try {
  await page.goto(await ticket());
  const open = page.getByRole("button", { name: "Open Chat" }), box = page.locator(".composer textarea"); // the first time only
  await open.or(box).waitFor(); if (await open.isVisible()) await open.click();
  await box.waitFor();

  say("the first time, it says where the sound goes");
  await page.getByRole("button", { name: "Talk, and show your screen" }).click();
  await page.getByText("Your voice goes to Google, through OpenRouter.").waitFor(); await shot("talk-notice");
  await page.getByRole("button", { name: "Not now" }).click(); assert.equal(await bar.count(), 0);
  await page.getByRole("button", { name: "Talk, and show your screen" }).click();
  await page.getByRole("button", { name: "Start to talk" }).click();
  await bar.getByText("Listens").waitFor({ timeout: 8000 }); await shot("talk-on");

  say("the screen is shown, and what is said becomes a message with its picture");
  await bar.getByRole("button", { name: "Show my screen" }).click(); await bar.getByText("Shown").waitFor();
  const wanted = await page.evaluate(() => window.__sound.asked);
  assert.ok(!wanted.preferCurrentTab && wanted.monitorTypeSurfaces === "include" && wanted.selfBrowserSurface === "include", "tabs, windows and screens can be chosen");
  await page.locator(".question").getByText("By voice: Tell me about heat pumps, slowly").waitFor({ timeout: 20000 });
  await page.locator(".question img").first().waitFor(); await bar.getByText("The chat has it, and answers.").waitFor(); await shot("talk-told");
  assert.ok((await asked()).includes("image_url"), "the picture went to the model");

  say("the answer is told, and other views keep the bar");
  await page.getByRole("button", { name: "Apps", exact: true }).click(); await page.waitForTimeout(400); await shot("talk-floats");
  assert.ok(await bar.evaluate((b) => b.classList.contains("floats") && b.isConnected));
  await bar.getByText("News: [hi] The chat has answered").waitFor({ timeout: 20000 });
  await page.locator(".chats a").first().click(); await page.locator(".composer textarea").waitFor(); await page.waitForTimeout(400);
  assert.ok(await bar.evaluate((b) => !b.classList.contains("floats")), "it is back over the box");

  say("its tools reach what isn't open, and the page follows");
  await use("look", { what: "overview" }, /open on the screen/);
  await use("start", { what: "chat", text: "Three names for a cat" }, /answers/);
  await page.locator(".question").getByText("By voice: Three names for a cat").waitFor();
  await page.waitForTimeout(3000); // it is kept, with its name
  await use("change", { what: "title", to: "Names for a cat" }, /«Names for a cat»/);
  await page.locator(".chats .now").getByText("Names for a cat").waitFor();
  await use("open", { what: "chat", name: "heat pumps" }, /shows the chat/);
  await page.locator(".question").getByText("By voice: Tell me about heat pumps, slowly").waitFor();
  await use("change", { what: "title", to: "Pumps" }, /«Pumps»/); await page.locator(".chats .now").getByText("Pumps").waitFor();
  await use("look", { what: "chats", name: "cat" }, /^(?!.*Pumps).*Names for a cat/s);
  await use("change", { what: "model", to: "sonnet" }, /The next answer in this chat is from .*Sonnet/);
  await use("start", { what: "job", text: "What changed in the rules?", name: "Rules", every: "week", day: 1, at: "08:00" }, /every Monday at 08:00/);
  await page.getByRole("heading", { name: "Jobs" }).waitFor(); await page.getByText("Rules", { exact: true }).waitFor(); await shot("talk-job");
  await use("open", { what: "settings" }, /shows it/); await page.getByRole("heading", { name: "How to answer" }).waitFor();
  await use("open", { what: "chat", name: "the moon" }, /no chat is called/);

  say("what can't be undone waits for the person's word");
  await use("press_button", { on: "Delete" }, /the page asks nothing now/);
  await use("ask_for", { what: "delete_chat", name: "cat" }, /until they press the button there, or tell you to\. It asks: «Delete this chat\? [^]*Names for a cat[^]*» In it: button «Keep it»; button «Delete»\./);
  await use("press_button", { on: "Delete" }, /nothing was pressed: the person has said nothing since/);
  const dialog = page.getByRole("dialog", { name: "Delete this chat?" }); await dialog.getByText("Names for a cat", { exact: true }).waitFor(); await shot("talk-ask");
  assert.ok(await dialog.locator("[data-hi-talk]").getByText(/Listens|Speaks/).isVisible(), "the bar is in the question, where it can be used");
  await says("No, keep it"); await use("press_button", { on: "keep it" }, /Pressed «Keep it»\. The question is gone/); assert.equal(await dialog.count(), 0);
  await page.waitForTimeout(400); assert.ok(await bar.isVisible(), "and then where it was");
  await use("look", { what: "chats", name: "cat" }, /Names for a cat/);
  await use("ask_for", { what: "delete_job", name: "rules" }, /until they press/);
  await use("press_button", { on: "Burn it" }, /nothing was pressed/); await says("Yes, delete it");
  await use("press_button", { on: "Burn it" }, /the question has nothing called that\. «Delete this job\?/);
  await use("press_button", { on: "Delete" }, /Pressed «Delete»\.[^]*(gone|The job is deleted)/); await page.getByText("The job is deleted.").waitFor();
  await use("look", { what: "jobs" }, /There are no jobs/);
  await use("open", { what: "chat", name: "pumps" }, /shows the chat/);

  say("it uses the app beside the chat itself, and that can be undone");
  await use("use", { do: "click", on: "Add" }, /no app is beside this chat/);
  await use("start", { what: "app", text: "Build me an app for who has which tool" }, /answers/);
  const app = page.frameLocator(".panel iframe"), build = page.getByRole("dialog", { name: "Build Tool loans?" });
  await build.waitFor({ timeout: 15000 }); await bar.getByText("The page asks the person something now").waitFor({ timeout: 25000 }); await shot("talk-build");
  await says("Yes, but not the files"); await use("press_button", { on: "files.example" }, /Pressed «files\.example/); assert.ok(!await build.getByLabel(/^files\.example/).isChecked());
  await use("press_button", { on: "Build" }, /Pressed «Build»/); await app.getByText("Tool loans, part 1").waitFor({ timeout: 20000 });
  await use("page", {}, /The app beside the chat, «Tool loans»[^]*\[p\d+ field «A loan», empty\]/);
  await page.locator(".panel").getByLabel("Close").click(); // it opens again by itself
  await use("use", { do: "type", on: "A loan", text: "A drill for Bo" }, /Typed «A drill for Bo»/); await shot("talk-hand");
  await use("use", { do: "press", text: "Enter" }, /New on the page:[^]*A drill for Bo\./);
  await use("use", { do: "click", on: "Remind them" }, /Errors: [^]*sendReminder is not defined/);
  await use("use", { do: "click", on: "Close" }, /nothing on the page is called/); assert.ok(await page.locator(".panel iframe").isVisible(), "hi's own buttons are out of its reach");
  await page.locator(".panel").getByLabel("More for this app").click(); await page.getByText("Undo what the voice did").click();
  await page.getByText("Undo what the voice did in this talk?").waitFor(); await shot("talk-hand-undo"); await page.getByRole("button", { name: "Undo", exact: true }).click();
  await page.getByText("It is as it was before.").waitFor(); await app.getByText("Tool loans, part 1").waitFor({ timeout: 15000 }); await page.waitForTimeout(500);
  assert.doesNotMatch(await app.locator("#k").innerText(), /drill/);
  // A live model asks for several steps at once: one copy, from before the first.
  const some = (...list) => Promise.all(list.map(async ([tool, args], i) => { await page.waitForTimeout(60 * i); return (await fetch(demo + "/voice?tool=" + tool, { method: "POST", body: JSON.stringify(args) })).text(); }));
  let came = await some(["use", { do: "type", on: "A loan", text: "A saw" }], ["use", { do: "press", text: "Enter" }], ["use", { do: "type", on: "A loan", text: "A rake" }], ["use", { do: "press", text: "Enter" }], ["page", {}]);
  assert.match(came[4], /A saw\. ?A rake\./, came.join("\n"));
  await page.locator(".panel").getByLabel("More for this app").click(); await page.getByText("Undo what the voice did").click(); await page.getByRole("button", { name: "Undo", exact: true }).click();
  await page.getByText("It is as it was before.").last().waitFor(); await app.getByText("Tool loans, part 1").waitFor({ timeout: 15000 }); await page.waitForTimeout(500);
  assert.doesNotMatch(await app.locator("#k").innerText(), /saw|rake/);
  came = await some(["use", { do: "type", on: "A loan", text: "A hammer for Bo and Cy" }], ["use", { do: "press", text: "Enter" }], ["stop", {}]);
  assert.match(came[0], /Typed/); assert.match(came[1], /this step wasn't done, because the person said stop/, came.join("\n")); assert.doesNotMatch(await app.locator("#k").innerText(), /hammer/);
  await use("open", { what: "chat", name: "pumps" }, /shows the chat/);

  say("the coder asks for a site: it comes up by itself, and the voice allows it when told");
  await use("open", { what: "app", name: "tool loans" }, /is open/);
  for (const part of [2, 3]) { await use("tell", { to: "coder", text: "Once more" }, /has it/); await app.getByText("Tool loans, part " + part).waitFor({ timeout: 25000 }); }
  const site = page.getByRole("dialog", { name: "Tool loans asks to reach a site" });
  await site.getByText("asks to reach post.example").waitFor({ timeout: 25000 }); await shot("talk-site");
  await use("page", {}, /The app beside the chat/);
  await use("press_button", { on: "Allow" }, /nothing was pressed/); assert.ok(await site.isVisible());
  await says("Ja, tillåt den"); await use("press_button", { on: "Allow" }, /Pressed «Allow»\. The question is gone/); assert.equal(await site.count(), 0);
  await use("ask_for", { what: "allow_site" }, /It asks: «The sites Tool loans may reach[^]*post\.example[^]*button «Remove post\.example»[^]*field «Another site»/);
  await says("Add one more"); await use("press_button", { on: "Another site", text: "inside.example" }, /«Another site» has it now/);
  await use("press_button", { on: "Allow" }, /The page asks now: [^]*(private|inside|isn't|address)/); await use("press_button", { on: "Close" }, /The question is gone/);

  say("a form that lacks something: the voice hears what, and a button that is greyed out says so");
  for (const text of ["And once more", "And again"]) await use("tell", { to: "coder", text }, /has it/); // the second waits for the first
  await use("ask_for", { what: "promote_app", name: "tool loans" }, /«Make Tool loans a hi app[^]*Its coder still works on it[^]*button «Not now»; button «Create», greyed out\. Still needed from the person: «Who needs access\?», one of «Only me, to begin with», /);
  await says("Yes, create it"); await use("press_button", { on: "Create" }, /nothing was pressed: «Create» is greyed out now/);
  const promote = page.getByRole("dialog", { name: "Make Tool loans a hi app" }), create = promote.getByRole("button", { name: "Create" });
  await page.waitForFunction(() => [...document.querySelectorAll("dialog button")].some((b) => b.textContent === "Create" && !b.disabled), null, { timeout: 25000 });
  await use("press_button", { on: "Create" }, /nothing was done: «Create» works only when nothing is lacking\. Still needed from the person: «Who needs access\?», one of «Only me[^]*and then «Create» again/); assert.ok(await create.isVisible()); await shot("talk-lacks");
  await use("press_button", { on: "Only me, to begin with" }, /^(?![^]*Still needed)[^]*«Only me, to begin with», chosen/);
  await use("press_button", { on: "Its name", text: "Tool Loans!" }, /Still needed from the person: «Its name», written another way \(Lowercase letters/);
  await use("press_button", { on: "Its name", text: "tool-loans" }, /^(?![^]*Still needed)[^]*has it now/);
  await use("press_button", { on: "Create" }, /Pressed «Create»\. The page says: «It becomes a hi app now/); assert.equal(await promote.count(), 0);
  await use("open", { what: "chat", name: "pumps" }, /shows the chat/);

  say("off, paused, and on again");
  await page.keyboard.press("Alt+KeyM"); await bar.getByText("The microphone is off").waitFor(); await shot("talk-off"); await page.keyboard.press("Alt+KeyM");
  await bar.getByRole("button", { name: "Pause" }).click(); await bar.getByText("Paused.").waitFor(); await shot("talk-paused");
  await bar.getByRole("button", { name: "Go on" }).click(); await bar.getByText("Listens").waitFor();
  assert.match(await bar.locator(".cost").textContent(), /^\$0\.\d\d$/);

  say("another app takes the sound, and the voice comes back after it");
  const sound = (what, ...args) => page.evaluate(([what, args]) => { const s = window.__sound; return typeof s[what] === "function" ? s[what](...args) : Array.isArray(s[what]) ? s[what].length : s[what]; }, [what, args]);
  const taken = bar.getByText("Another app has the sound"), listens = bar.getByText(/^(Listens|Speaks)$/);
  await sound("taken"); await taken.waitFor({ timeout: 3000 }); await shot("talk-taken");
  for (const width of [555, 390]) { await page.setViewportSize({ width, height: 700 }); await page.waitForTimeout(300); await shot("talk-taken-" + width); assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.ok(await bar.locator(".words").evaluate((w) => [...w.children].every((c) => c.scrollWidth <= c.clientWidth && c.scrollHeight <= c.clientHeight + 1)), "all of its words are seen at " + width); }
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.waitForTimeout(3000); assert.equal(await sound("resumes"), 0, "it doesn't take the sound from the other app");
  let mics = await sound("tracks");
  await sound("free"); await listens.waitFor({ timeout: 4000 }); assert.equal(await sound("tracks"), mics + 1, "a new microphone for the silent one");
  // What the browser calls running is silent, before and after (bug 283419).
  await sound("taken", { says: "running", needs: "suspend" }); await taken.waitFor({ timeout: 3000 });
  await sound("free"); await listens.waitFor({ timeout: 6000 });
  // Only a new sound helps.
  let made = await sound("made");
  await sound("taken", { says: "running", needs: "new" }); await taken.waitFor({ timeout: 3000 });
  await sound("free"); await listens.waitFor({ timeout: 9000 }); assert.equal(await sound("made"), made + 1);
  // The person takes it while the other app plays.
  await sound("taken"); await taken.waitFor({ timeout: 3000 });
  await bar.getByRole("button", { name: "Take it back" }).click(); await listens.waitFor({ timeout: 4000 });
  await page.waitForTimeout(2500); assert.equal(await taken.count(), 0, "and it stays"); assert.ok(await listens.isVisible());
  await use("look", { what: "overview" }, /open on the screen/);

  say("on a phone, and in the dark");
  await page.setViewportSize({ width: 390, height: 780 }); await page.waitForTimeout(400); await shot("talk-phone");
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.setViewportSize({ width: 1280, height: 800 }); await page.emulateMedia({ colorScheme: "dark" }); await shot("talk-dark");

  say("the end");
  await bar.getByRole("button", { name: "End the talk" }).click(); assert.equal(await bar.count(), 0);
  await page.getByRole("button", { name: "Talk, and show your screen" }).filter({ visible: true }).waitFor();
  assert.deepEqual(logs.filter((l) => !/Content Security Policy|camera is not allowed|status of (4\d\d|5\d\d)|sendReminder/.test(l)), [], "the console");
  console.log("everything works");
} catch (e) {
  await shot("talk-failed").catch(() => {});
  console.error("FAILED at: " + step + "\n" + e.stack.slice(0, 1500) + "\n" + logs.slice(-8).join("\n") + "\nthe bar: " + await bar.locator(".words").textContent({ timeout: 500 }).catch(() => "none"));
  process.exitCode = 1;
} finally { await browser.close(); }
