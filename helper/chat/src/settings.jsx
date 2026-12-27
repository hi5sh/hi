// Everything beside the chats: projects, jobs, keys, prompts, memory,
// what was used, the PIN.
import React, { useEffect, useRef, useState } from "react";
import * as store from "./store.js";
import { useChat, state, tried, say, set } from "./store.js";
import { get, post } from "./api.js";
import { newID } from "./crypto.js";
import { cut } from "./chat.js";
import { accept, readFile } from "./files.js";
import { SaveWords, WhatITSees, Protects } from "./signin.jsx";
import { Button, Dialog, Icon, Switch, count, dollars } from "./ui.jsx";

const day = (at) => new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
const moment = (at) => new Date(at).toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
const Page = ({ title, about, action, children }) => <div className="page"><header><h1>{title}</h1>{action}</header>{about && <p className="quiet">{about}</p>}{children}</div>;
// Sure asks twice, in the button's own place.
function Sure({ children, onSure, icon = "trash", label }) {
  const [asked, setAsked] = useState(false);
  useEffect(() => { if (!asked) return undefined; const t = setTimeout(() => setAsked(false), 5000); return () => clearTimeout(t); }, [asked]);
  return asked ? <Button kind="danger" onClick={() => { setAsked(false); onSure(); }}>{children || "Delete?"}</Button> : <Button icon={icon} label={label || "Delete"} onClick={() => setAsked(true)} />;
}

// Form keeps what is typed until it is saved.
function Form({ first, onSave, children, label = "Save", onCancel }) {
  const [value, setValue] = useState(first), [busy, setBusy] = useState(false), [problem, setProblem] = useState("");
  const field = (name) => ({ value: value[name] ?? "", onChange: (e) => setValue({ ...value, [name]: e.target.value }) });
  return <form className="form" onSubmit={async (e) => { e.preventDefault(); setBusy(true); setProblem(""); try { await onSave(value); } catch (e2) { setProblem(e2.message); } setBusy(false); }}>
    {children(field, value, (patch) => setValue({ ...value, ...patch }))}
    {problem && <p className="problem" role="alert">{problem}</p>}
    <div className="row"><Button kind="main" type="submit" disabled={busy}>{typeof label === "function" ? label(value) : label}</Button>{onCancel && <Button onClick={onCancel}>Cancel</Button>}</div>
  </form>;
}

// ---- projects
export function Projects() {
  const s = useChat(), [open, setOpen] = useState(null);
  const project = s.projects[open];
  if (project) return <Project project={project} back={() => setOpen(null)} />;
  const list = Object.values(s.projects).sort((a, b) => a.name.localeCompare(b.name));
  return <Page title="Projects" about="Chats about the same thing, with instructions and files that every chat in the project has.">
    {list.map((p) => <button type="button" key={p.id} className="card" onClick={() => setOpen(p.id)}><Icon name="folder" /><span><b>{p.name}</b><small>{Object.values(s.chats).filter((c) => c.project === p.id).length} chats · {p.files?.length || 0} files</small></span></button>)}
    <h2>New project</h2>
    <Form key={list.length} first={{ name: "" }} label="Make it" onSave={async (v) => { if (!v.name.trim()) throw new Error("Give it a name."); const id = newID(); await store.change("project", id, { name: v.name.trim().slice(0, 100), instructions: "", files: [], made: new Date().toISOString() }); setOpen(id); }}>
      {(field) => <label>Name<input {...field("name")} maxLength={100} /></label>}</Form>
  </Page>;
}
function Project({ project, back }) {
  const s = useChat(), [busy, setBusy] = useState("");
  const chats = Object.values(s.chats).filter((c) => c.project === project.id).sort((a, b) => a.changed < b.changed ? 1 : -1);
  const add = async (list) => {
    for (const file of list) {
      try {
        setBusy(file.name);
        const text = (await readFile(file, (at) => setBusy(file.name + ", " + at))).filter((p) => p.t === "file").map((p) => p.text).join("\n\n");
        if (!text) throw new Error("There is no text in " + file.name + ". Projects take files with text; put a picture in a chat.");
        const id = newID();
        await store.keepIndex(id, cut(text));
        const now = state.projects[project.id];
        await store.change("project", project.id, { ...now, files: [...(now.files || []), { id, name: file.name, letters: text.length, at: new Date().toISOString() }] });
      } catch (e) { say(e.message, true); }
    }
    setBusy("");
  };
  return <Page title={project.name} action={<><Button onClick={back}>All projects</Button><Button kind="main" icon="plus" onClick={() => store.newChat(project.id)}>New chat</Button></>}>
    <h2>Instructions</h2>
    <Form key={project.id} first={{ name: project.name, instructions: project.instructions }} onSave={async (v) => { await store.change("project", project.id, { ...project, name: v.name.trim() || project.name, instructions: v.instructions }); say("Saved."); }}>
      {(field) => <><label>Name<input {...field("name")} maxLength={100} /></label><label>What the model knows and does in every chat here<textarea rows={6} {...field("instructions")} maxLength={20000} /></label></>}</Form>
    <h2>Files</h2>
    <p className="quiet">A question takes the parts of the files that fit it. The files' text is locked like your chats, and searched in this browser.</p>
    <ul className="rows">{(project.files || []).map((f) => <li key={f.id}><Icon name="page" /><span className="grow">{f.name} <small>{Math.ceil(f.letters / 1800)} pages of text</small></span><Sure label={"Remove " + f.name} onSure={tried(async () => { await store.change("project", project.id, { ...project, files: project.files.filter((x) => x.id !== f.id) }); await store.dropIndex(f.id); })}>Remove?</Sure></li>)}</ul>
    <label className="button file-button"><Icon name="plus" />{busy || "Add files"}<input type="file" multiple accept={accept} disabled={!!busy} onChange={(e) => { const list = [...e.target.files]; e.target.value = ""; add(list); }} /></label>
    <h2>Chats</h2>
    <ul className="rows">{chats.map((c) => <li key={c.id}><button type="button" className="link grow" onClick={() => store.openChat(c.id)}>{c.title}</button><small>{day(c.changed)}</small></li>)}</ul>{!chats.length && <p className="quiet">None yet.</p>}
    <h2>Delete the project</h2><p className="quiet">Its instructions and files are deleted. Its chats stay, outside a project.</p>
    <Sure onSure={tried(async () => { for (const c of chats) { const { project: _, ...rest } = c; await store.saveMeta(c.id, rest, true); } for (const f of project.files || []) await store.dropIndex(f.id).catch(() => {}); back(); await store.remove("project", project.id); })}>Delete {project.name}</Sure>
  </Page>;
}

// ---- jobs
const everies = [["now", "Once, now"], ["once", "Once, at a time"], ["hour", "Every hour"], ["day", "Every day"], ["weekday", "Every working day"], ["week", "Every week"], ["month", "Every month"]];
const weekdays = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const whenWords = (w) => w.every === "now" ? "once" : w.every === "once" ? "once, " + moment(w.on + "T" + w.at) : w.every === "hour" ? "every hour, " + w.at.slice(3) + " past" : w.every === "week" ? "every " + weekdays[w.day] + " at " + w.at : w.every === "month" ? "day " + w.day + " of every month at " + w.at : (w.every === "day" ? "every day at " : "every working day at ") + w.at;
const states = { running: "Working now", waiting: "Waiting for its model", done: "Done", failed: "Didn't work", stopped: "Stopped", over: "Stopped: its limit" };

export function Jobs() {
  const s = useChat(), [edit, setEdit] = useState(null), [jobs, setJobs] = useState(null), seen = useRef("");
  const refresh = tried(async () => {
    const now = (await get("/api/jobs")).jobs;
    setJobs(now);
    // A run that ended has its result in the inbox: it becomes a chat now.
    const ended = now.flatMap((j) => (j.runs || []).filter((r) => r.ended).map((r) => r.id)).join();
    if (ended !== seen.current) { seen.current = ended; await store.sync().catch(() => {}); }
  });
  useEffect(() => { refresh(); const t = setInterval(refresh, 10000); return () => clearInterval(t); }, []);
  const act = (id, what) => tried(async () => { await post("/api/jobs/" + id + "/" + what); await refresh(); });
  if (edit) return <Page title={edit.id ? "Change the job" : "New job"}><JobForm job={edit} done={() => { setEdit(null); refresh(); }} /></Page>;
  return <Page title="Jobs" action={<Button kind="main" icon="plus" onClick={() => setEdit({})}>New job</Button>} about="A job works while Chat is closed. It can repeat. You get a message in Slack when it is done, without what it says; the result is a chat here.">
    {jobs && !jobs.length && <p>No jobs yet. For example: every Monday at 8, what changed in the rules for my field, with links.</p>}
    {(jobs || []).map((j) => <article key={j.id} className="card tall"><header><b>{j.name}</b><span className="grow" />
      {j.paused ? <Button onClick={act(j.id, "resume")}>Go on</Button> : j.when.every !== "now" && <Button onClick={act(j.id, "pause")}>Pause</Button>}
      {!j.running ? <Button onClick={act(j.id, "run")}>Run now</Button> : <Button onClick={act(j.id, "stop")}>Stop</Button>}
      <Button icon="edit" label="Change" onClick={() => setEdit(j)} /><Sure onSure={tried(async () => { await post("/api/jobs/" + j.id, {}, "DELETE"); await refresh(); })} /></header>
      <p className="quiet">{j.paused ? "Paused" + (j.why ? ": " + j.why : "") : whenWords(j.when) + (j.next ? " · next " + moment(j.next) : "")} · {(state.models.find((m) => m.id === j.model) || { name: j.model }).name} · stops at {dollars(j.most)} each time</p>
      {j.runs?.length > 0 && <ul className="rows">{j.runs.slice().reverse().slice(0, 5).map((r) => <li key={r.at}><span className="grow">{moment(r.at)} · {states[r.state] || r.state}{r.why ? ": " + r.why : ""}</span><small>{r.usd ? dollars(r.usd) : ""}</small></li>)}</ul>}
    </article>)}
    <p className="quiet small">A job's text is locked with the server's key, not with your PIN: the server must read it while you aren't here. Its results are locked for you alone.</p>
  </Page>;
}
function JobForm({ job, done }) {
  const s = useChat(), model = store.chosenModel(), now = new Date();
  const first = { name: "", task: "", model: model?.id, most: 1, web: true, code: false, instead: "", ...job, ...(job.tools ? { web: job.tools.includes("web"), code: job.tools.includes("code") } : {}), ...(job.when || { every: "day", at: "08:00", day: 1, on: now.toLocaleDateString("sv") }) };
  return <Form first={first} onCancel={done} label={(v) => job.id ? "Save" : v.every === "now" ? "Start" : "Make the job"} onSave={async (v) => {
    const save = (accept) => post("/api/jobs", { accept, about: s.settings.about || "", id: job.id, name: v.name.trim() || v.task.trim().split("\n")[0].slice(0, 60), task: v.task, model: v.model, most: Number(v.most), instead: v.instead, tools: [...(v.web ? ["web"] : []), ...(v.code ? ["code"] : [])], when: { every: v.every, at: v.at, day: Number(v.day), on: v.on }, zone: Intl.DateTimeFormat().resolvedOptions().timeZone });
    try { await save(false); } catch (e) {
      if (e.status !== 422 || e.body.stops) throw e;
      if (!confirm("The org asks you to look at this first: " + e.body.found.map((f) => f.what + " (" + f.text + ")").join(", ") + ". Save the job as it is?")) return;
      await save(true);
    }
    say(v.every === "now" ? "It has started." : "Saved."); done();
  }}>{(field, v, patch) => {
    const mine = s.models.find((m) => m.id === v.model), outside = s.models.filter((m) => m.group !== "own");
    return <>
      <label>What to do<textarea required rows={6} {...field("task")} maxLength={40000} placeholder="Write it as you would ask it in a chat." /></label>
      <label>Name<input {...field("name")} maxLength={80} placeholder="The first words, when empty" /></label>
      <div className="row"><label>When<select {...field("every")}>{everies.map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></label>
        {v.every === "once" && <label>Day<input type="date" required {...field("on")} /></label>}
        {v.every === "week" && <label>Day<select {...field("day")}>{weekdays.map((name, i) => <option key={i} value={i}>{name}</option>)}</select></label>}
        {v.every === "month" && <label>Day<input type="number" min={1} max={28} {...field("day")} /></label>}
        {v.every === "hour" && <label>Minutes past the hour<input type="number" required min={0} max={59} value={Number(v.at.slice(3))} onChange={(e) => patch({ at: v.at.slice(0, 3) + String(Math.min(59, Math.max(0, Math.floor(Number(e.target.value))))).padStart(2, "0") })} /></label>}
        {v.every !== "now" && v.every !== "hour" && <label>Time<input type="time" required {...field("at")} /></label>}</div>
      <label>Model<select {...field("model")}>{s.models.map((m) => <option key={m.id} value={m.id}>{m.name} — {m.group === "own" ? "the org's own" : m.to}</option>)}</select></label>
      {mine?.group === "own" && <label>When the org's model doesn't answer<select {...field("instead")}><option value="">Wait, and try again for a day</option>{outside.map((m) => <option key={m.id} value={m.id}>Use {m.name}: the task goes to {m.to}</option>)}</select></label>}
      <label>Stop each time at (dollars)<input type="number" min={0.05} max={20} step={0.05} {...field("most")} /></label>
      <Switch on={v.web} onChange={(web) => patch({ web })} note="The words it searches for leave the org">It may search the web</Switch>
      {!s.me.no_code && <Switch on={v.code} onChange={(code) => patch({ code })} note="In a closed box, without network">It may run code</Switch>}
    </>;
  }}</Form>;
}

// ---- keys
function Keys() {
  const s = useChat(), [data, setData] = useState(null), [made, setMade] = useState("");
  const refresh = tried(async () => setData(await get("/api/keys")));
  useEffect(() => { refresh(); }, []);
  if (!data) return null;
  return <><h1>Keys</h1><p className="quiet">For your own programs: any that speaks OpenAI's API. What a key uses counts as yours. What goes through a key isn't kept as a chat.</p>
    <p>Address: <code>{data.url}</code></p>
    {made && <div className="notice"><p><b>The key, shown this once:</b></p><p><code className="wrap">{made}</code></p><Button icon="copy" onClick={async () => { await navigator.clipboard.writeText(made); say("Copied."); }}>Copy</Button></div>}
    <ul className="rows">{data.keys.map((k) => <li key={k.id}><Icon name={k.terminal ? "code" : "key"} /><span className="grow"><b>{k.name}</b> <small>{k.terminal ? "hi chat in a terminal" : k.start + "… · " + (k.models?.length ? k.models.length + " models" : "all models")} · ends {day(k.ends)}{k.used ? " · last used " + day(k.used) : " · not used yet"}</small></span>{!k.terminal && <small>{dollars(k.usd)} of {dollars(k.most)}</small>}<Sure label={"End " + k.name} onSure={tried(async () => { await post("/api/keys/" + k.id, {}, "DELETE"); await refresh(); })}>End it?</Sure></li>)}</ul>
    {!data.keys.length && <p className="quiet">No keys.</p>}
    <h2>New key</h2>
    {data.off ? <p>{data.off}</p> : <Form key={data.keys.length} first={{ name: "", days: 7, most: 5, models: [] }} label="Make the key" onSave={async (v) => { const got = await post("/api/keys", { name: v.name, days: Number(v.days), most: Number(v.most), models: v.models }); setMade(got.key); await refresh(); }}>{(field, v, patch) => <>
      <label>What it is for<input required {...field("name")} maxLength={60} /></label>
      <div className="row"><label>Ends after (days, at most {data.days})<input type="number" min={1} max={data.days} {...field("days")} /></label><label>Stops at (dollars)<input type="number" min={0.1} max={1000} step={0.1} {...field("most")} /></label></div>
      <fieldset><legend>Models: none chosen is all</legend>{s.models.map((m) => <label key={m.id} className="check"><input type="checkbox" checked={v.models.includes(m.id)} onChange={(e) => patch({ models: e.target.checked ? [...v.models, m.id] : v.models.filter((x) => x !== m.id) })} />{m.name}{m.group === "own" ? " (the org's own)" : ""}</label>)}</fieldset></>}</Form>}
    <h2>In a terminal</h2><p>With hi on your computer: <code>hi chat connect {location.origin}</code>. Then <code>hi chat</code>.</p>
  </>;
}

// ---- what was used, and what IT sees
function Use() {
  const { use } = useChat(), [rules, setRules] = useState(null);
  useEffect(() => { store.refreshUse(); get("/api/rules").then(setRules).catch(() => {}); }, []);
  if (!use) return null;
  const most = Math.max(...use.days.map((d) => d.usd), 0.01);
  return <><h1>What you used</h1><p>This month: <b>{dollars(use.usd)}</b>, {count(use.tokens)} tokens, {use.calls} calls.{use.stop > 0 ? " The limit is " + dollars(use.stop) + (use.warn > 0 ? ", with a word at " + dollars(use.warn) : "") + "." : " There is no limit."}</p>
    {use.over && <p className="limit bad">{use.over}</p>}
    {use.days.length > 0 && <div className="days" role="img" aria-label="Dollars by day">{use.days.map((d) => <i key={d.day} style={{ height: Math.max(2, d.usd / most * 70) }} title={d.day + ": " + dollars(d.usd) + ", " + d.calls + " calls"} />)}</div>}
    <table><thead><tr><th>Model</th><th>Calls</th><th>Tokens</th><th>Cost</th></tr></thead><tbody>{use.models.map((m) => <tr key={m.model}><td>{m.model.replace(/^[a-z]+:/, "")}</td><td>{m.calls}</td><td>{count(m.in + m.out)}</td><td>{dollars(m.usd)}</td></tr>)}</tbody></table>
    <h1>What IT sees</h1><WhatITSees />
    {rules && <><p>Of you, IT sees what is above, and this:</p>{rules.seen.length ? <ul className="rows">{rules.seen.map((r, i) => <li key={i}><span className="grow">{r.what}</span><small>{moment(r.at)}</small></li>)}</ul> : <p className="quiet">No check or rule found anything in your messages this month.</p>}
      <h2>Rules of the org</h2><ul className="small-list"><li>Keys and passwords don't leave the org: Chat finds the usual kinds before it sends.</li>{rules.rules.map((r) => <li key={r.name}><b>{r.name}</b>: {r.stop ? "stops the message" : "asks you first"}</li>)}</ul></>}
    <h1>Who can read your chats</h1><Protects />
    <p className="quiet"><a href="/licenses.txt" target="_blank" rel="noopener">What this page is made with</a></p></>;
}

function You() {
  const s = useChat(), notes = Object.values(s.memories).sort((a, b) => a.at < b.at ? 1 : -1);
  return <><h1>How to answer</h1>
    <Form first={{ about: s.settings.about || "" }} onSave={async (v) => { await store.settle({ about: v.about }); say("Saved."); }}>{(field) => <label>About you, and how you like answers. Every chat gets this.<textarea rows={5} maxLength={8000} {...field("about")} placeholder="For example: I work with hardware. Short answers, metric units." /></label>}</Form>
    <label className="inline">How hard a model thinks<select value={s.settings.effort || ""} onChange={(e) => store.settle({ effort: e.target.value })}><option value="">As it does by itself</option><option value="low">Little: faster and cheaper</option><option value="medium">Medium</option><option value="high">Hard: slower and dearer</option></select></label>
    <Switch on={s.settings.pages !== false} onChange={(pages) => store.settle({ pages })} note="Documents and small programs open beside the chat">Pages</Switch>
    {!s.me.no_code && <Switch on={s.settings.code !== false} onChange={(code) => store.settle({ code })} note="In a closed box on the org's server, without network. For numbers, charts and files">A model may run code</Switch>}
    <Switch on={s.settings.tell !== false} onChange={(tell) => store.settle({ tell })} note="Only when Chat is closed, and never what it says">A Slack message when a long answer is ready</Switch>
    <h1>Memory</h1>
    <Switch on={s.settings.memory !== false} onChange={(memory) => store.settle({ memory })} note="Every chat gets what is remembered, also one with a model outside the org">Remember things from my chats</Switch>
    <ul className="rows">{notes.map((n) => <li key={n.id}><span className="grow">{n.text}</span><small>{day(n.at)}</small><Sure label="Forget" onSure={tried(() => store.remove("memory", n.id))}>Forget?</Sure></li>)}</ul>{!notes.length && <p className="quiet">Nothing is remembered yet.</p>}
    <Form key={notes.length} first={{ text: "" }} label="Remember" onSave={async (v) => { if (v.text.trim()) await store.change("memory", newID(), { text: v.text.trim(), at: new Date().toISOString() }); }}>{(field) => <label>Something to remember<input {...field("text")} maxLength={1000} /></label>}</Form>
  </>;
}
function Prompts() {
  const s = useChat(), [edit, setEdit] = useState(null), list = Object.values(s.prompts).sort((a, b) => a.name.localeCompare(b.name));
  return <><h1>Saved prompts</h1><p className="quiet">Type <kbd>/</kbd> and the name in a chat.</p>
    <ul className="rows">{list.map((p) => <li key={p.id}><span className="grow"><b>/{p.name}</b> <small>{p.text.slice(0, 80)}</small></span><Button icon="edit" label={"Change " + p.name} onClick={() => setEdit(p)} /><Sure onSure={tried(() => store.remove("prompt", p.id))} /></li>)}</ul>
    <h2>{edit ? "Change /" + edit.name : "New"}</h2>
    <Form key={edit?.id || "new" + list.length} first={edit || { name: "", text: "" }} onCancel={edit ? () => setEdit(null) : undefined} onSave={async (v) => {
      const name = v.name.trim().replace(/^\//, "").replace(/\s+/g, "-");
      if (!name || !v.text.trim()) throw new Error("It needs a name and a text.");
      if (list.some((p) => p.name.toLowerCase() === name.toLowerCase() && p.id !== edit?.id)) throw new Error("There is one with this name.");
      await store.change("prompt", edit?.id || newID(), { name, text: v.text }); setEdit(null);
    }}>{(field) => <><label>Name<input {...field("name")} maxLength={40} placeholder="summary" /></label><label>Text<textarea rows={5} {...field("text")} maxLength={20000} /></label></>}</Form></>;
}
function Safety() {
  const s = useChat(), [words, setWords] = useState(null), pin = (field, name, label) => <label>{label}<input className="pin" type="password" inputMode="numeric" autoComplete="off" pattern="\d{6}" title="Six digits" maxLength={6} required {...field(name)} /></label>;
  return <><h1>PIN</h1><p>Your PIN is remembered in this browser until {moment(s.me.until)}. Everyone who uses this computer as you can open your chats until then.</p>
    <Button icon="lock" onClick={tried(store.lockNow)}>Lock now</Button>
    <h2>Change the PIN</h2>
    <Form key={"pin" + s.me.salt} first={{}} label="Change it" onSave={async (v) => { if (v.pin !== v.again) throw new Error("The two new ones aren't the same."); await store.changePIN(v.old, v.pin); say("Your PIN is changed. Other browsers ask for it."); }}>{(field) => <div className="row">{pin(field, "old", "Old")}{pin(field, "pin", "New")}{pin(field, "again", "New again")}</div>}</Form>
    <h1>Recovery key</h1><p>24 words that open your chats when you forget your PIN. A new one ends the old one.</p>
    <Form first={{}} label="Make a new one" onSave={async (v) => setWords(await store.newRecovery(v.pin))}>{(field) => pin(field, "pin", "Your PIN")}</Form>
    {words && <Dialog title="Your new recovery key" wide><SaveWords words={words} label="Done" onDone={async () => { setWords(null); say("The old recovery key doesn't work any more."); }} /></Dialog>}
    <h1>Signed in</h1><p>As {s.me.name || s.me.email}{s.me.name && s.me.email ? " (" + s.me.email + ")" : ""}.</p>
    <div className="row"><Button onClick={tried(async () => { await post("/api/signout/others"); say("Every other browser and terminal is signed out."); })}>Sign out everywhere else</Button><Button onClick={tried(store.signOut)}>Sign out</Button></div>
    <h1>Your chats</h1><p>Chats are kept until you delete them.</p><Button icon="download" onClick={tried(store.exportAll)}>Download all as a file</Button><p className="quiet small">The file isn't locked.</p></>;
}

const tabs = [["you", "You", You], ["prompts", "Saved prompts", Prompts], ["keys", "Keys", Keys], ["use", "Use and privacy", Use], ["safety", "PIN and sign-in", Safety]];
export function Settings() {
  const s = useChat(), Part = (tabs.find(([id]) => id === s.tab) || tabs[0])[2];
  return <div className="page settings"><nav aria-label="Settings">{tabs.map(([id, name]) => <button key={id} type="button" aria-current={(s.tab || "you") === id ? "page" : undefined} onClick={() => set({ tab: id })}>{name}</button>)}</nav><section><Part /></section></div>;
}

// Connect lets a terminal in: the person types the code that it shows.
export function Connect() {
  const [done, setDone] = useState("");
  if (done) return <Page title="The terminal is in"><p>{done} asks for your PIN now. You can close this page.</p><Button onClick={() => { history.replaceState(null, "", "/"); set({ view: "chat" }); }}>To my chats</Button></Page>;
  return <Page title="Let a terminal in" about="Only when you typed “hi chat connect” yourself, just now. Nobody from IT asks you for this code.">
    <Form first={{ code: "" }} label="Let it in" onSave={async (v) => setDone((await post("/api/device/allow", { code: v.code })).name)}>{(field) => <label>The code in the terminal<input className="pin" autoFocus autoComplete="off" autoCapitalize="characters" maxLength={9} {...field("code")} /></label>}</Form>
  </Page>;
}
