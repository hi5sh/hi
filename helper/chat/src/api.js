// The chat's server, asked from the page.
export class Refused extends Error {
  constructor(status, body) {
    super((body && body.error) || "The chat answered " + status + ".");
    this.status = status;
    this.body = body || {};
  }
}
export class Offline extends Error {
  constructor() { super("Chat can't be reached. Check your network, or VPN."); }
}

let onSession = () => {};
// whenEnded is told when the server says this browser isn't signed in.
export const whenEnded = (tell) => { onSession = tell; };

// Every request says whose page this is: when another tab signed in as
// someone else meanwhile, the server refuses it.
let person = "";
export const pageOf = (id) => { person = id || ""; };

export async function ask(path, options = {}) {
  let answer;
  try {
    answer = await fetch(path, { credentials: "same-origin", cache: "no-store", redirect: "error", ...options, headers: { ...options.headers, ...(person ? { "Hi-Chat-Person": person } : {}) } });
  } catch (e) {
    if (e.name === "AbortError") throw e;
    throw new Offline();
  }
  if (!answer.ok) {
    let body = null;
    try { body = await answer.json(); } catch { /* a proxy's own page */ }
    if (answer.status === 401) onSession();
    throw new Refused(answer.status, body);
  }
  return answer;
}
export const get = async (path) => (await ask(path)).json();
export const post = async (path, body = {}, method = "POST") => (await ask(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })).json();

// follow reads an answer's events, and goes on where it was after the
// connection broke.
export async function follow(run, tell, stopped) {
  let from = 0;
  for (let tries = 0; ; ) {
    try {
      const answer = await ask("/api/runs/" + run + "?from=" + from);
      const reader = answer.body.pipeThrough(new TextDecoderStream()).getReader();
      let rest = "";
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        rest += value;
        let end;
        while ((end = rest.indexOf("\n\n")) >= 0) {
          const block = rest.slice(0, end);
          rest = rest.slice(end + 2);
          const data = block.split("\n").find((line) => line.startsWith("data: "));
          if (!data) continue;
          from++; tries = 0;
          const event = JSON.parse(data.slice(6));
          tell(event);
          if (event.t === "done") { reader.cancel().catch(() => {}); return; }
        }
      }
    } catch (e) {
      if (e instanceof Refused) throw e;
    }
    if (stopped && stopped()) return;
    if (++tries > 40) throw new Offline();
    await new Promise((go) => setTimeout(go, Math.min(300 * tries, 5000)));
  }
}
