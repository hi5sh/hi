// What the page knows of the chat's apps: what the server says of them, and
// what an app's own page beside the chat tells.
import { useEffect } from "react";
import { get, post, Refused } from "./api.js";
import { refreshUse, set, state, tried, useChat } from "./store.js";

export const refreshApps = tried(async () => {
  const got = await get("/api/apps");
  set({ apps: got.apps, coders: got.coders, firstCoder: got.first, appLimits: { most: got.most, minutes: got.minutes, ai: got.ai }, mayApps: got.may });
});
export const leaving = (app) => ["approved", "moving"].includes(app?.promote?.state), moved = (app) => app?.promote?.state === "moved";
const watched = new Map(), asked = new Map();
export const keep = (view) => {
  // A limit was told of since: its box comes with what was used (Notices in
  // thread.jsx).
  if (view.told && !state.use?.notices?.some((n) => n.app === view.id && n.at === view.told)) refreshUse();
  return set((s) => ({ appViews: { ...s.appViews, [view.id]: view }, apps: s.apps.some((a) => a.id === view.id) ? s.apps.map((a) => a.id === view.id ? view : a) : view.gone ? s.apps : [view, ...s.apps] }));
};
async function look(id) {
  asked.set(id, Date.now());
  try { keep(await get("/api/apps/" + id)); } catch (e) {
    if (e instanceof Refused && e.status === 404) set((s) => ({ appViews: { ...s.appViews, [id]: { id, gone: true } }, apps: s.apps.filter((a) => a.id !== id) }));
  }
}
// lookSoon is for when the chat's model changed something in one: often it
// does ten things in a row.
const soon = {};
export const lookSoon = (id) => { clearTimeout(soon[id]); soon[id] = setTimeout(() => look(id), 400); };
// One that is being built is looked at every two seconds, others now and
// then.
setInterval(() => {
  if (state.phase !== "open" || document.visibilityState !== "visible") return;
  for (const id of watched.keys()) if (Date.now() - (asked.get(id) || 0) > (state.appViews[id]?.going || leaving(state.appViews[id]) ? 1900 : 20000)) look(id);
}, 1000);
setInterval(() => { if (state.phase === "open" && document.visibilityState === "visible" && state.apps.some((a) => a.going && !watched.has(a.id))) refreshApps(); }, 10000);
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") for (const id of watched.keys()) look(id); });
export function useApp(id) {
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
export const tell = async (id, what, body = {}) => { const view = await post("/api/apps/" + id + "/" + what, body); keep(view); return view; };
// checked asks once more when the org's rules found something.
export async function checked(send) {
  try { return await send(false); } catch (e) {
    if (!(e instanceof Refused && e.status === 422 && e.body.found)) throw e;
    if (e.body.stops) throw new Error("This has " + e.body.found.map((f) => f.what).join(", ") + " in it, which may not leave the org. Ask for the brief without it.");
    return new Promise((done, no) => set({ dialog: { what: "app-found", found: e.body.found, go: () => send(true).then(done, no), stop: () => done(undefined) } }));
  }
}
export const askFor = tried((id, text, seen) => checked((accept) => tell(id, "ask", { text, accept, ...(seen ? { seen } : {}) })));

// ---- what waits for the person
//
// needs are what comes up by itself in front of the page (needs.jsx), one
// after the other. ids name what is asked: what was put off before doesn't
// come up again, and what is new does.
export function needs(s) {
  const list = [];
  for (const app of s.apps) {
    if (app.gone || leaving(app) || moved(app)) continue;
    if (app.wants?.length) list.push({ what: "sites", app, ids: app.wants.map((w) => "site " + app.id + " " + w.site + " " + (w.at || "")) });
    if (app.ai?.asked) list.push({ what: "ai", app, ids: ["ai " + app.id + " " + (app.ai.at || "")] });
    if (app.build?.state === "asks") list.push({ what: "asks", app, ids: ["asks " + app.id + " " + app.build.n] });
  }
  const { offer } = s;
  if (offer && s.view === "chat" && s.current === offer.chat && s.mayApps && s.coders.length && !s.apps.some((a) => a.id === offer.show.app)) list.push({ what: "build", show: offer.show, ids: ["build " + offer.show.app] });
  for (const wish of s.wishes || []) list.push({ what: "wish", wish, ids: ["wish " + wish.id] });
  return list.filter((need) => need.ids.some((id) => !s.later.includes(id)));
}
const laterKey = "hi-chat-later";
try { const kept = JSON.parse(localStorage.getItem(laterKey)); if (Array.isArray(kept)) set({ later: kept }); } catch { /* it asks again */ }
export function putOff({ ids }) {
  set((s) => ({ later: [...new Set([...s.later, ...ids])].slice(-300) }));
  try { localStorage.setItem(laterKey, JSON.stringify(state.later)); } catch { /* it asks again when the page is loaded */ }
}

// ---- what the app's page beside the chat tells (chat_apps_point.go)
//
// All of it is made by code nobody has read: each thing is cut to size here,
// and shown as text.
const words = (v, most) => typeof v === "string" ? v.slice(0, most) : "";
const pathOf = (url) => { try { const at = new URL(url); return (at.pathname + at.search + at.hash).slice(0, 300); } catch { return "/"; } };
// wrong keeps what went wrong on the pages of an app, each thing once.
export function wrong(id, list) {
  if (!Array.isArray(list)) return;
  const all = new Map((state.appWrong[id] || []).map((one) => [one.kind + one.text + one.page, one]));
  for (const got of list.slice(0, 20)) {
    const one = { kind: words(got?.kind, 20), text: words(got?.text, 1200), where: words(got?.where, 300), page: words(got?.page, 300), n: Math.min(9999, Math.round(Number(got?.n)) || 1) };
    if (one.text) all.set(one.kind + one.text + one.page, one);
  }
  set((s) => ({ appWrong: { ...s.appWrong, [id]: [...all.values()].slice(-20) } }));
}
export const rightAgain = (id) => set((s) => ({ appWrong: { ...s.appWrong, [id]: [] } }));

const kinds = { button: "Button", a: "Link", input: "Field", select: "Field", textarea: "Field", img: "Picture", svg: "Picture", h1: "Heading", h2: "Heading", h3: "Heading", tr: "Row", td: "Cell", th: "Cell", li: "Line", p: "Text", form: "Form", table: "Table" };
// pointed puts a part of an app in the box to write in, like a file: its
// picture comes a moment later, or never.
const pictures = new Map();
export function pointed(app, data) {
  const ref = data.ref;
  if (!ref || typeof ref !== "object" || JSON.stringify(ref).length > 40000) return;
  const text = words(ref.text, 200).replace(/\s+/g, " ").trim() || words(ref.landmarks?.label, 200), kind = kinds[words(ref.tag, 30).toLowerCase()] || "Part";
  const label = kind + (text ? " “" + (text.length > 32 ? text.slice(0, 30).trim() + "…" : text) + "”" : "");
  const file = new File([], "pointed-" + crypto.randomUUID().slice(0, 8) + ".png", { type: "image/png" });
  file.point = { app: app.id, name: app.name, page: pathOf(data.url), label, ref };
  file.picture = new Promise((done) => { pictures.set(app.id + data.id, done); setTimeout(() => done(""), 9000); });
  set((s) => ({ pointed: [...s.pointed, file] }));
  return file.picture;
}
export function pictured(app, data) {
  const done = pictures.get(app.id + data.id);
  pictures.delete(app.id + data.id);
  done?.(typeof data.image === "string" && /^data:image\/(png|jpeg);base64,/.test(data.image) && data.image.length < 12e6 ? data.image : "");
}
