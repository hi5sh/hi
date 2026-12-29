// Talk in the chat (helper/talk/talk.js, internal/cli/talk_places.go): the
// person speaks, and what the voice passes on is their message here, as if
// they had typed it. The page tells the voice when an answer is there.
import { useEffect, useRef } from "react";
import "../../talk/talk.js";
import * as store from "./store.js";
import { useChat, state, tried, say } from "./store.js";
import { branch, textOf } from "./chat.js";
import { readFile } from "./files.js";
import { Button } from "./ui.jsx";

const talks = globalThis.hiTalk;
let home = null;
// waits are messages by voice for a chat that is still answering, and asked
// the chats the voice has a message in.
const waits = new Map(), asked = new Set();
const answers = (chat) => !!chat && Object.values(state.running).includes(chat);
const own = (model) => /^own:/.test(model || "") || store.modelOf(model)?.group === "own";
const title = (chat) => chat === state.current ? "" : " in the chat «" + (state.chats[chat]?.title || "without a name") + "»";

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
  if (state.dialog?.what === "found") return "It isn't sent yet: the page asks the person whether it may be. They answer there.";
  return "The chat has it, and answers." + (files.length && !sees ? " Without the picture: its model can't see pictures." : "");
}

async function tell({ text, picture }, talk) {
  text = String(text || "").trim();
  if (!text) throw new Error("there was no text");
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
  const list = branch(doc), last = list.filter((m) => m.role === "assistant").pop();
  if (answers(chat)) return "The chat is answering now." + (waits.has(chat) ? " One more message waits." : "");
  return last ? "The chat waits for the next message. " + told(last) : "Nothing was answered yet.";
}

// readers ask the page of an app beside the chat for its words (AppPanel).
export const readers = new Set();
async function page(_, talk) {
  if (!talk.shows) throw new Error("the person doesn't show the screen now: they press Show my screen for it");
  const doc = state.docs[state.current]?.doc, out = [];
  if (doc) for (const m of branch(doc).slice(-2)) out.push((m.role === "user" ? "The person's message" : "The chat's answer") + ": «" + textOf(m).slice(0, 4000) + "»");
  for (const read of readers) out.push(await read());
  return out.join("\n\n") || "A new chat is open, with nothing in it.";
}

function start() {
  return talks.start({
    url: () => location.origin.replace(/^http/, "ws") + "/api/talk?person=" + encodeURIComponent(state.me.person) + "&language=" + encodeURIComponent(navigator.language || ""),
    mic: "/talk-mic.js", known: state.me.talk, thisTab: true,
    notes: ["What the chat answers goes there too, so that the voice can tell you of it. What the org's own models answer doesn't.", "It costs about a dollar an hour, and counts in your month."],
    does: { tell, news, page, stop: async () => { if (!answers(state.current)) throw new Error("the chat isn't answering now"); await store.stop(); return "Stopped."; } },
    home: () => home,
    changed: () => store.set({ talks: !!talks.now }),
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
  // An app is built long after the answer that asked for it.
  const built = useRef({});
  useEffect(() => {
    for (const app of Object.values(s.appViews)) {
      const is = app.gone ? "" : app.going ? "going" : app.build?.state || "", was = built.current[app.id];
      built.current[app.id] = is;
      if (was !== "going" || !is || is === was) continue;
      talks.news("The coder of the app «" + app.name + "» " + (is === "asks" ? "asks the person something, on the page." : is === "done" ? "is done. The app is beside the chat, or in its card." : "stopped before it was done: the page says why."));
    }
  }, [s.appViews]);
}
