// Runs SolidCraft for the other files here. From hi's hi-dev-3d skill;
// change it freely.

import { mkdir, mkdtemp, rename, rm } from "node:fs/promises";
import { join } from "node:path";

// ModelError's message is for the person who uses the app.
export class ModelError extends Error {}

export type Command = { command: string; params: Record<string, unknown> };

export type Run = {
  // What it said: warnings, or why it failed.
  said: string;
  ok: boolean;
  tooLong: boolean;
};

// A large file takes gigabytes, so those are read one at a time. Parts the
// app makes are small, and don't wait behind one.
const lanes = { large: 1, small: 2 };
const busy = { large: 0, small: 0 };
const waiting: Record<keyof typeof lanes, (() => void)[]> = { large: [], small: [] };

export function solidcraft(): string {
  const program = process.env.SOLIDCRAFT_CLI;
  if (!program) {
    throw new ModelError(
      "3D files can't be read here yet: an admin has to turn on SolidCraft (hi server solidcraft on).",
    );
  }
  return program;
}

// It reads files that people upload, so it gets none of the app's keys.
export function solidcraftEnv(more: Record<string, string> = {}): Record<string, string> {
  const { HOME = "/tmp", PATH = "" } = process.env;
  return { HOME, PATH, SOLIDCRAFT_NO_DOWNLOAD: "1", ...more };
}

export async function runSolidcraft(
  args: string[],
  { cwd, lane, seconds }: { cwd: string; lane: keyof typeof lanes; seconds: number },
): Promise<Run> {
  const program = solidcraft();
  while (busy[lane] >= lanes[lane]) {
    await new Promise<void>((resolve) => waiting[lane].push(resolve));
  }
  busy[lane]++;
  try {
    const child = Bun.spawn([program, ...args], {
      cwd,
      env: solidcraftEnv(),
      stdout: "ignore",
      stderr: "pipe",
      timeout: seconds * 1000,
      killSignal: "SIGKILL",
    });
    const said = (await new Response(child.stderr).text()).trim();
    await child.exited;
    return { said, ok: child.exitCode === 0, tooLong: child.signalCode !== null };
  } finally {
    busy[lane]--;
    waiting[lane].shift()?.();
  }
}

// runDesign runs SolidCraft on a file that can have something wrong in it,
// and makes what it can. SolidCraft names a step that doesn't work only
// when it may refuse the file for it, so that is asked first.
export async function runDesign(
  args: string[],
  options: Parameters<typeof runSolidcraft>[1],
): Promise<Run & { broken: string[] }> {
  const run = await runSolidcraft(args, options);
  if (run.ok || run.tooLong) {
    return { ...run, broken: [] };
  }
  const [, steps = ""] = run.said.split(/timeline feature\(s\) failed.*\n/);
  const broken = [...steps.matchAll(/^ {2}(\S.*)$/gm)].map((step) => step[1] ?? "");
  return { ...(await runSolidcraft([...args, "--allow-errors"], options)), broken };
}

// keepWork makes files in a folder of their own and moves it into place
// when they are all there, so nothing half-made is found. What someone else
// made meanwhile stays: it came from the same input.
export async function keepWork<T>(
  folder: string,
  id: string,
  make: (work: string, home: string) => Promise<T>,
): Promise<T> {
  const home = join(folder, id);
  const kept = Bun.file(join(home, "model.json"));
  if (await kept.exists()) {
    return (await kept.json()) as T;
  }
  await mkdir(folder, { recursive: true });
  const work = await mkdtemp(join(folder, ".new-"));
  try {
    const made = await make(work, home);
    await Bun.write(join(work, "model.json"), JSON.stringify(made));
    await rename(work, home).catch(async (error) => {
      if (!(await kept.exists())) {
        throw error;
      }
    });
    return made;
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

export function hashOf(...what: (string | Uint8Array)[]): string {
  const hash = new Bun.CryptoHasher("sha256");
  for (const one of what) {
    hash.update(one);
  }
  return hash.digest("hex");
}

export type Measured = {
  bodies: {
    name: string;
    closed?: boolean;
    volume_mm3?: number;
    area_mm2?: number;
    bbox?: { min: number[]; max: number[] };
  }[];
};

export type Measure = {
  // The outer size in millimetres, along X, Y and Z.
  size: [number, number, number];
  // In cubic millimetres; null when a part is only a surface, or can't be
  // measured: a total without it would be wrong.
  volume: number | null;
  parts: { name: string; volume: number | null; area: number | null }[];
};

export function measureOf(measured: Measured): Measure | null {
  const boxes = measured.bodies.flatMap((body) => body.bbox ?? []);
  if (boxes.length === 0) {
    return null;
  }
  const side = (axis: number) =>
    Math.max(...boxes.map((box) => box.max[axis] ?? 0)) -
    Math.min(...boxes.map((box) => box.min[axis] ?? 0));
  const parts = measured.bodies.map((body) => ({
    name: body.name,
    volume: body.closed && body.volume_mm3 !== undefined ? body.volume_mm3 : null,
    area: body.area_mm2 ?? null,
  }));
  return {
    size: [side(0), side(1), side(2)],
    volume: parts.reduce<number | null>(
      (sum, part) => (sum === null || part.volume === null ? null : sum + part.volume),
      0,
    ),
    parts,
  };
}
