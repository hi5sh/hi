// Models that people edit by hand in the page, on the server: editor.ts
// shows SolidCraft's editor, and takes and gives a design as text. From
// hi's hi-dev-3d skill; change it freely.

import { basename, join } from "node:path";
import {
  hashOf,
  keepWork,
  type Measure,
  type Measured,
  ModelError,
  measureOf,
  runDesign,
  runSolidcraft,
} from "./solidcraft";

// The editor takes 16 MB at most, as a string inside JSON.
const mostText = 16 * 1024 * 1024 - 1024;
const fits = (text: string) => Buffer.byteLength(JSON.stringify(text)) <= mostText;

const tooLarge =
  "This model is too large to edit in the browser. Edit it on a computer, and upload the new STEP file.";

// designText turns a STEP file, or a design (.sc), into the text the editor
// opens. A STEP file has its shape and no history: people change it with
// new steps.
export async function designText(original: string, folder: string): Promise<string> {
  const id = `text-${hashOf(await Bun.file(original).bytes())}`;
  const { design } = await keepWork(folder, id, async (work, home) => {
    const run = await runSolidcraft(
      ["run", "--in", original, "--allow-errors", "--quiet", "--save", "design.json"],
      { cwd: work, lane: "large", seconds: 120 },
    );
    if (run.tooLong) {
      throw new ModelError(tooLarge);
    }
    if (!run.ok) {
      console.error(`solidcraft: ${original}: ${run.said}`);
      throw new ModelError("This file can't be opened in the editor.");
    }
    return { design: join(home, "design.json") };
  });
  const text = JSON.stringify(await Bun.file(design).json());
  if (!fits(text)) {
    throw new ModelError(tooLarge);
  }
  return text;
}

export type Saved = Measure & {
  id: string;
  // The text for the editor, with the history: keep it, and open this one
  // next time.
  design: string;
  glb: string;
  step: string;
  // What doesn't work in the design, in words for people. The files show
  // the rest of it.
  warnings: string[];
};

// saveDesign makes the files of what the editor gave. Each save is a new
// folder, so the one before stays: the app keeps which is the newest.
export async function saveDesign(text: string, folder: string): Promise<Saved> {
  checkDesign(text);
  return keepWork(folder, hashOf(text), async (work, home) => {
    await Bun.write(join(work, "design.json"), text);
    const run = await runDesign(
      [
        "run",
        "--in",
        "design.json",
        "--quiet",
        "--out",
        "part.glb",
        "--out",
        "part.step",
        "--json-out",
        "report.json",
      ],
      { cwd: work, lane: "large", seconds: 120 },
    );
    if (run.tooLong) {
      throw new ModelError("This took too long to save. Make the change smaller.");
    }
    const report = Bun.file(join(work, "report.json"));
    const measure = (await report.exists()) ? measureOf((await report.json()) as Measured) : null;
    if (!run.ok || !measure) {
      console.error(`solidcraft: saving a design: ${run.said}`);
      throw new ModelError("There is nothing to save: the design has no part.");
    }
    return {
      ...measure,
      id: basename(home),
      design: join(home, "design.json"),
      glb: join(home, "part.glb"),
      step: join(home, "part.step"),
      warnings: run.broken.map(
        (step) => `A step of the design doesn't work, and is left out: ${step}.`,
      ),
    };
  });
}

// The text comes from a browser, so it can be anything. A design can link
// other files by their path, and SolidCraft reads those: one that names
// another person's file must not get in.
function checkDesign(text: string) {
  if (!fits(text)) {
    throw new ModelError(tooLarge);
  }
  let design: unknown;
  try {
    design = JSON.parse(text);
  } catch {
    throw new ModelError("This isn't a design from the editor.");
  }
  const { format, links } = (design ?? {}) as { format?: unknown; links?: unknown };
  if (typeof format !== "string" || !format.startsWith("solidcraft/")) {
    throw new ModelError("This isn't a design from the editor.");
  }
  if (links && Object.keys(links).length > 0) {
    throw new ModelError(
      "This design uses other design files, which can't be saved here. Break the links first.",
    );
  }
}
