// The page's logic without a browser, and the 3D skill's: node test/unit.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";

globalThis.window = globalThis.document = { addEventListener() {} };
globalThis.BroadcastChannel = undefined;
// The first import begins timers that a test doesn't wait for.
const every = globalThis.setInterval;
globalThis.setInterval = (...a) => { const t = every(...a); t.unref(); return t; };
const store = await import("../src/store.js"), { forModel } = await import("../src/chat.js");

const own = { id: "own:office/demo", name: "demo", group: "own" }, own2 = { ...own, id: "own:office/other", name: "other" };
const router = { id: "or:lab/one", name: "One", group: "openrouter", to: "OpenRouter" }, router2 = { ...router, id: "or:lab/two" }, sup = { id: "sup:firm/one", name: "Firm one", group: "firm", to: "firm" };
const chat = "aaaaaaaaaa", first = { id: "first", role: "user", parent: "", parts: [{ t: "text", text: "for the org only" }] };
// asks sends a message in a chat that was made with the model was, and says
// which model gets it, or why none does.
async function asks({ was, now, start, chose }) {
  let asked = null;
  store.set({ phase: "open", current: chat, chats: { [chat]: { id: chat, model: was } }, docs: { [chat]: { doc: { head: "first", messages: { first } } } }, running: {}, appViews: {},
    me: { no_code: true }, settings: {}, models: now, modelProblem: "", defaultModel: start?.id || "" });
  globalThis.fetch = async (path, options) => {
    if (path === "/api/runs") { asked = JSON.parse(options.body).model; throw new Error("stop here"); }
    if (path === "/api/models") return new Response(JSON.stringify({ models: now, default: start?.id || "" }), { headers: { "Content-Type": "application/json" } });
    return new Response("{}", { headers: { "Content-Type": "application/json" } });
  };
  if (chose) store.chooseModel(chose);
  try { await store.send({ text: "Go on" }); } catch (e) { if (!asked) return e.message; }
  return asked;
}

test("a chat with a model that is gone goes to nobody new by itself", async () => {
  const gone = /demo.*isn't in Chat now.*Choose a model/;
  assert.match(await asks({ was: own.id, now: [router], start: router }), gone);
  assert.match(await asks({ was: own.id, now: [router, own2], start: own2 }), gone);
  assert.match(await asks({ was: own.id, now: [router] }), gone);
  assert.match(await asks({ was: router.id, now: [sup, own], start: sup }), /lab\/one.*Choose/);
  assert.match(await asks({ was: sup.id, now: [router], start: router }), /Choose/);
  // One that is down stays the chat's, and a choice is a choice.
  assert.equal(await asks({ was: own.id, now: [router, { ...own, down: "away" }], start: router }), own.id);
  assert.equal(await asks({ was: own.id, now: [router], start: router, chose: router.id }), router.id);
  // The same maker is nobody new.
  assert.equal(await asks({ was: router.id, now: [router2], start: router2 }), router2.id);
  assert.equal(await asks({ was: "or:~lab/one-latest", now: [router2], start: router2 }), router2.id);
  // Another maker behind OpenRouter is somebody new.
  const maker = { ...router, id: "or:maker/one", to: "Maker" };
  assert.match(await asks({ was: router.id, now: [maker], start: maker }), /Choose/);
  // Nor does one of the org's own take its place unasked: the chat would go
  // out again with the next question when the other is back.
  assert.match(await asks({ was: router.id, now: [own], start: own }), /Choose/);
  assert.equal(await asks({ was: "", now: [router], start: router }), router.id);
});

const json = (value) => new Response(JSON.stringify(value), { headers: { "Content-Type": "application/json", ETag: '"r9"' } });
const later = () => { let open; const wait = new Promise((done) => { open = done; }); return { open, wait }; };
const soon = () => new Promise((done) => setTimeout(done, 20));

test("what is sent goes to its own chat's model, also when another is opened", async () => {
  const other = "bbbbbbbbbb", loads = later(); let asked;
  store.set({ phase: "open", current: chat, chats: { [chat]: { id: chat, model: own.id }, [other]: { id: other, model: router.id } }, docs: { [other]: { doc: { head: "", messages: {} } } }, running: {}, appViews: {}, me: { no_code: true }, settings: {}, models: [own, router], modelProblem: "", defaultModel: router.id });
  globalThis.fetch = async (path, o) => {
    if (path === "/api/runs") { asked = JSON.parse(o.body); throw new Error("stop here"); }
    if (path === "/api/items/chat/" + chat) { await loads.wait; return json({ v: 1, head: "first", messages: { first } }); }
    return json({});
  };
  const sent = store.send({ text: "Go on" }).catch(() => {});
  store.set({ current: other });
  loads.open(); await sent;
  assert.deepEqual([asked.chat, asked.model, asked.messages.length], [chat, own.id, 2]);
});

// server keeps chats as hi does: a save with an old revision is refused.
function server(meta) {
  const at = { meta, rev: 1, slow: null, down: false, asked: null };
  globalThis.fetch = async (path, o = {}) => {
    if (path === "/api/items/meta") { const was = [{ id: chat, rev: String(at.rev), value: { ...at.meta } }]; await at.slow; return json(was); }
    if (path === "/api/items/meta/" + chat) {
      if (!o.body) return new Response(JSON.stringify(at.meta), { headers: { ETag: `"${at.rev}"` } });
      if (at.down) throw new Error("no network");
      if (o.headers["If-Match"] !== `"${at.rev}"`) return new Response(JSON.stringify({ error: "changed" }), { status: 409, headers: { "Content-Type": "application/json" } });
      at.meta = JSON.parse(o.body); at.rev++;
      return json({ rev: String(at.rev) });
    }
    if (path === "/api/runs" && o.body) { at.asked = JSON.parse(o.body).model; throw new Error("stop here"); }
    if (/^\/api\/(items\/[a-z]+|runs|inbox)$/.test(path)) return json([]);
    return json({ rev: "1" });
  };
  store.set({ phase: "open", current: chat, chats: {}, docs: { [chat]: { doc: { head: "first", messages: { first } }, rev: "1" } }, running: {}, appViews: {}, me: { no_code: true }, settings: {}, models: [own, router], modelProblem: "", defaultModel: router.id, revs: {} });
  return at;
}

test("a chosen model stays, whatever is under way", async () => {
  const at = server({ title: "Loans", model: router.id, changed: "1" }), slow = later();
  await store.sync();
  assert.equal(store.chosenModel().id, router.id);
  // The list was asked for before the choice, and comes after it.
  at.slow = slow.wait;
  const synced = store.sync(); await soon();
  store.chooseModel(own.id); await soon();
  slow.open(); await synced; at.slow = null;
  assert.equal(store.chosenModel().id, own.id);
  assert.equal(at.meta.model, own.id);
  // A choice that couldn't be saved is still one, and is saved with the next.
  store.chooseModel(router.id); await soon();
  at.down = true;
  store.chooseModel(own.id); await soon();
  at.down = false;
  await store.sync();
  assert.deepEqual([store.chosenModel().id, at.meta.model], [own.id, router.id]);
  await store.saveMeta(chat, { ...store.state.chats[chat], pinned: true }, true);
  assert.deepEqual(at.meta, { title: "Loans", model: own.id, changed: "1", pinned: true });
});

test("two devices change a chat, and both changes stay", async () => {
  const at = server({ title: "Loans", model: router.id, changed: "1", untitled: true });
  await store.sync();
  at.meta = { ...at.meta, model: own.id }; at.rev++; // in a terminal
  const { untitled: _, ...rest } = store.state.chats[chat];
  await store.saveMeta(chat, { ...rest, title: "Who has what" }, true);
  assert.deepEqual(at.meta, { title: "Who has what", model: own.id, changed: "1" });
  assert.equal(store.chosenModel().id, own.id);
});

test("Undo in one app says nothing of another", async () => {
  const run = "run0000001", part = (app) => ({ t: "tool", name: "use_app", id: "call-" + app, args: {}, text: "added", data: { app, changed: true }, done: true });
  for (const [undone, kept] of [["loans", "stock"], ["stock", "loans"]]) {
    const said = Object.fromEntries((await forModel([first, { id: run, role: "assistant", parts: [part("loans"), part("stock")] }], () => "", [], { [undone]: [run], [kept]: [] })).filter((m) => m.role === "tool").map((m) => [m.tool_call_id, m.content]));
    assert.match(said["call-" + undone], /person undid this/);
    assert.equal(said["call-" + kept], "added");
  }
});

const bundle = await build({ entryPoints: [fileURLToPath(new URL("../../../skills/hi/app/hi-dev-3d/design-chat.ts", import.meta.url))], bundle: true, write: false, platform: "node", format: "esm", logLevel: "error" });
const { DesignChat } = await import("data:text/javascript;base64," + Buffer.from(bundle.outputFiles[0].contents).toString("base64"));
// draws lets a model that follows plan work on a part 10 wide: each edit
// makes it as wide as a number of the plan says.
async function draws(plan, camera = true) {
  const design = Object.create(DesignChat.prototype), seen = [];
  let size = 10;
  const measured = (n) => ({ measure: { size: [n, 10, 1], volume: 10 * n, parts: [{ name: "a", volume: 10 * n, area: 22 * n + 20 }] }, holes: [] });
  Object.assign(design, {
    messages: [], pictures: new Map(),
    think: async () => { const next = plan.length > 1 ? plan.shift() : plan[0]; if (typeof next === "number") size = next; return { message: typeof next === "number" ? { role: "assistant", tool_calls: [{ id: "one", function: { name: "call_command", arguments: "{}" } }] } : { role: "assistant", content: next }, spent: 0 }; },
    use: async () => ({ said: "ok", pictures: [] }),
    command: async (id) => id === "inspect.measure" ? { bodies: [{ name: "a", closed: true, volume_mm3: 10 * size, area_mm2: 22 * size + 20, bbox: { min: [0, 0, 0], max: [size, 10, 1] } }] } : { holes: [] },
    view: async () => { seen.push(size); return camera ? [{ url: "picture", shows: "after" }] : []; },
  });
  const { now, unseen } = await design.work("demo", measured(10));
  return { seen, width: now.measure.size[0], unseen };
}

test("a 3D part is looked at after its last correction", async () => {
  assert.deepEqual(await draws([11, "Done"]), { seen: [11], width: 11, unseen: false });
  assert.deepEqual(await draws([11, "Done", 12, "Done"]), { seen: [11, 12], width: 12, unseen: false });
  assert.deepEqual(await draws(["Nothing to do"]), { seen: [], width: 10, unseen: false });
  assert.deepEqual(await draws([11, "Done", 10, "I put it back"]), { seen: [11, 10], width: 10, unseen: false });
  // What only moves has the same size.
  assert.deepEqual(await draws([11, "Done", 11, "Moved"]), { seen: [11, 11], width: 11, unseen: false });
  assert.deepEqual(await draws([10, "Moved"]), { seen: [10], width: 10, unseen: false });
  // The last step is for its answer: the work isn't thrown away.
  assert.deepEqual(await draws([...Array.from({ length: 37 }, (_, i) => 11 + i), "Done", 100, "Done"]), { seen: [47], width: 100, unseen: true });
  // One that never ends correcting is stopped, and says so.
  assert.deepEqual(await draws([11, "a", 12, "b", 13, "c", 14, "d"]), { seen: [11, 12, 13], width: 14, unseen: true });
  assert.deepEqual(await draws([11, "Done"], false), { seen: [11], width: 11, unseen: true });
});
