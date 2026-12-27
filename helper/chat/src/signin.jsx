// Before the chats: who you are, then your PIN.
import React, { useEffect, useRef, useState } from "react";
import { get, post } from "./api.js";
import { start, unlock, firstPIN, recover, signOut, useChat, download } from "./store.js";
import { Button } from "./ui.jsx";

const Card = ({ title, children }) => <main className="door"><section className="door-card"><div className="door-name">Chat</div><h1>{title}</h1>{children}</section></main>;
const Problem = ({ children }) => children ? <p className="problem" role="alert">{children}</p> : null;

export function SignIn() {
  const [ways, setWays] = useState({ slack: true, email: true });
  const [email, setEmail] = useState(""), [asked, setAsked] = useState(null), [code, setCode] = useState("");
  const [problem, setProblem] = useState(""), [busy, setBusy] = useState(false);
  useEffect(() => { get("/api/email").then(setWays).catch(() => {}); }, []);
  const run = async (work) => { setBusy(true); setProblem(""); try { await work(); } catch (e) { setProblem(e.message); } setBusy(false); };
  const send = (via) => run(async () => setAsked(await post("/api/email", { email, via })));
  if (asked) return <Card title="Type the code">
    <p>{asked.text}</p>
    <form onSubmit={(e) => { e.preventDefault(); run(async () => { await post("/api/email/code", { request: asked.request, code: code.trim() }); await start(); }); }}>
      <label>The six-digit code<input className="pin" autoFocus inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))} /></label>
      <Problem>{problem}</Problem>
      <Button kind="main" type="submit" disabled={busy || code.length !== 6}>Go on</Button>
    </form>
    <button type="button" className="link" onClick={() => { setAsked(null); setCode(""); setProblem(""); }}>Another email address</button>
  </Card>;
  return <Card title="Sign in">
    <p>First, who you are. Then your PIN, which opens your chats.</p>
    <form onSubmit={(e) => { e.preventDefault(); if (email) send(ways.slack ? "slack" : "email"); }}>
      <label>Your email address at work<input type="email" autoFocus required autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      <Problem>{problem}</Problem>
      {ways.slack && <Button kind="main" type="submit" disabled={busy || !email}>Send a code to my Slack</Button>}
      {ways.email && <Button kind={ways.slack ? "" : "main"} type={ways.slack ? "button" : "submit"} disabled={busy || !email} onClick={ways.slack ? () => send("email") : undefined}>Send a code by email</Button>}
      {!ways.slack && !ways.email && <p className="problem">This server can send no codes yet. Ask the IT team.</p>}
    </form>
    <p className="quiet">Quicker: the Chat button on hi's Home tab in Slack.</p>
  </Card>;
}

// PINBox takes six digits, and says when they are there.
function PINBox({ label, value, onChange, onFull, disabled, focus = true }) {
  const box = useRef(null);
  useEffect(() => { if (focus && !disabled) box.current?.focus(); }, [disabled, focus]);
  return <label>{label}<input ref={box} className="pin" type="password" inputMode="numeric" autoComplete="off" data-1p-ignore="true" maxLength={6} disabled={disabled} value={value}
    onChange={(e) => { const next = e.target.value.replace(/\D/g, ""); onChange(next); if (next.length === 6) onFull?.(next); }} /></label>;
}
// The PINs that are tried first.
const easy = (pin) => /^(\d)\1+$/.test(pin) || "0123456789012345".includes(pin) || "9876543210987654".includes(pin) || /^(\d\d)\1\1$/.test(pin) || /^(\d{3})\1$/.test(pin) || /^(19|20)\d{4}$/.test(pin);

const Who = () => { const { me } = useChat(); return <p className="quiet">Signed in as {me.name || me.email}{me.name && me.email ? " (" + me.email + ")" : ""}. <button type="button" className="link" onClick={() => signOut()}>Not you?</button></p>; };

export function PIN() {
  const { me } = useChat();
  const [pin, setPin] = useState(""), [problem, setProblem] = useState(""), [busy, setBusy] = useState(false), [lost, setLost] = useState(false);
  const [wait, setWait] = useState(me.wait ? new Date(me.wait) : null);
  useEffect(() => { if (!wait) return undefined; const t = setInterval(() => { if (new Date() > wait) { setWait(null); setProblem(""); } }, 1000); return () => clearInterval(t); }, [wait]);
  const go = async (typed) => {
    setBusy(true); setProblem("");
    try { await unlock(typed); } catch (e) { setProblem(e.message); setPin(""); if (e.body?.wait) setWait(new Date(e.body.wait)); setBusy(false); }
  };
  if (lost) return <Lost back={() => setLost(false)} />;
  return <Card title="Your PIN">
    <form onSubmit={(e) => { e.preventDefault(); if (pin.length === 6) go(pin); }}>
      <PINBox label="Six digits" value={pin} onChange={setPin} onFull={go} disabled={busy || !!wait} />
      {busy && <p className="quiet" role="status">Opening your chats…</p>}
      {wait && !problem && <Problem>Too many wrong PINs. Try again at {wait.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}, or use your recovery key.</Problem>}
      <Problem>{problem}</Problem>
    </form>
    <button type="button" className="link" onClick={() => setLost(true)}>I forgot my PIN</button>
    <Who />
  </Card>;
}

function ChoosePIN({ title, onDone, children, label = "Go on" }) {
  const [first, setFirst] = useState(""), [again, setAgain] = useState(""), [problem, setProblem] = useState(""), [busy, setBusy] = useState(false);
  const go = async (e) => {
    e.preventDefault();
    if (easy(first)) return setProblem("That PIN is one of the first that people try. Choose another.");
    if (first !== again) { setAgain(""); return setProblem("The two aren't the same."); }
    setBusy(true); setProblem("");
    try { await onDone(first); } catch (e2) { setProblem(e2.message); setBusy(false); }
  };
  return <Card title={title}>{children}
    <form onSubmit={go}>
      <PINBox label="Six digits" value={first} onChange={setFirst} disabled={busy} />
      <PINBox label="The same again" value={again} onChange={setAgain} disabled={busy} focus={false} />
      <Problem>{problem}</Problem>
      <Button kind="main" type="submit" disabled={busy || first.length !== 6 || again.length !== 6}>{busy ? "One moment…" : label}</Button>
    </form>
  </Card>;
}

// SaveWords shows a recovery key once, and asks two of its words back.
export function SaveWords({ words, onDone, label }) {
  const [asked] = useState(() => { const a = Math.floor(Math.random() * 12), b = 12 + Math.floor(Math.random() * 12); return [a, b]; });
  const [step, setStep] = useState("show"), [typed, setTyped] = useState(["", ""]), [problem, setProblem] = useState(""), [busy, setBusy] = useState(false), [copied, setCopied] = useState(false);
  const text = words.map((w, i) => (i + 1) + ". " + w).join("\n");
  if (step === "show") return <>
    <p>These 24 words open your chats when you forget your PIN. This is the only time they are shown.</p>
    <ol className="words">{words.map((w, i) => <li key={i}>{w}</li>)}</ol>
    <div className="row">
      <Button icon="download" onClick={() => download("chat-recovery-key.txt", "Recovery key of your chats in Chat\nMade " + new Date().toLocaleDateString() + "\n\n" + text + "\n\nWith these words, and signed in as you, anyone can open your chats. Keep them where only you look.\n", "text/plain")}>Save as a file</Button>
      <Button icon={copied ? "check" : "copy"} onClick={async () => { await navigator.clipboard.writeText(words.join(" ")); setCopied(true); }}>Copy</Button>
      <Button icon="page" onClick={() => window.print()}>Print</Button>
    </div>
    <ul className="small-list"><li>A password manager is a good place.</li><li>hi doesn't keep them, and can't send them to you.</li><li>PIN and words both lost: the chats are gone. Nobody can bring them back.</li></ul>
    <Button kind="main" onClick={() => setStep("ask")}>I have saved them</Button>
  </>;
  return <form onSubmit={async (e) => {
    e.preventDefault();
    if (asked.some((at, i) => typed[i].trim().toLowerCase() !== words[at])) return setProblem("That isn't right. Look at what you saved.");
    setBusy(true); setProblem("");
    try { await onDone(); } catch (e2) { setProblem(e2.message); setBusy(false); }
  }}>
    <p>Two of the words, from where you saved them:</p>
    {asked.map((at, i) => <label key={at}>Word {at + 1}<input autoFocus={i === 0} autoCapitalize="none" autoComplete="off" spellCheck={false} value={typed[i]} onChange={(e) => setTyped(typed.map((t, n) => n === i ? e.target.value : t))} /></label>)}
    <Problem>{problem}</Problem>
    <Button kind="main" type="submit" disabled={busy || typed.some((t) => !t.trim())}>{busy ? "One moment…" : label}</Button>
    <button type="button" className="link" onClick={() => setStep("show")}>Show the words again</button>
  </form>;
}

export const Protects = () => <table className="protects"><thead><tr><th>Who</th><th>Can they read your chats?</th></tr></thead><tbody>
  <tr><td>Another person, also with your email address</td><td>No</td></tr>
  <tr><td>An admin, on the admin page</td><td>No, there is no such button</td></tr>
  <tr><td>Someone with a copy of the disk or a backup, without the vault's key</td><td>No</td></tr>
  <tr><td>Someone who controls the server</td><td><b>Yes, with some work</b>: by trying every PIN, or by changing hi's code</td></tr>
  <tr><td>OpenRouter and the company behind the model</td><td>What you send to that model</td></tr>
  <tr><td>Whoever runs one of the org's model servers</td><td>What you send to it, if they log it</td></tr>
</tbody></table>;

export const WhatITSees = () => <ul className="small-list"><li>IT sees who used which model, when, how many tokens, and what it cost. You see the same, under Settings.</li><li>IT sees that the check for secrets or a rule of the org stopped or warned about a message, and which rule. Never the text.</li><li>IT doesn't see titles, messages, or topics.</li></ul>;

export function SetUp() {
  const [step, setStep] = useState("about"), [made, setMade] = useState(null);
  if (step === "about") return <Card title="Your chats are locked">
    <p>You choose a PIN. Your chats are encrypted under it, and only it opens them.</p>
    <Protects />
    <h2>What IT sees</h2>
    <WhatITSees />
    <Button kind="main" onClick={() => setStep("pin")}>Choose a PIN</Button>
    <Who />
  </Card>;
  if (step === "pin") return <ChoosePIN title="Choose a PIN" onDone={async (pin) => { setMade(await firstPIN(pin)); setStep("words"); }}>
    <p>Six digits. It is asked again after 12 hours. Not one that you use for something else.</p>
  </ChoosePIN>;
  return <Card title="Your recovery key"><SaveWords words={made.words} onDone={made.finish} label="Open Chat" /></Card>;
}

function Lost({ back }) {
  const { me } = useChat();
  const [step, setStep] = useState("words"), [typed, setTyped] = useState(""), [problem, setProblem] = useState(""), [finish, setFinish] = useState(null), [sure, setSure] = useState("");
  if (finish) return <ChoosePIN title="Choose a new PIN" onDone={finish} label="Open my chats"><p>Your recovery key is right. It stays as it is.</p></ChoosePIN>;
  if (step === "over") return <Card title="Start over">
    <p>Without the PIN and without the recovery key, nobody can open these chats. You can delete them, and begin again with a new PIN.</p>
    <form onSubmit={async (e) => { e.preventDefault(); setProblem(""); try { await post("/api/start-over", { sure }); await start(); } catch (e2) { setProblem(e2.message); } }}>
      <label>Type: delete my chats<input autoFocus autoComplete="off" value={sure} onChange={(e) => setSure(e.target.value)} /></label>
      <Problem>{problem}</Problem>
      <Button kind="danger" type="submit" disabled={sure.trim().toLowerCase() !== "delete my chats"}>Delete all my chats</Button>
    </form>
    <button type="button" className="link" onClick={() => setStep("words")}>Back</button>
  </Card>;
  return <Card title="Use your recovery key">
    <form onSubmit={async (e) => { e.preventDefault(); setProblem(""); try { const next = await recover(typed); setFinish(() => next); } catch (e2) { setProblem(e2.message); } }}>
      <label>The 24 words<textarea autoFocus rows={5} autoCapitalize="none" spellCheck={false} value={typed} onChange={(e) => setTyped(e.target.value)} /></label>
      <Problem>{problem}</Problem>
      <Button kind="main" type="submit" disabled={!typed.trim() || !me.recovery}>Go on</Button>
    </form>
    <button type="button" className="link" onClick={back}>Back to the PIN</button>
    <button type="button" className="link" onClick={() => { setProblem(""); setStep("over"); }}>I don't have the words either</button>
  </Card>;
}
