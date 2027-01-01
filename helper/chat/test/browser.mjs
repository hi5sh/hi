// The page in a real browser, on the demo chat (TestChatDemo):
//   HI_CHAT_DEMO=8975 go test -run TestChatDemo -timeout 0 ./internal/cli &
//   node helper/chat/test/browser.mjs 8975 [chromium] [folder for pictures]
// PART=apps, PART=ai or PART=chat runs a part, each on a demo of its own.
import { chromium } from "playwright-core";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import assert from "node:assert/strict";

const [port = "8975", executablePath, shots] = process.argv.slice(2);
const demo = "http://127.0.0.1:" + port, ticket = async (who = "") => (await fetch(demo + "/ticket?who=" + who)).text(), asked = async () => (await fetch(demo + "/asked")).text();
const browser = await chromium.launch(executablePath ? { executablePath } : { channel: "chrome" });
const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, acceptDownloads: true, permissions: ["clipboard-read", "clipboard-write"] });
const page = await context.newPage(), logs = [], elsewhere = [];
const start = new URL(await ticket()).origin;
page.on("pageerror", (e) => logs.push("ERROR " + e.message));
page.on("console", (m) => { if (["error", "warning"].includes(m.type())) logs.push(m.text().slice(0, 300)); });
context.on("request", (q) => { if (!q.url().startsWith(start) && !/^(data|blob):/.test(q.url()) && !/^http:\/\/[a-z0-9-]+\.localhost:/.test(q.url())) elsewhere.push(q.url()); });
// The made page tries, and its policy stops it before it leaves.
context.on("requestfailed", (q) => { const at = elsewhere.indexOf(q.url()); if (at >= 0 && /csp/i.test(q.failure()?.errorText || "")) elsewhere.splice(at, 1); });
let step = ""; const part = (name) => !process.env.PART || process.env.PART === name;
const say = (what) => { step = what; console.log("· " + what); };
const shot = async (name) => { if (shots) await page.screenshot({ path: path.join(shots, name + ".png") }); };
const answers = () => page.locator(".answer").count();
const settled = () => page.waitForFunction(() => !document.querySelector("[aria-label=Stop]"), null, { timeout: 30000 });
const send = async (text) => { const n = await answers(); await page.fill(".composer textarea", text); await page.keyboard.press("Enter"); await page.waitForFunction((k) => document.querySelectorAll(".answer").length > k, n); await settled(); };
const last = () => page.locator(".answer").last();

try {
  say("a ticket from Slack signs in, and the page says who sees what");
  await page.goto(await ticket());
  await page.getByText("Who can read your chats").waitFor(); assert.equal(new URL(page.url()).hash, ""); await shot("welcome");
  await page.getByRole("button", { name: "Open Chat" }).click();
  await page.locator(".composer textarea").waitFor(); await page.waitForTimeout(500); await shot("empty");
  await page.reload(); await page.locator(".composer textarea").waitFor();

  if (part("chat")) {
  say("an answer in Markdown, safe");
  await send("Show me Markdown");
  assert.equal(await last().locator("table").count(), 1); assert.equal(await last().locator("pre code").count(), 1);
  assert.equal(await last().locator("math").count(), 2, "formulas");
  assert.match(await last().innerText(), /costs \$5 or \$10/);
  assert.equal(await last().locator("script, img").count(), 0); assert.notEqual(await page.title(), "pwned");
  assert.equal(await last().locator("a[href^=javascript]").count(), 0);
  await page.getByText("A chat with a name").first().waitFor(); await shot("markdown");

  say("a page runs, closed in, and changes");
  await send("Make a page with a clock");
  await last().locator(".page-card").click();
  const frame = page.frameLocator(".panel iframe");
  await frame.getByText("The page runs").waitFor(); await frame.getByText("no picture").waitFor();
  const found = await frame.locator("#l").innerText();
  assert.match(found, /no storage/); assert.match(found, /no parent/); assert.match(found, /no network/); assert.doesNotMatch(found, /NETWORK|PICTURE/);
  await shot("page");
  await send("Now change it");
  await frame.getByText("The page runs again").waitFor(); assert.match(await page.locator(".panel header").innerText(), /2\/2/);
  await page.locator(".panel").getByLabel("Close").click();

  say("a picture from a site that is named, and a page that shows it");
  await send("Please fetch the red one from lamps.example"); await last().getByText("Fetched red lamp").waitFor(); await last().locator(".made img").waitFor();
  await send("Show our lamps"); await last().locator(".page-card").waitFor();
  if (!await page.locator(".panel").count()) await last().locator(".page-card").click();
  await frame.getByText("shown 1").waitFor(); await shot("page-picture");
  await page.locator(".panel").getByLabel("Close").click();

  say("remembers");
  await send("Please remember this");
  await page.getByRole("button", { name: "Settings" }).click(); await page.getByText("They like short answers.").waitFor(); await shot("settings");
  await page.locator(".chats a").first().click(); await page.locator(".answer").first().waitFor();

  say("an edit makes a branch");
  const n = await page.locator(".question").count();
  await page.locator(".question").last().hover(); await page.locator(".question").last().getByLabel("Change and ask again").click();
  await page.locator(".editing textarea").fill("Something else"); await page.getByRole("button", { name: "Ask again", exact: true }).click();
  await page.getByText("You said: Something else").waitFor(); await settled();
  assert.equal(await page.locator(".question").count(), n);
  await page.locator(".question").last().getByLabel("Previous version").click(); await page.getByText("Please remember this").first().waitFor();
  await page.locator(".question").last().getByLabel("Next version").click(); await page.getByText("You said: Something else").waitFor();

  say("a key is found before it is sent");
  await page.fill(".composer textarea", "My key is sk-or-" + "v1-" + "0123456789abcdef".repeat(4)); await page.keyboard.press("Enter");
  await page.locator("dialog").waitFor(); await shot("found");
  assert.ok(!(await asked()).includes("0123456789abcdef0123"));
  await page.getByRole("button", { name: "Take it out, and send" }).click(); await page.getByText("You said: My key is [removed]").waitFor(); await settled();
  say("a rule of the org asks first");
  await page.fill(".composer textarea", "What about Bluebird?"); await page.keyboard.press("Enter");
  await page.getByRole("button", { name: "Change my message" }).click();
  assert.equal(await page.inputValue(".composer textarea"), "What about Bluebird?"); assert.ok(!(await asked()).includes("Bluebird"));
  await page.keyboard.press("Enter"); await page.getByRole("button", { name: "Send it as it is" }).click(); await page.getByText("You said: What about Bluebird?").waitFor(); await settled();

  say("files: text, a picture, a PDF");
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "hi-chat-")), text = path.join(dir, "notes.txt"), png = path.join(dir, "dot.png"), pdf = path.join(dir, "paper.pdf");
  fs.writeFileSync(text, "The answer in the file is FORTYTWO.");
  fs.writeFileSync(png, Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64"));
  const printer = await context.newPage(); await printer.setContent("<h1>PDFWORDS in a paper</h1><p>" + "Many words to read. ".repeat(20) + "</p>"); fs.writeFileSync(pdf, await printer.pdf()); await printer.close();
  const [chooser] = await Promise.all([page.waitForEvent("filechooser"), page.getByLabel("Add files or pictures").click()]);
  await chooser.setFiles([text, png, pdf]);
  await page.waitForFunction(() => document.querySelectorAll(".composer .file").length === 3 && !document.querySelector(".composer .dots"), null, { timeout: 15000 }); await shot("files");
  await send("What is in these?");
  const got = await asked();
  assert.ok(got.includes("FORTYTWO")); assert.ok(got.includes("PDFWORDS")); assert.ok(got.includes("data:image/png;base64"));
  await page.locator(".question").last().locator("img").waitFor();

  if (process.env.CODE !== "0") {
    say("code runs in its box, and its files stay with the chat");
    await send("Use code for this");
    await last().locator(".made img").waitFor({ timeout: 15000 });
    await last().locator("summary").first().click();
    assert.match(await last().innerText(), /42/); assert.match(await last().innerText(), /notes\.txt/);
    await shot("code");
    const [download] = await Promise.all([page.waitForEvent("download"), last().locator(".made .file").first().click()]);
    assert.equal(fs.readFileSync(await download.path(), "utf8"), "a,b\n1,2\n");
  }

  say("the page loads again, straight into the chat");
  await page.reload(); await page.locator(".answer").first().waitFor(); await page.locator(".question img").first().waitFor();
  assert.match(page.url(), /\/c\//);

  say("an answer goes on when the page closes");
  await page.getByRole("button", { name: "New chat" }).click();
  await page.fill(".composer textarea", "Write slowly"); await page.keyboard.press("Enter"); await page.getByText("word3").waitFor();
  const address = page.url(); await page.goto("about:blank"); await page.waitForTimeout(1500); await page.goto(address);
  await page.getByText("the end.").waitFor({ timeout: 15000 }); await settled();
  say("and stops when told");
  await page.fill(".composer textarea", "Write slowly again"); await page.keyboard.press("Enter"); await page.locator(".answer").last().getByText("word3").waitFor();
  await page.getByLabel("Stop").click(); await page.getByText("Stopped.").waitFor(); await settled();

  say("a project's instructions and files go along");
  await page.getByRole("button", { name: "Projects" }).click();
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("Garden"); await page.getByRole("button", { name: "Make it" }).click();
  await page.getByLabel("What the model knows").fill("Speak of ROSES."); await page.getByRole("button", { name: "Save" }).click(); await page.getByText("Saved.").waitFor();
  await page.locator(".file-button input").setInputFiles(text); await page.locator(".rows").getByText("notes.txt").waitFor(); await shot("project");
  await page.locator(".page").getByRole("button", { name: "New chat" }).click(); await send("Hello there");
  assert.ok((await asked()).includes("Speak of ROSES.")); await shot("in-project");

  }
  if (part("apps")) {
  say("an app: a card, Build, and it comes up beside the chat");
  await page.getByRole("button", { name: "New chat" }).click(); await send("Can you make an app for this?");
  const card = page.locator(".app-card").last(), app = page.frameLocator(".panel iframe"), dialog = page.locator("dialog");
  await page.getByRole("dialog", { name: "Build Tool loans?" }).waitFor(); await page.waitForTimeout(600); await shot("app-offer-up");
  // Keys that were meant for the page answer nothing, and a click beside it neither.
  await page.keyboard.press("Enter"); await page.keyboard.press("Space"); await page.mouse.click(5, 5); assert.ok(await dialog.isVisible()); assert.ok(!(await dialog.innerText()).includes("undefined"));
  await dialog.getByRole("button", { name: "Later" }).click(); await dialog.waitFor({ state: "detached" });
  await card.getByRole("button", { name: "Build", exact: true }).waitFor(); await page.waitForTimeout(400); await shot("app-offer"); assert.equal(await dialog.count(), 0, "what was put off stays off");
  assert.equal(await page.locator(".panel").count(), 0); assert.match(await card.innerText(), /under \$1/);
  assert.match(await card.innerText(), /asks to reach:\s+tools\.example: what a tool is worth/); assert.match(await card.innerText(), /Look twice: anyone can put files there/); await card.getByLabel(/^files\.example/).uncheck();
  await card.getByRole("button", { name: "Build", exact: true }).click(); await card.getByRole("button", { name: "Follow" }).waitFor(); await shot("app-works");
  await app.getByText("Tool loans, part 1").waitFor({ timeout: 15000 }); await app.getByText("no picture").waitFor();
  const reached = await app.locator("#l").innerText(); assert.match(reached, /no parent/); assert.match(reached, /no chat/); assert.match(reached, /no network/); assert.doesNotMatch(reached, /THE CHAT|NETWORK$|PICTURE$/m);
  await app.getByLabel("A loan").fill("A drill for Bo"); await page.keyboard.press("Enter"); await app.locator("#k").getByText("A drill for Bo.").waitFor();
  await card.getByText("Part 1 keeps your loans.").waitFor({ timeout: 15000 }); await shot("app-done");
  say("a change, with a click, keeps what is in it");
  await card.getByRole("button", { name: "Show the late ones in red" }).click(); await card.locator(".app-now, .waiting, .dots").first().waitFor(); await app.locator("body").click();
  // Someone who uses the app isn't thrown out of it.
  await page.getByText("Version 2 is ready.").waitFor({ timeout: 15000 }); await shot("app-ready"); await app.getByText("Tool loans, part 1").waitFor(); await page.getByRole("button", { name: "Show it" }).click();
  await app.getByText("Tool loans, part 2").waitFor({ timeout: 20000 }); await app.locator("#k").getByText("A drill for Bo.").waitFor(); await card.getByText("Part 2 keeps your loans.").waitFor({ timeout: 15000 });
  await page.getByRole("button", { name: /^Version 2/ }).click(); await page.getByRole("menuitemradio", { name: /^1\./ }).click(); await shot("app-back"); await page.getByRole("button", { name: "Go back", exact: true }).click(); await app.getByText("Tool loans, part 1").waitFor({ timeout: 15000 });
  say("the chat's model puts something in the app, and it can be undone");
  await send("Please put one in for Cy"); await app.locator("#k").getByText("A saw for Cy.").waitFor({ timeout: 8000 }); await last().getByText("1 change in Tool loans").waitFor(); assert.match(await last().innerText(), /Tool loans: add note/);
  await last().locator("summary").first().click(); await shot("app-used"); await last().getByRole("button", { name: "Undo" }).click(); await shot("app-undo"); await page.locator("dialog").getByRole("button", { name: "Undo" }).click();
  await last().getByText("1 change in Tool loans, undone").waitFor(); await app.locator("#k").getByText("A drill for Bo.").waitFor(); await page.waitForTimeout(500); assert.doesNotMatch(await app.locator("#k").innerText(), /saw/);
  say("what goes wrong on its page is seen");
  const wrongs = page.locator(".panel .wrongs"); await wrongs.waitFor(); const had = parseInt(await wrongs.innerText()); await app.getByRole("button", { name: "Remind them" }).click();
  await page.waitForFunction((n) => parseInt(document.querySelector(".wrongs")?.innerText) > n, had); await wrongs.click(); await page.locator("dialog").getByText("sendReminder is not defined").first().waitFor(); await shot("app-wrong"); await page.locator("dialog").getByLabel("Close").click();
  say("a click on Point, a click in the app, and the coder gets both");
  await page.getByRole("button", { name: "Point", exact: true }).click(); await app.getByRole("button", { name: "Remind them" }).hover(); await shot("app-pointing"); await app.getByRole("button", { name: "Remind them" }).click();
  await page.locator(".composer .file", { hasText: "Button “Remind them”" }).waitFor(); await page.waitForFunction(() => !document.querySelector(".composer .file .dots"), null, { timeout: 12000 });
  await send("This does nothing"); await page.locator(".question").last().locator("img").waitFor(); await shot("app-pointed");
  assert.match(await asked(), /what I point at in the app tool-loans-[a-z0-9]{6}[\s\S]{0,40}Button “Remind them”, on the page \/[\s\S]{0,60}its picture: pointed-/);
  const got = await (await fetch(demo + "/coder")).text(); for (const what of ["== pointed-", "== seen-", "sendReminder is not defined", "Remind them", "Stopped by the page's policy", "The last lines of its log"]) assert.ok(got.includes(what), what + " isn't in what the coder got:\n" + got.slice(0, 3000));
  assert.match(await asked(), /Later the person undid this/);
  say("the coder asks for a site, and the person allows it");
  const asks = page.getByRole("dialog", { name: "Tool loans asks to reach a site" }); await asks.getByText("asks to reach post.example: to remind people").waitFor({ timeout: 20000 }); await page.waitForTimeout(600); await shot("app-wants-up");
  await page.keyboard.press("Escape"); await asks.waitFor({ state: "detached" }); await card.getByText("asks to reach post.example: to remind people").waitFor(); await shot("app-wants"); await page.waitForTimeout(2500); assert.equal(await asks.count(), 0, "put off");
  await page.locator(".panel").getByText("It asks to reach post.example.").waitFor(); await card.getByRole("button", { name: "Allow" }).click(); await card.getByRole("button", { name: "Allow" }).waitFor({ state: "hidden" });
  await page.getByLabel("More for this app").click(); await shot("app-menu"); await page.getByRole("menuitem", { name: /^Allowed sites/ }).click(); const sites = page.locator("dialog"); await sites.locator("li", { hasText: "post.example" }).waitFor(); assert.match(await sites.innerText(), /tools\.example/); assert.doesNotMatch(await sites.innerText(), /files\.example/);
  await sites.getByLabel("Another site").fill("inside.example"); await sites.getByRole("button", { name: "Allow" }).click(); await sites.getByRole("alert").waitFor(); await shot("app-sites"); await sites.locator("li", { hasText: "post.example" }).getByRole("button", { name: "Remove" }).click(); await sites.locator("li", { hasText: "post.example" }).waitFor({ state: "hidden" }); await sites.getByLabel("Close").click();
  await page.getByRole("button", { name: /^Version 4/ }).click(); await page.getByRole("menuitemradio", { name: /^1\./ }).click(); await page.getByRole("button", { name: "Go back", exact: true }).click(); await app.getByText("Tool loans, part 1").waitFor({ timeout: 15000 });
  say("a link lets someone else in, until it is turned off");
  await page.getByRole("button", { name: "Share", exact: true }).click(); const share = page.locator("dialog"); await share.getByText("How long does the link work?").waitFor(); assert.ok(await share.getByLabel("1 week").isChecked()); await shot("app-share"); await share.getByLabel("Never expires").check(); await share.getByRole("button", { name: "Make a link" }).click();
  await share.getByRole("button", { name: "Copy" }).click(); await share.getByText("Copied").waitFor(); const link = await page.evaluate(() => navigator.clipboard.readText()); assert.match(link, /\/__hi\/share\/[0-9a-f]{32}$/); assert.match(await share.locator("select").innerText(), /without an end/);
  await share.locator("select").selectOption({ label: "1 day from now" }); await page.waitForFunction(() => /until/.test(document.querySelector("dialog select")?.innerText)); await shot("app-shared"); assert.equal(await share.getByLabel("The link").inputValue(), link);
  const others = await browser.newContext({ viewport: { width: 420, height: 800 } }), guest = await others.newPage(); await guest.goto(link); await guest.getByText("Tool loans, part 1").waitFor(); assert.doesNotMatch(guest.url(), /share/); if (shots) await guest.screenshot({ path: shots + "/app-guest.png" });
  await share.getByRole("button", { name: "Turn off the link" }).click(); await share.getByText("How long does the link work?").waitFor(); await share.getByLabel("Close").click(); await guest.reload(); await guest.getByText("This link has ended").waitFor(); await guest.goto(link); await guest.getByText("This link has ended").waitFor(); await others.close();
  say("in a tab of its own, in the list, and after the chat is gone");
  const [tab] = await Promise.all([context.waitForEvent("page"), page.getByLabel("More for this app").click().then(() => page.getByRole("menuitem", { name: "Open in a tab" }).click())]); await tab.getByText("Tool loans, part 1").waitFor(); await tab.close();
  await page.locator(".panel").getByLabel("Close").click(); await page.getByLabel("More for A chat with a name").first().click(); await page.getByRole("menuitem", { name: "Delete" }).click(); await page.getByText("they stay").or(page.getByText("it stays")).waitFor(); await shot("app-chat-delete");
  await page.getByRole("button", { name: "Delete", exact: true }).click(); await page.locator(".hello").waitFor();
  await page.getByRole("button", { name: "Apps", exact: true }).click(); await page.locator(".page .card", { hasText: "Tool loans" }).click(); await app.getByText("Tool loans, part 1").waitFor(); await shot("app-list");

  say("Promote: it becomes a hi app, and the chat leads to it");
  await page.getByLabel("More for this app").click(); await page.getByRole("menuitem", { name: "Promote…" }).click();
  const form = page.locator("dialog"); await form.getByLabel("Its name").waitFor(); assert.equal(await form.getByLabel("Its name").inputValue(), "tool-loans"); assert.equal(await form.getByLabel("What it is for").inputValue(), "A list of who has which tool.");
  await form.getByText("Your chat doesn't go along").waitFor({ state: "attached" }); await shot("promote");
  await form.getByRole("button", { name: "Create" }).click(); assert.equal(await form.locator("input[name=needs]:invalid").count() > 0 && await form.isVisible(), true, "it doesn't go before it is said who needs access");
  await form.getByLabel("Only me, to begin with").check();
  await form.getByLabel("Its name").fill("payments"); await form.getByRole("button", { name: "Create" }).click(); await form.getByRole("alert").getByText("already exists").waitFor(); await form.getByLabel("Its name").fill("loans");
  await form.getByLabel("Everyone in its Slack channel").check(); await form.getByText("Anyone in Slack can join #loans").waitFor();
  await form.getByLabel("People and Slack groups I choose").check(); await form.getByRole("button", { name: "Create" }).click(); await form.getByText("at least one person or Slack group").waitFor();
  const find = form.getByLabel("Find a person or a Slack group"); await find.fill("sal"); await form.getByRole("button", { name: "@sales" }).click(); await find.fill("nobody-at-all"); await form.getByText("Nobody by that name.").waitFor();
  await find.fill("bo"); await form.locator(".finds button").first().waitFor(); await shot("promote-whom"); await find.press("Enter"); assert.equal(await form.locator(".chosen li").count(), 2); await shot("promote-chosen");
  await page.setViewportSize({ width: 390, height: 844 }); await shot("promote-chosen-phone"); await page.setViewportSize({ width: 1280, height: 800 });
  await form.getByRole("button", { name: "Create" }).click(); const panel = page.locator(".panel"); await panel.getByText("Becomes the hi app loans").waitFor(); await shot("promote-moving");
  await panel.getByText("This is a hi app now").waitFor({ timeout: 30000 }); assert.equal(await panel.getByRole("link", { name: "Open the app" }).getAttribute("href"), "https://loans.corp.example"); await panel.getByText("Who can use it: its owner, @sales and Bo").waitFor(); await shot("promote-moved");
  await page.setViewportSize({ width: 390, height: 844 }); await shot("promote-moved-phone"); await page.setViewportSize({ width: 1280, height: 800 });
  await page.getByLabel("More for this app").click(); await page.getByRole("menuitem", { name: "Remove from Chat" }).click(); await page.getByText("The hi app stays.").waitFor(); await page.locator("dialog").getByRole("button", { name: "Delete" }).click(); await page.getByText("None yet.").waitFor();

  }
  if (part("ai")) {
  say("AI in an app: the card says what it costs, and the chat tells when it is near its limit, and at it");
  const app = page.frameLocator(".panel iframe"), dialog = page.locator("dialog"), ai = async (name, cost) => (await fetch(demo + "/ai?app=" + encodeURIComponent(name) + "&cost=" + cost)).text();
  await page.getByRole("button", { name: "New chat" }).click(); await send("Can you make an app that answers?");
  await dialog.getByText("It may use AI models").waitFor(); await page.waitForTimeout(600); assert.match(await dialog.innerText(), /answers what you ask about a tool\s+Costs about \$0\.01 a question, while you use it\. It is paid from your month in Chat, and stops at \$5 a month\./); await shot("ai-offer");
  await dialog.getByRole("button", { name: "Build", exact: true }).click(); await app.getByText("Tool loans, part").waitFor({ timeout: 15000 }); await page.locator(".app-card").last().getByText("keeps your loans.").waitFor({ timeout: 15000 });
  assert.match(await ai("Tool answers", 4.2), /^200/); const box = page.locator(".view .told"); await box.getByText("The AI in Tool answers has used $4.20 of its $5.00 this month.").waitFor({ timeout: 30000 }); await shot("ai-near");
  assert.match(await ai("Tool answers", 1), /^200/); await box.getByText("has used its $5.00 for this month, and is off until").waitFor({ timeout: 30000 }); assert.match(await ai("Tool answers", 1), /^402/); await page.locator(".panel").getByText("Its AI has used its $5 for this month").waitFor(); await shot("ai-stopped");
  await page.setViewportSize({ width: 390, height: 844 }); await page.locator(".panel").getByLabel("Close").click(); await page.waitForTimeout(500); await shot("ai-stopped-phone"); await page.setViewportSize({ width: 1280, height: 800 });
  await box.getByRole("button", { name: "Change its limit" }).click(); await dialog.getByText("$5.20 of $5").waitFor(); await dialog.getByLabel("Stops at, dollars a month").fill("90"); await dialog.getByRole("button", { name: "Save" }).click(); await dialog.getByRole("alert").getByText("an app's can't be higher").waitFor();
  await dialog.getByLabel("Stops at, dollars a month").fill("12,5"); await dialog.getByRole("button", { name: "Save" }).click(); await dialog.getByText("$5.20 of $12.50").waitFor(); await shot("ai-dialog"); assert.match(await ai("Tool answers", 0.1), /^200/);
  await dialog.getByRole("button", { name: "Turn AI off" }).click(); await dialog.getByText("It may not use AI models.").waitFor(); assert.match(await ai("Tool answers", 1), /^403/); await dialog.getByRole("button", { name: "Done" }).click();
  await send("And then?"); assert.equal(await box.count(), 2, "the boxes stay where they were"); assert.equal(await last().locator(".told").count(), 0);
  say("an app that tries a model without asking: its person is asked");
  await page.getByRole("button", { name: "New chat" }).click(); await send("Can you make an app for this?"); await dialog.waitFor(); await page.waitForTimeout(600); await dialog.getByRole("button", { name: "Build", exact: true }).click(); await app.getByText("Tool loans, part").waitFor({ timeout: 15000 }); await page.locator(".app-card").last().getByText("keeps your loans.").waitFor({ timeout: 15000 });
  assert.match(await ai("Tool loans", 1), /^403/); const may = page.getByRole("dialog", { name: "Tool loans asks to use AI models" }); await may.waitFor({ timeout: 30000 }); await page.waitForTimeout(600); await shot("ai-asks"); await may.getByRole("button", { name: "Allow" }).click(); await may.waitFor({ state: "detached" }); assert.match(await ai("Tool loans", 1), /^200/);
  await page.getByLabel("More for this app").click(); await page.getByRole("menuitem", { name: /^AI in this app/ }).waitFor(); await shot("ai-menu"); await page.keyboard.press("Escape");

  }
  if (part("chat")) {
  say("saved prompts");
  await page.getByRole("button", { name: "Settings" }).click(); await page.getByRole("button", { name: "Saved prompts" }).click();
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("short"); await page.getByLabel("Text", { exact: true }).fill("Say it in one line:"); await page.getByRole("button", { name: "Save", exact: true }).click(); await page.getByText("/short").waitFor();
  await page.getByRole("button", { name: "New chat" }).click(); await page.fill(".composer textarea", "/sh"); await page.getByRole("option").waitFor(); await page.keyboard.press("Enter");
  assert.equal(await page.inputValue(".composer textarea"), "Say it in one line:");

  say("search opens every chat here");
  await page.getByLabel("Search your chats").fill("fortytwo"); await page.locator(".chats li").first().waitFor(); await page.getByText("Nothing found").waitFor({ state: "hidden" });
  assert.ok(await page.locator(".chats li a").count() >= 1); await page.getByLabel("Search your chats").fill("");

  say("a chat whose model is gone waits for its person to choose");
  await page.locator(".chats li a").first().click(); await page.locator(".answer").first().waitFor(); await settled();
  const model = page.locator(".composer").getByRole("button", { name: /^(Model: |Choose a model)/ }), was = (await model.getAttribute("aria-label")).replace("Model: ", ""), chatAt = page.url();
  await page.route("**/api/models", (route) => route.fulfill({ json: { models: [{ id: "sup:firm/other", name: "Another one", group: "firm", to: "Firm" }], default: "sup:firm/other" } }));
  await page.goto(chatAt); await page.getByText("isn't in Chat now. Choose another one below.").waitFor(); assert.equal(await model.getAttribute("aria-label"), "Choose a model"); assert.ok(await page.getByRole("button", { name: "Send", exact: true }).isDisabled());
  const answered = await answers(); await page.locator(".composer").getByRole("button", { name: "Add files or pictures" }).waitFor();
  const [chooser] = await Promise.all([page.waitForEvent("filechooser"), page.locator(".composer").getByRole("button", { name: "Add files or pictures" }).click()]); await chooser.setFiles({ name: "secret.txt", mimeType: "text/plain", buffer: Buffer.from("Only for the org too") });
  await page.locator(".composer").getByText("secret.txt").waitFor(); await page.fill(".composer textarea", "Only for the org"); await shot("model-gone"); await page.keyboard.press("Enter"); await page.waitForTimeout(800);
  assert.equal(await page.locator(".composer .file").count(), 1, "the file stays");
  assert.equal(await answers(), answered); assert.equal(await page.inputValue(".composer textarea"), "Only for the org", "the draft stays"); assert.ok(!(await asked()).includes("Only for the org"));
  await model.click(); await page.getByRole("menuitemradio", { name: /Another one/ }).or(page.getByRole("menuitem", { name: /Another one/ })).click(); await page.getByText("isn't in Chat now").waitFor({ state: "hidden" }); assert.ok(await page.getByRole("button", { name: "Send", exact: true }).isEnabled());
  await page.unroute("**/api/models"); await page.fill(".composer textarea", ""); await page.waitForTimeout(500); await page.reload(); await page.getByText("isn't in Chat now").waitFor();
  await model.click(); await page.getByRole("menuitemradio", { name: was }).or(page.getByRole("menuitem", { name: was })).first().click(); await send("And with this one?");

  say("a chat that isn't kept");
  const before = await page.locator(".chats li").count();
  await page.getByLabel("A chat that isn't kept").click(); await send("Nobody keeps this"); assert.equal(await page.locator(".chats li").count(), before);

  say("a job, and its result");
  await page.getByRole("button", { name: "Jobs" }).click(); await page.getByRole("button", { name: "New job" }).click();
  await page.getByLabel("What to do").fill("Tell me about tides"); await page.getByRole("combobox", { name: /^When/ }).selectOption("now"); await shot("job");
  await page.getByRole("button", { name: "Start", exact: true }).click(); await page.getByText("It has started.").waitFor();
  await fetch(demo + "/jobs"); await page.getByText("Done", { exact: false }).first().waitFor({ timeout: 15000 });
  await page.locator(".chats").getByText("Tell me about tides").first().waitFor({ timeout: 15000 }); await shot("jobs");
  await page.locator(".chats a").first().click(); await page.getByText("You said: Tell me about tides").waitFor();

  say("keys, use, and the sign-in's page");
  await page.getByRole("button", { name: "Settings" }).click(); await page.getByRole("button", { name: "Keys", exact: true }).click();
  await page.getByLabel("What it is for").fill("My script"); await page.getByRole("button", { name: "Make the key" }).click(); await page.locator(".notice code").waitFor(); await shot("keys");
  const key = await page.locator(".notice code").innerText();
  const direct = await (await fetch(start + "/v1/chat/completions", { method: "POST", headers: { Authorization: "Bearer " + key, "Content-Type": "application/json" }, body: JSON.stringify({ model: "or:anthropic/claude-sonnet-9", messages: [{ role: "user", content: "by key" }] }) })).json();
  assert.equal(direct.choices?.[0].message.content, "You said: by key", JSON.stringify(direct));
  await page.getByRole("button", { name: "Use and privacy" }).click(); await page.getByText("Project names").first().waitFor(); await shot("use");
  await page.getByRole("button", { name: "Sign-in and data" }).click(); await shot("signin-data");
  const saved = page.waitForEvent("download"); await page.getByRole("button", { name: "Download all as a file" }).click();
  assert.match(fs.readFileSync(await (await saved).path(), "utf8"), /You said: Tell me about tides/);

  say("another program, with a key: it writes in a chat, and asks before it deletes one");
  await page.getByRole("button", { name: "Programs" }).click(); await page.getByText("No program is connected.").waitFor();
  await page.getByLabel("What the program is called").fill("Claude Code"); await page.getByRole("button", { name: "Make the key" }).click();
  const secret = (await page.locator(".paste code").first().textContent()).trim(); assert.match(secret, /^hid_/); await page.getByText("only looks").waitFor({ state: "detached" }); await shot("programs");
  const program = async (name, args) => { const answer = await (await fetch(start + "/mcp", { method: "POST", headers: { Authorization: "Bearer " + secret, "Content-Type": "application/json" }, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }) })).json(); return answer.result.content[0].text; };
  const had = await page.locator(".chats li").count();
  assert.match(await program("start", { what: "chat", text: "A word from outside" }), /open chat now/);
  assert.match(await program("news", { wait: 30 }), /is complete/);
  await page.waitForFunction((n) => document.querySelectorAll(".chats li").length > n, had, { timeout: 10000 }); await page.locator(".chats a").first().click(); await page.locator(".question").getByText("From Claude Code: A word from outside").waitFor({ timeout: 10000 }); await shot("program-chat");
  assert.match(await program("ask_for", { what: "delete_chat" }), /until they press/);
  const wish = page.getByRole("dialog", { name: "Claude Code asks you" }), put = page.locator(".wish"); await wish.getByText("asks you to delete the chat").waitFor({ timeout: 10000 }); await page.waitForTimeout(600); await shot("program-asks");
  await wish.getByRole("button", { name: "No" }).click(); await wish.waitFor({ state: "detached" }); assert.match(await program("news", {}), /They said no/);
  await program("ask_for", { what: "delete_chat" }); await wish.waitFor({ timeout: 10000 }); await page.waitForTimeout(600); await wish.getByRole("button", { name: "Later" }).click(); await put.getByRole("button", { name: "Look at it" }).click(); await page.getByRole("dialog", { name: "Delete this chat?" }).waitFor(); assert.equal(await put.count(), 0);
  await page.locator("dialog").getByRole("button", { name: "Delete" }).click();
  assert.match(await program("news", { wait: 20 }), /They pressed the button, and it is done/);
  await page.locator(".question").getByText("From Claude Code: A word from outside").waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Settings" }).click(); await page.getByRole("button", { name: "Programs" }).click();
  await page.getByRole("button", { name: "End Claude Code" }).click(); await page.getByRole("button", { name: "End it?" }).click(); await page.getByText("No program is connected.").waitFor();
  await page.getByRole("button", { name: "Sign-in and data" }).click();

  say("signing out, in a tab beside it too, and in again");
  const beside = await context.newPage(); await beside.goto(start); await beside.locator(".composer textarea").waitFor();
  await page.getByRole("button", { name: "Sign out", exact: true }).click(); await page.getByLabel("Your email address at work").waitFor(); await shot("signin");
  await beside.getByLabel("Your email address at work").waitFor(); assert.equal(await page.evaluate(() => localStorage.length), 0);
  await page.goto(await ticket()); await page.locator(".composer textarea").waitFor(); assert.ok(await page.locator(".chats li").count() > 3);

  say("a tab that is open as someone else shows and writes nothing of theirs");
  await beside.goto(start); await beside.locator(".chats li").first().waitFor();
  // It asks before it has found out who is signed in now.
  let tell; const knows = new Promise((go) => { tell = go; });
  await beside.route("**/api/me", async (route) => { await knows; await route.continue(); });
  const other = await context.newPage(); other.on("dialog", (d) => d.accept());
  await other.goto(await ticket("U0BOB00001")); await other.getByText("Before you start").waitFor(); await other.getByRole("button", { name: "Open Chat" }).click(); await other.locator(".composer textarea").waitFor();
  assert.equal(await other.locator(".chats li").count(), 0);
  await beside.fill(".composer textarea", "This is Anna's"); await beside.keyboard.press("Enter"); await beside.locator(".question").getByText("This is Anna's").waitFor(); await beside.waitForTimeout(700); tell();
  await beside.waitForFunction(() => document.querySelector(".composer") && !document.querySelector(".chats li"), null, { timeout: 8000 }); await other.reload(); await other.locator(".composer textarea").waitFor();
  assert.equal(await other.locator(".chats li").count(), 0, "Anna's question is in Bob's chats"); assert.ok(!(await asked()).includes("This is Anna's"));

  say("everything is deleted");
  await other.getByRole("button", { name: "Settings" }).click(); await other.getByRole("button", { name: "Sign-in and data" }).click();
  await other.getByLabel(/^Type:/).fill("delete my chats"); await other.getByRole("button", { name: "Delete everything of mine" }).click(); await other.getByText("Before you start").waitFor();
  await other.close(); await beside.close();
  page.once("dialog", (d) => d.accept()); await page.goto(await ticket()); await page.waitForTimeout(500); await page.locator(".composer textarea").waitFor(); assert.ok(await page.locator(".chats li").count() > 3);

  say("on a phone, and in the light");
  await page.setViewportSize({ width: 390, height: 780 }); await page.locator(".chats a").nth(1).evaluate((a) => a.click()); await page.waitForTimeout(500); await shot("phone");
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "nothing is wider than the phone");
  await page.getByRole("button", { name: "Chats", exact: true }).click(); await page.waitForTimeout(300); await shot("phone-side"); await page.mouse.click(380, 400);
  await page.setViewportSize({ width: 1280, height: 800 }); await page.emulateMedia({ colorScheme: "dark" }); await shot("dark");

  say("a chat is deleted");
  await page.locator(".chats li").first().hover(); await page.locator(".chats li").first().getByLabel(/^More for/).click(); const count = await page.locator(".chats li").count();
  await page.getByRole("menuitem", { name: "Delete" }).click(); await page.locator("dialog").getByRole("button", { name: "Delete" }).click();
  await page.waitForFunction((k) => document.querySelectorAll(".chats li").length === k - 1, count);

  }
  assert.deepEqual(elsewhere, [], "requests to other addresses");
  const bad = logs.filter((l) => !/Content Security Policy|status of (4\d\d|5\d\d)|ERR_BLOCKED_BY_CSP|sendReminder is not defined/.test(l));
  assert.deepEqual(bad, [], "the console");
  console.log("everything works");
} catch (e) {
  if (shots) for (const [i, p] of context.pages().entries()) await p.screenshot({ path: path.join(shots, "failed" + (i || "") + ".png") }).catch(() => {});
  console.error("FAILED at: " + step + "\n" + e.stack.slice(0, 1800) + "\n" + logs.slice(-8).join("\n"));
  process.exitCode = 1;
} finally { await browser.close(); }
