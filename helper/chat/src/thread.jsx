// The chat itself, on assistant-ui's parts: messages, branches, the box
// to write in, files.
import React, { memo, useEffect, useMemo, useRef, useState } from "react";
import { AssistantRuntimeProvider, ActionBarPrimitive, AttachmentPrimitive, AuiIf, BranchPickerPrimitive, ComposerPrimitive, ExportedMessageRepository, MessagePrimitive, ThreadPrimitive, useAui, useAuiState, useExternalStoreRuntime } from "@assistant-ui/react";
import { MarkdownTextPrimitive, unstable_memoizeMarkdownComponents as memoizeMarkdownComponents } from "@assistant-ui/react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import rehypeHighlight from "rehype-highlight";
import * as store from "./store.js";
import { TalkBar } from "./talk.jsx";
import { useChat, state, set, tried, say } from "./store.js";
import { fromBase64 } from "./bytes.js";
import { branch, textOf } from "./chat.js";
import { accept, readFile } from "./files.js";
import { Button, Icon, Item, Menu, count, dollars } from "./ui.jsx";
import { pagesOf } from "./pages.jsx";
import { AppCard, Changes, Used, usedWords } from "./apps.jsx";

// ---- our messages, as assistant-ui has them
const shapes = new WeakMap();
function shape(message) {
  if (shapes.has(message)) return shapes.get(message);
  const content = [], attachments = [];
  for (const [i, p] of message.parts.entries()) {
    if (p.t === "text") content.push({ type: "text", text: p.text });
    else if (p.t === "think") content.push({ type: "reasoning", text: p.text });
    else if (p.t === "tool") content.push({ type: "tool-call", toolCallId: p.id, toolName: p.name, args: p.args || {}, ...(p.done ? { result: p.text || "", isError: !!p.why } : {}), artifact: p.data });
    else if (p.t === "error") content.push({ type: "data-error", data: { text: p.text, why: p.why, data: p.data } });
    else attachments.push({ id: message.id + "-" + i, type: p.t === "image" ? "image" : "document", name: p.name, contentType: p.mime || "", status: { type: "complete" }, content: [{ type: "data-part", data: p }] });
  }
  if (message.role === "user" && !content.length) content.push({ type: "text", text: "" });
  const made = ExportedMessageRepository.fromBranchableArray([{ parentId: null, message: {
    id: message.id, role: message.role, createdAt: new Date(message.at), content, metadata: { custom: { ours: message } },
    ...(message.role === "user" ? { attachments } : { status: message.running ? { type: "running" } : { type: "complete", reason: "stop" } }),
  } }]).messages[0].message;
  shapes.set(message, made);
  return made;
}
// Parents come first, brothers in the order they were made.
function repository(doc) {
  const below = {};
  for (const m of Object.values(doc.messages)) (below[doc.messages[m.parent] ? m.parent : ""] ||= []).push(m);
  const messages = [], walk = [...(below[""] || [])].sort(byTime).reverse();
  while (walk.length) {
    const m = walk.pop();
    messages.push({ parentId: doc.messages[m.parent] ? m.parent : null, message: shape(m) });
    walk.push(...[...(below[m.id] || [])].sort(byTime).reverse());
  }
  return { headId: doc.head || null, messages };
}
const byTime = (a, b) => a.at < b.at ? -1 : a.at > b.at ? 1 : 0;

// ---- files in the box
const waiting = new Map(); // by the attachment's ID: the parts it became
// pointParts is a part of an app that was pointed at: its picture, or only
// what it is.
async function pointParts({ name, point, picture }) {
  const url = await picture, bare = [{ t: "point", name: point.label, point }];
  if (!url) return bare;
  const [head, data] = url.split(",");
  return readFile(new File([fromBase64(data)], name, { type: head.slice(5).split(";")[0] })).then((parts) => parts.map((p) => ({ ...p, point })), () => bare);
}
const files = {
  accept,
  async *add({ file }) {
    const id = crypto.randomUUID(), base = { id, type: file.type.startsWith("image/") ? "image" : "document", name: file.point?.label || file.name || "picture.png", contentType: file.type, file };
    yield { ...base, status: { type: "running", reason: "uploading", progress: 0 } };
    try {
      const parts = file.point ? await pointParts(file) : await readFile(file.name ? file : new File([file], "picture.png", { type: file.type }));
      waiting.set(id, { parts, file });
      const model = store.chosenModel();
      if (parts.some((p) => p.t === "image" && !p.point) && model && !model.pictures) say(model.name + " can't see pictures. Choose another model for this.", true);
      yield { ...base, status: { type: "requires-action", reason: "composer-send" } };
    } catch (e) {
      say(e.message, true);
      yield { ...base, status: { type: "incomplete", reason: "error" } };
    }
  },
  async remove(attachment) { waiting.delete(attachment.id); },
  async send(attachment) { return { ...attachment, status: { type: "complete" }, content: [] }; },
};
// kept keeps the pictures and the files as they came, each on its own.
async function keptParts(attachments, unsaved) {
  const out = [];
  for (const a of attachments || []) {
    const got = waiting.get(a.id);
    if (!got) continue;
    waiting.delete(a.id);
    let original;
    for (const { data, ...p } of got.parts) {
      if (unsaved) { out.push(p); continue; }
      if (p.t === "image") { const { url: _, ...rest } = p; out.push({ ...rest, file: await store.keepFile(data) }); }
      else if (p.point || /^text\/|json|xml/.test(p.mime || "text/") || p.size > 25e6) out.push(p);
      else { original ||= await store.keepFile(new Uint8Array(await got.file.arrayBuffer())); out.push({ ...p, file: original }); }
    }
  }
  return out;
}

const empty = { headId: null, messages: [] };
export function ChatRuntime({ children }) {
  const s = useChat();
  const doc = s.docs[s.current]?.doc;
  const running = useMemo(() => Object.values(s.running).includes(s.current) && !!s.current, [s.running, s.current]);
  const messageRepository = useMemo(() => doc ? repository(doc) : empty, [doc]);
  const runtime = useExternalStoreRuntime({
    messageRepository, isRunning: running, isLoading: !!s.current && !doc,
    setMessages: (messages) => { if (s.current && messages.length) store.goTo(s.current, messages[messages.length - 1].id); },
    onNew: tried(async (message) => {
      const text = message.content.filter((p) => p.type === "text").map((p) => p.text).join("\n");
      const at = store.here(), files = (message.attachments || []).map((a) => waiting.get(a.id)?.file).filter(Boolean);
      try { await store.ready({ text, files, chat: at.chat }); } catch (e) {
        for (const a of message.attachments || []) waiting.delete(a.id); // they are in the box again, as new ones
        throw e;
      }
      await store.send({ text, parts: await keptParts(message.attachments, at.unsaved), at });
    }),
    onEdit: tried(async (message) => {
      const was = state.docs[state.current].doc.messages[message.sourceId];
      const text = message.content.filter((p) => p.type === "text").map((p) => p.text).join("\n");
      await store.send({ text, parts: was.parts.filter((p) => p.t !== "text"), parent: message.parentId || "" });
    }),
    onReload: tried(async (parent) => { await store.answer(state.current, parent); }),
    onCancel: tried(() => store.stop()),
    adapters: { attachments: files },
  });
  return <AssistantRuntimeProvider runtime={runtime}>{children}</AssistantRuntimeProvider>;
}

// ---- Markdown
function Code({ children, className, node, ...rest }) {
  const language = (className || "").match(/language-([\w+#-]+)/)?.[1];
  return <code className={className} {...rest} data-language={language}>{children}</code>;
}
function Pre({ children, node, ...rest }) {
  const box = useRef(null), [copied, setCopied] = useState(false), [language, setLanguage] = useState("");
  useEffect(() => { setLanguage(box.current?.querySelector("code")?.dataset.language || ""); });
  const copy = async () => { await navigator.clipboard.writeText(box.current.innerText); setCopied(true); setTimeout(() => setCopied(false), 1500); };
  return <div className="code"><div className="code-head"><span>{language}</span><button type="button" onClick={copy}><Icon name={copied ? "check" : "copy"} size={14} /> {copied ? "Copied" : "Copy"}</button></div><pre ref={box} {...rest}>{children}</pre></div>;
}
// A picture of another address would tell that address that this chat was
// read, so it is a link.
const Picture = ({ src, alt }) => typeof src === "string" && src.startsWith("data:image/") ? <img src={src} alt={alt || ""} /> : <a href={safe(src)} target="_blank" rel="noreferrer noopener">{alt || src || "picture"}</a>;
const safe = (href) => /^(https?:|mailto:|#)/i.test(href || "") ? href : undefined;
const Link = ({ href, children }) => <a href={safe(href)} title={href} target="_blank" rel="noreferrer noopener">{children}</a>;
const Table = ({ node, ...rest }) => <div className="table"><table {...rest} /></div>;
const components = memoizeMarkdownComponents({ a: Link, img: Picture, pre: Pre, code: Code, table: Table });
const remark = [remarkGfm, [remarkMath, { singleDollarTextMath: false }]];
const rehype = [[rehypeKatex, { output: "mathml", throwOnError: false, trust: false, maxExpand: 200 }], [rehypeHighlight, { detect: false, ignoreMissing: true }]];
// \( \) and \[ \] are how most models write formulas.
const formulas = (text) => text.replace(/(```[\s\S]*?(?:```|$)|`[^`\n]*`)|\\\[([\s\S]*?)\\\]|\\\(([\s\S]*?)\\\)/g, (all, code, block, line) => code ? all : block !== undefined ? "\n$$\n" + block.trim() + "\n$$\n" : "$$" + line.trim() + "$$");
const Text = memo(() => <MarkdownTextPrimitive remarkPlugins={remark} rehypePlugins={rehype} components={components} preprocess={formulas} className="md" smooth />);

function Think({ text, status }) {
  const running = status?.type === "running";
  return <details className="step"><summary><Icon name="brain" size={15} /> {running ? "Thinking…" : "Thought about it"}</summary><div className="step-in think">{text}</div></details>;
}

const names = {
  web_search: (a) => ["globe", "Searched the web for “" + (a.query || "…") + "”"], read_page: (a) => ["globe", "Read " + (a.url || "a page").replace(/^https?:\/\/(www\.)?/, "").slice(0, 60)],
  fetch_file: (a) => ["download", "Fetched " + (a.name || (a.url || "a file").replace(/[?#].*$/, "").replace(/^.*\//, "").slice(0, 60))], run_code: () => ["code", "Ran code"], remember: () => ["brain", "Remembered this"],
  app_state: () => ["app", "Looked how the app stands"], stop_build: () => ["stop", "Stopped the coder"],
  app_tools: (a, d) => ["app", "Looked what can be done in " + (d?.name || "the app")], use_app: (a, d) => ["app", usedWords(a, d)],
};
function Tool({ toolCallId, toolName, args, result, isError, artifact }) {
  if (toolName === "make_page" || toolName === "change_page") return <PageCard id={toolCallId} done={result !== undefined} failed={isError} args={args} why={result} />;
  if (toolName === "build_app" || toolName === "tell_coder") return <AppCard id={toolCallId} args={args} done={result !== undefined} failed={isError} why={result} show={artifact} />;
  const [icon, title] = (names[toolName] || (() => ["gear", toolName]))(args || {}, artifact);
  const data = artifact || {};
  return <>
    <details className={"step" + (isError ? " bad" : "")}>
      <summary><Icon name={icon} size={15} /> {title}{result === undefined && <span className="dots" aria-label="working" />}{isError && " — it didn't work"}</summary>
      <div className="step-in">
        {toolName === "run_code" && <pre>{args?.code}</pre>}
        {toolName === "remember" && <p>{args?.text}</p>}
        {Array.isArray(artifact) && artifact.length > 0 && <ol className="sources">{artifact.map((s) => <li key={s.url}><Link href={s.url}>{s.title || s.url}</Link><small>{hostOf(s.url)}</small></li>)}</ol>}
        {toolName === "use_app" && result !== undefined && <Used args={args} data={artifact} result={result} />}
        {toolName === "fetch_file" && <p><Link href={args?.url}>{args?.url}</Link></p>}
        {(isError && toolName !== "use_app" || toolName === "run_code") && result && <pre>{result}</pre>}
      </div>
    </details>
    {data.files?.length > 0 && <BoxFiles files={data.files} />}
  </>;
}
const hostOf = (url) => { try { return new URL(url).hostname.replace(/^www\./, ""); } catch { return ""; } };

// BoxFiles are what code made. Pictures show; the rest is to download.
// They are in the box until it is removed, so each can be kept.
function BoxFiles({ files: list }) {
  return <div className="made">{list.map((f) => <BoxFile key={f.name} file={f} />)}</div>;
}
function BoxFile({ file }) {
  const s = useChat();
  const url = "/api/box/" + s.current + "/files/" + file.name.split("/").map(encodeURIComponent).join("/"), [gone, setGone] = useState(false);
  const picture = /\.(png|jpe?g|gif|webp)$/i.test(file.name), [kept, setKept] = useState("");
  useEffect(() => { let on = true; if (picture && file.file) store.pictureURL({ file: file.file, mime: "image/" + file.name.split(".").pop().toLowerCase().replace("jpg", "jpeg") }).then((u) => { if (on) { setKept(u); if (!u) setGone(true); } }); return () => { on = false; }; }, [file.file]);
  if (picture && file.file && !gone) return kept ? <a className="picture" href={kept} download={file.name} title={"Download " + file.name}><img src={kept} alt={file.name} /></a> : <span className="file"><span className="dots" /></span>;
  if (file.file) return <button type="button" className="file" onClick={tried(async () => store.download(file.name.split("/").pop(), await store.readFile(file.file), "application/octet-stream"))}><Icon name="download" /> {file.name} <small>{size(file.size)}</small></button>;
  if (gone) return <span className="file quiet"><Icon name="page" /> {file.name} — the box is gone; ask for it again</span>;
  if (picture) return <a className="picture" href={url} download={file.name} title={"Download " + file.name}><img src={url} alt={file.name} onError={() => setGone(true)} /></a>;
  return <a className="file" href={url} download={file.name} onClick={async (e) => { e.preventDefault(); const answer = await fetch(url).catch(() => null); if (!answer?.ok) return setGone(true); store.download(file.name, await answer.blob(), "application/octet-stream"); }}><Icon name="download" /> {file.name} <small>{size(file.size)}</small></a>;
}
const size = (n) => n > 1e6 ? (n / 1e6).toFixed(1) + " MB" : n > 1e3 ? Math.round(n / 1e3) + " kB" : (n || 0) + " B";

function PageCard({ id, done, failed, args, why }) {
  const s = useChat(), doc = s.docs[s.current]?.doc;
  const page = doc && pagesOf(doc).find((p) => p.versions.some((v) => v.call === id));
  const at = page ? page.versions.findIndex((v) => v.call === id) : -1;
  // One that was made while its person looked on opens beside the chat.
  const was = useRef(done);
  useEffect(() => { if (!was.current && done && page && innerWidth > 1000) { was.current = true; store.set({ page: { id: page.id, version: at } }); } }, [done, !!page]);
  if (failed) return <details className="step bad"><summary><Icon name="page" size={15} /> A page: it didn't work</summary><div className="step-in"><pre>{why}</pre></div></details>;
  return <button type="button" className="page-card" disabled={!page} onClick={() => store.set({ page: { id: page.id, version: at } })}>
    <Icon name="page" size={22} /><span><b>{page?.title || args?.title || args?.id || "A page"}</b><small>{done ? (at > 0 ? "Version " + (at + 1) : "Page") + " · open" : "Writing…"}</small></span></button>;
}

// ---- an answer that didn't come
function Problem({ data }) {
  const s = useChat(), message = useAuiState((a) => a.message);
  const ours = message.metadata?.custom?.ours;
  if (data.why === "stopped" && !data.text) return <p className="quiet">Stopped.</p>;
  const other = data.data?.instead && { id: data.data.instead, name: modelName(data.data.instead) };
  return <div className="failed" role="alert"><p>{data.text || "The answer broke off."}</p>
    {data.why === "down" && <p className="quiet">Your message was sent to nobody else.</p>}
    <div className="row">
      <ActionBarPrimitive.Reload asChild><Button icon="again">Try again</Button></ActionBarPrimitive.Reload>
      {other && ours && <Button onClick={tried(() => store.answer(s.current, ours.parent, { model: other.id }))}>Send this chat to {other.name} at OpenRouter</Button>}
    </div></div>;
}

const modelName = (id) => state.models.find((m) => m.id === id)?.name || (id || "").replace(/^[a-z]+:/, "").replace(/^.*\//, "");

const Branches = () => <BranchPickerPrimitive.Root hideWhenSingleBranch className="branches"><BranchPickerPrimitive.Previous asChild><Button icon="left" label="Previous version" /></BranchPickerPrimitive.Previous><span><BranchPickerPrimitive.Number />/<BranchPickerPrimitive.Count /></span><BranchPickerPrimitive.Next asChild><Button icon="right" label="Next version" /></BranchPickerPrimitive.Next></BranchPickerPrimitive.Root>;

// Notices are the boxes that tell of a limit, near or reached: each is in the
// chat where it happened, after what was said before it (chat_notices.go).
function Notices({ id }) {
  const s = useChat(), doc = s.docs[s.current]?.doc, all = s.use?.notices?.filter((n) => n.chat === s.current);
  if (!all?.length || !doc || !id) return null;
  const list = branch(doc), at = (time) => new Date(time).getTime(), place = (n) => Math.max(0, list.findLastIndex((m) => at(m.at) <= at(n.at)));
  return all.filter((n) => list[place(n)]?.id === id).map((n) => <div key={n.key} className={"told" + (n.stop ? " bad" : "")} role="status"><p>{n.text}</p>
    {n.app && n.about === "ai" && s.appViews[n.app]?.ai && !s.appViews[n.app].gone && <Button onClick={() => set({ dialog: { what: "app-ai", app: n.app } })}>{n.stop ? "Change its limit" : "What it cost"}</Button>}
    <small className="quiet">{new Date(n.at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</small></div>);
}

function Answer() {
  const ours = useAuiState((a) => a.message.metadata?.custom?.ours);
  useChat();
  return <MessagePrimitive.Root className="answer" data-role="assistant">
    <MessagePrimitive.Parts components={{ Text, Reasoning: Think, tools: { Fallback: Tool }, data: { by_name: { error: Problem } } }} />
    {ours?.running && !ours.parts.some((p) => p.t === "text") && <p className="quiet waiting"><span className="dots" /> {ours.waits ? "Waiting for a free place at the org's model" : ""}</p>}
    {ours && !ours.running && <Changes message={ours} />}
    {!ours && <p className="quiet waiting"><span className="dots" /></p>}
    <ActionBarPrimitive.Root hideWhenRunning className="actions">
      <Branches />
      <ActionBarPrimitive.Copy asChild><Button label="Copy"><AuiIf condition={(a) => a.message.isCopied}><Icon name="check" size={16} /></AuiIf><AuiIf condition={(a) => !a.message.isCopied}><Icon name="copy" size={16} /></AuiIf></Button></ActionBarPrimitive.Copy>
      <ActionBarPrimitive.Reload asChild><Button label="Answer again"><Icon name="again" size={16} /></Button></ActionBarPrimitive.Reload>
      {ours && <span className="quiet used">{modelName(ours.model)}{ours.use ? " · " + count(ours.use.in + ours.use.out) + " tokens" + (ours.use.usd ? " · " + dollars(ours.use.usd) : "") : ""}</span>}
    </ActionBarPrimitive.Root>
    <Notices id={ours?.id} />
  </MessagePrimitive.Root>;
}

function Sent({ part }) {
  const [url, setURL] = useState(part.url || "");
  useEffect(() => { let on = true; if (part.t === "image") store.pictureURL(part).then((u) => on && setURL(u)); return () => { on = false; }; }, [part]);
  if (part.t === "image" && url) return <a href={url} download={part.name} className="picture" title={part.point ? part.point.label + " in " + part.point.name : part.name}><img src={url} alt={part.point?.label || part.name} />{part.point && <small className="quiet block">{part.point.label}</small>}</a>;
  if (part.point) return <span className="file"><Icon name="point" size={16} /> {part.point.label}</span>;
  return <span className="file"><Icon name={part.t === "image" ? "x" : "page"} size={16} /> {part.name} <small>{part.t === "image" ? "" : size(part.size)}</small></span>;
}
function Question() {
  const ours = useAuiState((a) => a.message.metadata?.custom?.ours);
  const extra = ours?.parts.filter((p) => ["file", "image", "point"].includes(p.t)) || [];
  return <MessagePrimitive.Root className="question" data-role="user">
    {extra.length > 0 && <div className="sent">{extra.map((p, i) => <Sent key={i} part={p} />)}</div>}
    {textOf(ours || { parts: [] }) && <div className="bubble">{textOf(ours)}</div>}
    <ActionBarPrimitive.Root hideWhenRunning className="actions"><Branches />
      <ActionBarPrimitive.Copy asChild><Button label="Copy"><Icon name="copy" size={16} /></Button></ActionBarPrimitive.Copy>
      <ActionBarPrimitive.Edit asChild><Button label="Change and ask again"><Icon name="edit" size={16} /></Button></ActionBarPrimitive.Edit></ActionBarPrimitive.Root>
    <Notices id={ours?.id} />
  </MessagePrimitive.Root>;
}
const Edit = () => <MessagePrimitive.Root className="question editing"><ComposerPrimitive.Root className="box"><ComposerPrimitive.Input autoFocus aria-label="Your message" className="box-text" />
  <div className="row end"><ComposerPrimitive.Cancel asChild><Button>Cancel</Button></ComposerPrimitive.Cancel><ComposerPrimitive.Send asChild><Button kind="main">Ask again</Button></ComposerPrimitive.Send></div></ComposerPrimitive.Root></MessagePrimitive.Root>;

// ---- the box to write in
function Waiting() {
  const a = useAuiState((x) => x.attachment), aui = useAui();
  // One that can't be read goes away again; the page said why.
  useEffect(() => { if (a.status.type === "incomplete") aui.attachment().remove(); }, [a.status.type]);
  return <AttachmentPrimitive.Root className={"file" + (a.status.type === "incomplete" ? " bad" : "")}><Icon name={a.file?.point ? "point" : a.type === "image" ? "x" : "page"} size={16} /> <AttachmentPrimitive.Name />{a.status.type === "running" && <span className="dots" />}<AttachmentPrimitive.Remove asChild><button type="button" aria-label={"Remove " + a.name}><Icon name="x" size={14} /></button></AttachmentPrimitive.Remove></AttachmentPrimitive.Root>;
}

const groups = [["own", "The org's own", "What you write stays on the org's machines"], ["openrouter", "OpenRouter", "Goes to OpenRouter and the company behind the model"]];
export function ModelMenu() {
  const s = useChat(), model = store.chosenModel();
  if (!s.models.length) return <span className="quiet">{s.modelProblem || "Looking for models…"}</span>;
  // A model that people expect and isn't there: the list says why.
  const missing = s.modelProblem && !s.models.some((m) => m.group === "openrouter");
  const known = groups.map(([id]) => id), rest = [...new Set(s.models.map((m) => m.group))].filter((g) => !known.includes(g)).map((g) => [g, s.models.find((m) => m.group === g).to || g, "Goes to this supplier"]);
  return <Menu up label={model ? "Model: " + model.name : "Choose a model"} button={<button type="button" className="model">{model?.group === "own" && <Icon name="lock" size={14} />}{model?.name || "Choose a model"}<Icon name="down" size={14} /></button>}>
    <div className="models">{[...groups, ...rest].map(([id, title, about]) => {
      const list = s.models.filter((m) => m.group === id);
      return list.length > 0 && <div key={id} role="group" aria-label={title}><div className="menu-title">{title}<small>{about}</small></div>
        {list.map((m) => <Item key={m.id} on={m.id === model?.id} disabled={!!m.down} onClick={() => store.chooseModel(m.id)} note={m.down || [m.about ? "about " + dollars(m.about) + " a question" : m.group === "own" ? "costs nothing" : "", m.pictures ? "" : "no pictures"].filter(Boolean).join(" · ")}>{m.name}</Item>)}</div>;
    })}
    {missing && <div role="group" aria-label="OpenRouter"><div className="menu-title">OpenRouter<small>Its models aren't there now. {s.modelProblem}.</small></div></div>}</div>
  </Menu>;
}

// Slash is the list of saved prompts, when the box starts with "/".
function Slash() {
  const s = useChat(), aui = useAui(), text = useAuiState((a) => a.composer.text), [at, setAt] = useState(0);
  const open = /^\/[^\s/]*$/.test(text), wanted = text.slice(1).toLowerCase();
  const list = open ? Object.values(s.prompts).filter((p) => p.name.toLowerCase().includes(wanted)).sort((a, b) => a.name.localeCompare(b.name)).slice(0, 8) : [];
  const live = useRef({}); live.current = { list, at };
  const take = (p) => { aui.composer().setText(p.text); document.querySelector(".composer textarea")?.focus(); };
  useEffect(() => { setAt(0); }, [text]);
  useEffect(() => {
    if (!list.length) return undefined;
    const key = (e) => {
      if (!e.target.closest?.(".composer")) return;
      const { list: now, at: i } = live.current;
      if (e.key === "ArrowDown") setAt((i + 1) % now.length); else if (e.key === "ArrowUp") setAt((i - 1 + now.length) % now.length);
      else if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") take(now[i]); else return;
      e.preventDefault(); e.stopPropagation();
    };
    document.addEventListener("keydown", key, true);
    return () => document.removeEventListener("keydown", key, true);
  }, [list.length]);
  if (!open) return null;
  if (!list.length) return Object.keys(s.prompts).length ? null : <div className="slash"><div className="menu-title">No saved prompts yet<small>Make one under Settings, Saved prompts.</small></div></div>;
  return <div className="slash" role="listbox" aria-label="Saved prompts">{list.map((p, i) => <button key={p.id} type="button" role="option" aria-selected={i === at} className="item" onMouseEnter={() => setAt(i)} onClick={() => take(p)}><span className="item-words"><span>/{p.name}</span><small>{p.text.slice(0, 90)}</small></span></button>)}</div>;
}

function Composer() {
  const s = useChat(), aui = useAui(), model = store.chosenModel(), web = store.webOn(model);
  const running = useAuiState((a) => a.thread.isRunning), reading = useAuiState((a) => a.composer.attachments.some((x) => x.status.type === "running"));
  useEffect(() => { if (s.draft) { aui.composer().setText(s.draft.text); document.querySelector(".composer textarea")?.focus(); } }, [s.draft?.at]);
  useEffect(() => { const list = s.pointed; if (list.length) { set({ pointed: [] }); for (const file of list) aui.composer().addAttachment(file); document.querySelector(".composer textarea")?.focus(); } }, [s.pointed]);
  // A person opens another chat: the box is empty there.
  return <ComposerPrimitive.Root className="composer"><Slash /><ComposerPrimitive.AttachmentDropzone className="box">
    <div className="sent"><ComposerPrimitive.Attachments>{() => <Waiting />}</ComposerPrimitive.Attachments></div>
    <ComposerPrimitive.Input className="box-text" placeholder={s.unsaved ? "Ask. Nothing of this chat is kept." : "Ask anything. / for a saved prompt"} aria-label="Your message" autoFocus rows={1} maxRows={12} submitMode="enter" />
    <div className="box-foot">
      <ComposerPrimitive.AddAttachment asChild multiple><Button icon="clip" label="Add files or pictures" /></ComposerPrimitive.AddAttachment>
      {model?.tools && <button type="button" className={"toggle" + (web ? " on" : "")} aria-pressed={web} title={web ? "The model may search the web. The words it searches for leave the org." : "The model doesn't search the web"} onClick={() => store.setWeb(!web)}><Icon name="globe" size={16} /> Web</button>}
      <span className="grow" />
      <ModelMenu />
      {running ? <ComposerPrimitive.Cancel asChild><Button icon="stop" label="Stop" kind="main" /></ComposerPrimitive.Cancel> : <ComposerPrimitive.Send asChild disabled={reading || (s.models.length > 0 && !model) || undefined}><Button icon="up" label="Send" kind="main" /></ComposerPrimitive.Send>}
    </div>
  </ComposerPrimitive.AttachmentDropzone></ComposerPrimitive.Root>;
}

// Gone says that the chat's model isn't there any more. Another could send the
// chat to somebody else, so the person chooses it.
function Gone() {
  const s = useChat(), gone = store.goneModel();
  if (!gone) return null;
  return <p className="limit" role="status">The model “{gone}” isn't in Chat now. Choose another one below.{s.modelProblem && " " + s.modelProblem + "."}</p>;
}

function Limit() {
  const { use } = useChat();
  if (!use) return null;
  const { warn, stop, usd: spent } = use;
  if (stop > 0 && spent >= stop) return <p className="limit bad" role="status">You have used {dollars(spent)} this month: the limit is {dollars(stop)}. The org's own models still answer.</p>;
  if (warn > 0 && spent >= warn) return <p className="limit" role="status">You have used {dollars(spent)} this month.{stop > 0 && " At " + dollars(stop) + " only the org's own models answer."}</p>;
  return null;
}

export function Thread() {
  const s = useChat();
  const project = s.projects[s.current ? s.chats[s.current]?.project : s.project];
  return <ThreadPrimitive.Root className="thread">
    <ThreadPrimitive.Viewport className="view" turnAnchor="bottom">
      <AuiIf condition={(a) => a.thread.isEmpty && !a.thread.isLoading}><div className="hello"><h1>{s.unsaved ? "A chat that isn't kept" : project ? project.name : "“Ask, and it shall be given you; seek, and ye shall find; knock, and it shall be opened unto you.”"}</h1>
        {s.unsaved ? <p className="quiet">It is gone when you close it, and nothing is remembered from it.</p> : project ? <p className="quiet">{project.files?.length ? project.files.length + (project.files.length === 1 ? " file" : " files") : "No files yet"}{project.instructions ? " · has instructions" : ""}</p> : null}</div></AuiIf>
      <ThreadPrimitive.Messages components={{ UserMessage: Question, AssistantMessage: Answer, UserEditComposer: Edit }} />
      <ThreadPrimitive.ViewportFooter className="foot">
        <ThreadPrimitive.ScrollToBottom asChild><Button icon="down" label="To the end" className="to-end" /></ThreadPrimitive.ScrollToBottom>
        <TalkBar /><Limit /><Gone /><Composer />
      </ThreadPrimitive.ViewportFooter>
    </ThreadPrimitive.Viewport>
  </ThreadPrimitive.Root>;
}
