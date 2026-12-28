// A chat's shape, and what is made of it, with nothing of the browser:
// the same as internal/cli/chat_client.go, so hi chat in a terminal reads
// the same chats.

export const emptyChat = () => ({ v: 1, head: "", messages: {} });

// branch is the messages from the first to one, or to the head.
export function branch(doc, to = doc.head) {
  const list = [], seen = new Set();
  for (let id = to; id && doc.messages[id] && !seen.has(id); id = doc.messages[id].parent) {
    seen.add(id);
    list.unshift(doc.messages[id]);
  }
  return list;
}

export const textOf = (message) => (message.parts || []).filter((p) => p.t === "text").map((p) => p.text).join("\n\n");

// lastOf is the newest leaf under a message: the branch that shows when a
// person goes to it.
export function lastOf(doc, id) {
  const children = {};
  for (const m of Object.values(doc.messages)) (children[m.parent || ""] ||= []).push(m);
  for (;;) {
    const next = (children[id] || []).sort((a, b) => a.at < b.at ? 1 : -1)[0];
    if (!next) return id;
    id = next.id;
  }
}

// addEvent puts one event of an answer into its parts, and gives new
// parts: the page shows them as they come.
export function addEvent(message, event) {
  const parts = message.parts.slice(), last = parts[parts.length - 1];
  const next = { ...message, parts };
  switch (event.t) {
    case "text": case "think":
      if (last && last.t === event.t) parts[parts.length - 1] = { ...last, text: last.text + event.d };
      else parts.push({ t: event.t, text: event.d });
      delete next.waits;
      break;
    case "tool": case "result": {
      let i = parts.findIndex((p) => p.t === "tool" && p.id === event.id);
      if (i < 0) { i = parts.length; parts.push({ t: "tool", id: event.id, name: event.name }); }
      const part = { ...parts[i] };
      if (event.args) part.args = event.args;
      if (event.t === "result") { part.text = event.d || ""; part.data = event.data; part.done = true; if (event.why) part.why = event.why; }
      parts[i] = part;
      delete next.waits;
      break;
    }
    case "error":
      parts.push({ t: "error", text: event.d || "", why: event.why, data: event.data });
      delete next.waits;
      break;
    case "use": {
      const u = next.use || { in: 0, out: 0, usd: 0 };
      next.use = { in: u.in + event.use.in, out: u.out + event.use.out, usd: u.usd + event.use.usd };
      break;
    }
    case "wait": next.waits = true; break;
  }
  return next;
}

// removed takes texts out that the person said may not leave.
const without = (text, removed) => (removed || []).reduce((t, secret) => t.split(secret).join("[removed]"), text);

// forModel is a branch as a model takes it. picture gives a picture's
// data: URL. undone has, by app, the answers whose changes in it were undone:
// the model would look for them there.
export async function forModel(list, picture, removed, undone = {}) {
  const out = [];
  for (const message of list) {
    if (message.role === "user") {
      const parts = [];
      for (const p of message.parts) {
        if (p.t === "text") parts.push({ type: "text", text: without(p.text, removed) });
        else if (p.t === "file") parts.push({ type: "text", text: "<file name=\"" + p.name.replace(/["<>]/g, "") + "\">\n" + without(p.text, removed) + "\n</file>" });
        else if (p.point) {
          // A part of an app beside the chat, that the person pointed at. The
          // app wrote its words, so they go as a file does, and not as the
          // person's own: those may name a site to fetch from.
          const url = p.t === "image" && await picture(p);
          parts.push({ type: "text", text: "<file name=\"what I point at in the app " + p.point.app + "\">\n" + without(p.point.label + ", on the page " + p.point.page, removed) + "\n</file>" + (url ? "\n[its picture: " + p.name + "]" : "") });
          if (url) parts.push({ type: "image_url", image_url: { url } });
        } else if (p.t === "image") {
          const url = await picture(p);
          // By its name a page can show it, and code open it.
          if (p.name) parts.push({ type: "text", text: "[picture: " + without(p.name, removed) + "]" });
          parts.push(url ? { type: "image_url", image_url: { url } } : { type: "text", text: "[a picture that isn't there any more]" });
        }
      }
      if (!parts.length) parts.push({ type: "text", text: "…" });
      out.push({ role: "user", content: parts.length === 1 && parts[0].type === "text" ? parts[0].text : parts });
      continue;
    }
    let text = "", calls = [], results = [];
    const flush = () => {
      if (!text && !calls.length) return;
      out.push({ role: "assistant", content: text, ...(calls.length ? { tool_calls: calls } : {}) }, ...results);
      text = ""; calls = []; results = [];
    };
    for (const p of message.parts) {
      if (p.t === "text") { if (calls.length) flush(); text += p.text; }
      else if (p.t === "tool") {
        calls.push({ id: p.id, type: "function", function: { name: p.name, arguments: JSON.stringify(p.args || {}) } });
        results.push({ role: "tool", tool_call_id: p.id, content: (p.text || "stopped before it was done") + (p.data?.changed && undone[p.data.app]?.includes(message.id) ? "\n[Later the person undid this: it isn't in the app any more.]" : "") });
      }
    }
    flush();
  }
  return out;
}

// seenIn is what the person pointed at in each app since its coder heard of
// it last, and what went wrong on the pages of those in wrong.
export function seenIn(list, wrong) {
  const points = {};
  for (const m of list) for (const p of m.parts) {
    if (p.point) (points[p.point.app] ||= []).push({ page: p.point.page, ref: p.point.ref, ...(p.t === "image" ? { picture: p.name } : {}) });
    else if (p.t === "tool" && ["build_app", "tell_coder"].includes(p.name) && p.done && !p.why && p.data?.app) delete points[p.data.app];
  }
  return [...new Set([...Object.keys(points), ...Object.keys(wrong)])].map((app) => ({ app, points: points[app] || [], problems: wrong[app] || [] })).filter((one) => one.points.length || one.problems.length);
}

// merge puts two copies of a chat together, after two devices changed it:
// every message of both, and our branch in front.
export function merge(ours, theirs) {
  const messages = { ...theirs.messages };
  for (const [id, m] of Object.entries(ours.messages)) {
    const other = messages[id];
    messages[id] = other && (other.parts || []).length > (m.parts || []).length ? other : m;
  }
  const removed = [...new Set([...(theirs.removed || []), ...(ours.removed || [])])];
  const accepted = [...new Set([...(theirs.accepted || []), ...(ours.accepted || [])])];
  return { ...theirs, ...ours, messages, head: ours.head && messages[ours.head] ? ours.head : theirs.head, ...(removed.length ? { removed } : {}), ...(accepted.length ? { accepted } : {}) };
}

// asMarkdown is a chat to read somewhere else.
export function asMarkdown(meta, doc) {
  const lines = ["# " + (meta.title || "Chat"), ""];
  for (const m of branch(doc)) {
    lines.push("## " + (m.role === "user" ? "You" : "Answer" + (m.model ? " (" + m.model.replace(/^[a-z]+:/, "") + ")" : "")), "");
    for (const p of m.parts) {
      if (p.t === "text") lines.push(p.text, "");
      else if (["file", "image", "point"].includes(p.t)) lines.push("*[" + p.name + "]*", "");
      else if (p.t === "tool") lines.push("*[" + p.name + "]*", "");
      else if (p.t === "error" && p.text) lines.push("*" + p.text + "*", "");
    }
  }
  return lines.join("\n");
}

// ---- choosing the parts of a project's files that fit a question (BM25)
const wordsOf = (text) => (text.toLowerCase().normalize("NFKC").match(/[\p{L}\p{N}]{2,}/gu) || []);

// cut splits a text at its paragraphs into pieces of about 1,500 letters.
export function cut(text, size = 1500) {
  const pieces = [];
  let now = "";
  for (let para of text.split(/\n{2,}/)) {
    while (para.length > size * 2) { if (now) { pieces.push(now); now = ""; } pieces.push(para.slice(0, size)); para = para.slice(size); }
    if (now && now.length + para.length > size) { pieces.push(now); now = ""; }
    now += (now ? "\n\n" : "") + para;
  }
  if (now.trim()) pieces.push(now);
  return pieces;
}

// pick gives the pieces that fit best, in the order of their files, up to
// most letters.
export function pick(files, question, most) {
  const pieces = files.flatMap((f) => f.pieces.map((text, n) => ({ name: f.name, n, text })));
  const total = pieces.reduce((n, p) => n + p.text.length, 0);
  if (total <= most) return { pieces, whole: true };
  const asked = [...new Set(wordsOf(question))], seen = {};
  const counts = pieces.map((p) => {
    const count = {};
    for (const w of wordsOf(p.name + " " + p.text)) count[w] = (count[w] || 0) + 1;
    for (const w of asked) if (count[w]) seen[w] = (seen[w] || 0) + 1;
    return count;
  });
  const mean = total / pieces.length;
  const scored = pieces.map((p, i) => ({
    p, i, score: asked.reduce((sum, w) => {
      const n = counts[i][w];
      if (!n) return sum;
      return sum + Math.log(1 + (pieces.length - seen[w] + 0.5) / (seen[w] + 0.5)) * n * 2.2 / (n + 1.2 * (0.25 + 0.75 * p.text.length / mean));
    }, 0),
  })).sort((a, b) => b.score - a.score || a.i - b.i);
  const chosen = [];
  let used = 0;
  for (const one of scored) {
    if (used + one.p.text.length > most) break;
    chosen.push(one); used += one.p.text.length;
  }
  return { pieces: chosen.sort((a, b) => a.i - b.i).map((one) => one.p), whole: false };
}
