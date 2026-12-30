// The page's state, and everything that changes it.
import { useSyncExternalStore } from "react";
import * as c from "./bytes.js";
import { ask, get, post, follow, pageOf, whenEnded, Refused, Offline } from "./api.js";
import { emptyChat, branch, textOf, addEvent, forModel, seenIn, merge, asMarkdown, pick, lastOf } from "./chat.js";

export const state = {
  phase: "loading", me: null, problem: "",
  chats: {}, docs: {}, current: null, unsaved: false, project: null,
  running: {}, models: [], modelProblem: "", defaultModel: "", use: null,
  settings: {}, projects: {}, memories: {}, prompts: {}, revs: {},
  dialog: null, toast: null, view: "chat", page: null, jobs: [],
  apps: [], appViews: {}, appWrong: {}, pointed: [], coders: [], firstCoder: "", appLimits: {}, mayApps: false, talks: false,
  // later is what the person put off, and offer an app that an answer just
  // proposed (appdata.js, needs).
  later: [], offer: null, wishes: [],
};
const listeners = new Set();
let version = 0;
export function set(patch) {
  Object.assign(state, typeof patch === "function" ? patch(state) : patch);
  version++;
  for (const tell of listeners) tell();
}
const subscribe = (tell) => { listeners.add(tell); return () => listeners.delete(tell); };
export function useChat() { useSyncExternalStore(subscribe, () => version); return state; }

let toastTimer;
export function say(text, bad) {
  clearTimeout(toastTimer);
  set({ toast: { text, bad } });
  toastTimer = setTimeout(() => set({ toast: null }), bad ? 9000 : 4000);
}
const failed = (e) => { if (!(e instanceof Refused && e.status === 401)) say(e.message, true); };
export const tried = (work) => async (...args) => { try { return await work(...args); } catch (e) { failed(e); return undefined; } };

const others = typeof BroadcastChannel === "undefined" ? null : new BroadcastChannel("hi-chat");
// over starts the page anew: when its person isn't signed in any more, or
// someone else is, nothing of theirs stays, and nothing half done goes on.
let ending = false;
function over() {
  ending = true;
  try { localStorage.removeItem("hi-chat-later"); } catch { /* there is none */ } // appdata.js, putOff
  location.reload();
}

// start finds out where the person is: not signed in, or straight in.
// A sign-in link that is opened in a tab with the chat changes only what is
// after the #, and that alone loads nothing.
window.addEventListener("hashchange", () => { if (location.hash.startsWith("#ticket=")) location.reload(); });
export async function start() {
  try {
    const ticket = new URLSearchParams(location.hash.slice(1)).get("ticket");
    if (ticket) {
      history.replaceState(null, "", location.pathname);
      try { await post("/api/ticket", { ticket }); } catch (e) {
        if (e instanceof Offline) throw e;
        if (e.status === 409 && confirm("This link signs in " + (e.body.name || "someone else") + ". You are " + e.body.now + " here. Go on as " + (e.body.name || "them") + "?")) await post("/api/ticket", { ticket, accept: true }).catch(() => {});
      }
    }
    const mine = await get("/api/me");
    if (state.me?.person && mine.person !== state.me.person) return over();
    pageOf(mine.person);
    set({ me: mine });
    if (mine.signed_in) return await enter();
    set({ phase: "signin" });
  } catch (e) {
    set({ phase: "offline", problem: e.message });
  }
}
whenEnded(async () => {
  if (state.phase !== "open" || ending) return;
  const mine = await get("/api/me").catch(() => null);
  if (mine && mine.person !== state.me.person) over();
});

export async function signOut() {
  await flushAll().catch(() => {});
  await post("/api/signout");
  others?.postMessage("signed out");
  over();
}
export async function deleteAll(sure) {
  await post("/api/delete-all", { sure });
  others?.postMessage("signed out"); // the other tabs start anew too
  history.replaceState(null, "", "/");
  over();
}
others?.addEventListener("message", (m) => {
  if (m.data === "signed out") over();
  if (m.data === "changed" && state.phase === "open") sync().catch(() => {});
});

// ---- things kept
async function load(kind, id) {
  const answer = await ask("/api/items/" + kind + "/" + id);
  return { answer, rev: (answer.headers.get("ETag") || "").replace(/^W\/|"/g, "") };
}
const loadJSON = async (kind, id) => { const { answer, rev } = await load(kind, id); return { value: await answer.json(), rev }; };
const loadFile = async (id) => new Uint8Array(await (await load("file", id)).answer.arrayBuffer());
async function put(kind, id, data, rev) {
  const answer = await ask("/api/items/" + kind + "/" + id, { method: "PUT", headers: { "Content-Type": kind === "file" ? "application/octet-stream" : "application/json", ...(rev ? { "If-Match": '"' + rev + '"' } : {}) }, body: data });
  return (await answer.json()).rev;
}
const drop = (kind, id) => post("/api/items/" + kind + "/" + id, {}, "DELETE");
async function list(kind) {
  const all = {}, revs = {};
  for (const item of await get("/api/items/" + kind)) { all[item.id] = { ...item.value, id: item.id }; revs[item.id] = item.rev; }
  return { all, revs };
}

// keep saves one of the small things (a project, a memory). The last change
// wins; they are small, and one person's.
const saving = {}, busy = new Set();
async function keep(kind, id, value) {
  const name = kind + "/" + id;
  const before = saving[name] || Promise.resolve();
  const job = before.catch(() => {}).then(async () => {
    const { id: _, ...plain } = value;
    const data = JSON.stringify(plain);
    for (let tries = 0; ; tries++) {
      try {
        const rev = await put(kind, id, data, state.revs[name]);
        state.revs[name] = rev;
        return;
      } catch (e) {
        if (!(e instanceof Refused && e.status === 409) || tries > 3) throw e;
        if (e.body.gone) { delete state.revs[name]; continue; }
        state.revs[name] = (await load(kind, id)).rev;
      }
    }
  });
  await inTurn(name, job);
  others?.postMessage("changed");
}
async function inTurn(name, job) {
  saving[name] = job;
  busy.add(name);
  try { await job; } finally { if (saving[name] === job) busy.delete(name); }
}
const kinds = { project: "projects", memory: "memories", prompt: "prompts" };
export async function change(kind, id, value) {
  const where = kinds[kind];
  set({ [where]: { ...state[where], [id]: { ...value, id } } });
  await keep(kind, id, value);
}
export async function remove(kind, id) {
  const where = kinds[kind], rest = { ...state[where] };
  delete rest[id];
  set({ [where]: rest });
  await drop(kind, id);
  delete state.revs[kind + "/" + id];
  others?.postMessage("changed");
}
export async function settle(patch) {
  const settings = { ...state.settings, ...patch };
  set({ settings });
  await keep("settings", "settings", settings);
}

// ---- in
async function enter() {
  const [metas, projects, memories, prompts, settings] = await Promise.all(["meta", "project", "memory", "prompt", "settings"].map(list));
  const revs = {};
  for (const [kind, got] of [["meta", metas], ["project", projects], ["memory", memories], ["prompt", prompts], ["settings", settings]]) for (const id in got.revs) revs[kind + "/" + id] = got.revs[id];
  metaKnown = metas.all; metaChanged = {};
  set({ phase: "open", chats: metas.all, projects: projects.all, memories: memories.all, prompts: prompts.all, settings: settings.all.settings || {}, revs });
  const wanted = (location.pathname.match(/^\/c\/([a-z0-9]{8,40})$/) || [])[1];
  if (wanted && metas.all[wanted]) openChat(wanted); else if (wanted) history.replaceState(null, "", "/");
  refreshModels();
  refreshUse();
  await catchUp().catch(failed);
}
export const refreshModels = tried(async () => {
  const got = await get("/api/models");
  set({ models: got.models, modelProblem: got.problem || "", defaultModel: got.default });
});
export const refreshUse = tried(async () => set({ use: await get("/api/use") }));

// sync takes what other devices changed, and what finished meanwhile.
let syncing = null;
export function sync() {
  return syncing ||= (async () => {
    if (state.phase !== "open") return;
    if (state.modelProblem) refreshModels(); // an admin may have solved it
    const revsBefore = { ...state.revs };
    const [metas, projects, memories, prompts] = await Promise.all(["meta", "project", "memory", "prompt"].map(list));
    if (state.phase !== "open") return;
    const revs = { ...state.revs };
    // What was saved here since the lists were asked for is newer than they are.
    for (const [kind, got, ours] of [["meta", metas, metaKnown], ["project", projects, state.projects], ["memory", memories, state.memories], ["prompt", prompts, state.prompts]]) for (const id of new Set([...Object.keys(got.all), ...Object.keys(ours)])) {
      const name = kind + "/" + id;
      if (!busy.has(name) && state.revs[name] === revsBefore[name]) { if (got.revs[id]) revs[name] = got.revs[id]; }
      else if (ours[id]) got.all[id] = ours[id];
      else delete got.all[id];
    }
    metaKnown = metas.all;
    const before = state.chats;
    const chats = Object.fromEntries(Object.entries(metas.all).map(([id, meta]) => [id, { title: "A job", ...patched(meta, metaChanged[id]), id }])); // before v2.6.513 a job's chat lost its name
    // A chat that isn't saved yet is only here.
    for (const id in before) if (!chats[id] && (busy.has("meta/" + id) || state.docs[id]?.dirty || Object.values(state.running).includes(id))) chats[id] = before[id];
    set({ chats, projects: projects.all, memories: memories.all, prompts: prompts.all, revs });
    for (const id in state.docs) if (chats[id] && before[id] && chats[id].changed > before[id].changed && !state.docs[id].dirty) await loadChat(id, true).catch(() => {});
    if (state.current && !chats[state.current] && !state.docs[state.current]?.unsaved) newChat();
    await catchUp();
  })().finally(() => { syncing = null; });
}

// catchUp follows the answers being written that this page doesn't know,
// and takes those from the inbox.
async function catchUp() {
  for (const run of await get("/api/runs")) {
    if (state.running[run.run]) continue;
    const known = state.docs[run.chat]?.doc || (state.chats[run.chat] && await loadChat(run.chat).catch(() => null));
    if (!known || known.messages[run.run]) continue;
    follower(run.run, run.chat, { id: run.run, parent: known.messages[run.parent] ? run.parent : known.head, role: "assistant", at: new Date().toISOString(), model: run.model, parts: [], running: true });
  }
  for (const item of await get("/api/inbox")) {
    if (state.running[item.id]) continue;
    const got = await get("/api/inbox/" + item.id);
    if (await take(got)) await post("/api/inbox/" + item.id, {}, "DELETE");
  }
}

// take puts something from the inbox where it belongs.
async function take(got) {
  let message = { id: got.run, parent: got.parent || "", role: "assistant", at: got.at, model: got.model, parts: [] };
  for (const event of got.events) message = addEvent(message, event);
  let doc = state.docs[got.chat]?.doc;
  if (!doc) {
    if (state.chats[got.chat]) doc = await loadChat(got.chat);
    else if (got.what === "job") doc = null;
    else return true; // its chat was deleted: nobody waits for it
  }
  if (!doc) {
    // A job's or a schedule's result begins a chat of its own.
    doc = emptyChat();
    const question = { id: got.run.slice(0, 24) + "question", parent: "", role: "user", at: got.at, parts: [{ t: "text", text: got.task || "" }] };
    doc.messages[question.id] = question;
    message.parent = question.id;
    const meta = { title: got.title || "A job", made: got.at, changed: got.at, model: got.model, ...(got.job ? { job: got.job } : {}), unread: true };
    await saveMeta(got.chat, meta, true);
  }
  if (!doc.messages[message.id]) {
    if (!doc.messages[message.parent]) message.parent = doc.head;
    const head = doc.head === message.parent || !doc.head ? message.id : doc.head;
    setDoc(got.chat, { ...doc, head, messages: { ...doc.messages, [message.id]: message } });
    await afterAnswer(got.chat, message);
  }
  return true;
}

// ---- chats
export function setDoc(id, doc, more = {}) {
  set({ docs: { ...state.docs, [id]: { ...state.docs[id], doc, dirty: true, ...more } } });
}
export async function loadChat(id, again) {
  if (state.docs[id] && !again) return state.docs[id].doc;
  const { value, rev } = await loadJSON("chat", id);
  const now = state.docs[id];
  const doc = now?.dirty || Object.values(state.running).includes(id) ? merge(now.doc, value) : value;
  set({ docs: { ...state.docs, [id]: { ...now, doc, rev } } });
  searchText.delete(id);
  return doc;
}
export function openChat(id) {
  set({ current: id, view: "chat", page: null, unsaved: false });
  if (location.pathname !== "/c/" + id) history.pushState(null, "", "/c/" + id);
  if (state.chats[id]?.unread) { const { unread: _, ...meta } = state.chats[id]; tried(() => saveMeta(id, meta, true))(); }
  tried(() => loadChat(id))();
}
export function newChat(project = null, unsaved = false) {
  set({ current: null, project, unsaved, view: "chat", page: null });
  if (location.pathname !== "/") history.pushState(null, "", "/");
}
window.addEventListener("popstate", () => {
  if (state.phase !== "open") return;
  const id = (location.pathname.match(/^\/c\/([a-z0-9]{8,40})$/) || [])[1];
  if (id && state.chats[id]) openChat(id); else set({ current: null, view: "chat", page: null });
});

// kept is a chat as it is saved: without what is still being written.
function kept(doc) {
  const messages = {};
  for (const [id, m] of Object.entries(doc.messages)) {
    if (m.running) continue;
    const { waits: _, ...rest } = m;
    messages[id] = rest;
  }
  let head = doc.head;
  while (head && !messages[head]) head = doc.messages[head]?.parent || "";
  return { ...doc, head, messages };
}
const chatSaves = {};
export function saveChat(id) {
  if (state.docs[id]?.unsaved) return Promise.resolve();
  const before = chatSaves[id] || Promise.resolve();
  return chatSaves[id] = before.catch(() => {}).then(async () => {
    for (let tries = 0; ; tries++) {
      const entry = state.docs[id];
      if (!entry || !state.chats[id]) return;
      const doc = entry.doc;
      try {
        const rev = await put("chat", id, JSON.stringify(kept(doc)), entry.rev);
        const now = state.docs[id];
        if (now) set({ docs: { ...state.docs, [id]: { ...now, rev, dirty: now.doc !== doc && now.dirty } } });
        searchText.delete(id);
        return;
      } catch (e) {
        if (!(e instanceof Refused && e.status === 409) || tries > 4) throw e;
        if (e.body.gone) { // deleted on another device: gone here too
          const docs = { ...state.docs }, chats = { ...state.chats };
          delete docs[id]; delete chats[id];
          set({ docs, chats, ...(state.current === id ? { current: null } : {}) });
          say("This chat was deleted on another device.");
          return;
        }
        const theirs = await loadJSON("chat", id);
        set({ docs: { ...state.docs, [id]: { ...state.docs[id], doc: merge(state.docs[id].doc, theirs.value), rev: theirs.rev } } });
      }
    }
  });
}
// A chat's name, model and so on may be changed on another device, or in a
// terminal, at the same time. So only what was changed here is written:
// metaKnown is what the server has, and metaChanged what it hasn't got yet.
let metaKnown = {}, metaChanged = {};
function patched(meta, patch) {
  const next = { ...meta, ...patch };
  for (const key in next) if (next[key] === undefined) delete next[key];
  return next;
}
export async function saveMeta(id, meta, quiet) {
  const next = { ...meta, ...(quiet ? {} : { changed: new Date().toISOString() }), id }, was = state.chats[id] || {}, patch = {};
  for (const key of new Set([...Object.keys(was), ...Object.keys(next)])) if (key !== "id" && JSON.stringify(was[key]) !== JSON.stringify(next[key])) patch[key] = next[key];
  metaChanged[id] = { ...metaChanged[id], ...patch };
  set({ chats: { ...state.chats, [id]: next } });
  const name = "meta/" + id, before = saving[name] || Promise.resolve();
  await inTurn(name, before.catch(() => {}).then(() => writeMeta(id, name)));
  others?.postMessage("changed");
}
async function writeMeta(id, name) {
  const mine = metaChanged[id];
  if (!mine) return; // it went with the one before
  delete metaChanged[id];
  try {
    for (let tries = 0; ; tries++) {
      const { id: _, ...value } = patched(metaKnown[id], mine);
      try {
        const rev = await put("meta", id, JSON.stringify(value), state.revs[name]);
        state.revs[name] = rev;
        metaKnown = { ...metaKnown, [id]: { ...value, id } };
        if (state.chats[id]) set({ chats: { ...state.chats, [id]: { ...patched(value, metaChanged[id]), id } } });
        return;
      } catch (e) {
        if (!(e instanceof Refused && e.status === 409) || tries > 3) throw e;
        if (e.body.gone) { delete state.revs[name]; delete metaKnown[id]; return; }
        const theirs = await loadJSON("meta", id);
        state.revs[name] = theirs.rev;
        metaKnown = { ...metaKnown, [id]: { ...theirs.value, id } };
      }
    }
  } catch (e) {
    metaChanged[id] = { ...mine, ...metaChanged[id] }; // it goes with the next
    throw e;
  }
}
export async function deleteChat(id) {
  const doc = await loadChat(id).catch(() => null);
  for (const [run, chat] of Object.entries(state.running)) if (chat === id) stopped.add(run), post("/api/runs/" + run + "/stop").catch(() => {});
  const chats = { ...state.chats }, docs = { ...state.docs };
  delete chats[id]; delete docs[id]; delete metaKnown[id]; delete metaChanged[id];
  set({ chats, docs });
  if (state.current === id) newChat();
  await drop("chat", id);
  await drop("meta", id);
  delete state.revs["meta/" + id];
  for (const m of Object.values(doc?.messages || {})) for (const p of m.parts) for (const f of [p, ...(p.data?.files || [])]) if (f.file) await drop("file", f.file).catch(() => {});
  others?.postMessage("changed");
}

// retry saves what couldn't be saved, when the network is back.
async function flushAll() {
  for (const id in state.docs) if (state.docs[id].dirty && !state.docs[id].unsaved) await saveChat(id);
}
setInterval(() => { if (state.phase === "open") flushAll().catch(() => {}); }, 5000);
setInterval(() => { if (state.phase === "open" && document.visibilityState === "visible") sync().catch(() => {}); }, 60000);
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible" && state.phase === "open") sync().catch(() => {}); });
window.addEventListener("beforeunload", (e) => { if (!ending && Object.values(state.docs).some((d) => d.dirty && !d.unsaved && !Object.values(d.doc.messages).some((m) => m.running))) e.preventDefault(); });

// ---- pictures and files, each kept on its own
const pictures = new Map();
export async function pictureURL(part) {
  if (part.url) return part.url;
  if (!part.file) return "";
  if (!pictures.has(part.file)) pictures.set(part.file, loadFile(part.file).then((data) => "data:" + part.mime + ";base64," + c.toBase64(data)).catch(() => ""));
  return pictures.get(part.file);
}
// withPictures puts the chat's pictures into a page that names them, as
// chat:<name>: the page's frame has no way to fetch one.
const pictureKinds = { png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif", webp: "image/webp", avif: "image/avif", svg: "image/svg+xml" };
const inPages = new Map();
export async function withPictures(chat, doc, content) {
  if (!content.includes("chat:")) return content;
  const files = new Map();
  for (const m of branch(doc)) for (const p of m.parts) for (const f of p.t === "tool" ? p.data?.files || [] : p.t === "image" || p.t === "file" ? [p] : []) {
    const kind = pictureKinds[f.name?.split(".").pop().toLowerCase()] || (p.t === "image" ? p.mime : "");
    if (kind) files.set(f.name, { ...f, kind, made: p.t === "tool" });
  }
  for (const [name, f] of [...files].sort((a, b) => b[0].length - a[0].length)) {
    const spelled = [...new Set([name, encodeURI(name), encodeURIComponent(name)])].filter((x) => content.includes("chat:" + x));
    if (!spelled.length) continue;
    const key = f.file || chat + "/" + name + "/" + f.size;
    if (!inPages.has(key)) inPages.set(key, (async () => {
      if (f.url) return f.url;
      const data = f.file ? await loadFile(f.file) : f.made ? new Uint8Array(await (await ask("/api/box/" + chat + "/files/" + name.split("/").map(encodeURIComponent).join("/"))).arrayBuffer()) : c.bytes(f.text || "");
      return "data:" + f.kind + ";base64," + c.toBase64(data);
    })().catch(() => { inPages.delete(key); return ""; }));
    const url = await inPages.get(key);
    if (url) for (const x of spelled) content = content.split("chat:" + x).join(url);
  }
  return content;
}
export async function keepFile(data) {
  const id = c.newID();
  await put("file", id, data);
  return id;
}
export const readFile = loadFile;
export const dropFile = (id) => drop("file", id);
export async function keepIndex(id, pieces) { await put("index", id, JSON.stringify(pieces)); indexes.set(id, pieces); }
const indexes = new Map();
export async function readIndex(id) {
  if (!indexes.has(id)) indexes.set(id, (await loadJSON("index", id)).value);
  return indexes.get(id);
}
export const dropIndex = (id) => { indexes.delete(id); return drop("index", id); };

// ---- asking
export function modelOf(id) { return state.models.find((m) => m.id === id); }
const wantedModel = (chat = state.current) => state.chats[chat]?.model || state.docs[chat]?.model || state.settings.model || "";
// sourceOf is who gets what a model is asked: the org itself (own), the maker
// behind OpenRouter (or:openai), or another supplier (sup:firm).
const sourceOf = (id) => id.startsWith("own:") ? "own" : id.replace(":~", ":").split("/")[0];
// chosenModel is what answers next in a chat. When the one that was chosen
// isn't there any more, the org's first choice takes its place only if the
// chat then goes to nobody new, or is empty and wasn't to stay in the org.
// Else it is undefined, and the person chooses.
export function chosenModel(chat = state.current) {
  const wanted = wantedModel(chat), found = modelOf(wanted), start = modelOf(state.defaultModel);
  if (found || !wanted) return found || start;
  if (!start || sourceOf(wanted) === "own") return undefined;
  const empty = !state.chats[chat] && !Object.keys(state.docs[chat]?.doc.messages || {}).length;
  return empty || sourceOf(start.id) === sourceOf(wanted) ? start : undefined;
}
// goneModel is the name of the chosen one that isn't there, while the person
// has to choose.
export const goneModel = (chat) => state.models.length && !chosenModel(chat) ? wantedModel(chat).replace(/^[a-z]+:/, "") : "";
export function chooseModel(id) {
  const chat = state.current;
  if (chat && state.docs[chat]) {
    // From the org's own to one outside: the whole chat goes there.
    const was = chosenModel()?.id || wantedModel(), next = modelOf(id);
    if (sourceOf(was) === "own" && next && next.group !== "own" && Object.keys(state.docs[chat].doc.messages).length) say("The next message sends this whole chat so far to " + next.to + ".");
    set({ docs: { ...state.docs, [chat]: { ...state.docs[chat], model: id } } });
    if (state.chats[chat]) tried(() => saveMeta(chat, { ...state.chats[chat], model: id }, true))();
  }
  tried(() => settle({ model: id }))();
}
// Web search is on for models outside, and off for the org's own until
// it is turned on: the words of a search leave the org.
export const webOn = (model = chosenModel()) => state.web ?? (model ? model.group !== "own" : false);
export const setWeb = (on) => set({ web: on });

const projectMost = 60000;
async function aboutText(chat, question) {
  const s = state.settings, parts = [];
  if (s.about?.trim()) parts.push("What the person says about themselves and how to answer:\n" + s.about.trim());
  const notes = Object.values(state.memories);
  if (s.memory !== false && notes.length) parts.push("What you remember about them from other chats:\n" + notes.sort((a, b) => a.at < b.at ? -1 : 1).map((m) => "- " + m.text).join("\n"));
  const project = state.projects[state.chats[chat]?.project || (state.docs[chat]?.project ?? "")];
  if (project) {
    if (project.instructions?.trim()) parts.push("This chat is in the project “" + project.name + "”. Its instructions:\n" + project.instructions.trim());
    if (project.files?.length) {
      const files = await Promise.all(project.files.map(async (f) => ({ name: f.name, pieces: await readIndex(f.id).catch(() => []) })));
      const chosen = pick(files, question, projectMost);
      let now = "";
      const lines = [chosen.whole ? "The project's files:" : "The project has these files: " + project.files.map((f) => f.name).join(", ") + ". The parts that fit the question best:"];
      for (const p of chosen.pieces) { if (p.name !== now) { now = p.name; lines.push("", "## " + p.name); } lines.push(p.text); }
      parts.push(lines.join("\n"));
    }
  }
  return parts.join("\n\n");
}

export async function giveFiles(chat, list) {
  const files = new Map();
  for (const m of list) for (const p of m.parts) if (p.t === "file" || p.t === "image") files.set(p.name, p);
  if (!files.size) return;
  const there = new Set((await get("/api/box/" + chat)).files);
  for (const [name, p] of files) {
    if (there.has(name)) continue;
    const data = p.file ? await readFile(p.file).catch(() => null) : p.text !== undefined ? c.bytes(p.text) : c.fromBase64((p.url || "").split(",")[1]);
    if (data) await ask("/api/box/" + chat + "/files/" + encodeURIComponent(name.replace(/[\/\x00-\x1f]+/g, " ")), { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: data });
  }
}

const noModel = (chat) => state.models.length ? (goneModel(chat) ? "The model “" + goneModel(chat) + "” isn't in Chat now. " : "") + "Choose a model for this chat first." : state.modelProblem || "There is no model to ask.";
const stopped = new Set();
// here is where the person is: what they send goes there, also when they open
// another chat before it is on its way.
export const here = () => ({ chat: state.current, unsaved: state.unsaved, project: state.project });
// ready says that a chat has a model to ask, or throws and puts what was
// written back in the box, with its files.
export async function ready({ text, files = [], chat }) {
  if (!chosenModel(chat)) await refreshModels(); // asked before the list came
  if (chosenModel(chat)) return;
  if (state.current === chat) set({ draft: { text, at: Date.now() }, pointed: [...state.pointed, ...files] });
  throw new Error(noModel(chat));
}
// send asks a new question: under the chat's head, or as an edit beside
// another one.
export async function send({ text, parts = [], parent, model, at = here() }) {
  let { chat } = at;
  if (!model) await ready({ text, chat });
  const fresh = !chat || !state.docs[chat];
  if (chat && fresh) await loadChat(chat);
  if (!chat) {
    chat = c.newID();
    set({ docs: { ...state.docs, [chat]: { doc: emptyChat(), dirty: false, unsaved: at.unsaved, project: at.project, model: model || chosenModel(null)?.id } }, ...(state.current ? {} : { current: chat }) });
  }
  const { doc, unsaved } = state.docs[chat];
  const message = { id: c.newID(), parent: parent === undefined ? doc.head : parent, role: "user", at: new Date().toISOString(), parts: [...parts, ...(text.trim() ? [{ t: "text", text }] : [])] };
  setDoc(chat, { ...doc, head: message.id, messages: { ...doc.messages, [message.id]: message } });
  await answer(chat, message.id, { model, fresh: !unsaved && !state.chats[chat] });
}

export async function answer(chat, parent, { model: asked, accept, fresh, quiet } = {}) {
  const model = asked ? modelOf(asked) || { id: asked } : chosenModel(chat);
  if (!model) throw new Error(noModel(chat));
  const run = c.newID();
  const { doc, unsaved } = state.docs[chat];
  const message = { id: run, parent, role: "assistant", at: new Date().toISOString(), model: model.id, parts: [], running: true };
  setDoc(chat, { ...doc, head: run, messages: { ...doc.messages, [run]: message } });
  set({ running: { ...state.running, [run]: chat } });
  const giveUp = (head) => {
    const now = state.docs[chat]?.doc, running = { ...state.running };
    delete running[run];
    if (now) { const messages = { ...now.messages }; delete messages[run]; setDoc(chat, { ...now, head, messages }); }
    set({ running });
  };
  try {
    const before = branch(doc, parent), question = textOf(doc.messages[parent]);
    const s = state.settings;
    const tools = [...(webOn(model) ? ["web"] : []), ...(s.pages === false ? [] : ["pages"]), ...(s.memory === false || unsaved ? [] : ["memory"]), ...(s.code === false || state.me.no_code ? [] : ["code"]), ...(state.me.apps && !unsaved ? ["apps"] : [])];
    // Code gets the chat's files, and so may a coder; those that are there
    // already aren't sent again.
    if (tools.includes("code") || tools.includes("apps")) await giveFiles(chat, before);
    await post("/api/runs", {
      run, chat, parent, model: model.id, messages: await forModel(before, (p) => p.point && !model.pictures ? "" : pictureURL(p), doc.removed, Object.fromEntries(Object.values(state.appViews).map((a) => [a.id, a.undone || []]))), about: await aboutText(chat, question),
      tools, effort: s.effort || "", zone: Intl.DateTimeFormat().resolvedOptions().timeZone, unsaved: !!unsaved, accept: !!accept, tell: s.tell !== false,
      ...(tools.includes("apps") ? { seen: seenIn(before, Object.fromEntries(Object.entries(state.appWrong).filter(([id]) => state.appViews[id]?.chat === chat))) } : {}),
    });
  } catch (e) {
    if (e instanceof Refused && e.status === 422 && e.body.found) {
      giveUp(parent);
      const known = state.docs[chat].doc.accepted || [];
      if (!e.body.stops && !accept && e.body.found.every((f) => known.includes(f.what))) return answer(chat, parent, { model: model.id, accept: true, fresh });
      return set({ dialog: { what: "found", chat, parent, model, found: e.body.found, stops: e.body.stops, fresh } });
    }
    giveUp(parent);
    // The question stays, with why it has no answer under it.
    const id = c.newID(), now = state.docs[chat].doc;
    setDoc(chat, { ...now, head: id, messages: { ...now.messages, [id]: { id, parent, role: "assistant", at: new Date().toISOString(), model: model.id, parts: [{ t: "error", text: e.message, why: e.body?.why }] } } });
    if (fresh) await begin(chat);
    if (!quiet) await saveChat(chat).catch(() => {});
    return;
  }
  if (fresh) await begin(chat).catch(failed);
  else if (state.chats[chat]) saveMeta(chat, state.chats[chat]).catch(failed);
  saveChat(chat).catch(failed);
  follower(run, chat, null);
}

// begin puts a new chat in the list.
async function begin(chat) {
  const entry = state.docs[chat];
  const first = Object.values(entry.doc.messages).find((m) => m.role === "user");
  const now = new Date().toISOString();
  const title = (textOf(first).trim().split("\n")[0] || first.parts[0]?.name || "New chat").slice(0, 60);
  await saveMeta(chat, { title, untitled: true, made: now, changed: now, model: entry.model, ...(entry.project ? { project: entry.project } : {}) });
  if (state.current === chat) history.replaceState(null, "", "/c/" + chat);
}

// follower takes an answer's events into its message, a frame at a time.
function follower(run, chat, message) {
  if (message) {
    const now = state.docs[chat].doc;
    setDoc(chat, { ...now, head: now.head === message.parent ? run : now.head, messages: { ...now.messages, [run]: message } }, { dirty: state.docs[chat].dirty });
    set({ running: { ...state.running, [run]: chat } });
  }
  let events = [], frame = 0;
  const show = () => {
    frame = 0;
    const entry = state.docs[chat], mine = entry?.doc.messages[run];
    if (!mine || !events.length) return;
    let next = mine;
    for (const event of events) next = addEvent(next, event);
    events = [];
    set({ docs: { ...state.docs, [chat]: { ...entry, doc: { ...entry.doc, messages: { ...entry.doc.messages, [run]: next } } } } });
  };
  // A page in the background has no frames.
  const later = () => { frame ||= document.visibilityState === "visible" ? requestAnimationFrame(show) : setTimeout(show, 200); };
  follow(run, (event) => { events.push(event); later(); }, () => state.phase !== "open").then(async () => {
    show();
    const running = { ...state.running };
    delete running[run];
    const entry = state.docs[chat];
    set({ running });
    if (!entry?.doc.messages[run]) { await post("/api/runs/" + run + "/saved").catch(() => {}); return; }
    const { running: _, waits: __, ...done } = entry.doc.messages[run];
    if (!done.parts.length) done.parts = [{ t: "error", why: "stopped", text: "" }];
    setDoc(chat, { ...entry.doc, messages: { ...entry.doc.messages, [run]: done } });
    await afterAnswer(chat, done);
    // Another tab may have said it already.
    await post("/api/runs/" + run + "/saved").catch(() => {});
  }).catch((e) => {
    // The server has the answer, and keeps it for the next time.
    const running = { ...state.running };
    delete running[run];
    const entry = state.docs[chat];
    if (entry?.doc.messages[run]?.running) {
      const messages = { ...entry.doc.messages }, was = messages[run];
      delete messages[run];
      setDoc(chat, { ...entry.doc, head: entry.doc.head === run ? was.parent : entry.doc.head, messages });
    }
    set({ running });
    if (state.phase === "open") { failed(e); setTimeout(() => sync().catch(() => {}), 3000); }
  });
}

// keepMade takes the files that code made out of its box, which is gone
// in half an hour, and keeps them with the chat.
async function keepMade(chat, message) {
  const parts = message.parts.slice();
  let changed = false, left = 60e6;
  for (const [i, p] of parts.entries()) {
    if (p.t !== "tool" || !p.data?.files?.length) continue;
    const files = [];
    for (const { data, ...f } of p.data.files) {
      const last = !parts.slice(i + 1).some((q) => q.data?.files?.some((g) => g.name === f.name));
      if (f.file || !last || f.size > left) { files.push(f); continue; }
      try {
        const bytes = data ? c.fromBase64(data) : new Uint8Array(await (await ask("/api/box/" + chat + "/files/" + f.name.split("/").map(encodeURIComponent).join("/"))).arrayBuffer());
        left -= bytes.length;
        files.push({ ...f, file: await keepFile(bytes) });
        changed = true;
      } catch { files.push(f); }
    }
    parts[i] = { ...p, data: { ...p.data, files } };
  }
  return changed ? { ...message, parts } : message;
}

// finished are told of each answer that ended.
export const finished = new Set();
// afterAnswer keeps an answer, what it remembered, and names the chat.
async function afterAnswer(chat, message) {
  for (const tell of finished) tell(chat, message);
  for (const [i, p] of message.parts.entries()) {
    const id = (message.id + "0000").slice(0, 28) + String(i).padStart(4, "0");
    if (p.t === "tool" && p.name === "remember" && p.done && !p.why && p.args?.text && !state.memories[id] && !state.docs[chat].unsaved) await change("memory", id, { text: String(p.args.text), at: message.at, chat }).catch(failed);
  }
  if (state.docs[chat].unsaved) { refreshUse(); return; }
  const kept = await keepMade(chat, message);
  if (kept !== message && state.docs[chat]?.doc.messages[message.id]) { const { doc } = state.docs[chat]; setDoc(chat, { ...doc, messages: { ...doc.messages, [message.id]: kept } }); }
  await saveChat(chat);
  if (state.chats[chat]) await saveMeta(chat, { ...state.chats[chat], ...(state.current !== chat ? { unread: true } : {}) }).catch(failed);
  refreshUse();
  const meta = state.chats[chat];
  if (meta?.untitled && message.parts.some((p) => p.t === "text")) {
    const list = branch(state.docs[chat].doc);
    const text = "Question: " + textOf(list[0]).slice(0, 1000) + "\n\nAnswer: " + textOf(message).slice(0, 600);
    try {
      const { title } = await post("/api/title", { model: message.model, text });
      const now = state.chats[chat];
      if (now?.untitled) { const { untitled: _, ...rest } = now; await saveMeta(chat, { ...rest, title: title || now.title }, true); }
    } catch { /* it keeps its first words */ }
  }
}

export async function stop(chat = state.current) {
  await Promise.all(Object.entries(state.running).filter(([, of]) => of === chat).map(([run]) => post("/api/runs/" + run + "/stop")));
}

// removeAndSend takes what the check found out of the question, and out
// of what the chat sends from now on.
export async function removeAndSend(d) {
  const { doc } = state.docs[d.chat], texts = d.found.map((f) => f.text), message = doc.messages[d.parent];
  const clean = (value) => texts.reduce((t, secret) => t.split(secret).join("[removed]"), value);
  set({ dialog: null });
  setDoc(d.chat, { ...doc, removed: [...new Set([...(doc.removed || []), ...texts])], messages: { ...doc.messages, [d.parent]: { ...message, parts: message.parts.map((p) => p.text ? { ...p, text: clean(p.text) } : p) } } });
  await answer(d.chat, d.parent, { model: d.model.id, fresh: d.fresh });
}
export async function sendAnyway(d) {
  const { doc } = state.docs[d.chat];
  set({ dialog: null });
  setDoc(d.chat, { ...doc, accepted: [...new Set([...(doc.accepted || []), ...d.found.map((f) => f.what)])] });
  await answer(d.chat, d.parent, { model: d.model.id, accept: true, fresh: d.fresh });
}
// takeBack is Cancel: the question goes back to the box, and nothing of
// it was sent or kept.
export function takeBack(d) {
  const { doc } = state.docs[d.chat], message = doc.messages[d.parent], messages = { ...doc.messages };
  delete messages[d.parent];
  if (d.fresh && !Object.keys(messages).length) {
    const docs = { ...state.docs };
    delete docs[d.chat];
    set({ docs, current: null, dialog: null, draft: { text: textOf(message), at: Date.now() } });
    return;
  }
  setDoc(d.chat, { ...doc, head: message.parent, messages });
  set({ dialog: null, draft: { text: textOf(message), at: Date.now() } });
  saveChat(d.chat).catch(failed);
}
export function goTo(chat, head) {
  const { doc } = state.docs[chat];
  if (head === doc.head) return;
  setDoc(chat, { ...doc, head });
  saveChat(chat).catch(failed);
}
export { lastOf };

// ---- search: every chat is opened here, once, and its text kept in this
// page's memory
const searchText = new Map();
let gathering = null;
export function gather(tell) {
  return gathering ||= (async () => {
    const left = Object.keys(state.chats).filter((id) => !searchText.has(id));
    let done = 0;
    await Promise.all(Array.from({ length: 6 }, async () => {
      for (let id; (id = left.shift()); ) {
        try {
          const doc = state.docs[id]?.doc || (await loadJSON("chat", id)).value;
          searchText.set(id, Object.values(doc.messages).map((m) => m.parts.map((p) => p.t === "text" || p.t === "file" ? p.text : "").join("\n")).join("\n"));
        } catch { searchText.set(id, ""); }
        if (++done % 25 === 0) tell?.();
      }
    }));
    tell?.();
  })().finally(() => { gathering = null; });
}
export function search(query) {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
  const found = [];
  for (const chat of Object.values(state.chats)) {
    const text = searchText.get(chat.id) || "", low = (chat.title + "\n" + text).toLowerCase();
    if (!terms.every((t) => low.includes(t))) continue;
    const at = text.toLowerCase().indexOf(terms[0]);
    found.push({ ...chat, around: at < 0 ? "" : (at > 40 ? "…" : "") + text.slice(Math.max(0, at - 40), at + 90).replace(/\s+/g, " ") + "…" });
  }
  return found.sort((a, b) => a.changed < b.changed ? 1 : -1);
}

// ---- export
export function download(name, data, type) {
  const url = URL.createObjectURL(new Blob([data], { type }));
  const a = document.createElement("a");
  a.href = url; a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}
const fileName = (title) => (title || "chat").replace(/[\\/:*?"<>|\x00-\x1f]+/g, " ").trim().slice(0, 80) || "chat";
export async function exportChat(id) {
  download(fileName(state.chats[id].title) + ".md", asMarkdown(state.chats[id], await loadChat(id)), "text/markdown");
}
export async function exportAll() {
  const chats = [];
  for (const meta of Object.values(state.chats)) chats.push({ ...meta, chat: await loadJSON("chat", meta.id).then((g) => g.value).catch(() => null) });
  download("chats-" + new Date().toISOString().slice(0, 10) + ".json", JSON.stringify({ exported: new Date().toISOString(), chats, projects: Object.values(state.projects), memories: Object.values(state.memories), prompts: Object.values(state.prompts) }, null, 1), "application/json");
}
