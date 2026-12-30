// Other programs that use the chat with a key of the person's
// (internal/cli/door_chat.go): the keys, in the settings, and the card with
// what a program asks the person for.
import React, { useEffect, useRef, useState } from "react";
import { useChat, state, tried, say, set, sync } from "./store.js";
import { get, post } from "./api.js";
import { refreshApps } from "./appdata.js";
import { askFor } from "./talk.jsx";
import { Button, Icon } from "./ui.jsx";
import { Form, Sure, day } from "./settings.jsx";

const lasts = [["hour", "An hour"], ["day", "A day"], ["week", "A week"], ["month", "30 days"], ["always", "Until I end it"]];
const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "";

// Paste is a line to put in a terminal.
function Paste({ children }) {
  return <p className="paste"><code className="wrap">{children}</code><Button icon="copy" label="Copy" onClick={async () => { await navigator.clipboard.writeText(children); say("Copied."); }} /></p>;
}

export function Programs() {
  const s = useChat(), [data, setData] = useState(null), [made, setMade] = useState("");
  const refresh = tried(async () => { const got = await get("/api/doors"); setData(got); set({ me: { ...state.me, doors: got.keys.length > 0 } }); });
  useEffect(() => { refresh(); }, []);
  if (!data) return null;
  const chats = Object.values(s.chats).sort((a, b) => a.changed < b.changed ? 1 : -1).slice(0, 100);
  return <><h1>Connect a program</h1><p className="quiet">For Claude Code, Codex, or another program on your computer that speaks MCP. It uses your chats for you, also when this page is closed.</p>
    {made && <div className="notice"><p><b>The key, shown this once.</b> Keep it as you keep a password.</p><Paste>{made}</Paste>
      <p>For Claude Code, type this in a terminal:</p><Paste>{"claude mcp add --transport http hi-chat " + data.url + " --header \"Authorization: Bearer " + made + "\""}</Paste>
      <p>For Codex, these two. It needs the first one each time it starts:</p><Paste>{"export HI_CHAT_KEY=" + made}</Paste><Paste>{"codex mcp add hi-chat --url " + data.url + " --bearer-token-env-var HI_CHAT_KEY"}</Paste>
      <p>For another program: the address is <code className="wrap">{data.url}</code>, and it sends the header <code>Authorization: Bearer</code> with the key.</p></div>}
    <ul className="rows">{data.keys.map((k) => <li key={k.id}><Icon name="key" /><span className="grow"><b>{k.name}</b> <small>{[k.start + "…", k.of_name || "all chats", k.looks ? "only looks" : "looks and works", k.ends ? "ends " + day(k.ends) : "never ends", k.used ? "last used " + day(k.used) : "not used yet"].join(" · ")}</small></span><Sure label={"End " + k.name} onSure={tried(async () => { await post("/api/doors/" + k.id, {}, "DELETE"); setMade(""); await refresh(); })}>End it?</Sure></li>)}</ul>
    {!data.keys.length && <p className="quiet">No program is connected.</p>}
    <h2>New program</h2>
    <Form key={data.keys.length} first={{ name: "", what: "work", chat: "", lasts: "week" }} label="Make the key" onSave={async (v) => { const got = await post("/api/doors", { name: v.name, looks: v.what === "look", chat: v.chat, lasts: v.lasts, zone: zone() }); setMade(got.key); await refresh(); }}>{(field) => <>
      <label>What the program is called<input required {...field("name")} maxLength={40} placeholder="Claude Code" /></label>
      <div className="row"><label>It can<select {...field("what")}><option value="work">Look and work</option><option value="look">Only look</option></select></label>
        <label>In<select {...field("chat")}><option value="">All my chats</option>{chats.map((c) => <option key={c.id} value={c.id}>{(c.title || "New chat").slice(0, 60)}</option>)}</select></label>
        <label>The key works for<select {...field("lasts")}>{lasts.map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></label></div></>}</Form>
    <h2>How it works</h2>
    <ul className="small-list">
      <li>The program looks at your chats, projects, jobs and apps, and writes in them for you.</li>
      <li>What it reads leaves Chat. The program gets it, and so does the company of the model that the program uses.</li>
      <li>What only the org's own models read stays here. Of those chats, the program sees only the names.</li>
      <li>Each message that it sends begins with its name, for example “From Claude Code:”.</li>
      <li>It can't delete, share or promote anything. It asks you, with a card on this page or a message in Slack. Then you press the button.</li>
      <li>What it asks the models here counts in your month.</li>
    </ul></>;
}

// useDoors looks for what programs ask, and what they changed.
export function useDoors() {
  const on = useChat().me?.doors, turn = useRef(null);
  useEffect(() => {
    if (!on) return undefined;
    let gone = false;
    const look = async () => {
      if (gone || state.phase !== "open" || document.visibilityState !== "visible") return;
      const now = await get("/api/doors/now").catch(() => null);
      if (!now || gone) return;
      if (JSON.stringify(now.wishes) !== JSON.stringify(state.wishes)) set({ wishes: now.wishes });
      if (turn.current !== null && turn.current !== now.turn) { sync().catch(() => {}); refreshApps(); }
      turn.current = now.turn;
    };
    look();
    const t = setInterval(look, 3000);
    document.addEventListener("visibilitychange", look);
    return () => { gone = true; clearInterval(t); document.removeEventListener("visibilitychange", look); };
  }, [on]);
}

// A wish is what a program asks the person for. It comes up in front of the
// page (needs.jsx), and is a card when they put it off. The page's own question
// comes next, and hi sees what became of it.
let looked = null;
const answer = (id, was) => { set({ wishes: state.wishes.filter((w) => w.id !== id) }); return post("/api/doors/wish/" + id, { state: was }).catch(() => {}); };
export const WishButtons = ({ wish, children }) => <div className="row end">{children}<Button onClick={() => answer(wish.id, "no")}>No</Button><Button kind="main" onClick={tried(async () => { await post("/api/doors/wish/" + wish.id, { state: "seen" }); looked = wish.id; askFor(wish.args); })}>Look at it</Button></div>;
export function Wish() {
  const s = useChat(), wish = s.wishes.find((w) => s.later.includes("wish " + w.id));
  useEffect(() => { if (!s.dialog && looked) { answer(looked, "closed"); looked = null; } }, [s.dialog]);
  if (!wish || s.dialog) return null;
  return <section className="wish" role="alert" aria-label="A program asks you"><p><b>{wish.from}</b> asks you to {wish.words}.</p><WishButtons wish={wish} /></section>;
}
