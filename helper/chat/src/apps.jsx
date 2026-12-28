// The apps of a chat (chat_apps.go): the card with what will be built and
// how it goes, the app beside the chat with its versions, and the list of
// all of them. The app runs at an address of its own, in a frame that
// can't reach this page.
import React, { useEffect, useMemo, useRef, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { get, post, Refused } from "./api.js";
import { branch } from "./chat.js";
import * as store from "./store.js";
import { say, set, state, tried, useChat } from "./store.js";
import { Button, Dialog, Icon, Item, Menu, dollars, when } from "./ui.jsx";

// ---- what the server says of them
export const refreshApps = tried(async () => {
  const got = await get("/api/apps");
  set({ apps: got.apps, coders: got.coders, firstCoder: got.first, appLimits: { most: got.most, minutes: got.minutes }, mayApps: got.may });
});
const leaving = (app) => ["approved", "moving"].includes(app?.promote?.state), moved = (app) => app?.promote?.state === "moved";
const watched = new Map(), asked = new Map();
const keep = (view) => set((s) => ({ appViews: { ...s.appViews, [view.id]: view }, apps: s.apps.some((a) => a.id === view.id) ? s.apps.map((a) => a.id === view.id ? { ...a, ...view } : a) : view.gone ? s.apps : [view, ...s.apps] }));
async function look(id) {
  asked.set(id, Date.now());
  try { keep(await get("/api/apps/" + id)); } catch (e) {
    if (e instanceof Refused && e.status === 404) set((s) => ({ appViews: { ...s.appViews, [id]: { id, gone: true } }, apps: s.apps.filter((a) => a.id !== id) }));
  }
}
// One that is being built is looked at every two seconds, others now and
// then.
setInterval(() => {
  if (state.phase !== "open" || document.visibilityState !== "visible") return;
  for (const id of watched.keys()) if (Date.now() - (asked.get(id) || 0) > (state.appViews[id]?.going || leaving(state.appViews[id]) ? 1900 : 20000)) look(id);
}, 1000);
setInterval(() => { if (state.phase === "open" && document.visibilityState === "visible" && state.apps.some((a) => a.going && !watched.has(a.id))) refreshApps(); }, 10000);
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") for (const id of watched.keys()) look(id); });
function useApp(id) {
  const s = useChat();
  useEffect(() => {
    if (!id) return undefined;
    watched.set(id, (watched.get(id) || 0) + 1);
    look(id);
    return () => { const n = watched.get(id) - 1; if (n > 0) watched.set(id, n); else watched.delete(id); };
  }, [id]);
  return s.appViews[id];
}
// tell sends something about an app, and shows what became of it.
const tell = async (id, what, body = {}) => { const view = await post("/api/apps/" + id + "/" + what, body); keep(view); return view; };
// checked asks once more when the org's rules found something.
async function checked(send) {
  try { return await send(false); } catch (e) {
    if (!(e instanceof Refused && e.status === 422 && e.body.found)) throw e;
    if (e.body.stops) throw new Error("This has " + e.body.found.map((f) => f.what).join(", ") + " in it, which may not leave the org. Ask for the brief without it.");
    return new Promise((done, no) => set({ dialog: { what: "app-found", found: e.body.found, go: () => send(true).then(done, no), stop: () => done(undefined) } }));
  }
}
const askFor = tried((id, text) => checked((accept) => tell(id, "ask", { text, accept })));

// ---- the card
const short = (model) => state.models.find((m) => m.id.endsWith(":" + model))?.name.replace(/^[^:]+: /, "") || (model || "").replace(/^.*\//, "");
const plans = { claude: "the Claude plan", chatgpt: "the ChatGPT plan" };
const took = (seconds) => seconds < 90 ? Math.round(seconds || 0) + " s" : Math.floor(seconds / 60) + " min " + String(Math.round(seconds % 60)).padStart(2, "0") + " s";
const paid = (b) => b.payer && b.payer !== "openrouter" ? " · on " + (plans[b.payer] || "a plan") : b.usd ? " · " + dollars(b.usd) : "";
const cardsOf = (doc) => doc ? branch(doc).flatMap((m) => m.parts).filter((p) => p.t === "tool" && p.done && !p.why && p.data?.app) : [];

export function AppCard({ id, args, done, failed, why, show }) {
  const s = useChat(), doc = s.docs[s.current]?.doc, cards = useMemo(() => cardsOf(doc), [doc]);
  const app = useApp(show?.app);
  if (failed) return <details className="step bad"><summary><Icon name="app" size={15} /> The app: it didn't work</summary><div className="step-in"><pre>{why}</pre></div></details>;
  if (!done || !show) return <p className="step"><Icon name="app" size={15} /> Writing what the coder gets{args?.name ? " for " + args.name : ""} <span className="dots" /></p>;
  if (!app) return <div className="app-card"><header><Icon name="app" size={20} /><b>{show.name}</b></header></div>;
  if (app.gone) {
    if (!show.new) return <p className="step"><Icon name="app" size={15} /> {show.name} was deleted</p>;
    const last = cards.filter((c) => c.data.new).pop()?.id === id;
    return last ? <Offer show={show} /> : <details className="step"><summary><Icon name="app" size={15} /> An earlier proposal: {show.name}</summary><div className="step-in"><p className="wrapped">{show.brief}</p></div></details>;
  }
  const newest = cards.filter((c) => c.data.app === app.id).pop()?.id === id;
  if (moved(app)) return newest ? <section className="app-card" aria-label={app.name}><header><Icon name="app" size={20} /><b>{app.name}</b></header><Promotion app={app} /></section> : <p className="step"><Icon name="app" size={15} /> {app.name}</p>;
  return <Work app={app} build={newest ? app.build : app.builds?.find((b) => b.n === (show.build || 1))} newest={newest} />;
}

function CoderMenu({ chosen, onChoose, coders }) {
  const now = coders.find((c) => c.id === chosen.coder) || coders[0];
  if (!now) return null;
  const model = chosen.model || now.model, effort = chosen.effort || now.effort;
  return <Menu label={"Coder: " + now.name} button={<button type="button" className="model">{now.name} · {short(model)}<Icon name="down" size={14} /></button>}>
    {coders.map((c) => <div key={c.id} role="group" aria-label={c.name}><div className="menu-title">{c.name}<small>{c.payer === "openrouter" ? "OpenRouter, counts in your limit" : "On " + (plans[c.payer] || "a plan")}</small></div>
      {c.models.map((m) => <Item key={m} on={c.id === now.id && m === model} onClick={() => onChoose({ coder: c.id, model: m, effort: "" })}>{short(m) || "Its own model"}</Item>)}</div>)}
    {now.efforts.length > 1 && <div role="group" aria-label="Effort"><div className="menu-title">Effort</div>{now.efforts.map((e) => <Item key={e} on={e === effort} onClick={() => onChoose({ ...chosen, coder: now.id, model, effort: e })}>{e}</Item>)}</div>}
  </Menu>;
}

// Offer is an app that isn't built yet: nothing starts before Build.
function Offer({ show }) {
  const s = useChat(), [chosen, setChosen] = useState({ coder: s.firstCoder }), [busy, setBusy] = useState(false);
  const coder = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  const build = async () => {
    setBusy(true);
    await tried(async () => {
      const chat = s.current;
      if (show.files?.length) await store.giveFiles(chat, branch(state.docs[chat].doc));
      const view = await checked((accept) => post("/api/apps", { id: show.app, chat, name: show.name, about: show.about, brief: show.brief, files: show.files || [], sites: show.sites || [], ...chosen, accept }));
      if (view) keep(view);
    })();
    setBusy(false);
  };
  return <section className="app-card" aria-label={"An app: " + show.name}>
    <header><Icon name="app" size={20} /><b>{show.name}</b></header>
    <p>{show.about}</p>
    {coder && s.mayApps ? <>
      <div className="row middle"><span className="quiet">Coder</span><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
      <p className="quiet small">Usually {coder.low} to {coder.high} minutes{coder.payer === "openrouter" ? " and under " + dollars(coder.usd).replace(".00", "") + ". Stops at " + dollars(s.appLimits.most).replace(".00", "") + "." : ", on " + (plans[coder.payer] || "a plan") + "."}
        {show.sites?.length > 0 && " It may fetch from " + show.sites.join(", ") + "."}{show.own && " The brief and the app's code go to " + coder.name + ", outside the org."}{!s.apps.length && " Whoever runs this server can read an app's code and data; your chats stay encrypted."}</p>
      <div className="row middle"><Button kind="main" disabled={busy} onClick={build}>Build</Button>{busy && <span className="dots" />}</div></>
      : <p className="quiet small">Apps are off for you now. Ask the IT team.</p>}
    <details className="step"><summary>What the coder gets</summary><div className="step-in"><p className="wrapped">{show.brief}</p>{show.files?.length > 0 && <p>Files: {show.files.join(", ")}</p>}</div></details>
  </section>;
}

function Working({ app, build }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(t); }, []);
  const seen = useRef({}); if (seen.current.b !== build) seen.current = { b: build, at: Date.now() };
  const seconds = (build.seconds || 0) + (build.began ? (now - seen.current.at) / 1000 : 0);
  if (build.state === "waits") return <p className="quiet"><span className="dots" /> {build.why || "Starting."}</p>;
  if (build.state === "starts") return <p className="quiet"><span className="dots" /> The coder is done. The app is being started.</p>;
  return <><p className="app-now"><span className="dots" /> {took(seconds)}{paid(build)}{build.again && " · once more: it didn't start"}</p>
    <p className="quiet small step-line">{build.live?.step || "Gets its box ready"}</p></>;
}

function Work({ app, build, newest }) {
  const s = useChat();
  // The first part that runs comes up beside the chat, while its person
  // looks on.
  const had = useRef(app.now || 0);
  useEffect(() => { if (newest && !had.current && app.now && !state.page && state.view === "chat" && innerWidth > 1000) set({ page: { app: app.id } }); had.current = app.now || 0; }, [app.now]);
  if (!build) return <button type="button" className="page-card" onClick={() => set({ page: { app: app.id } })}><Icon name="app" size={22} /><span><b>{app.name}</b><small>open</small></span></button>;
  const going = ["waits", "works", "starts"].includes(build.state), open = app.now > 0;
  const title = <header><Icon name="app" size={20} /><b>{app.name}</b><span className="grow" />{open && s.page?.app !== app.id && <Button onClick={() => set({ page: { app: app.id } })}>Open</Button>}</header>;
  if (!newest && !going) return <section className="app-card old" aria-label={app.name}>{title}<p className="quiet small">{{ done: "Done", asks: "Asked something", failed: "It didn't work", stopped: "Stopped" }[build.state]}{build.seconds ? " · " + took(build.seconds) + paid(build) : ""}</p>
    {build.text && <details className="step"><summary>What the coder said</summary><div className="step-in md"><Report text={build.text} /></div></details>}</section>;
  return <section className="app-card" aria-label={app.name} aria-live="polite">{title}
    {going && <><Working app={app} build={build} /><div className="row middle"><Button icon="stop" onClick={tried(() => tell(app.id, "stop"))}>Stop</Button>{build.state === "works" && <Button onClick={() => set({ dialog: { what: "app-follow", app: app.id } })}>Follow</Button>}</div></>}
    {build.state === "failed" && <p className="problem">{build.why}</p>}
    {build.state === "stopped" && <p className="quiet">{build.why || "Stopped."}{open ? " What was made so far is there." : ""}</p>}
    {!going && build.text && <div className="md app-report"><Report text={build.text} /></div>}
    {build.state === "asks" && <Question app={app} build={build} />}
    {newest && app.promote && <Promotion app={app} />}
    {!going && !leaving(app) && build.state !== "asks" && newest && <>
      {build.follow_ups?.length > 0 && <div className="follow-ups"><span className="quiet small">Next, if you like:</span>{build.follow_ups.map((f) => <Button key={f} onClick={() => askFor(app.id, f)}>{f}</Button>)}</div>}
      {(build.state === "failed" || build.state === "stopped") && <div className="row middle"><Button icon="again" onClick={() => askFor(app.id, build.state === "stopped" ? "Go on with what you were doing: " + build.ask : build.ask)}>{build.state === "stopped" ? "Go on" : "Try again"}</Button></div>}
      {build.seconds > 0 && <p className="quiet small">{took(build.seconds)}{paid(build)}{build.tests ? " · tests: " + build.tests.slice(0, 200) : ""}</p>}</>}
    {build.n > 1 && <details className="step"><summary>What the coder {going ? "gets" : "got"}</summary><div className="step-in"><p className="wrapped">{build.ask}</p></div></details>}
    {app.next?.length > 0 && newest && <p className="quiet small wrapped">Next for the coder: {app.next.join(" · ")}</p>}
  </section>;
}
const link = { a: ({ href, children }) => <a href={/^https?:/.test(href || "") ? href : undefined} target="_blank" rel="noreferrer noopener">{children}</a>, img: ({ alt }) => <span>{alt}</span> };
const Report = ({ text }) => <Markdown remarkPlugins={[remarkGfm]} components={link}>{text}</Markdown>;

function Question({ app, build }) {
  const [text, setText] = useState("");
  const answer = (words) => askFor(app.id, "You asked: " + build.question + "\nThe answer: " + words);
  return <div className="follow-ups"><p><b>{build.question}</b></p>{build.choices?.map((c) => <Button key={c} onClick={() => answer(c)}>{c}</Button>)}
    <form className="row middle" onSubmit={(e) => { e.preventDefault(); if (text.trim()) answer(text.trim()); }}><input aria-label="Your answer" placeholder="Or say it yourself" value={text} onChange={(e) => setText(e.target.value)} /><Button type="submit" disabled={!text.trim()}>Answer</Button></form></div>;
}

// Promotion is an app's way to a hi app, and what it is then.
const day = (at) => new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "long" });
function Promotion({ app }) {
  const p = app.promote, out = (url, words, kind = "") => url && <a className={"button " + kind} href={url} target="_blank" rel="noreferrer noopener">{words}</a>;
  if (p.state === "moved") return p.gone ? <p className="problem">This became the hi app {p.name}, which was removed since.{p.kept && new Date(p.kept) > new Date() ? " Chat has its copy until " + day(p.kept) + ": ask an admin." : ""}</p> : <div role="status">
    <p>This is a hi app now: <b>{p.name}</b>. It is changed on its dev page, or by writing to @hi in its channel.</p>
    <div className="row middle">{out(p.url, "Open the app", "main")}{out(p.dev, "Its dev page")}{out(p.channel, "Its channel")}</div>
    {p.kept && new Date(p.kept) > new Date() && <p className="quiet small">Chat keeps its own copy, stopped, until {day(p.kept)}.</p>}</div>;
  if (leaving(app)) return <div role="status"><p className="app-now"><span className="dots" /> Becomes the hi app {p.name}</p><p className="quiet small">{p.step || "Starts in a moment"}. This takes a few minutes, and the app is stopped meanwhile.</p></div>;
  if (p.state === "asked") return <p className="quiet small" role="status">An admin was asked to make this the hi app {p.name}. <button type="button" className="link" onClick={tried(async () => keep(await post("/api/apps/" + app.id + "/promote", {}, "DELETE")))}>Take it back</button></p>;
  if (p.state === "refused") return <p className="quiet small" role="status">{p.by || "An admin"} said no to making this a hi app. It stays here as it is.</p>;
  return <p className="problem" role="status">This didn't become a hi app: {p.why}. It is here as before. <button type="button" className="link" onClick={() => set({ dialog: { what: "app-promote", app: app.id } })}>Try again</button></p>;
}

// ---- the app beside the chat
export function AppPanel() {
  const s = useChat(), app = useApp(s.page?.app), box = useRef(null), [url, setURL] = useState(""), [shown, setShown] = useState(0), [turn, setTurn] = useState(0);
  const id = app?.id, now = app?.now || 0;
  const load = tried(async () => { const got = await post("/api/apps/" + id + "/open", { to: "/" }); setShown(now); setTurn((n) => n + 1); setURL(got.url); });
  // A new version shows by itself, but not to someone who is typing in the
  // old one.
  const typing = () => document.activeElement === box.current;
  const left = moved(app) || leaving(app);
  useEffect(() => { if (left) { setURL(""); setShown(0); } else if (id && now && (!shown || !typing())) load(); }, [id, now, left]);
  if (!app || app.gone) return <aside className="panel" aria-label="App"><header><b>{app ? "This app isn't there any more" : ""}</b><span className="grow" /><Button icon="x" label="Close" onClick={() => set({ page: null })} /></header></aside>;
  const going = app.going && app.build;
  if (left) return <aside className="panel" aria-label={app.name}>
    <header><b>{app.name}</b><span className="grow" />{moved(app) && <Menu side="right" button={<Button icon="more" label="More for this app" />}><Item icon="trash" danger onClick={() => set({ dialog: { what: "app-delete", app: id } })}>Remove from Chat</Item></Menu>}
      <Button icon="x" label="Close" onClick={() => set({ page: null })} /></header>
    <div className="panel-in"><Promotion app={app} /></div></aside>;
  return <aside className="panel" aria-label={app.name}>
    <header><b>{app.name}</b><span className="grow" />
      {app.versions?.length > 1 && <Menu side="right" button={<button type="button" className="model">Version {now}<Icon name="down" size={14} /></button>}><div className="models">{app.versions.map((v) => <Item key={v.n} on={v.n === now} disabled={v.n === now || !!going} note={new Date(v.at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })} onClick={() => set({ dialog: { what: "app-back", app: id, version: v } })}>{v.n}. {v.title}</Item>)}</div></Menu>}
      {now > 0 && <Button icon="out" label="Open in a tab" onClick={() => window.open(app.url, "_blank", "noopener")} />}
      <Menu side="right" button={<Button icon="more" label="More for this app" />}>
        {state.view !== "chat" && s.chats[app.chat] && <Item icon="edit" onClick={() => { store.openChat(app.chat); set({ page: { app: id } }); }}>Change it, in its chat</Item>}
        {s.coders.length > 0 && <Item icon="gear" onClick={() => set({ dialog: { what: "app-coder", app: id } })}>Its coder</Item>}
        {app.promote?.state !== "asked" && <Item icon="up" disabled={!now || !!going} onClick={() => set({ dialog: { what: "app-promote", app: id } })}>Promote…</Item>}
        <Item icon="again" disabled={!now} onClick={tried(async () => { await tell(id, "restart"); await load(); })}>Restart</Item>
        <Item icon="page" disabled={!now} onClick={() => set({ dialog: { what: "app-log", app: id } })}>Log</Item>
        <Item icon="download" onClick={tried(async () => {
          const got = await fetch("/api/apps/" + id + "/code.zip"); if (!got.ok) throw new Error((await got.json().catch(() => ({}))).error || "The code can't be downloaded now.");
          store.download(app.id + ".zip", await got.blob(), "application/zip"); })}>Download the code</Item>
        <Item icon="trash" danger onClick={() => set({ dialog: { what: "app-delete", app: id } })}>Delete</Item></Menu>
      <Button icon="x" label="Close" onClick={() => set({ page: null })} /></header>
    {going && now > 0 && <p className="app-bar" role="status"><span className="dots" /> {app.build.state === "waits" ? app.build.why || "The next change waits." : "The coder works on it."} You can go on using it.</p>}
    {now > shown && shown > 0 && <p className="app-bar" role="status">Version {now} is ready. <button type="button" className="link" onClick={load}>Show it</button></p>}
    {app.full && <p className="app-bar problem">This app keeps more than it may, and is stopped. Ask in the chat for a change that keeps less, or ask an admin for more room.</p>}
    {now > 0 ? url && <iframe key={turn} ref={box} title={app.name} src={url} sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-popups" /> : <div className="panel-in quiet"><p>{going ? "The app comes up here when its first part runs." : "Nothing of it runs yet."}</p>{going && <Working app={app} build={app.build} />}</div>}
  </aside>;
}

// ---- all of them
export function Apps() {
  const s = useChat();
  useEffect(() => { refreshApps(); }, []);
  return <div className="page"><header><h1>Apps</h1></header>
    <p className="quiet">Ask for an app in a chat: a list, a register, a small tool. It is built for you, keeps what you put in, and is yours alone.</p>
    {s.apps.map((a) => <button type="button" key={a.id} className="card" onClick={() => { if (s.chats[a.chat]) store.openChat(a.chat); set({ page: { app: a.id }, side: false }); }}>
      <Icon name="app" size={22} /><span className="grow"><b>{a.name}</b><small>{a.about}</small></span><small>{moved(a) ? "a hi app now" : leaving(a) ? "becomes a hi app" : a.going ? "being built" : a.build?.state === "asks" ? "has a question" : !a.now ? "nothing yet" : when(a.visited && a.visited > a.made ? a.visited : a.made)}</small></button>)}
    {!s.apps.length && <p className="quiet">None yet.</p>}
  </div>;
}

// ---- dialogs
function Follow({ app, close }) {
  const [list, setList] = useState([]), view = useApp(app), end = useRef(null), at = useRef({ of: "", to: 0 });
  useEffect(() => {
    let on = true;
    const more = async () => {
      const got = await get("/api/apps/" + app + "/coder?of=" + at.current.of + "&from=" + at.current.to).catch(() => null);
      if (!on || !got?.of) return;
      const fresh = got.of !== at.current.of;
      at.current = { of: got.of, to: got.to };
      if (got.entries.length || fresh) setList((was) => [...(fresh ? [] : was), ...got.entries].slice(-400));
    };
    more();
    const t = setInterval(more, 2000);
    return () => { on = false; clearInterval(t); };
  }, [app]);
  useEffect(() => { const box = end.current?.parentElement; if (box && box.scrollHeight - box.scrollTop - box.clientHeight < 400) end.current.scrollIntoView({ block: "end" }); }, [list]);
  // What came back is folded under its step: the steps' results come in
  // the order of the steps.
  const steps = [], open = [];
  for (const e of list) {
    if (e.t === "result" && open.length) { const at = open.shift(); at.back = e.text; at.bad = e.bad; continue; }
    const one = { ...e };
    steps.push(one);
    if (e.t === "tool") open.push(one);
  }
  return <Dialog wide title={"The coder of " + (view?.name || "the app")} onClose={close}>
    <div className="talk">{steps.map((e, i) => e.t === "text" ? <div key={i} className="md"><Report text={e.text} /></div> : e.t === "tool" && !e.back ? <p key={i}><code>{e.text}</code></p>
      : <details key={i}><summary>{e.t === "tool" ? <code className={e.bad ? "problem" : ""}>{e.text}</code> : e.t === "thinking" ? "Thought about it" : "What came back"}</summary><pre>{e.t === "tool" ? e.back : e.text}</pre></details>)}
      {!list.length && <p className="quiet">{view?.going ? "Nothing yet." : "The coder does nothing now."}</p>}<div ref={end} /></div></Dialog>;
}
function Log({ app, close }) {
  const [text, setText] = useState(null);
  useEffect(() => { get("/api/apps/" + app + "/log").then((g) => setText(g.log), (e) => setText(e.message)); }, [app]);
  return <Dialog wide title="The app's log" onClose={close}><pre className="log">{text === null ? "…" : text || "It says nothing now. A log is there while the app is up."}</pre></Dialog>;
}
function Back({ d, close }) {
  const [then, setThen] = useState(false), v = d.version, later = state.appViews[d.app]?.versions.filter((x) => x.n > v.n).length;
  return <Dialog title={"Go back to version " + v.n + "?"} onClose={close}><p>{v.title}. {later === 1 ? "The version after it stays" : "The " + later + " versions after it stay"} in the list.</p>
    <fieldset className="choices"><legend>With which data?</legend>
      <label className="check"><input type="radio" name="data" checked={!then} onChange={() => setThen(false)} /> Today's</label>
      <label className="check"><input type="radio" name="data" disabled={!v.kept} checked={then} onChange={() => setThen(true)} /> {v.kept ? "As it was when that version was in use last. What was put in since then goes." : "From then: not kept any more"}</label></fieldset>
    <div className="row end"><Button onClick={close}>Stay here</Button><Button kind="main" onClick={tried(async () => { close(); await tell(d.app, "back", { version: v.n, then }); say("Version " + v.n + " is back."); })}>Go back</Button></div></Dialog>;
}
function Coder({ app, close }) {
  const s = useChat(), view = s.appViews[app], [chosen, setChosen] = useState({ coder: view.coder || s.firstCoder, model: view.model, effort: view.effort });
  const now = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  return <Dialog title="Its coder" onClose={close}><p>Who works on {view.name}, from the next change on. Another coder reads the project first, so its first change takes longer.</p>
    <div className="row middle"><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
    <div className="row end"><Button onClick={close}>Leave it</Button><Button kind="main" onClick={tried(async () => { close(); await tell(app, "coder", { coder: now.id, model: chosen.model || "", effort: chosen.effort || "" }); say(now.name + " makes the next change."); })}>Save</Button></div></Dialog>;
}
const size = (n) => n < 1e6 ? Math.max(1, Math.round((n || 0) / 1e3)) + " kB" : n < 1e9 ? (n / 1e6).toFixed(1) + " MB" : (n / 1e9).toFixed(1) + " GB";
function Promote({ app, close }) {
  const s = useChat(), view = s.appViews[app], [form, setForm] = useState(null), [ask, setAsk] = useState({ data: true, channel: "", private: false }), [why, setWhy] = useState(""), [busy, setBusy] = useState(false);
  const [chosen, setChosen] = useState({ coder: view.coder || s.firstCoder, model: view.model, effort: view.effort }), now = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  const change = (more) => setAsk((was) => ({ ...was, ...more }));
  useEffect(() => { get("/api/apps/" + app + "/promote").then((f) => { setForm(f); change({ name: f.name, purpose: f.purpose }); }, (e) => setWhy(e.message)); }, [app]);
  const send = async (e) => {
    e.preventDefault(); setBusy(true); setWhy("");
    try { await tell(app, "promote", { ...ask, coder: now?.id || "", model: chosen.model || "", effort: chosen.effort || "" }); close(); say(form.may ? "It becomes a hi app now." : "An admin was asked in Slack."); } catch (e) { setWhy(e.message); setBusy(false); }
  };
  const title = "Make " + view.name + " a hi app";
  if (!form || form.problem) return <Dialog title={title} onClose={close}><p className={why || form ? "problem" : "quiet"}>{why || form?.problem || "…"}</p></Dialog>;
  return <Dialog wide title={title} onClose={close}><form className="form" onSubmit={send}>
    <ul className="plain"><li>It gets an address of its own, and other people can use it.</li><li>It gets a Slack channel with a lead, and a dev page where you and others change it.</li><li>It can use the network, keys and AI models, and work at night.</li><li>It is changed there from then on, not in this chat.</li></ul>
    <label>Its name<input required maxLength={20} pattern="[a-z][a-z0-9\-]*" title="Lowercase letters, digits and dashes; a letter first" value={ask.name} onChange={(e) => change({ name: e.target.value.toLowerCase() })} /></label>
    <label>What it is for<textarea rows={2} maxLength={600} value={ask.purpose || ""} onChange={(e) => change({ purpose: e.target.value })} /></label>
    <label>Its Slack channel<select value={ask.channel} onChange={(e) => change({ channel: e.target.value })}><option value="">A new one, #{ask.name || "…"}</option>{form.channels.map((c) => <option key={c.id} value={c.id}>#{c.name}</option>)}</select></label>
    {!ask.channel && <label className="check"><input type="checkbox" checked={ask.private} onChange={(e) => change({ private: e.target.checked })} /> A private channel</label>}
    <label className="check"><input type="checkbox" checked={ask.data} onChange={(e) => change({ data: e.target.checked })} /> <span>Take along what is in it now ({size(form.bytes)})<small className="quiet block">The people who use the new app may see it.</small></span></label>
    <div className="row middle"><span className="quiet">Its coder</span><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
    <details className="step"><summary>What goes along</summary><div className="step-in"><p>Its code with every version, and the brief below. Your chat doesn't go along.</p><p className="wrapped">{form.brief}</p></div></details>
    {why && <p className="problem" role="alert">{why}</p>}
    {!form.may && <p className="quiet small">An admin creates it: they are asked in Slack. You become its owner.</p>}
    <div className="row end"><Button onClick={close}>Not now</Button><Button kind="main" type="submit" disabled={busy || form.going}>{form.may ? "Create" : "Ask for it"}</Button></div>
  </form></Dialog>;
}
export function AppDialogs({ d, close }) {
  if (d.what === "app-promote") return <Promote app={d.app} close={close} />;
  if (d.what === "app-coder") return <Coder app={d.app} close={close} />;
  if (d.what === "app-follow") return <Follow app={d.app} close={close} />;
  if (d.what === "app-log") return <Log app={d.app} close={close} />;
  if (d.what === "app-back") return <Back d={d} close={close} />;
  if (d.what === "app-delete") return <Dialog title="Delete this app?" onClose={close}>{moved(state.appViews[d.app]) ? <p>The hi app stays. Chat forgets its own copy of <b>{state.appViews[d.app].name}</b>, and the old address leads nowhere.</p> : <p><b>{state.appViews[d.app]?.name}</b>, its code and everything you put in are deleted. They can't be brought back.</p>}<div className="row end"><Button onClick={close}>Keep it</Button><Button kind="danger" autoFocus onClick={tried(async () => { close(); await dropApp(d.app); })}>Delete</Button></div></Dialog>;
  if (d.what === "app-found") return <Dialog title="Send this to the coder?" onClose={() => { close(); d.stop(); }}><p>The org asks you to look at this first:</p><ul className="found">{d.found.map((f, i) => <li key={i}><b>{f.what}</b><code>{f.text}</code></li>)}</ul>
    <div className="row end"><Button onClick={() => { close(); d.stop(); }}>Don't send it</Button><Button onClick={() => { close(); d.go(); }}>Send it as it is</Button></div></Dialog>;
  return null;
}
export async function dropApp(id) {
  await post("/api/apps/" + id, {}, "DELETE");
  set((s) => ({ page: s.page?.app === id ? null : s.page, apps: s.apps.filter((a) => a.id !== id), appViews: { ...s.appViews, [id]: { id, gone: true } } }));
}
