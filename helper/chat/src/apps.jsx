// The apps of a chat (chat_apps.go): the card with what will be built and
// how it goes, the app beside the chat with its versions, and the list of
// all of them. The app runs at an address of its own, in a frame that
// can't reach this page.
import React, { useEffect, useMemo, useRef, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { get, post } from "./api.js";
import { askFor, checked, keep, leaving, lookSoon, moved, pictured, pointed, refreshApps, rightAgain, tell, useApp, wrong } from "./appdata.js";
import { branch } from "./chat.js";
import * as store from "./store.js";
import { say, set, state, tried, useChat } from "./store.js";
import { frames } from "./talk.jsx";
import { Button, Dialog, Icon, Item, Menu, dollars, when } from "./ui.jsx";

// ---- the card
const short = (model) => state.models.find((m) => m.id.endsWith(":" + model))?.name.replace(/^[^:]+: /, "") || (model || "").replace(/^.*\//, "");
const plans = { claude: "the Claude plan", chatgpt: "the ChatGPT plan" };
const took = (seconds) => seconds < 90 ? Math.round(seconds || 0) + " s" : Math.floor(seconds / 60) + " min " + String(Math.round(seconds % 60)).padStart(2, "0") + " s";
// What the coder made with AI models costs also when a plan pays for the coder.
const paid = (b) => b.payer && b.payer !== "openrouter" ? " · on " + (plans[b.payer] || "a plan") + (b.made ? ", and " + dollars(b.made) + " for what it made with AI" : "") : b.usd ? " · " + dollars(b.usd) + (b.made ? ", of it " + dollars(b.made) + " for what it made with AI" : "") : "";
const round = (n) => dollars(n).replace(".00", "");
const cardsOf = (doc) => doc ? branch(doc).flatMap((m) => m.parts).filter((p) => p.t === "tool" && ["build_app", "tell_coder"].includes(p.name) && p.done && !p.why && p.data?.app) : [];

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

// Offer is an app that isn't built yet: nothing starts before Build. It is on
// the card, and comes up in front of the page (needs.jsx).
const Offer = ({ show }) => <section className="app-card" aria-label={"An app: " + show.name}><header><Icon name="app" size={20} /><b>{show.name}</b></header><OfferIn show={show} /></section>;
export function OfferIn({ show, later }) {
  const s = useChat(), [chosen, setChosen] = useState({ coder: s.firstCoder }), [busy, setBusy] = useState(false), [not, setNot] = useState([]), [ai, setAI] = useState(true);
  const coder = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  const build = async () => {
    setBusy(true);
    await tried(async () => {
      const chat = s.current;
      if (show.files?.length) await store.giveFiles(chat, branch(state.docs[chat].doc));
      const view = await checked((accept) => post("/api/apps", { id: show.app, chat, name: show.name, about: show.about, brief: show.brief, files: show.files || [], sites: show.sites || [], reach: (show.reach || []).map((w) => w.site).filter((site) => !not.includes(site)), ...(show.ai ? { ai: { ...show.ai, on: ai } } : {}), ...chosen, accept }));
      if (view) keep(view);
    })();
    setBusy(false);
  };
  // What the org's own model wrote stays in the org: the voice doesn't get it.
  return <>
    <p data-unsaid={show.own || undefined}>{show.about}</p>
    {coder && s.mayApps ? <>
      {show.reach?.length > 0 && <div className="wants" data-unsaid={show.own || undefined}><p>The app itself asks to reach:</p>{show.reach.map((w) => <label key={w.site} className="check"><input type="checkbox" checked={!not.includes(w.site)} onChange={(e) => setNot(e.target.checked ? not.filter((site) => site !== w.site) : [...not, w.site])} /><span><b>{w.site}</b>{w.why && ": " + w.why}<Known want={w} /></span></label>)}</div>}
      {show.ai && <div className="wants" data-unsaid={show.own || undefined}><label className="check"><input type="checkbox" checked={ai} onChange={(e) => setAI(e.target.checked)} /><span><b>It may use AI models</b>: {show.ai.why}<small className="quiet block">{show.ai.each && "Costs " + show.ai.each.replace(/^costs /i, "").replace(/\.$/, "") + ", while you use it. "}It is paid from your month in Chat, and stops at {round(s.appLimits.ai)} a month.</small></span></label></div>}
      <div className="row middle"><span className="quiet">Coder</span><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
      <p className="quiet small">Usually {coder.low} to {coder.high} minutes{coder.payer === "openrouter" ? " and under " + dollars(coder.usd).replace(".00", "") + ". Stops at " + dollars(s.appLimits.most).replace(".00", "") + "." : ", on " + (plans[coder.payer] || "a plan") + ". Sounds and pictures it makes with AI cost extra, usually cents, from your month in Chat."}
        {show.sites?.length > 0 && " The coder may fetch from " + show.sites.join(", ") + "."}{show.own && " The brief and the app's code go to " + coder.name + ", outside the org."}{!s.apps.length && " Whoever runs this server can read an app's code and data; your chats stay encrypted."}</p>
      <div className={later ? "row end" : "row middle"}>{later && <Button onClick={later}>Later</Button>}<Button kind="main" disabled={busy} onClick={build}>Build</Button>{busy && <span className="dots" />}</div></>
      : <p className="quiet small">Apps are off for you now. Ask the IT team.</p>}
    <details className="step"><summary>What the coder gets</summary><div className="step-in"><p className="wrapped">{show.brief}</p>{show.files?.length > 0 && <p>Files: {show.files.join(", ")}</p>}</div></details>
  </>;
}

// Known is what hi knows of a site that is asked for.
const Known = ({ want }) => <>{want.about && <small className="quiet block">{want.about}</small>}{want.warn && <small className="problem block">Look twice: {want.warn}</small>}</>;
// Wants are the sites that the app asks for. Only its person can answer.
export function Wants({ app, answer = tried((site, allow) => tell(app.id, "site", { site, allow })) }) {
  const which = (w, word) => app.wants.length > 1 ? word + " " + w.site : undefined;
  return app.wants?.length > 0 && <div className="wants">{app.wants.map((w) => <div key={w.site}><p>{app.name} asks to reach <b>{w.site}</b>{w.why && ": " + w.why}</p><Known want={w} />
    <div className="row middle"><Button kind="main" aria-label={which(w, "Allow")} onClick={() => answer(w.site, true)}>Allow</Button><Button aria-label={which(w, "No to")} onClick={() => answer(w.site, false)}>No</Button></div></div>)}</div>;
}

// AskAI is the app's question whether it may use AI models: what for, and what
// it costs. Only its person can answer.
export function AskAI({ app, later }) {
  const { ai } = app, [why, setWhy] = useState("");
  const answer = async (on) => { setWhy(""); try { await tell(app.id, "ai", { on }); } catch (e) { setWhy(e.message); } };
  return <div className={later ? "" : "wants"}><p>{later ? <>What for: {ai.why}</> : app.name + " asks to use AI models: " + ai.why}</p>
    <ul className="plain quiet small">{ai.each && <li>What it costs: {ai.each}.</li>}<li>It is paid from your month in Chat.</li><li>It stops at {round(ai.most)} a month. You change that in the app's menu, under AI in this app.</li><li>What you put in can go to the company behind the model.</li></ul>
    {why && <p className="problem" role="alert">{why}</p>}
    <div className={later ? "row end" : "row middle"}>{later && <Button onClick={later}>Later</Button>}<Button onClick={() => answer(false)}>No</Button><Button kind="main" onClick={() => answer(true)}>Allow</Button></div></div>;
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
    {newest && !leaving(app) && <Wants app={app} />}
    {newest && !leaving(app) && app.ai?.asked && <AskAI app={app} />}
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

export function Question({ app, build }) {
  const [text, setText] = useState("");
  const answer = (words) => askFor(app.id, "You asked: " + build.question + "\nThe answer: " + words);
  return <div className="follow-ups"><p className="wrapped"><b>{build.question}</b></p>{build.choices?.map((c) => <Button key={c} onClick={() => answer(c)}>{c}</Button>)}
    <form className="row middle" onSubmit={(e) => { e.preventDefault(); if (text.trim()) answer(text.trim()); }}><input aria-label="Your answer" placeholder="Or say it yourself" value={text} onChange={(e) => setText(e.target.value)} /><Button type="submit" disabled={!text.trim()}>Answer</Button></form></div>;
}

// ---- the chat's model at work in an app
export const usedWords = (args, data) => (data?.name ? data.name + ": " : "In the app: ") + String(args?.tool || "…").replace(/[_-]+/g, " ").slice(0, 60);
export function Used({ data, args, result }) {
  useEffect(() => { if (data?.changed) lookSoon(data.app); }, []);
  const given = args?.args && typeof args.args === "object" ? Object.entries(args.args) : [];
  return <>{given.length > 0 && <dl className="given">{given.map(([k, v]) => <React.Fragment key={k}><dt>{k}</dt><dd>{typeof v === "string" ? v : JSON.stringify(v)}</dd></React.Fragment>)}</dl>}{result && <pre>{result}</pre>}</>;
}
// Changes is under an answer that changed something in an app.
export function Changes({ message }) {
  const by = {};
  // One that failed may have changed something before it did.
  for (const p of message.parts) if (p.t === "tool" && p.name === "use_app" && p.done && p.data?.changed) (by[p.data.app] ||= { ...p.data, n: 0 }).n += p.why ? 0 : 1;
  return Object.values(by).map((one) => <Change key={one.app} message={message} one={one} />);
}
function Change({ message, one }) {
  const run = message.id, app = useApp(one.app), open = app?.now > 0 && !app.gone && !leaving(app) && !moved(app);
  const can = app?.undo?.some((u) => u.run === run), undone = app?.undone?.includes(run);
  return <p className="changes" role="status"><Icon name="app" size={15} /> {one.n === 0 ? "Something may have changed" : one.n === 1 ? "1 change" : one.n + " changes"} in {one.name}{undone ? ", undone" : open && !can && !message.running ? ", can't be undone any more" : ""}
    {open && state.page?.app !== one.app && <Button onClick={() => set({ page: { app: one.app } })}>Open</Button>}
    {open && can && !undone && <Button icon="undo" onClick={() => set({ dialog: { what: "app-undo", app: one.app, run } })}>Undo</Button>}</p>;
}
function Undo({ d, close }) {
  const app = state.appViews[d.app], at = app.undo?.findIndex((u) => u.run === d.run) ?? -1, later = at < 0 ? 0 : app.undo.length - at - 1;
  if (at < 0) return <Dialog title="This can't be undone any more" onClose={close}><p>The copy from before it is gone.</p></Dialog>;
  return <Dialog title={d.run.startsWith("voice-") ? "Undo what the voice did in this talk?" : "Undo what this answer changed?"} voice onClose={close}>
    <p>{app.name} gets back what was in it at {new Date(app.undo[at].at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}.</p>
    <p>What was put in after that goes too, also what you{app.share ? " or others" : ""} typed in{later ? " and what " + (later === 1 ? "a later answer" : later + " later answers") + " changed" : ""}.</p>
    <div className="row end"><Button onClick={close}>Leave it</Button><Button kind="main" onClick={tried(async () => { close(); await tell(d.app, "undo", { run: d.run }); say("It is as it was before."); })}>Undo</Button></div></Dialog>;
}

// Promotion is an app's way to a hi app, and what it is then.
const day = (at) => new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "long" });
function Promotion({ app }) {
  const p = app.promote, out = (url, words, kind = "") => url && <a className={"button " + kind} href={url} target="_blank" rel="noreferrer noopener">{words}</a>;
  if (p.state === "moved") return p.gone ? <p className="problem">This became the hi app {p.name}, which was removed since.{p.kept && new Date(p.kept) > new Date() ? " Chat has its copy until " + day(p.kept) + ": ask an admin." : ""}</p> : <div role="status">
    <p>This is a hi app now: <b>{p.name}</b>. It is changed on its dev page, or by writing to @hi in its channel.</p>
    <div className="row middle">{out(p.url, "Open the app", "main")}{out(p.dev, "Its dev page")}{out(p.channel, "Its channel")}</div>
    {p.users && <p className="quiet small">Who can use it: {p.users}. You change that on its dev page, under Sign-in.</p>}
    {p.kept && new Date(p.kept) > new Date() && <p className="quiet small">Chat keeps its own copy, stopped, until {day(p.kept)}.</p>}</div>;
  if (leaving(app)) return <div role="status"><p className="app-now"><span className="dots" /> Becomes the hi app {p.name}</p><p className="quiet small">{p.step || "Starts in a moment"}. This takes a few minutes, and the app is stopped meanwhile.</p></div>;
  if (p.state === "asked") return <p className="quiet small" role="status">An admin was asked to make this the hi app {p.name}. <button type="button" className="link" onClick={tried(async () => keep(await post("/api/apps/" + app.id + "/promote", {}, "DELETE")))}>Take it back</button></p>;
  if (p.state === "refused") return <p className="quiet small" role="status">{p.by || "An admin"} said no to making this a hi app. It stays here as it is.</p>;
  return <p className="problem" role="status">This didn't become a hi app: {p.why}. It is here as before. <button type="button" className="link" onClick={() => set({ dialog: { what: "app-promote", app: app.id } })}>Try again</button></p>;
}

// ---- the app beside the chat
export function AppPanel() {
  const s = useChat(), app = useApp(s.page?.app), box = useRef(null), [url, setURL] = useState(""), [shown, setShown] = useState(null), [turn, setTurn] = useState(0);
  const [answers, setAnswers] = useState(false), [pointing, setPointing] = useState(false), at = useRef("/"), asked = useRef(0);
  const id = app?.id, now = app?.now || 0, wrongs = s.appWrong[id] || [];
  // is is what the frame shows: another version, other data or other sites
  // need it anew.
  const is = [now, app?.touched || "", (app?.reach || []).join()].join("|");
  const load = tried(async (to) => { const got = await post("/api/apps/" + id + "/open", { to: typeof to === "string" ? to : at.current }); asked.current = 0; setAnswers(false); setPointing(false); rightAgain(id); setShown({ is, now }); setTurn((n) => n + 1); setURL(got.url); });
  // What is new shows by itself, but not to someone who is typing in it.
  const typing = () => document.activeElement === box.current;
  const left = moved(app) || leaving(app), old = !!shown && shown.is !== is;
  useEffect(() => { if (left) { setURL(""); setShown(null); } else if (id && now && !old && !shown) load("/"); }, [id, now, left]);
  useEffect(() => { if (!old || left || !now) return undefined; const t = setTimeout(() => { if (!typing() && !pointing) load(); }, 300); return () => clearTimeout(t); }, [is, old, left, pointing]);
  // The page in the frame answers through hi's helper, and only it is heard.
  const say = (message) => { try { box.current?.contentWindow.postMessage(message, new URL(url).origin); } catch { /* it is being loaded */ } };
  useEffect(() => {
    if (!url || !app) return undefined;
    const hear = (event) => {
      if (event.source !== box.current?.contentWindow || event.origin !== new URL(url).origin || typeof event.data?.hi !== "string") return;
      const data = event.data;
      if (data.hi === "ready") { asked.current = 0; setAnswers(true); setPointing(false); try { const u = new URL(data.url); at.current = u.pathname + u.search + u.hash; } catch { /* as it was */ } }
      else if (data.hi === "pick" && !data.on) { asked.current = 0; setPointing(false); }
      else if (data.hi === "problems") wrong(id, data.list);
      else if (data.hi === "picture") pictured(app, data);
      // Only what the person asked for with Point, and at most ten.
      else if (data.hi === "picked" && asked.current > 0 && asked.current--) pointed(app, data)?.then(() => { if (innerWidth <= 1100) set({ page: null }); });
    };
    addEventListener("message", hear);
    return () => removeEventListener("message", hear);
  }, [url, app]);
  // The click on Point left the keyboard here.
  useEffect(() => {
    if (!pointing) return undefined;
    const key = (e) => { if (["Escape", "Enter", "ArrowUp", "ArrowDown"].includes(e.key) && !e.target.closest?.("textarea, input, dialog")) { e.preventDefault(); say({ hi: "key", key: e.key, altKey: e.altKey, shiftKey: e.shiftKey }); } };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [pointing, url]);
  // The voice of Talk reads the page and uses it, once it answers (talk.jsx).
  useEffect(() => {
    if (!url || !answers || !app) return undefined;
    const one = { app: id, name: app.name, old, show: load, at: () => ({ window: box.current?.contentWindow, origin: new URL(url).origin }) };
    frames.add(one);
    return () => frames.delete(one);
  }, [url, answers, turn, old, app?.name]);
  const chat = s.chats[app?.chat], point = () => {
    if (state.view !== "chat" || s.current !== app.chat) { store.openChat(app.chat); set({ page: { app: id } }); }
    asked.current = pointing ? 0 : 10; say({ hi: "pick", on: !pointing }); setPointing(!pointing);
  };
  if (!app || app.gone) return <aside className="panel" aria-label="App"><header><b>{app ? "This app isn't there any more" : ""}</b><span className="grow" /><Button icon="x" label="Close" onClick={() => set({ page: null })} /></header></aside>;
  const going = app.going && app.build, voiced = app.undo?.findLast((u) => u.run.startsWith("voice-"));
  if (left) return <aside className="panel" aria-label={app.name}>
    <header><b>{app.name}</b><span className="grow" />{moved(app) && <Menu side="right" button={<Button icon="more" label="More for this app" />}><Item icon="trash" danger onClick={() => set({ dialog: { what: "app-delete", app: id } })}>Remove from Chat</Item></Menu>}
      <Button icon="x" label="Close" onClick={() => set({ page: null })} /></header>
    <div className="panel-in"><Promotion app={app} /></div></aside>;
  return <aside className="panel" aria-label={app.name}>
    <header><b>{app.name}</b><span className="grow" />
      {wrongs.length > 0 && <button type="button" className="link problem wrongs" onClick={() => set({ dialog: { what: "app-wrong", app: id } })}>{wrongs.length === 1 ? "1 problem" : wrongs.length + " problems"}</button>}
      {now > 0 && chat && <button type="button" className={"toggle" + (pointing ? " on" : "")} aria-pressed={pointing} disabled={!answers} title="Click a part of the app, and say what you want of it" onClick={point}><Icon name="point" size={16} /> Point</button>}
      {app.versions?.length > 1 && <Menu side="right" button={<button type="button" className="model">Version {now}<Icon name="down" size={14} /></button>}><div className="models">{app.versions.map((v) => <Item key={v.n} on={v.n === now} disabled={v.n === now || !!going} note={new Date(v.at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })} onClick={() => set({ dialog: { what: "app-back", app: id, version: v } })}>{v.n}. {v.title}</Item>)}</div></Menu>}
      {now > 0 && <Button icon="share" label={app.share ? "Shared" : "Share"} className={app.share ? "on" : ""} onClick={() => set({ dialog: { what: "app-share", app: id } })} />}
      <Menu side="right" button={<Button icon="more" label="More for this app" />}>
        {state.view !== "chat" && s.chats[app.chat] && <Item icon="edit" onClick={() => { store.openChat(app.chat); set({ page: { app: id } }); }}>Change it, in its chat</Item>}
        {now > 0 && <Item icon="out" onClick={() => window.open(app.url, "_blank", "noopener")}>Open in a tab</Item>}
        {s.coders.length > 0 && <Item icon="gear" onClick={() => set({ dialog: { what: "app-coder", app: id } })}>Its coder</Item>}
        {now > 0 && <Item icon="globe" note={app.reach?.length ? app.reach.length === 1 ? "It may reach one" : "It may reach " + app.reach.length : "None"} onClick={() => set({ dialog: { what: "app-sites", app: id } })}>Allowed sites</Item>}
        {now > 0 && <Item icon="spark" note={app.ai?.on ? dollars(app.ai.usd) + " of " + round(app.ai.most) + " this month" : "Off"} onClick={() => set({ dialog: { what: "app-ai", app: id } })}>AI in this app</Item>}
        {now > 0 && <Item icon="edit" role="menuitemcheckbox" on={!app.shut} note={app.tools?.length ? "Find, add and change things when you ask" : "Once a change gave it tools for that"} onClick={tried(() => tell(id, "hands", { on: !!app.shut }))}>The chat may use this app</Item>}
        {voiced && <Item icon="undo" note={"As it was " + new Date(voiced.at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })} onClick={() => set({ dialog: { what: "app-undo", app: id, run: voiced.run } })}>Undo what the voice did</Item>}
        {app.promote?.state !== "asked" && <Item icon="up" disabled={!now || !!going} onClick={() => set({ dialog: { what: "app-promote", app: id } })}>Promote…</Item>}
        <Item icon="again" disabled={!now} onClick={tried(async () => { await tell(id, "restart"); await load("/"); })}>Restart</Item>
        <Item icon="page" disabled={!now} onClick={() => set({ dialog: { what: "app-log", app: id } })}>Log</Item>
        <Item icon="download" onClick={tried(async () => {
          const got = await fetch("/api/apps/" + id + "/code.zip"); if (!got.ok) throw new Error((await got.json().catch(() => ({}))).error || "The code can't be downloaded now.");
          store.download(app.id + ".zip", await got.blob(), "application/zip"); })}>Download the code</Item>
        <Item icon="trash" danger onClick={() => set({ dialog: { what: "app-delete", app: id } })}>Delete</Item></Menu>
      <Button icon="x" label="Close" onClick={() => set({ page: null })} /></header>
    {going && now > 0 && <p className="app-bar" role="status"><span className="dots" /> {app.build.state === "waits" ? app.build.why || "The next change waits." : "The coder works on it."} You can go on using it.</p>}
    {old && <p className="app-bar" role="status">{now !== shown.now ? "Version " + now + " is ready." : "Something in it changed."} <button type="button" className="link" onClick={() => load()}>Show it</button></p>}
    {app.wants?.length > 0 && <p className="app-bar" role="status">It asks to reach {app.wants.length === 1 ? app.wants[0].site : app.wants.length + " sites"}. <button type="button" className="link" onClick={() => set({ dialog: { what: "app-sites", app: id } })}>Look at it</button></p>}
    {app.ai?.asked && <p className="app-bar" role="status">It asks to use AI models. <button type="button" className="link" onClick={() => set({ dialog: { what: "app-ai", app: id } })}>Look at it</button></p>}
    {app.ai?.on && app.ai.usd >= app.ai.most && <p className="app-bar problem" role="status">Its AI has used its {round(app.ai.most)} for this month, and is off. <button type="button" className="link" onClick={() => set({ dialog: { what: "app-ai", app: id } })}>Change its limit</button></p>}
    {app.full && <p className="app-bar problem">This app keeps more than it may, and is stopped. Ask in the chat for a change that keeps less, or ask an admin for more room.</p>}
    {now > 0 ? url && <iframe key={turn} ref={box} title={app.name} src={url} sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-popups" /> : <div className="panel-in quiet"><p>{going ? "The app comes up here when its first part runs." : "Nothing of it runs yet."}</p>{going && <Working app={app} build={app.build} />}</div>}
  </aside>;
}

// ---- all of them
export function Apps() {
  const s = useChat();
  useEffect(() => { refreshApps(); }, []);
  return <div className="page"><header><h1>Apps</h1></header>
    <p className="quiet">Ask for an app in a chat: a list, a register, a small tool. It is built for you, keeps what you put in, and is yours. You can share it with a link.</p>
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
const wrongKinds = { load: "A file didn't load", call: "A call that failed" };
function Wrong({ app, close }) {
  const s = useChat(), view = useApp(app), list = s.appWrong[app] || [];
  return <Dialog wide title={"What went wrong in " + (view?.name || "the app")} voice onClose={close}>
    <div className="talk">{list.map((one, i) => { const [first, ...rest] = one.text.split("\n"); return <details key={i}><summary>{wrongKinds[one.kind] && <b>{wrongKinds[one.kind]}: </b>}{first}{one.n > 1 && " (" + one.n + " times)"}</summary><pre>{[...rest, one.where, one.page && "on " + one.page].filter(Boolean).join("\n")}</pre></details>; })}{!list.length && <p className="quiet">Nothing now.</p>}</div>
    <p className="quiet small">The coder gets this list, and the last lines of the app's log.</p>
    <div className="row end"><Button onClick={close}>Leave it</Button><Button kind="main" disabled={!list.length || !!view?.going} onClick={() => { close(); askFor(app, "Find out what goes wrong on the app's page, and repair it.", [{ app, problems: list }]); }}>Have it repaired</Button></div></Dialog>;
}
function Sites({ app, close }) {
  const view = useApp(app), [site, setSite] = useState(""), [why, setWhy] = useState("");
  if (!view || view.gone) return null;
  const answer = async (one, allow) => { setWhy(""); try { await tell(app, "site", { site: one, allow }); return true; } catch (e) { setWhy(e.message); return false; } };
  const asked = (view.wants || []).map((w) => w.site), missed = (view.missed || []).filter((one) => !asked.includes(one));
  return <Dialog title={"The sites " + view.name + " may reach"} voice onClose={close}>
    <ul className="plain"><li>The app reaches these and no others.</li><li>What you put in can go there.</li></ul>
    <Wants app={view} answer={answer} />
    {view.reach?.length > 0 ? <ul className="rows">{view.reach.map((one) => <li key={one}><span className="grow">{one}</span><Button aria-label={"Remove " + one} onClick={() => answer(one, false)}>Remove</Button></li>)}</ul> : <p className="quiet">None now.</p>}
    {missed.length > 0 && <><p>It tried to reach these, and couldn't:</p><ul className="rows">{missed.map((one) => <li key={one}><span className="grow">{one}</span><Button aria-label={"Allow " + one} onClick={() => answer(one, true)}>Allow</Button></li>)}</ul></>}
    <form className="row middle" onSubmit={async (e) => { e.preventDefault(); if (await answer(site, true)) setSite(""); }}><input aria-label="Another site" placeholder="api.example.com" value={site} onChange={(e) => setSite(e.target.value)} /><Button type="submit" disabled={!site.trim()}>Allow</Button></form>
    {why && <p className="problem" role="alert">{why}</p>}</Dialog>;
}
// AI is the AI models an app uses: whether it may, what it cost, and where it
// stops.
function AI({ app, close }) {
  const view = useApp(app), [most, setMost] = useState(null), [why, setWhy] = useState("");
  if (!view || view.gone) return null;
  const ai = view.ai || {}, send = async (body) => { setWhy(""); try { await tell(app, "ai", body); return true; } catch (e) { setWhy(e.message); return false; } };
  const limit = async (e) => { e.preventDefault(); const n = Number(String(most).trim().replace(/^\$/, "").replace(",", ".")); if (!(n > 0)) { setWhy("Give a sum in dollars, as in 5."); return; } if (await send({ most: n })) { setMost(null); say("It stops at " + round(n) + " a month."); } };
  return <Dialog title={"AI in " + view.name} voice onClose={close}>
    {ai.off ? <p className="problem">{ai.off}.</p> : ai.asked ? <AskAI app={view} /> : <>
      <p>{ai.on ? <>It may use AI models{ai.why && ": " + ai.why}.</> : "It may not use AI models."}</p>
      <ul className="plain"><li>It costs money only while the app is used, from your month in Chat.</li>{ai.on && ai.each && <li>What it costs: {ai.each}.</li>}{view.share && <li>What others do with your link costs you too.</li>}<li>Sounds and pictures that the coder made are in the app, and cost nothing more.</li></ul></>}
    <p>This month: <b>{dollars(ai.usd)}</b> of {round(ai.most)}.</p>
    {ai.models?.length > 0 && <table><thead><tr><th>Model</th><th>Calls</th><th>Cost</th></tr></thead><tbody>{ai.models.map((m) => <tr key={m.model}><td>{m.model}</td><td>{m.calls}</td><td>{dollars(m.usd)}</td></tr>)}</tbody></table>}
    <form className="row middle" onSubmit={limit}><label className="works"><span>Stops at, dollars a month</span><input inputMode="decimal" size={6} value={most ?? String(ai.most ?? "")} onChange={(e) => setMost(e.target.value)} /></label><Button type="submit" disabled={most === null}>Save</Button></form>
    <p className="quiet small">Near the limit, and at it, you are told in the chat and in Slack.</p>
    {why && <p className="problem" role="alert">{why}</p>}
    <div className="row end">{!ai.off && !ai.asked && <Button onClick={() => send({ on: !ai.on })}>{ai.on ? "Turn AI off" : "Turn AI on"}</Button>}<Button onClick={close}>Done</Button></div></Dialog>;
}
// How long a link works, in hours; 0 never expires.
const lengths = [[1, "1 hour"], [24, "1 day"], [168, "1 week"], [720, "30 days"], [0, "Never expires"]];
function Share({ app, close }) {
  const view = useApp(app), [hours, setHours] = useState(168), [copied, setCopied] = useState(false), [why, setWhy] = useState(""), [busy, setBusy] = useState(false), link = useRef(null);
  if (!view || view.gone) return null;
  const now = view.share, here = now && new URL(now.url).hostname.endsWith(".localhost");
  const send = async (work) => { setWhy(""); setBusy(true); try { await work(); } catch (e) { setWhy(e.message); } setBusy(false); };
  const lasts = (n) => send(() => tell(app, "share", n ? { hours: n } : { never: true }));
  const copy = async () => { link.current.select(); try { await navigator.clipboard.writeText(now.url); setCopied(true); setTimeout(() => setCopied(false), 1500); } catch { setWhy("Copy it from the field."); } };
  return <Dialog title={"Share " + view.name} voice onClose={close}>
    <ul className="plain"><li>Anyone with the link can open the app, without signing in.</li><li>They see and change what is in it, as you do.</li><li>They don't see your chat.</li>{view.ai?.on && <li>The app uses AI models: what they do with it costs you, up to {round(view.ai.most)} a month in all.</li>}</ul>
    {now ? <>
      <div className="row middle"><input ref={link} data-unsaid className="grow" readOnly aria-label="The link" value={now.url} onFocus={(e) => e.target.select()} /><Button kind="main" icon={copied ? "check" : "copy"} onClick={copy}>{copied ? "Copied" : "Copy"}</Button></div>
      <label className="works"><span>It works</span><select value="" disabled={busy} onChange={(e) => lasts(Number(e.target.value))}><option value="" disabled>{now.ends ? "until " + new Date(now.ends).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : "without an end"}</option>{lengths.map(([n, name]) => <option key={n} value={n}>{n ? name + " from now" : name}</option>)}</select></label>
      {here && <p className="quiet small">Chat runs on this machine only, so the link works on it only.</p>}
      {why && <p className="problem" role="alert">{why}</p>}
      <div className="row end"><Button disabled={busy} onClick={() => send(async () => { keep(await post("/api/apps/" + app + "/share", {}, "DELETE")); say("The link doesn't work any more."); })}>Turn off the link</Button><Button onClick={close}>Done</Button></div></>
    : <form onSubmit={(e) => { e.preventDefault(); lasts(hours); }}>
      <fieldset className="choices lengths"><legend>How long does the link work?</legend>{lengths.map(([n, name]) => <label key={n} className="check"><input type="radio" name="lasts" checked={hours === n} onChange={() => setHours(n)} /> {name}</label>)}</fieldset>
      {why && <p className="problem" role="alert">{why}</p>}
      <div className="row end"><Button onClick={close}>Not now</Button><Button kind="main" type="submit" disabled={busy}>Make a link</Button></div></form>}
  </Dialog>;
}
function Back({ d, close }) {
  const [then, setThen] = useState(false), v = d.version, later = state.appViews[d.app]?.versions.filter((x) => x.n > v.n).length;
  return <Dialog title={"Go back to version " + v.n + "?"} voice onClose={close}><p>{v.title}. {later === 1 ? "The version after it stays" : "The " + later + " versions after it stay"} in the list.</p>
    <fieldset className="choices"><legend>With which data?</legend>
      <label className="check"><input type="radio" name="data" checked={!then} onChange={() => setThen(false)} /> Today's</label>
      <label className="check"><input type="radio" name="data" disabled={!v.kept} checked={then} onChange={() => setThen(true)} /> {v.kept ? "As it was when that version was in use last. What was put in since then goes." : "From then: not kept any more"}</label></fieldset>
    <div className="row end"><Button onClick={close}>Stay here</Button><Button kind="main" onClick={tried(async () => { close(); await tell(d.app, "back", { version: v.n, then }); say("Version " + v.n + " is back."); })}>Go back</Button></div></Dialog>;
}
function Coder({ app, close }) {
  const s = useChat(), view = s.appViews[app], [chosen, setChosen] = useState({ coder: view.coder || s.firstCoder, model: view.model, effort: view.effort });
  const now = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  return <Dialog title="Its coder" voice onClose={close}><p>Who works on {view.name}, from the next change on. Another coder reads the project first, so its first change takes longer.</p>
    <div className="row middle"><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
    <div className="row end"><Button onClick={close}>Leave it</Button><Button kind="main" onClick={tried(async () => { close(); await tell(app, "coder", { coder: now.id, model: chosen.model || "", effort: chosen.effort || "" }); say(now.name + " makes the next change."); })}>Save</Button></div></Dialog>;
}
const size = (n) => n < 1e6 ? Math.max(1, Math.round((n || 0) / 1e3)) + " kB" : n < 1e9 ? (n / 1e6).toFixed(1) + " MB" : (n / 1e9).toFixed(1) + " GB";
const needs = [["team", "Only me, to begin with"], ["channel", "Everyone in its Slack channel"], ["chosen", "People and Slack groups I choose"], ["workspace", "Everyone in our Slack, but not its guests"]];
// People and Slack groups by name: what is typed finds them, a click takes one.
function Whom({ app, chosen, onChange }) {
  const [q, setQ] = useState(""), [found, setFound] = useState(null), [why, setWhy] = useState("");
  useEffect(() => {
    if (!q.trim()) { setFound(null); setWhy(""); return; }
    let on = true;
    const t = setTimeout(() => get("/api/apps/" + app + "/promote/find?q=" + encodeURIComponent(q.trim())).then((r) => { if (on) { setFound(r.found); setWhy(""); } }, (e) => { if (on) { setFound(null); setWhy(e.message); } }), 200);
    return () => { on = false; clearTimeout(t); };
  }, [q, app]);
  const left = found?.filter((f) => !chosen.some((c) => c.pick === f.pick)), take = (f) => { onChange([...chosen, f]); setQ(""); };
  return <div className="whom">
    {!!chosen.length && <ul className="chosen">{chosen.map((c) => <li key={c.pick}>{c.name}<button type="button" aria-label={"Take " + c.name + " away"} onClick={() => onChange(chosen.filter((x) => x !== c))}>×</button></li>)}</ul>}
    <input type="search" aria-label="Find a person or a Slack group" placeholder="A name, an email, or a Slack group" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (left?.length) take(left[0]); } }} />
    {left && <ul className="finds">{left.map((f) => <li key={f.pick}><button type="button" onClick={() => take(f)}><b>{f.name}</b> <span className="quiet small">{f.note}</span></button></li>)}{!left.length && <li className="quiet small">{found.length ? "Chosen already." : "Nobody by that name."}</li>}</ul>}
    {why && <p className="problem small" role="alert">{why}</p>}
  </div>;
}
function Promote({ app, close }) {
  const s = useChat(), view = useApp(app), [form, setForm] = useState(null), [ask, setAsk] = useState({ data: true, channel: "", private: false, who: "", chosen: [] }), [why, setWhy] = useState(""), [busy, setBusy] = useState(false);
  const [chosen, setChosen] = useState({ coder: view.coder || s.firstCoder, model: view.model, effort: view.effort }), now = s.coders.find((c) => c.id === chosen.coder) || s.coders[0];
  const change = (more) => { setAsk((was) => ({ ...was, ...more })); setWhy(""); };
  useEffect(() => { get("/api/apps/" + app + "/promote").then((f) => { setForm(f); change({ name: f.name, purpose: f.purpose }); }, (e) => setWhy(e.message)); }, [app]);
  const send = async (e) => {
    e.preventDefault(); setWhy("");
    if (ask.who === "chosen" && !ask.chosen.length) { setWhy("Choose who needs access: at least one person or Slack group."); return; }
    setBusy(true);
    try { await tell(app, "promote", { ...ask, chosen: ask.who === "chosen" ? ask.chosen.map((c) => c.pick) : [], coder: now?.id || "", model: chosen.model || "", effort: chosen.effort || "" }); close(); say(form.may ? "It becomes a hi app now." : "An admin was asked in Slack."); } catch (e) { setWhy(e.message); setBusy(false); }
  };
  const title = "Make " + view.name + " a hi app";
  if (!form || form.problem) return <Dialog title={title} onClose={close}><p className={why || form ? "problem" : "quiet"}>{why || form?.problem || "…"}</p></Dialog>;
  return <Dialog wide title={title} voice onClose={close}><form className="form" onSubmit={send}>
    <ul className="plain"><li>It gets an address of its own, and other people can use it.</li><li>It gets a Slack channel with a lead, and a dev page where you and others change it.</li><li>It can have keys of its own, send mail, and work at night.</li><li>It is changed there from then on, not in this chat.</li></ul>
    <label>Its name<input required maxLength={20} pattern="[a-z][a-z0-9\-]*" title="Lowercase letters, digits and dashes; a letter first" value={ask.name} onChange={(e) => change({ name: e.target.value.toLowerCase() })} /></label>
    <label>What it is for<textarea rows={2} maxLength={600} value={ask.purpose || ""} onChange={(e) => change({ purpose: e.target.value })} /></label>
    <label>Its Slack channel<select value={ask.channel} onChange={(e) => change({ channel: e.target.value })}><option value="">A new one, #{ask.name || "…"}</option>{form.channels.map((c) => <option key={c.id} value={c.id}>#{c.name}</option>)}</select></label>
    {!ask.channel && <label className="check"><input type="checkbox" checked={ask.private} onChange={(e) => change({ private: e.target.checked })} /> A private channel</label>}
    <fieldset className="choices"><legend>Who needs access?</legend>
      {needs.map(([id, name]) => <React.Fragment key={id}><label className="check"><input type="radio" name="needs" required checked={ask.who === id} onChange={() => change({ who: id })} /> {name}</label>
        {id === "chosen" && ask.who === id && <Whom app={app} chosen={ask.chosen} onChange={(chosen) => change({ chosen })} />}</React.Fragment>)}
      <ul className="plain quiet small">{ask.who === "channel" && !ask.channel && !ask.private && <li>Anyone in Slack can join #{ask.name || "…"}. Make it a private channel to decide who is in it.</li>}<li>They sign in with a link from hi, in Slack.</li><li>You can change this later, on the app's dev page.</li></ul></fieldset>
    <label className="check"><input type="checkbox" checked={ask.data} onChange={(e) => change({ data: e.target.checked })} /> <span>Take along what is in it now ({size(form.bytes)})<small className="quiet block">The people who use the new app may see it.</small></span></label>
    <div className="row middle"><span className="quiet">Its coder</span><CoderMenu coders={s.coders} chosen={chosen} onChoose={setChosen} /></div>
    <details className="step"><summary>What goes along</summary><div className="step-in"><p>Its code with every version, and the brief below. Your chat doesn't go along.</p><p className="wrapped">{form.brief}</p></div></details>
    {why && <p className="problem" role="alert">{why}</p>}
    {view.going && <p className="quiet small">Its coder still works on it. You can go on when that is done.</p>}
    {!form.may && <p className="quiet small">An admin creates it: they are asked in Slack, in the server's ops channel. You become its owner.</p>}
    <div className="row end"><Button onClick={close}>Not now</Button><Button kind="main" type="submit" disabled={busy || !!view.going}>{form.may ? "Create" : "Ask for it"}</Button></div>
  </form></Dialog>;
}
export function AppDialogs({ d, close }) {
  if (d.what === "app-promote") return <Promote app={d.app} close={close} />;
  if (d.what === "app-coder") return <Coder app={d.app} close={close} />;
  if (d.what === "app-follow") return <Follow app={d.app} close={close} />;
  if (d.what === "app-log") return <Log app={d.app} close={close} />;
  if (d.what === "app-wrong") return <Wrong app={d.app} close={close} />;
  if (d.what === "app-sites") return <Sites app={d.app} close={close} />;
  if (d.what === "app-ai") return <AI app={d.app} close={close} />;
  if (d.what === "app-share") return <Share app={d.app} close={close} />;
  if (d.what === "app-undo") return <Undo d={d} close={close} />;
  if (d.what === "app-back") return <Back d={d} close={close} />;
  if (d.what === "app-delete") return <Dialog title="Delete this app?" voice onClose={close}>{moved(state.appViews[d.app]) ? <p>The hi app stays. Chat forgets its own copy of <b>{state.appViews[d.app].name}</b>, and the old address leads nowhere.</p> : <p><b>{state.appViews[d.app]?.name}</b>, its code and everything you put in are deleted. They can't be brought back.{state.appViews[d.app]?.share ? " It is shared: the link stops working." : ""}</p>}<div className="row end"><Button onClick={close}>Keep it</Button><Button kind="danger" autoFocus onClick={tried(async () => { close(); await dropApp(d.app); })}>Delete</Button></div></Dialog>;
  if (d.what === "app-found") return <Dialog title="Send this to the coder?" voice onClose={() => { close(); d.stop(); }}><p>The org asks you to look at this first:</p><ul className="found">{d.found.map((f, i) => <li key={i}><b>{f.what}</b><code data-unsaid>{f.text}</code></li>)}</ul>
    <div className="row end"><Button onClick={() => { close(); d.stop(); }}>Don't send it</Button><Button onClick={() => { close(); d.go(); }}>Send it as it is</Button></div></Dialog>;
  return null;
}
export async function dropApp(id) {
  await post("/api/apps/" + id, {}, "DELETE");
  set((s) => ({ page: s.page?.app === id ? null : s.page, apps: s.apps.filter((a) => a.id !== id), appViews: { ...s.appViews, [id]: { id, gone: true } } }));
}
