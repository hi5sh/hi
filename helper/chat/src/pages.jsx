// A page (a document, a picture, a small program) that a model made in a
// chat, beside it, with its versions. A program runs in a closed frame:
// its own origin, no network, no way to this page.
import React, { useEffect, useMemo, useRef, useState } from "react";
import Markdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import { branch } from "./chat.js";
import { download, set, tried, useChat, withPictures } from "./store.js";
import { Button } from "./ui.jsx";

// pagesOf are the pages of the branch that shows. The server makes the
// same of the messages (chat_pages.go), to check a change.
export function pagesOf(doc) {
  const pages = new Map();
  for (const m of branch(doc)) for (const p of m.parts) {
    if (p.t !== "tool" || !p.args || p.why || !p.done) continue;
    if (p.name === "make_page" && p.args.id) {
      const page = pages.get(p.args.id) || { id: p.args.id, versions: [] };
      page.title = p.args.title || page.title || p.args.id;
      page.kind = p.args.kind || "html";
      page.versions.push({ call: p.id, kind: page.kind, title: page.title, content: p.args.content || "", at: m.at });
      pages.set(page.id, page);
    } else if (p.name === "change_page" && pages.has(p.args.id)) {
      const page = pages.get(p.args.id), last = page.versions[page.versions.length - 1];
      let content = last.content;
      for (const e of p.args.edits || []) { const at = content.indexOf(e.find); if (at >= 0) content = content.slice(0, at) + e.replace + content.slice(at + e.find.length); }
      page.versions.push({ ...last, call: p.id, content, at: m.at });
    }
  }
  return [...pages.values()];
}

function Frame({ kind, content }) {
  const ref = useRef(null);
  const tell = () => ref.current?.contentWindow?.postMessage({ kind, content }, "*");
  useEffect(() => {
    const heard = (e) => { if (e.source === ref.current?.contentWindow && e.data === "ready") tell(); };
    window.addEventListener("message", heard);
    return () => window.removeEventListener("message", heard);
  });
  // A key of its content: another version starts from nothing.
  return <iframe ref={ref} title="Page" src="/frame" sandbox="allow-scripts" referrerPolicy="no-referrer" />;
}

// The page with the chat's pictures in it: "" until they are there.
function useWhole(chat, doc, version) {
  const [whole, setWhole] = useState({});
  useEffect(() => {
    let on = true;
    if (version) withPictures(chat, doc, version.content).then((content) => { if (on) setWhole({ of: version.call, content }); });
    return () => { on = false; };
  }, [version?.call]);
  return whole.of === version?.call ? whole.content : undefined;
}
const inMarkdown = {
  img: ({ src, alt }) => typeof src === "string" && src.startsWith("data:image/") ? <img src={src} alt={alt || ""} /> : <span>{alt}</span>,
  a: ({ href, children }) => <a href={/^https?:/.test(href || "") ? href : undefined} target="_blank" rel="noreferrer noopener">{children}</a>,
};
const urls = (url) => url.startsWith("data:image/") ? url : defaultUrlTransform(url);

const ends = { html: ".html", svg: ".svg", markdown: ".md", text: ".txt" };
export function PagePanel() {
  const s = useChat(), doc = s.docs[s.current]?.doc;
  const pages = useMemo(() => doc ? pagesOf(doc) : [], [doc]);
  const [code, setCode] = useState(false);
  const page = pages.find((p) => p.id === s.page?.id);
  // A new version shows when it is there.
  const total = page?.versions.length || 0, seen = useRef(total);
  useEffect(() => { if (total > seen.current && seen.current > 0) set({ page: { id: page.id, version: total - 1 } }); seen.current = total; }, [total]);
  const at = Math.min(s.page?.version ?? total - 1, total - 1), version = page?.versions[at];
  const whole = useWhole(s.current, doc, version);
  if (!page) return null;
  const run = version.kind === "html" || version.kind === "svg";
  return <aside className="panel" aria-label="Page">
    <header><b>{version.title}</b><span className="grow" />
      {total > 1 && <span className="branches"><Button icon="left" label="Older version" disabled={at === 0} onClick={() => set({ page: { id: page.id, version: at - 1 } })} /><span>{at + 1}/{total}</span><Button icon="right" label="Newer version" disabled={at === total - 1} onClick={() => set({ page: { id: page.id, version: at + 1 } })} /></span>}
      <Button icon="code" label={code ? "Show the page" : "Show how it is written"} aria-pressed={code} onClick={() => setCode(!code)} />
      <Button icon="download" label="Download" onClick={tried(async () => download(version.title.replace(/[\\/:*?"<>|]+/g, " ") + (ends[version.kind] || ".txt"), await withPictures(s.current, doc, version.content), "application/octet-stream"))} />
      <Button icon="x" label="Close" onClick={() => set({ page: null })} /></header>
    {code || version.kind === "text" ? <pre className="panel-in">{version.content}</pre> : whole === undefined ? <p className="panel-in quiet"><span className="dots" /></p>
      : run ? <Frame key={version.call} kind={version.kind} content={whole} /> : <div className="panel-in md"><Markdown remarkPlugins={[remarkGfm]} urlTransform={urls} components={inMarkdown}>{whole}</Markdown></div>}
  </aside>;
}
