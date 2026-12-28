// What goes wrong on the page of an app in the chat, told to the chat's
// page beside it (chat_apps_point.go): errors, calls that failed, and what
// the page's policy stopped. hi puts this first in the page, and only in
// the chat's frame, so it also sees what the page does while it loads.
// CHAT is the chat's own address: nobody else is told.
const list = [];
let soon = 0;
const tell = () => { soon = 0; window.parent.postMessage({ hi: "problems", list }, CHAT); };
const cut = (text, most) => { text = String(text ?? "").trim(); return text.length > most ? text.slice(0, most) + "…" : text; };
function note(kind, text, where = "", at = "") {
  text = cut(text, 1200);
  if (!text) return;
  const same = list.find((one) => one.kind === kind && one.text === text);
  if (same) same.n++;
  else if (list.length < 20) list.push({ kind, text, where: cut(where, 300), page: cut(location.pathname + location.search + location.hash, 300), n: 1, ...(at ? { at } : {}) });
  soon ||= setTimeout(tell, 200);
}
const words = (error) => {
  if (!(error instanceof Error)) { try { return typeof error === "object" ? JSON.stringify(error) : String(error); } catch { return String(error); } }
  // Chrome's stack starts with the message, the others' doesn't.
  const stack = String(error.stack || ""), said = error.name + ": " + error.message;
  return stack.includes(error.message) ? stack : said + "\n" + stack;
};
// unless waits for the word that the page's policy stopped this address: then
// that is the one thing to say.
const unless = (url, say) => setTimeout(() => { let at; try { at = new URL(url, location.href).href; } catch { at = String(url); } if (!list.some((one) => one.kind === "stopped" && at.startsWith(one.at))) say(); }, 150);
const path = (url) => { try { const at = new URL(url, location.href); return at.origin === location.origin ? at.pathname + at.search : at.href; } catch { return String(url); } };

addEventListener("error", (event) => {
  const at = event.target;
  if (at && at !== window && at.tagName) { const url = at.currentSrc || at.src || at.href || ""; unless(url, () => note("load", "<" + at.tagName.toLowerCase() + "> didn't load " + path(url))); }
  else note("error", event.error ? words(event.error) : event.message, event.filename ? path(event.filename) + ":" + event.lineno : "");
}, true);
addEventListener("unhandledrejection", (event) => note("error", words(event.reason)));
document.addEventListener("securitypolicyviolation", (event) => {
  if (event.disposition === "enforce") note("stopped", "The page may not reach " + (event.blockedURI || "this") + " (" + event.effectiveDirective + ")", event.sourceFile ? path(event.sourceFile) + ":" + event.lineNumber : "", /^(https?|wss?):/.test(event.blockedURI) ? event.blockedURI : "");
});
const said = console.error;
console.error = function (...args) { note("error", args.map(words).join(" ")); return said.apply(this, args); };
const asks = window.fetch;
window.fetch = async function (what, how) {
  const call = (how?.method || what?.method || "GET").toUpperCase() + " " + path(what?.url || what);
  try {
    const answer = await asks.apply(this, arguments);
    if (answer.status >= 500 || answer.status === 404) note("call", call + " answered " + answer.status);
    return answer;
  } catch (error) {
    if (error?.name !== "AbortError") unless(what?.url || what, () => note("call", call + " failed: " + error?.message));
    throw error;
  }
};
addEventListener("message", (event) => { if (event.source === window.parent && event.origin === CHAT && event.data?.hi === "hello") tell(); });
