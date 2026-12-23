// CAD files for the app's pages: SolidCraft (solidcraft.ts) reads one once,
// and three.js shows the GLB (viewer.ts). From hi's hi-dev-3d skill; change it freely.

import { basename, extname, join } from "node:path";
import {
  hashOf,
  keepWork,
  type Measure,
  type Measured,
  ModelError,
  measureOf,
  runSolidcraft,
} from "./solidcraft";

export { ModelError };

export type Model = Measure & {
  // The model's name in its folder: the hash of the file.
  id: string;
  glb: string;
  original: string;
  // What was left out, in words for people. Show it near the model.
  warnings: string[];
};

export const modelKinds = [
  ".step",
  ".stp",
  ".iges",
  ".igs",
  ".fcstd",
  ".3dm",
  ".stl",
  ".obj",
  ".3mf",
  ".glb",
];

const nativeKinds: Record<string, string> = {
  ".sldprt": "SolidWorks",
  ".sldasm": "SolidWorks",
  ".f3d": "Fusion",
  ".f3z": "Fusion",
  ".ipt": "Inventor",
  ".iam": "Inventor",
  ".catpart": "CATIA",
  ".catproduct": "CATIA",
};

export async function convertModel(
  bytes: Uint8Array,
  name: string,
  folder: string,
): Promise<Model> {
  const kind = extname(name).toLowerCase();
  const program = nativeKinds[kind];
  if (program) {
    throw new ModelError(
      `This is a ${program} file, which only ${program} can read. Export it as STEP and upload that.`,
    );
  }
  if (!modelKinds.includes(kind)) {
    throw new ModelError(
      `This kind of file can't be shown. Upload one of: ${modelKinds.join(", ")}.`,
    );
  }
  return keepWork(folder, hashOf(bytes), async (work, home) => {
    const original = `original${kind}`;
    await Bun.write(join(work, original), bytes);
    // --allow-errors: a body that can't be measured is still shown.
    const run = await runSolidcraft(
      [
        "run",
        "--in",
        original,
        "--allow-errors",
        "--quiet",
        "--out",
        "model.glb",
        "--json-out",
        "report.json",
      ],
      { cwd: work, lane: "large", seconds: 120 },
    );
    if (run.tooLong) {
      throw new ModelError("This model is too large to read here. Try a smaller part of it.");
    }
    if (!run.ok || !(await Bun.file(join(work, "model.glb")).exists())) {
      console.error(`solidcraft: ${name}: ${run.said}`);
      throw new ModelError(
        "This file can't be read. It may be damaged, or only named like a 3D file. Export it again, as STEP.",
      );
    }
    const measure = measureOf((await Bun.file(join(work, "report.json")).json()) as Measured);
    if (!measure) {
      throw new ModelError("There is no 3D shape in this file. Export it again, as STEP.");
    }
    return {
      ...measure,
      id: basename(home),
      glb: join(home, "model.glb"),
      original: join(home, original),
      warnings: leftOut(run.said),
    };
  });
}

// leftOut reads what SolidCraft says of a file it could only partly read.
// Most of its lines are about tolerances, and nothing is missing then.
export function leftOut(said: string): string[] {
  const faces = new Set([...said.matchAll(/face (#\d+) not imported/g)].map((found) => found[1]))
    .size;
  if (faces === 0) {
    return [];
  }
  return [
    `${faces === 1 ? "1 face" : `${faces} faces`} could not be read, so the model can have small gaps.`,
  ];
}
