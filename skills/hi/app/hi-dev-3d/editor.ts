// SolidCraft's editor in the page, for people who change a part by hand.
// hi serves it on the app's own address (/__hi/cad/). From hi's hi-dev-3d
// skill; change it freely.
//
//   const editor = await openEditor(element, text, "Bracket");
//   await editor.save((text) => post("/api/parts/7", text));
//   editor.close();

const address = "/__hi/cad/";
const slowest = 180_000; // the first visit downloads about 100 MB

export type Editor = {
  // Gives send the design as text. It counts as saved when send is done:
  // send throws when the server didn't take it.
  save: (send: (text: string) => Promise<void>) => Promise<void>;
  // Whether something changed since it was opened or saved.
  changed: () => Promise<boolean>;
  close: () => void;
};

type Program = {
  request: (method: string, params?: unknown) => Promise<unknown>;
};

export async function openEditor(
  element: HTMLElement,
  design: string,
  name: string,
): Promise<Editor> {
  // A frame says nothing when its page isn't there.
  const there = await fetch(`${address}build.json`).catch(() => null);
  if (!there?.ok) {
    throw new Error("The editor isn't here. An admin turns it on with SolidCraft.");
  }
  const frame = document.createElement("iframe");
  frame.title = "SolidCraft";
  frame.src = `${address}?embed=editor`;
  frame.allow = "clipboard-read; clipboard-write; fullscreen";
  frame.style.cssText = "border: 0; width: 100%; height: 100%; display: block";
  element.append(frame);
  // Asks before the page goes away with changes in it. A page can't wait
  // for an answer then, so it is asked for all along.
  let changes = false;
  const leaving = (event: BeforeUnloadEvent) => {
    if (changes) {
      event.preventDefault();
    }
  };
  let watch: ReturnType<typeof setInterval> | undefined;
  const close = () => {
    clearInterval(watch);
    window.removeEventListener("beforeunload", leaving);
    frame.remove();
  };
  try {
    const program = await started(frame);
    await program.request("document.import", { text: design, name });
    // What was just opened is what the server has.
    const { revision } = (await program.request("document.export")) as { revision: number };
    await program.request("document.saved", { revision });
    const changed = async () => {
      const now = (await program.request("document.inspect")) as { dirty?: boolean };
      changes = now.dirty === true;
      return changes;
    };
    watch = setInterval(() => void changed().catch(() => {}), 3000);
    window.addEventListener("beforeunload", leaving);
    return {
      save: async (send) => {
        const now = (await program.request("document.export")) as {
          text: string;
          revision: number;
        };
        await send(now.text);
        // Changes made while it was sent are newer than this revision, and
        // stay unsaved.
        await program.request("document.saved", { revision: now.revision });
        await changed();
      },
      changed,
      close,
    };
  } catch (error) {
    close();
    throw error;
  }
}

// started waits for the program in the frame. It shows its own progress.
async function started(frame: HTMLIFrameElement): Promise<Program> {
  const until = Date.now() + slowest;
  while (Date.now() < until) {
    const { solidcraft } = (frame.contentWindow ?? {}) as { solidcraft?: Program };
    if (solidcraft) {
      return solidcraft;
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error("The editor didn't start. Load the page again.");
}
