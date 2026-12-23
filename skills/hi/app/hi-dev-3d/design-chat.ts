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
import { type Command, changesOf, pointedAt, type Ray, type State, stateOf } from "./pointing";
import { type Measure, ModelError, runSolidcraft, solidcraft, solidcraftEnv } from "./solidcraft";

// A model gets what builds and checks, and no pictures: the page shows the
// part. The full list costs about 8,000 tokens in each call.
const given = new Set([
  "find_commands",
  "call_command",
  "batch",
  "inspect_design",
  "measure",
  "body_topology",
  "skill_reference",
]);

const mostOpen = 3;
const mostSteps = 40; // calls to the model for one answer
const idleMinutes = 10;
const open = new Map<string, DesignChat>();

export type Answer = {
  text: string;
  glb: string;
  step: string;
  // null while there is nothing in the design.
  measure: Measure | null;
  // What the answer did to the part, measured, in words for people. The
  // text is what the model says it did, which can be wrong.
  changes: string[];
  // US dollars, when the models' service says it.
  cost: number;
};

type Message = {
  role: "system" | "user" | "assistant" | "tool";
  content: string | null;
  tool_calls?: { id: string; type: "function"; function: { name: string; arguments: string } }[];
  tool_call_id?: string;
};

type Tool = { name: string; description?: string; inputSchema: unknown };
type ToolAnswer = { content: { type: string; text?: string }[]; isError?: boolean };

export class DesignChat {
  private messages: Message[] = [];
  private tools: Tool[] = [];
  private busy = false;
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
      chat.tools = tools.filter((tool) => given.has(tool.name));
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
    { model, at, onStep }: { model: string; at?: Ray; onStep?: (what: string) => void },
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
        this.messages.push({ role: "user", content: pointed ? `${text}\n\n${pointed}` : text });
        const { said, cost } = await this.work(model, onStep);
        const now = await stateOf(this.command);
        const files = await this.keep(now);
        this.state = now;
        return { ...files, text: said, changes: changesOf(state, now), cost };
      } catch (error) {
        // Half an exchange would break the next message, and half a change
        // the part.
        this.messages.length = before;
        await this.restore().catch(() => this.close());
        throw error;
      }
    });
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

  private async work(model: string, onStep?: (what: string) => void) {
    let cost = 0;
    for (let step = 0; step < mostSteps; step++) {
      const { message, spent } = await this.think(model);
      cost += spent;
      this.messages.push(message);
      if (!message.tool_calls?.length) {
        return { said: message.content ?? "", cost };
      }
      for (const call of message.tool_calls) {
        const said = await this.use(call.function.name, call.function.arguments, onStep);
        this.messages.push({ role: "tool", tool_call_id: call.id, content: said });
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

  private async think(model: string): Promise<{ message: Message; spent: number }> {
    const response = await fetch(`${process.env.OPENROUTER_BASE_URL}/chat/completions`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${process.env.OPENROUTER_API_KEY}`,
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        model,
        messages: this.messages,
        tools: this.tools.map((tool) => ({
          type: "function",
          function: {
            name: tool.name,
            description: tool.description,
            parameters: tool.inputSchema,
          },
        })),
        usage: { include: true },
      }),
      signal: AbortSignal.timeout(300_000),
    });
    if (!response.ok) {
      console.error(`design chat: ${response.status} ${(await response.text()).slice(0, 500)}`);
      throw new ModelError("The model doesn't answer now. Try again in a moment.");
    }
    const answer = (await response.json()) as {
      choices?: { message: Message }[];
      usage?: { cost?: number };
    };
    const message = answer.choices?.[0]?.message;
    if (!message) {
      throw new ModelError("The model doesn't answer now. Try again in a moment.");
    }
    return {
      message: {
        role: "assistant",
        content: message.content ?? null,
        ...(message.tool_calls?.length ? { tool_calls: message.tool_calls } : {}),
      },
      spent: answer.usage?.cost ?? 0,
    };
  }

  private async use(name: string, input: string, onStep?: (what: string) => void) {
    if (!given.has(name)) {
      return `There is no tool ${name}.`;
    }
    let args: Record<string, unknown>;
    try {
      args = JSON.parse(input || "{}");
    } catch {
      return "The arguments aren't JSON.";
    }
    onStep?.(typeof args.id === "string" ? args.id : name);
    try {
      const answer = await this.tool(name, args);
      return answer.text.slice(0, 30_000);
    } catch (error) {
      return `It failed: ${error instanceof Error ? error.message : error}`;
    }
  }

  private async tool(name: string, args: Record<string, unknown>) {
    const answer = (await this.request("tools/call", { name, arguments: args })) as ToolAnswer;
    return {
      text: answer.content.map((part) => part.text ?? "").join("\n"),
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
