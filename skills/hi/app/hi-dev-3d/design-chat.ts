// People describe a part or a change in words, and a model makes it with
// SolidCraft's tools. From hi's hi-dev-3d skill; change it freely.
//
//   const chat = await DesignChat.open(folder, { from: "/data/part.step" });
//   const answer = await chat.ask("Add a 4 mm hole in the middle", { model });
//   const next = await chat.ask("Remove this", { model, at: ray });
//   await chat.undo();
//   await chat.close();
//
// A chat is one process with one design in memory, a few hundred MB, so
// only some are open at once. What it made is in its folder after each
// answer, and open() goes on from there. The folder is the only place the
// process may read or write: give each chat its own.

import { copyFile, mkdir, rm } from "node:fs/promises";
import { join } from "node:path";
import {
  type Command,
  changesOf,
  type Look,
  lookWords,
  openingsOf,
  openingWords,
  pointedAt,
  type Ray,
  type State,
  stateOf,
} from "./pointing";
import { type Measure, ModelError, runSolidcraft, solidcraft, solidcraftEnv } from "./solidcraft";

// A model gets what builds, checks, and takes pictures. The full list costs
// about 8,000 tokens in each call.
const given = new Set([
  "find_commands",
  "call_command",
  "batch",
  "inspect_design",
  "measure",
  "body_topology",
  "screenshot",
  "skill_reference",
]);

// These leave the part as it is.
const readers = new Set([
  "find_commands",
  "inspect_design",
  "measure",
  "body_topology",
  "screenshot",
  "skill_reference",
  "list_openings",
]);

const mostOpen = 3;
const openingsTool: Tool = {
  name: "list_openings",
  description:
    "Lists the openings in a body's flat faces (slots, vents, windows, pockets, holes), each with its place, its size and all its wall faces. Give all the walls of each opening to face.delete to close it; several openings can go in one call.",
  inputSchema: {
    type: "object",
    properties: { body: { type: "string", description: "The body's name" } },
    required: ["body"],
  },
};

// placeIn in pointing.ts counts on this shape, 4 to 3.
const pictureSize = { width: 800, height: 600 };

const mostSteps = 40; // calls to the model for one answer
// How often it looks at the part again after a correction.
const mostLooks = 3;
const notSeen = "Not checked in a picture: look at it yourself.";
const idleMinutes = 10;
const open = new Map<string, DesignChat>();

export type Answer = {
  text: string;
  glb: string;
  step: string;
  // null while there is nothing in the design.
  measure: Measure | null;
  // What the answer did to the part, measured, in words for people. The
  // text is what the model says it did, which can be wrong. It says too when
  // the model didn't see the result in a picture.
  changes: string[];
  // US dollars, when the models' service says it.
  cost: number;
};

// A picture for the model, as a data: address, and what it shows.
type Picture = { shows: string; url: string };

type Message = {
  role: "system" | "user" | "assistant" | "tool";
  content: string | null;
  tool_calls?: { id: string; type: "function"; function: { name: string; arguments: string } }[];
  tool_call_id?: string;
  // What the model thought before its tool calls. It needs this back, as it
  // was, to go on from there.
  reasoning_details?: unknown[];
};

type Tool = { name: string; description?: string; inputSchema: unknown };
type ToolAnswer = {
  content: { type: string; text?: string; data?: string; mimeType?: string }[];
  isError?: boolean;
};

export class DesignChat {
  private messages: Message[] = [];
  private tools: Tool[] = [];
  private busy = false;
  // Where the person looks from, during an answer.
  private look: Look | undefined;
  // Pictures for the model during an answer. They aren't kept with what was said.
  private pictures = new Map<Message, Picture[]>();
  // The part as the last answer left it.
  private state: State | undefined;
  private idle: Timer | undefined;
  private calls = new Map<
    number,
    { done: (value: unknown) => void; failed: (why: Error) => void }
  >();
  private last = 0;

  private constructor(
    private folder: string,
    private child: Bun.Subprocess<"pipe", "pipe", "ignore">,
  ) {}

  static async open(folder: string, { from }: { from?: string } = {}): Promise<DesignChat> {
    const there = open.get(folder);
    if (there) {
      return there;
    }
    if (open.size >= mostOpen) {
      const free = [...open.values()].find((chat) => !chat.busy);
      if (!free) {
        throw new ModelError("Others are designing now. Try again in a few minutes.");
      }
      await free.close();
    }
    await mkdir(folder, { recursive: true });
    const design = join(folder, "design.sc");
    if (from && !(await Bun.file(design).exists())) {
      const run = await runSolidcraft(
        ["run", "--in", from, "--allow-errors", "--quiet", "--save", design],
        { cwd: folder, lane: "large", seconds: 120 },
      );
      if (!run.ok) {
        console.error(`solidcraft: ${from}: ${run.said}`);
        throw new ModelError("This file can't be opened for a change.");
      }
    }
    const child = Bun.spawn(
      [
        solidcraft(),
        "mcp",
        "--headless",
        "--compact",
        "--param-check",
        "strict",
        "--allow-path",
        folder,
        ...((await Bun.file(design).exists()) ? ["--in", design] : []),
      ],
      {
        cwd: folder,
        // Its own place for recovery files, which its tools can open.
        env: solidcraftEnv({ XDG_DATA_HOME: join(folder, ".solidcraft") }),
        stdin: "pipe",
        stdout: "pipe",
        stderr: "ignore",
      },
    );
    const chat = new DesignChat(folder, child);
    open.set(folder, chat);
    try {
      void chat.listen();
      const hello = (await chat.request("initialize", {
        protocolVersion: "2025-06-18",
        capabilities: {},
        clientInfo: { name: "hi-app", version: "1" },
      })) as { instructions?: string };
      chat.write({ jsonrpc: "2.0", method: "notifications/initialized" });
      const { tools } = (await chat.request("tools/list", {})) as { tools: Tool[] };
      chat.tools = [...tools.filter((tool) => given.has(tool.name)), openingsTool];
      chat.messages = await chat.kept(hello.instructions ?? "");
      chat.rest();
      return chat;
    } catch (error) {
      await chat.close();
      throw error;
    }
  }

  // ask answers one message. at is where the person points: a click on the
  // model. onStep hears what it does meanwhile: show it, since an answer
  // can take a minute or more. When it fails, the part is as it was.
  async ask(
    text: string,
    {
      model,
      at,
      look,
      onStep,
    }: { model: string; at?: Ray; look?: Look; onStep?: (what: string) => void },
  ): Promise<Answer> {
    return this.alone(async () => {
      const before = this.messages.length;
      try {
        this.state ??= await stateOf(this.command);
        const state = this.state;
        const pointed = at ? await pointedAt(this.command, at, state.holes) : null;
        if (at && !pointed) {
          throw new ModelError("There is no part there. Click on the part.");
        }
        const about = [pointed, look && lookWords(look)].filter(Boolean).join("\n");
        const asked: Message = {
          role: "user",
          content: about ? `${text}\n\n[From the page] ${about}` : text,
        };
        this.messages.push(asked);
        this.look = look;
        this.pictures.set(asked, state.measure ? await this.view("before", look) : []);
        const { said, cost, now, unseen } = await this.work(model, state, look, onStep);
        this.tidy(before);
        const files = await this.keep(now);
        this.state = now;
        return { ...files, text: said, changes: [...changesOf(state, now), ...(unseen ? [notSeen] : [])], cost };
      } catch (error) {
        // Half an exchange would break the next message, and half a change
        // the part.
        this.messages.length = before;
        await this.restore().catch(() => this.close());
        throw error;
      } finally {
        // The next message has new ones, and old ones cost in each call.
        this.pictures.clear();
      }
    });
  }

  // tidy leaves of an answer only what the next one needs: not what the page
  // said to the model, nor what the model thought.
  private tidy(from: number) {
    const kept = this.messages.splice(from).filter((message, i, all) => {
      const next = all[i + 1];
      const early = message.role === "assistant" && !message.tool_calls && next !== undefined;
      return i === 0 || !(early || message.role === "user");
    });
    this.messages.push(...kept.map(({ reasoning_details: _, ...message }) => message));
  }

  // undo takes back the last answer: the part, its files, and what was
  // said. It is false when there is none.
  async undo(): Promise<boolean> {
    return this.alone(async () => {
      const last = await this.answers();
      if (last === 0) {
        return false;
      }
      const old = this.before(last);
      const design = join(this.folder, "design.sc");
      await copyFile(`${old}.json`, join(this.folder, "chat.json"));
      if (await Bun.file(`${old}.sc`).exists()) {
        await copyFile(`${old}.sc`, design);
      } else {
        await rm(design, { force: true });
      }
      await this.restore();
      this.messages.splice(1, Infinity, ...((await Bun.file(`${old}.json`).json()) as Message[]));
      this.state = await stateOf(this.command);
      await this.files(this.state);
      await rm(`${old}.json`);
      await rm(`${old}.sc`, { force: true });
      return true;
    });
  }

  // view is the picture of the part as it is, from where the person looks.
  // Only one: with a second view beside it, a model took "left" from that.
  private async view(when: "before" | "after", look?: Look): Promise<Picture[]> {
    const { failed, pictures } = await this.tool("screenshot", {
      ...pictureSize,
      grid: false,
      ...(look ? { camera: look } : { view: "iso" }),
    });
    const shows = look ? "what the person sees" : "the whole part from a corner above";
    return failed ? [] : pictures.map((url) => ({ shows: `${shows}, ${when}`, url }));
  }

  private async work(model: string, before: State, look?: Look, onStep?: (what: string) => void) {
    let cost = 0;
    // The part as it was last measured, until a tool is used again.
    let now: State | undefined;
    // Whether the model changed something since it last saw the part in a
    // picture, and how often it looked. Measuring isn't enough to tell: what
    // is moved has the same size.
    let changed = false;
    let shown = true;
    let looks = 0;
    let reminded = false;
    for (let step = 0; step < mostSteps; step++) {
      const { message, spent } = await this.think(model);
      cost += spent;
      this.messages.push(message);
      if (!message.tool_calls?.length && !message.content?.trim() && !reminded) {
        // Some models stop without a word, often in the middle of the work.
        reminded = true;
        this.messages.push({
          role: "user",
          content:
            "[From the page] Your last answer was empty. Go on with the work when it isn't finished. Then say in a few sentences what you changed, or why you couldn't.",
        });
        continue;
      }
      if (!message.tool_calls?.length) {
        now ??= await stateOf(this.command);
        const said = message.content ?? "";
        if (!now.measure || (looks === 0 && !changed)) {
          return { said, cost, now, unseen: false };
        }
        // There must be a step left for what it says after a look.
        if (!changed || looks === mostLooks || step === mostSteps - 1) {
          return { said, cost, now, unseen: changed || !shown };
        }
        // It changed the part: it looks at what it made before it answers,
        // and again at what it corrected.
        looks++;
        changed = false;
        onStep?.("look");
        const after = await this.view("after", look);
        shown = after.length > 0;
        const check: Message = {
          role: "user",
          content: `[From the page, not the person] The part after your change, in the same view. Measured: ${changesOf(before, now).join(" ")}\n${shown ? "Compare it with the pictures before" : "No picture could be taken. Compare the measurements with the part before"} and with what the person asked: the right feature, in the right place, and nothing else. A picture can't show a small error in size: go by the measurements for that. When something is wrong, correct it now. Then give the person your answer, complete, without mentioning this check.`,
        };
        this.messages.push(check);
        this.pictures.set(check, after);
        continue;
      }
      now = undefined;
      const looked: Picture[] = [];
      for (const call of message.tool_calls) {
        changed ||=
          !readers.has(call.function.name) &&
          !/"id"\s*:\s*"inspect\./.test(call.function.arguments);
        const { said, pictures } = await this.use(
          call.function.name,
          call.function.arguments,
          onStep,
        );
        this.messages.push({ role: "tool", tool_call_id: call.id, content: said });
        looked.push(...pictures.map((url) => ({ shows: "the picture you took", url })));
      }
      if (looked.length > 0) {
        // Not every model takes a picture in a tool's answer.
        const shown: Message = { role: "user", content: "[From the page] Your pictures:" };
        this.messages.push(shown);
        this.pictures.set(shown, looked);
      }
    }
    throw new ModelError(
      "I couldn't do this, so I changed nothing. Ask for less at a time, or click on the place you mean.",
    );
  }

  private async alone<T>(what: () => Promise<T>): Promise<T> {
    if (this.busy) {
      throw new ModelError("It is still working on your last message.");
    }
    this.busy = true;
    clearTimeout(this.idle);
    try {
      return await what();
    } finally {
      this.busy = false;
      if (open.has(this.folder)) {
        this.rest();
      }
    }
  }

  async close(): Promise<void> {
    clearTimeout(this.idle);
    open.delete(this.folder);
    this.child.kill();
    await this.child.exited;
  }

  // An open chat holds memory: one that nobody uses closes.
  private rest() {
    clearTimeout(this.idle);
    this.idle = setTimeout(() => void this.close(), idleMinutes * 60_000);
    this.idle.unref();
  }

  private withPictures(message: Message) {
    const pictures = this.pictures.get(message) ?? [];
    return pictures.length === 0
      ? message
      : {
          ...message,
          content: [
            { type: "text", text: message.content ?? "" },
            ...pictures.flatMap(({ shows, url }) => [
              { type: "text", text: `Picture: ${shows}.` },
              { type: "image_url", image_url: { url } },
            ]),
          ],
        };
  }

  private async think(model: string): Promise<{ message: Message; spent: number }> {
    const body = JSON.stringify({
      model,
      messages: this.messages.map((message) => this.withPictures(message)),
      tools: this.tools.map((tool) => ({
        type: "function",
        function: {
          name: tool.name,
          description: tool.description,
          parameters: tool.inputSchema,
        },
      })),
      usage: { include: true },
      // Each call sends everything again. Most services keep what they have
      // read, for a tenth of the price; some only when asked.
      cache_control: { type: "ephemeral" },
    });
    // A busy service often answers a moment later: a long answer isn't lost.
    for (const wait of [2_000, 8_000, 0]) {
      const response = await fetch(`${process.env.OPENROUTER_BASE_URL}/chat/completions`, {
        method: "POST",
        headers: {
          Authorization: `Bearer ${process.env.OPENROUTER_API_KEY}`,
          "Content-Type": "application/json",
        },
        body,
        signal: AbortSignal.timeout(300_000),
      });
      const text = await response.text();
      const answer = response.ok
        ? (JSON.parse(text) as { choices?: { message?: Message }[]; usage?: { cost?: number } })
        : null;
      const message = answer?.choices?.[0]?.message;
      if (message) {
        return {
          message: {
            role: "assistant",
            content: message.content ?? null,
            ...(message.tool_calls?.length ? { tool_calls: message.tool_calls } : {}),
            ...(message.reasoning_details ? { reasoning_details: message.reasoning_details } : {}),
          },
          spent: answer?.usage?.cost ?? 0,
        };
      }
      console.error(`design chat: ${response.status} ${text.slice(0, 500)}`);
      if (wait === 0 || (!response.ok && response.status !== 429 && response.status < 500)) {
        break;
      }
      await Bun.sleep(wait);
    }
    throw new ModelError("The model doesn't answer now. Try again in a moment.");
  }

  private async use(
    name: string,
    input: string,
    onStep?: (what: string) => void,
  ): Promise<{ said: string; pictures: string[] }> {
    const only = (said: string) => ({ said, pictures: [] });
    if (!given.has(name) && name !== openingsTool.name) {
      return only(`There is no tool ${name}.`);
    }
    let args: Record<string, unknown>;
    try {
      args = JSON.parse(input || "{}");
    } catch {
      return only("The arguments aren't JSON.");
    }
    onStep?.(typeof args.id === "string" ? args.id : name);
    try {
      if (name === openingsTool.name) {
        return only(openingWords(await openingsOf(this.command, String(args.body)), this.look));
      }
      const answer = await this.tool(name, args);
      return { said: answer.text.slice(0, 30_000), pictures: answer.pictures };
    } catch (error) {
      return only(`It failed: ${error instanceof Error ? error.message : error}`);
    }
  }

  private async tool(name: string, args: Record<string, unknown>) {
    const answer = (await this.request("tools/call", { name, arguments: args })) as ToolAnswer;
    return {
      text: answer.content.map((part) => part.text ?? "").join("\n"),
      pictures: answer.content.flatMap((part) =>
        part.type === "image" && part.data
          ? [`data:${part.mimeType ?? "image/png"};base64,${part.data}`]
          : [],
      ),
      failed: answer.isError === true,
    };
  }

  private command: Command = async (id, params) => {
    const answer = await this.tool("call_command", { id, params });
    if (answer.failed) {
      throw new Error(`${id}: ${answer.text}`);
    }
    return JSON.parse(answer.text);
  };

  // keep writes the design, its files and the conversation, after each
  // answer. What was there goes to before/, for undo.
  private async keep(now: State) {
    await mkdir(join(this.folder, "before"), { recursive: true });
    const old = this.before((await this.answers()) + 1);
    const chat = Bun.file(join(this.folder, "chat.json"));
    const design = Bun.file(join(this.folder, "design.sc"));
    if (await design.exists()) {
      await Bun.write(`${old}.sc`, design);
    }
    await Bun.write(`${old}.json`, (await chat.exists()) ? await chat.text() : "[]");
    await Bun.write(chat, JSON.stringify(this.messages.slice(1)));
    return this.files(now);
  }

  private async files({ measure }: State) {
    const files = { glb: join(this.folder, "part.glb"), step: join(this.folder, "part.step") };
    if (measure) {
      await this.command("file.save", { path: join(this.folder, "design.sc") });
      await this.command("file.export", { path: files.glb });
      await this.command("file.export", { path: files.step });
    }
    return { ...files, measure };
  }

  private before(answer: number): string {
    return join(this.folder, "before", String(answer));
  }

  // answers is how many undo can take back.
  private async answers(): Promise<number> {
    let count = 0;
    while (await Bun.file(`${this.before(count + 1)}.json`).exists()) {
      count++;
    }
    return count;
  }

  // restore puts the design back as it was kept.
  private async restore() {
    this.state = undefined;
    const design = join(this.folder, "design.sc");
    if (await Bun.file(design).exists()) {
      await this.command("doc.open", { path: design });
    } else {
      await this.command("file.new", {});
    }
  }

  private async kept(instructions: string): Promise<Message[]> {
    const file = Bun.file(join(this.folder, "chat.json"));
    const before = (await file.exists()) ? ((await file.json()) as Message[]) : [];
    const system = `${instructions}

You work in a web page, for a person who sees the part beside this chat and doesn't know SolidCraft. The page saves and exports the part after each answer: don't save, export or open files.
- When a size that matters is missing, ask, or choose one and say which.
- Change only what they ask for. A hole you weren't asked about must be the same after.
- An imported part has its shape and no history. To remove a feature of it (a hole, a rounding, a boss, a pocket), give all the feature's faces to one face.delete, which closes the gap. To change a size, use solid.offset_face or solid.press_pull. Don't fill or cover a feature with a new body.
- When the message says what the person points at, that is what "this" means. Its face names are exact: use them, and don't search for others.
- For vents, slots, windows and other openings that aren't round, call list_openings first. A round end of a slot looks like a small hole and isn't one. When it isn't clear which openings they mean, say which you took, or ask.
- Look before you change: the pictures show what the part is and what the person means. "Left", "behind" and "on top" mean in the picture of what the person sees. When a picture doesn't show the place, take one with screenshot, from another side or closer.
- Pictures show which feature and where. For names and sizes, use the tools: never measure in a picture.
- When a change is wrong or doesn't work, take it back with edit.undo before you try another.
- Before you answer, check the part by measuring it: the size, the holes, that each body is closed, that nothing overlaps.
- Answer in a few short sentences, in their language: what you made, its main sizes in millimetres, and what you checked. Say plainly what you couldn't do.
- Never say that a part is safe, strong enough, or ready to be made. A person checks that.`;
    return [{ role: "system", content: system }, ...before];
  }

  private write(message: unknown) {
    this.child.stdin.write(`${JSON.stringify(message)}\n`);
    this.child.stdin.flush();
  }

  private request(method: string, params: unknown): Promise<unknown> {
    if (!open.has(this.folder)) {
      return Promise.reject(new ModelError("This chat was closed. Open it again."));
    }
    const id = ++this.last;
    return new Promise((done, failed) => {
      const late = setTimeout(() => {
        this.calls.delete(id);
        // It is still at it, and nothing else would be answered: start again
        // from what was kept.
        void this.close();
        failed(new ModelError("That took too long, so it was stopped. Ask for less at a time."));
      }, 120_000);
      this.calls.set(id, {
        done: (value) => {
          clearTimeout(late);
          done(value);
        },
        failed: (why) => {
          clearTimeout(late);
          failed(why);
        },
      });
      this.write({ jsonrpc: "2.0", id, method, params });
    });
  }

  private async listen() {
    let rest = "";
    const decoder = new TextDecoder();
    for await (const chunk of this.child.stdout) {
      rest += decoder.decode(chunk, { stream: true });
      const lines = rest.split("\n");
      rest = lines.pop() ?? "";
      for (const line of lines.filter((one) => one.trim())) {
        const answer = JSON.parse(line) as {
          id?: number;
          result?: unknown;
          error?: { message: string };
        };
        const call = answer.id === undefined ? undefined : this.calls.get(answer.id);
        if (!call || answer.id === undefined) {
          continue;
        }
        this.calls.delete(answer.id);
        if (answer.error) {
          call.failed(new Error(answer.error.message));
        } else {
          call.done(answer.result);
        }
      }
    }
    open.delete(this.folder);
    for (const call of this.calls.values()) {
      call.failed(new ModelError("The design program stopped. Send your message again."));
    }
    this.calls.clear();
  }
}
