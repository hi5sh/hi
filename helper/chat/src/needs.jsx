// What waits for the person comes up by itself in front of the page, so that
// nobody misses it: an app that asks to reach a site
// or to use AI models, a question of its coder, an
// app to build, and what another program asks for. One at a time. Later puts it
// off: it stays on the app's card, and doesn't come up again.
import React, { useRef, useState } from "react";
import { needs, putOff, tell } from "./appdata.js";
import { AskAI, OfferIn, Question, Wants } from "./apps.jsx";
import { WishButtons } from "./doors.jsx";
import { finished, set, useChat } from "./store.js";
import { Button, Dialog } from "./ui.jsx";

// An app that an answer proposes comes up once, when the answer is there. In an
// older chat it is on its card.
finished.add((chat, message) => {
  const show = message.parts.findLast((p) => p.t === "tool" && p.name === "build_app" && p.done && !p.why && p.data?.new)?.data;
  if (show) set({ offer: { chat, show } });
});

export function Needs() {
  const need = needs(useChat())[0];
  if (!need) return null;
  const later = () => putOff(need), { what, app, show, wish } = need;
  if (what === "sites") return <Sites key={"sites " + app.id} app={app} ids={need.ids} later={later} />;
  if (what === "ai") return <Dialog key={need.ids[0]} title={app.name + " asks to use AI models"} voice={need.ids[0]} firm onClose={later}><AskAI app={app} later={later} /></Dialog>;
  if (what === "asks") return <Dialog key={need.ids[0]} title={"The coder of " + app.name + " asks"} voice={need.ids[0]} firm onClose={later}><Question app={app} build={app.build} /><div className="row end"><Button onClick={later}>Later</Button></div></Dialog>;
  if (what === "build") return <Dialog key={need.ids[0]} title={"Build " + show.name + "?"} voice={need.ids[0]} firm onClose={later}><OfferIn show={show} later={later} /></Dialog>;
  return <Dialog key={need.ids[0]} title={wish.from + " asks you"} voice={need.ids[0]} firm onClose={later}><p>It asks you to {wish.words}.</p><WishButtons wish={wish}><Button onClick={later}>Later</Button></WishButtons></Dialog>;
}

function Sites({ app, ids, later }) {
  const [why, setWhy] = useState(""), { wants } = app, all = wants.length > 1 && !wants.some((w) => w.warn);
  // One more site is another question. One less isn't: that was answered.
  const known = useRef({ ids: [], n: 0 }).current;
  if (ids.some((id) => !known.ids.includes(id))) { known.ids = ids; known.n++; }
  const answer = async (site, allow) => { setWhy(""); try { await tell(app.id, "site", { site, allow }); return true; } catch (e) { setWhy(e.message); return false; } };
  return <Dialog title={app.name + " asks to reach " + (wants.length > 1 ? wants.length + " sites" : "a site")} voice={"sites " + app.id + " " + known.n} firm onClose={later}>
    <Wants app={app} answer={answer} />
    <ul className="plain quiet small"><li>The app reaches only the sites that you allow.</li><li>What you put in can go there.</li><li>You change it later in the app's menu, under Allowed sites.</li></ul>
    {why && <p className="problem" role="alert">{why}</p>}
    <div className="row end"><Button onClick={later}>Later</Button>{all && <Button kind="main" onClick={async () => { for (const { site } of wants) if (!await answer(site, true)) return; }}>Allow all {wants.length}</Button>}</div></Dialog>;
}
