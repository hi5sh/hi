// Before the chats: who you are.
import React, { useEffect, useState } from "react";
import { get, post } from "./api.js";
import { settle, signOut, start, tried, useChat } from "./store.js";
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
      <label>The six-digit code<input className="code" autoFocus inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))} /></label>
      <Problem>{problem}</Problem>
      <Button kind="main" type="submit" disabled={busy || code.length !== 6}>Go on</Button>
    </form>
    <button type="button" className="link" onClick={() => { setAsked(null); setCode(""); setProblem(""); }}>Another email address</button>
  </Card>;
  return <Card title="Sign in">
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

export const Protects = () => <table className="protects"><thead><tr><th>Who</th><th>Can they read your chats?</th></tr></thead><tbody>
  <tr><td>Another person in the org</td><td>No</td></tr>
  <tr><td>An admin, on the admin page</td><td>No, there is no such button</td></tr>
  <tr><td>Someone with a copy of the disk or a backup, without the vault's key</td><td>No, they are encrypted</td></tr>
  <tr><td>Someone who runs the server's machine</td><td><b>Yes, they could</b>: the server has the key, as for everything it keeps</td></tr>
  <tr><td>OpenRouter and the company behind the model</td><td>What you send to that model</td></tr>
  <tr><td>Whoever runs one of the org's model servers</td><td>What you send to it, if they log it</td></tr>
</tbody></table>;

export const WhatITSees = () => <ul className="small-list"><li>IT sees who used which model, when, how many tokens, and what it cost. You see the same, under Settings.</li><li>IT sees that the check for secrets or a rule of the org stopped or warned about a message, and which rule. Never the text.</li><li>The admin page shows no titles, messages, or topics.</li></ul>;

// Welcome says once who can see what.
export function Welcome() {
  const { me } = useChat();
  return <Card title="Before you start">
    <p>Chat keeps your chats on the org's server, encrypted, until you delete them.</p>
    <h2>What IT sees</h2>
    <WhatITSees />
    <h2>Who can read your chats</h2>
    <Protects />
    <Button kind="main" onClick={tried(() => settle({ welcomed: new Date().toISOString() }))}>Open Chat</Button>
    <p className="quiet">Signed in as {me.name || me.email}{me.name && me.email ? " (" + me.email + ")" : ""}. <button type="button" className="link" onClick={tried(signOut)}>Not you?</button></p>
  </Card>;
}
