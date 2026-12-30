// Talk in the chat (helper/talk/talk.js, internal/cli/talk_places.go): the
// person speaks, and what the voice passes on is their message here, as if
// they had typed it. The page tells the voice when an answer is there.
import { useEffect, useRef } from "react";
import "../../talk/talk.js";
import * as store from "./store.js";
import { useChat, state, tried, say } from "./store.js";
import { branch, textOf } from "./chat.js";
import { readFile } from "./files.js";
import { checked, refreshApps, tell as tellApp } from "./appdata.js";
import { Button } from "./ui.jsx";

const talks = globalThis.hiTalk;
let home = null;
// waits are messages by voice for a chat that is still answering, and asked
// the chats the voice has a message in.
const waits = new Map(), asked = new Set();
const answers = (chat) => !!chat && Object.values(state.running).includes(chat);
const own = (model) => /^own:/.test(model || "") || store.modelOf(model)?.group === "own";
const title = (chat) => { // a chat without a name shows its first words, and those of the org's own models stay in the org
  const meta = state.chats[chat];
  return chat === state.current ? "" : " in the chat «" + (!meta?.title || ownWords(chat) ? "without a name" : meta.title) + "»";
};
export const ownWords = (chat) => !!state.chats[chat]?.untitled && own(state.chats[chat].model);

// told is an answer for the voice. The words of the org's own models stay in
// the org: the voice is somebody else's.
function told(message) {
  const wrong = message.parts.filter((p) => p.t === "error").pop(), text = textOf(message).trim();
  if (own(message.model)) return "The org's own model answered. You don't get its words, as they stay in the org: the person reads them on the page.";
  const cut = text.length > 2200 ? text.slice(0, 1500) + " […] " + text.slice(-700) : text;
  return (wrong ? "It ended with an error: «" + (wrong.text || wrong.why || "unknown") + "». " : "") + (cut ? "The answer: «" + cut + "»" : wrong ? "" : "It has no words.");
}

store.finished.add((chat, message) => {
  if (talks.now && (chat === state.current || asked.has(chat))) talks.news("The chat has answered" + title(chat) + ". " + told(message));
  asked.delete(chat);
  // Now what the person said meanwhile.
  const next = waits.get(chat);
  if (next) { waits.delete(chat); setTimeout(() => give(chat, next.text, next.files).catch((e) => say(e.message, true)), 50); }
});

async function give(chat, text, files) {
  const at = chat && chat !== state.current ? { chat, unsaved: false, project: null } : store.here();
  await store.ready({ text, files, chat: at.chat });
  const parts = [], sees = store.chosenModel(at.chat)?.pictures;
  for (const file of sees ? files : []) for (const { data, url, ...part } of await readFile(file)) parts.push(at.unsaved ? { ...part, url } : { ...part, file: await store.keepFile(data) });
  await store.send({ text: "By voice: " + text, parts, at });
  asked.add(at.chat || state.current);
  // The check for secrets asks the person first.
  if (state.dialog?.what === "found") return "It isn't sent yet: the page asks the person whether it may be.";
  return "The chat has it, and answers." + (files.length && !sees ? " Without the picture: its model can't see pictures." : "");
}

// beside is the app of the chat that is open, if it has one.
const beside = () => state.apps.find((a) => a.id === state.page?.app) || state.apps.find((a) => a.chat && a.chat === state.current);

// tellCoder has the coder of the app change it. The org's rules may want the
// person to look first: then the page asks, and the voice doesn't wait.
async function tellCoder(text) {
  const app = beside();
  if (!app) throw new Error("no app is beside this chat");
  const sent = checked((accept) => tellApp(app.id, "ask", { text: "By voice: " + text, accept })).then((view) => view ? "The coder of «" + app.name + "» has it." : "The person didn't send it.");
  let look;
  const asks = new Promise((done) => { look = setInterval(() => { if (state.dialog?.what === "app-found") done("It isn't sent yet: the page asks the person whether it may be."); }, 100); });
  try { return await Promise.race([sent, asks]); } finally { clearInterval(look); sent.catch(() => {}); }
}

async function tell({ text, picture, chat: other, to }, talk) {
  text = String(text || "").trim();
  if (!text) throw new Error("there was no text");
  if (other && other !== state.current) { store.openChat(other); await store.loadChat(other); }
  if (to === "coder") return await tellCoder(text);
  if (state.view !== "chat") store.set({ view: "chat" }); // the person sees what goes in
  const chat = state.current, shot = picture ? await talk.shot() : null, files = shot ? [new File([shot.bytes], shot.name, { type: "image/jpeg" })] : [];
  const without = picture && !shot ? " Without a picture: the person shows no screen." : "";
  if (answers(chat)) {
    const was = waits.get(chat);
    waits.set(chat, { text: was ? was.text + "\n\n" + text : text, files: [...(was?.files || []), ...files] });
    talk.say("Waits for the answer: “" + text + "”");
    return "The chat is still answering. It gets this right after." + without;
  }
  return await give(chat, text, files) + without;
}

function news() {
  const chat = state.current, doc = state.docs[chat]?.doc;
  if (!doc) return "A new chat is open. Nothing was asked in it yet.";
  const list = branch(doc), last = list.filter((m) => m.role === "assistant").pop(), app = beside(), is = app && (state.appViews[app.id] || app);
  const coder = !is ? "" : is.going ? " The coder works on the app «" + is.name + "»." : is.build?.state === "asks" ? " The coder of the app «" + is.name + "» asks: «" + is.build.question + "»" + (is.build.choices || []).map((c, i) => " " + (i + 1) + ". «" + c + "»").join("") : "";
  if (answers(chat)) return "The chat is answering now." + (waits.has(chat) ? " One more message waits." : "") + coder;
  return (last ? "The chat waits for the next message. " + told(last) : "Nothing was answered yet.") + coder;
}

// The rest of what the voice's tools ask of the page (page_tools_chat.go).
// hi has found which one is meant, and says it by its id.
function open({ what, id, name, chat }) {
  store.set({ side: false, dialog: null });
  switch (what) {
    case "chat": store.openChat(id); return "The page shows the chat «" + name + "» now. What you pass on goes there.";
    case "new_chat": store.newChat(); return "A new chat is open.";
    case "project": store.set({ view: "projects", inProject: id, page: null }); break;
    case "app":
      if (state.chats[chat]) store.openChat(chat); else store.set({ view: "apps" });
      store.set({ page: { app: id } });
      return "The app «" + name + "» is open.";
    default: store.set({ view: what, page: null });
  }
  return "The page shows it.";
}

function begin({ text, project }, talk) {
  store.newChat(project || null);
  return tell({ text }, talk);
}

function change({ what, id, on }) {
  if (what === "web") { store.setWeb(on); return on ? "The model may search the web now." : "The model doesn't search the web now."; }
  const was = store.chosenModel()?.group, model = store.modelOf(id);
  if (!model) throw new Error("that model isn't there now");
  store.chooseModel(id);
  return "The next answer in this chat is from " + model.name + "." + (was === "own" && model.group !== "own" && state.docs[state.current] ? " With the next message, what was said in this chat so far goes to " + model.to + ": tell the person." : "");
}

async function stop({ what }) {
  if (what === "coder") {
    const app = beside();
    if (!(state.appViews[app?.id] || app)?.going) throw new Error("no coder works on an app of this chat now");
    await tellApp(app.id, "stop");
    return "The coder is stopped.";
  }
  if (!answers(state.current)) throw new Error("the chat isn't answering now");
  await store.stop();
  return "Stopped.";
}

// askFor puts the page's own question before the person, for the voice or for
// another program (doors.jsx).
export function askFor({ what, id, name }) {
  const kind = { delete_chat: "delete", delete_job: "delete-job", delete_app: "app-delete", share_app: "app-share", promote_app: "app-promote", allow_site: "app-sites" }[what];
  store.set({ side: false, dialog: what === "delete_chat" ? { what: kind, chat: id } : what === "delete_job" ? { what: kind, job: id, name } : { what: kind, app: id } });
  return "The page asks the person now. Nothing is done until they press the button there, or tell you to.";
}

// frames are the pages of apps beside the chat that answer (AppPanel).
export const frames = new Set();
// An app of a chat with the org's own model stays in the org, as its words
// do, unless the person shows it.
const stays = (app, talk) => !talk.shows && own(state.chats[app.chat]?.model);
const STAYS = "this app is of a chat with the org's own model, so what is in it stays in the org: you can read and use it only while the person shows their screen";

async function page(_, talk) {
  const doc = state.docs[state.current]?.doc, out = [];
  if (!talk.shows && !frames.size) throw new Error("the person doesn't show the screen now, and no app is open beside the chat: they press Show my screen for it, and open opens an app");
  if (talk.shows && doc) for (const m of branch(doc).slice(-2)) out.push((m.role === "user" ? "The person's message" : "The chat's answer") + ": «" + textOf(m).slice(0, 4000) + "»");
  for (const one of frames) {
    if (stays(state.apps.find((a) => a.id === one.app) || {}, talk)) throw new Error(STAYS);
    const got = await talks.inApp.read(one.at);
    out.push("The app beside the chat, «" + one.name + "», at " + new URL(got.url).pathname + ". In view:\n«" + got.text + "»");
  }
  return out.join("\n\n") || "A new chat is open, with nothing in it.";
}

// use is the voice's hand in the app beside the chat. Before its first change
// in a talk, or in a new version, hi copies the app's data, so that the person
// can undo it.
const copies = new Map();
const use = (args, talk) => talks.inApp.use(() => ready(args, talk), args);
async function ready(args, talk) {
  const app = beside();
  if (!app) throw new Error("no app is beside this chat: look shows the apps, and open opens one");
  if (stays(app, talk)) throw new Error(STAYS);
  const view = () => state.appViews[app.id] || app;
  if (!view().now) throw new Error("nothing of this app runs yet: its coder works on the first part");
  if (state.page?.app !== app.id) store.set({ page: { app: app.id }, dialog: null });
  let one, shown = false;
  for (let i = 0; i < 100 && !one; i++) {
    const found = [...frames].find((f) => f.app === app.id);
    if (found && !found.old) one = found;
    else { if (found && !shown) { shown = true; found.show(); } await new Promise((done) => setTimeout(done, 100)); } // a newer version first
  }
  if (!one) throw new Error("the app's page doesn't answer yet: it may be starting. Try again in a moment, and if it stays so, tell the person");
  if (/click|type|press|drag/.test(args.do)) {
    const copy = copies.get(app.id);
    if (copy?.talk !== talk || copy.now !== view().now || view().undone?.includes("voice-" + copy.run)) {
      const run = Array.from(crypto.getRandomValues(new Uint8Array(6)), (n) => n.toString(16).padStart(2, "0")).join("");
      await tellApp(app.id, "keep", { run });
      copies.set(app.id, { talk, run, now: view().now });
    }
  }
  return one.at();
}

// here is the chat that hi knows too: one that isn't kept has no name there.
const here = () => state.unsaved ? "" : state.current || "";
function start() {
  return talks.start({
    url: () => location.origin.replace(/^http/, "ws") + "/api/talk?" + new URLSearchParams({ person: state.me.person, chat: here(), language: navigator.language || "", zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "" }),
    mic: "/talk-mic.js", known: state.me.talk,
    goes: ["So does what it looks up for you: your chats, projects, jobs and apps. And what an app shows, when it uses that app for you.", "What only the org's own models read doesn't, except names."],
    notes: ["It costs about a dollar an hour, and counts in your month."],
    does: { tell, news, page, use, stop, open, start: begin, change, ask_for: askFor },
    refresh: () => { store.sync().catch(() => {}); refreshApps(); },
    home: () => home,
    changed: () => store.set({ talks: !!talks.now }),
    said: () => state.toast?.text || "",
  });
}

export function TalkButton() {
  const s = useChat();
  if (!s.me?.talk) return null;
  return <Button icon="mic" label={s.talks ? "End the talk" : "Talk, and show your screen"} className={s.talks ? "on" : ""} aria-pressed={!!s.talks} onClick={tried(start)} />;
}

// TalkBar is where the bar sits while a chat is open. Beside other views it
// floats in the corner.
export function TalkBar() {
  const here = useRef(null);
  useEffect(() => { home = here.current; return () => { home = null; }; }, []);
  return <div ref={here} />;
}

// useTalkNews tells the voice what goes on, in every view of the page.
export function useTalkNews() {
  const s = useChat(), working = Object.keys(s.running).length > 0;
  useEffect(() => { talks.working(working); }, [working, s.talks]);
  useEffect(() => { talks.at(here()); }, [s.current, s.unsaved, s.talks]);
  // An app is built long after the answer that asked for it.
  const built = useRef({});
  useEffect(() => {
    for (const app of Object.values(s.appViews)) {
      const is = app.gone ? "" : app.going ? "going" : app.build?.state || "", was = built.current[app.id];
      built.current[app.id] = is;
      // What it asks comes up on the page, and the voice hears of that.
      if (was !== "going" || !is || is === was || is === "asks") continue;
      talks.news("The coder of the app «" + app.name + "» " + (is === "done" ? "is done. The app is beside the chat, or in its card." : "stopped before it was done: the page says why."));
    }
  }, [s.appViews]);
}
