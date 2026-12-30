import React, { useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import { TalkButton, ownWords, useTalkNews } from "./talk.jsx";
import { Wish, useDoors } from "./doors.jsx";
import * as store from "./store.js";
import { useChat, set, state, tried } from "./store.js";
import { ChatRuntime, Thread } from "./thread.jsx";
import { PagePanel } from "./pages.jsx";
import { AppDialogs, AppPanel, Apps, dropApp } from "./apps.jsx";
import { refreshApps } from "./appdata.js";
import { post } from "./api.js";
import { Needs } from "./needs.jsx";
import { SignIn, Welcome } from "./signin.jsx";
import { Connect, Jobs, Projects, Settings } from "./settings.jsx";
import { Button, Dialog, Icon, Item, Menu, Switch, when } from "./ui.jsx";
import "./chat.css";

function ChatRow({ chat }) {
  const s = useChat(), [name, setName] = useState(null), working = Object.values(s.running).includes(chat.id);
  if (name !== null) {
    const save = tried(async () => { setName(null); const { untitled: _, ...rest } = chat; if (name.trim() && name !== chat.title) await store.saveMeta(chat.id, { ...rest, title: name.trim().slice(0, 100) }, true); });
    return <li><input autoFocus className="rename" aria-label="Name" value={name} onChange={(e) => setName(e.target.value)} onBlur={save} onKeyDown={(e) => { if (e.key === "Enter") save(); if (e.key === "Escape") setName(null); }} /></li>;
  }
  return <li className={s.current === chat.id && s.view === "chat" ? "now" : ""}>
    <a href={"/c/" + chat.id} aria-current={s.current === chat.id ? "page" : undefined} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); store.openChat(chat.id); set({ side: false }); }}>
      {chat.job && <Icon name="clock" size={14} />}<span className="title">{chat.title}{chat.around && <small>{chat.around}</small>}</span>{working ? <span className="dots" aria-label="working" /> : chat.unread && <span className="unread" aria-label="new" />}</a>
    <Menu side="right" button={<Button icon="more" label={"More for " + chat.title} />}>
      <Item icon="edit" onClick={() => setName(chat.title)}>Rename</Item>
      <Item icon="pin" onClick={tried(() => store.saveMeta(chat.id, { ...chat, pinned: !chat.pinned }, true))}>{chat.pinned ? "Unpin" : "Pin"}</Item>
      <Item icon="folder" onClick={() => set({ dialog: { what: "move", chat: chat.id } })}>Move to a project</Item>
      <Item icon="download" onClick={tried(() => store.exportChat(chat.id))}>Download as text</Item>
      <Item icon="trash" danger onClick={() => set({ dialog: { what: "delete", chat: chat.id } })}>Delete</Item>
    </Menu></li>;
}

function Side() {
  const s = useChat(), [query, setQuery] = useState(""), [, again] = useState(0);
  useEffect(() => { if (query) store.gather(() => again((n) => n + 1)); }, [!!query, s.chats]);
  const found = query.trim() ? store.search(query.trim()) : null;
  const parts = useMemo(() => {
    const list = Object.values(s.chats).sort((a, b) => a.changed < b.changed ? 1 : -1), groups = new Map();
    for (const c of list) { const g = c.pinned ? "Pinned" : when(c.changed); if (!groups.has(g)) groups.set(g, []); groups.get(g).push(c); }
    return [...(groups.has("Pinned") ? [["Pinned", groups.get("Pinned")]] : []), ...[...groups].filter(([g]) => g !== "Pinned")];
  }, [s.chats]);
  const go = (view) => () => set({ view, side: false, page: null, inProject: null });
  return <nav className={"side" + (s.side ? " open" : "")} aria-label="Chats">
    <div className="side-top"><b className="grow">Chat</b><TalkButton /><Button icon="ghost" label="A chat that isn't kept" onClick={() => { store.newChat(null, true); set({ side: false }); }} /></div>
    <Button icon="plus" className="new" onClick={() => { store.newChat(); set({ side: false }); }}>New chat</Button>
    <button type="button" className={"nav" + (s.view === "projects" ? " now" : "")} onClick={go("projects")}><Icon name="folder" /> Projects</button>
    <button type="button" className={"nav" + (s.view === "jobs" ? " now" : "")} onClick={go("jobs")}><Icon name="clock" /> Jobs</button>
    {(s.me.apps || s.apps.length > 0) && <button type="button" className={"nav" + (s.view === "apps" ? " now" : "")} onClick={go("apps")}><Icon name="app" /> Apps</button>}
    <label className="find"><Icon name="search" size={16} /><input type="search" placeholder="Search your chats" aria-label="Search your chats" value={query} onChange={(e) => setQuery(e.target.value)} /></label>
    <div className="chats">{found ? <ul>{found.map((c) => <ChatRow key={c.id} chat={c} />)}{!found.length && <li className="quiet none">Nothing found.</li>}</ul> : parts.map(([g, list]) => <section key={g}><h2>{g}</h2><ul>{list.map((c) => <ChatRow key={c.id} chat={c} />)}</ul></section>)}
      {!found && !parts.length && <p className="quiet none">Your chats will be here.</p>}</div>
    <button type="button" className={"nav" + (s.view === "settings" ? " now" : "")} onClick={go("settings")}><Icon name="gear" /> Settings</button>
  </nav>;
}

// Deleting a chat asks about its apps: they can stay without it.
function DeleteChat({ chat, close }) {
  const s = useChat(), apps = s.apps.filter((a) => a.chat === chat), [too, setToo] = useState(false);
  return <Dialog title="Delete this chat?" voice onClose={close}><p><b data-unsaid={ownWords(chat) || undefined}>{s.chats[chat]?.title}</b> and its files are deleted. They can't be brought back.</p>
    {apps.length > 0 && <Switch on={too} onChange={setToo} note={"Else " + (apps.length > 1 ? "they stay" : "it stays") + " under Apps, but can't be changed any more."}>Delete {apps.map((a) => a.name).join(", ")} too, with everything in {apps.length > 1 ? "them" : "it"}</Switch>}
    <div className="row end"><Button onClick={close}>Keep it</Button><Button kind="danger" autoFocus onClick={tried(async () => { close(); if (too) for (const a of apps) await dropApp(a.id); await store.deleteChat(chat); })}>Delete</Button></div></Dialog>;
}

function Dialogs() {
  const s = useChat(), d = s.dialog, close = () => set({ dialog: null });
  if (!d) return <Needs />;
  if (d.what.startsWith("app-")) return <AppDialogs d={d} close={close} />;
  if (d.what === "delete") return <DeleteChat chat={d.chat} close={close} />;
  if (d.what === "delete-job") return <Dialog title="Delete this job?" voice onClose={close}><p><b>{d.name}</b> doesn't run again. The chats with its results stay.</p>
    <div className="row end"><Button onClick={close}>Keep it</Button><Button kind="danger" autoFocus onClick={tried(async () => { close(); await post("/api/jobs/" + d.job, {}, "DELETE"); store.say("The job is deleted."); })}>Delete</Button></div></Dialog>;
  if (d.what === "move") {
    const chat = s.chats[d.chat], list = Object.values(s.projects);
    const move = (project) => tried(async () => { close(); const { project: _, ...rest } = chat; await store.saveMeta(d.chat, project ? { ...rest, project } : rest, true); });
    return <Dialog title="Move to a project" voice onClose={close}><div className="choices">{list.map((p) => <Item key={p.id} icon="folder" on={chat.project === p.id} onClick={move(p.id)}>{p.name}</Item>)}{chat.project && <Item icon="x" onClick={move(null)}>Take it out of its project</Item>}{!list.length && <p>There are no projects yet.</p>}</div></Dialog>;
  }
  if (d.what === "found") return <Dialog title={d.stops ? "This message can't go to " + d.model.to : "Send this to " + (d.model.to || "a model outside") + "?"} voice onClose={() => store.takeBack(d)}>
    <p>{d.stops ? "The org doesn't let this leave:" : "The org asks you to look at this first:"}</p>
    <ul className="found">{d.found.map((f, i) => <li key={i}><b>{f.what}</b><code data-unsaid>{f.text}</code></li>)}</ul>
    <p className="quiet">Nothing was sent. IT sees that this was found, not what you wrote.</p>
    <div className="row end"><Button onClick={() => store.takeBack(d)}>Change my message</Button>
      {!d.stops && <Button onClick={tried(() => store.sendAnyway(d))}>Send it as it is</Button>}
      {d.stops && s.models.some((m) => m.group === "own" && !m.down) && <Button onClick={tried(async () => { close(); const own = s.models.find((m) => m.group === "own" && !m.down); await store.answer(d.chat, d.parent, { model: own.id, fresh: d.fresh }); })}>Ask the org's own model</Button>}
      <Button kind="main" onClick={tried(() => store.removeAndSend(d))}>Take it out, and send</Button></div></Dialog>;
  return null;
}

function Inside() {
  const s = useChat();
  useEffect(() => { refreshApps(); }, []);
  useTalkNews();
  useDoors();
  const panel = s.page && (s.view === "chat" || s.view === "apps" && s.page.app);
  if (s.connect) return <main className="work"><Connect /></main>;
  return <div className={"inside" + (panel ? " with-panel" : "")}>
    <Side />{s.side && <div className="shade" onClick={() => set({ side: false })} />}
    <main className="work"><div className="top"><Button icon="menu" label="Chats" className="menu-button" onClick={() => set({ side: true })} /><span className="top-title">{s.view === "chat" ? s.unsaved ? "Not kept" : s.chats[s.current]?.title : ""}</span><span className="grow" /><TalkButton /></div>
      {s.view === "chat" ? <ChatRuntime key={s.current || "new"}><Thread /></ChatRuntime> : s.view === "projects" ? <Projects /> : s.view === "jobs" ? <Jobs /> : s.view === "apps" ? <Apps /> : <Settings />}</main>
    {panel && (s.page.app ? <AppPanel key={s.page.app} /> : <PagePanel />)}<Dialogs /><Wish />
  </div>;
}

function App() {
  const s = useChat();
  return <>{s.phase === "loading" ? <main className="door"><p className="quiet" role="status">Opening Chat…</p></main>
    : s.phase === "offline" ? <main className="door"><section className="door-card"><h1>Chat can't be reached</h1><p>{s.problem}</p><Button kind="main" onClick={() => store.start()}>Try again</Button></section></main>
    : s.phase === "signin" ? <SignIn /> : !s.settings.welcomed ? <Welcome /> : <Inside />}
    {s.toast && <div className={"toast" + (s.toast.bad ? " bad" : "")} role="status"><span>{s.toast.text}</span><button type="button" aria-label="Close" onClick={() => set({ toast: null })}><Icon name="x" size={14} /></button></div>}</>;
}

class Broken extends React.Component {
  state = { error: null };
  static getDerivedStateFromError(error) { return { error }; }
  render() { return this.state.error ? <main className="door"><section className="door-card"><h1>This page broke</h1><p>Your chats are safe on the server. {String(this.state.error.message)}</p><Button kind="main" onClick={() => location.reload()}>Load it again</Button></section></main> : this.props.children; }
}

if (location.pathname === "/connect") set({ connect: true });
document.addEventListener("keydown", (e) => {
  if (state.phase !== "open") return;
  if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === "o") { e.preventDefault(); store.newChat(); }
});
createRoot(document.getElementById("root")).render(<Broken><App /></Broken>);
store.start();
