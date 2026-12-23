// CAD files for the app's pages: SolidCraft reads one once, and three.js
// shows the GLB (viewer.ts). From hi's hi-dev-3d skill; change it freely.

import { mkdir, mkdtemp, rename, rm } from "node:fs/promises";
import { extname, join } from "node:path";

export type ModelPart = {
  name: string;
  // In cubic millimetres; null for a surface, which has none.
  volume: number | null;
};

export type Model = {
  // The model's name in its folder: the hash of the file.
  id: string;
  glb: string;
  original: string;
  // The outer size in millimetres, along X, Y and Z.
  size: [number, number, number];
  volume: number | null;
  parts: ModelPart[];
  // What was left out, in words for people. Show it near the model.
  warnings: string[];
};

// ModelError's message is for the person who uploaded the file.
export class ModelError extends Error {}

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

const timeLimit = 120_000;

// One at a time: a large file takes much of the box's memory.
let last: Promise<unknown> = Promise.resolve();

export function convertModel(bytes: Uint8Array, name: string, folder: string): Promise<Model> {
  const run = last.then(() => convert(bytes, name, folder));
  last = run.catch(() => {});
  return run;
}

async function convert(bytes: Uint8Array, name: string, folder: string): Promise<Model> {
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
  const id = new Bun.CryptoHasher("sha256").update(bytes).digest("hex");
  const home = join(folder, id);
  const kept = Bun.file(join(home, "model.json"));
  if (await kept.exists()) {
    return (await kept.json()) as Model;
  }
  const cli = process.env.SOLIDCRAFT_CLI;
  if (!cli) {
    throw new ModelError(
      "3D files can't be read here yet: an admin has to turn on SolidCraft (hi server solidcraft on).",
    );
  }
  // Everything is made in a folder of its own, then moved into place, so
  // a half-made model is never found.
  await mkdir(folder, { recursive: true });
  const work = await mkdtemp(join(folder, ".new-"));
  try {
    const original = `original${kind}`;
    await Bun.write(join(work, original), bytes);
    // --allow-errors: a body that can't be measured is still shown.
    const child = Bun.spawn(
      [
        cli,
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
      { cwd: work, stdout: "ignore", stderr: "pipe", timeout: timeLimit, killSignal: "SIGKILL" },
    );
    const said = await new Response(child.stderr).text();
    await child.exited;
    if (child.signalCode) {
      throw new ModelError("This model is too large to read here. Try a smaller part of it.");
    }
    if (child.exitCode !== 0 || !(await Bun.file(join(work, "model.glb")).exists())) {
      console.error(`solidcraft: ${name}: ${said.trim()}`);
      throw new ModelError(
        "This file can't be read. It may be damaged, or only named like a 3D file. Export it again, as STEP.",
      );
    }
    const model = readReport(await Bun.file(join(work, "report.json")).json(), id, home, original);
    model.warnings = leftOut(said);
    await Bun.write(join(work, "model.json"), JSON.stringify(model));
    await rename(work, home);
    return model;
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

type Report = {
  bodies: {
    name: string;
    closed?: boolean;
    volume_mm3?: number;
    bbox?: { min: number[]; max: number[] };
  }[];
};

function readReport(report: Report, id: string, home: string, original: string): Model {
  const low = [Infinity, Infinity, Infinity];
  const high = [-Infinity, -Infinity, -Infinity];
  const parts = report.bodies.map((body) => {
    for (const axis of [0, 1, 2]) {
      low[axis] = Math.min(low[axis] ?? 0, body.bbox?.min[axis] ?? Infinity);
      high[axis] = Math.max(high[axis] ?? 0, body.bbox?.max[axis] ?? -Infinity);
    }
    return {
      name: body.name,
      volume: body.closed && body.volume_mm3 !== undefined ? body.volume_mm3 : null,
    };
  });
  if (!report.bodies.some((body) => body.bbox)) {
    throw new ModelError("There is no 3D shape in this file. Export it again, as STEP.");
  }
  const side = (axis: number) => Math.max(0, (high[axis] ?? 0) - (low[axis] ?? 0));
  // One part without a volume makes the total unknown, not smaller.
  const known = parts.length > 0 && parts.every((part) => part.volume !== null);
  return {
    id,
    glb: join(home, "model.glb"),
    original: join(home, original),
    size: [side(0), side(1), side(2)],
    volume: known ? parts.reduce((sum, part) => sum + (part.volume ?? 0), 0) : null,
    parts,
    warnings: [],
  };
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
