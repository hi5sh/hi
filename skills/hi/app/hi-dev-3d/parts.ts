// Parts that the app makes in sizes people choose, and changes to a model
// they have. From hi's hi-dev-3d skill; change it freely.
//
// A design is a script of SolidCraft commands that names its sizes. It is
// built once; each part then changes the sizes of the built design, so an
// edge that was rounded is still the right one at another size.

import { basename, join } from "node:path";
import {
  type Command,
  hashOf,
  keepWork,
  type Measure,
  type Measured,
  ModelError,
  measureOf,
  runDesign,
  runSolidcraft,
} from "./solidcraft";

export type Size = {
  // As the script's parameters.add names it.
  name: string;
  // For people: "Width".
  label: string;
  unit: "mm" | "deg" | "";
  min: number;
  max: number;
  start: number;
  whole?: boolean; // a count
};

export type Sizes = Record<string, number>;

export type Design = {
  // Without parameters.add: makePart writes those, from sizes.
  script: Command[];
  sizes: Size[];
  // The thinnest wall that may be, in millimetres.
  thinnest: number;
  // What the part must be at these sizes, worked out by hand and not with
  // SolidCraft: makePart compares it with what was made.
  expect: (sizes: Sizes) => {
    size: [number, number, number];
    bodies: number;
    holes: number;
  };
  // What fits together only at some sizes, in words for people, or null.
  refuse?: (sizes: Sizes) => string | null;
};

export type Files = { glb: string; step: string; stl: string };

export type Hole = { diameter: number; depth: number; through: boolean; count: number };

export type Part = Measure &
  Files & {
    id: string;
    holes: Hole[];
    // The thinnest wall found, in millimetres; null when none was measured.
    wall: number | null;
    // What is wrong with it, in words for people. Don't offer the files of
    // a part that has any.
    problems: string[];
  };

const files = ["part.glb", "part.step", "part.stl"];
const filesIn = (home: string): Files => ({
  glb: join(home, "part.glb"),
  step: join(home, "part.step"),
  stl: join(home, "part.stl"),
});

export async function makePart(design: Design, sizes: Sizes, folder: string): Promise<Part> {
  const chosen = checkSizes(design, sizes);
  const script = [
    ...design.sizes.map((size) => ({
      command: "parameters.add",
      params: { name: size.name, expression: inUnit(size, size.start) },
    })),
    ...design.script,
  ];
  const made = hashOf(JSON.stringify(script));
  // The checks are part of the name: a part made under older ones isn't
  // taken for one that passed these.
  const rules = JSON.stringify([chosen, design.thinnest, design.expect(chosen)]);
  return keepWork(folder, hashOf(made, rules), async (work, home) => {
    const built = await keepWork(folder, `design-${made}`, async (draft, place) => {
      await Bun.write(join(draft, "script.json"), JSON.stringify(script));
      const run = await runSolidcraft(
        ["run", "script.json", "--param-check", "strict", "--quiet", "--save", "design.sc"],
        { cwd: draft, lane: "small", seconds: 60 },
      );
      if (!run.ok) {
        // The design itself is wrong: for the developer, not for people.
        throw new Error(`the design can't be built: ${run.said}`);
      }
      return { design: join(place, "design.sc") };
    });
    await Bun.write(join(work, "checks.json"), JSON.stringify(checks(design.thinnest)));
    const run = await runSolidcraft(
      [
        "run",
        "checks.json",
        "--in",
        built.design,
        ...design.sizes.flatMap((size) => [
          "--param",
          `${size.name}=${inUnit(size, chosen[size.name] ?? size.start)}`,
        ]),
        "--param-check",
        "strict",
        "--quiet",
        "--results",
        "--json-out",
        "report.json",
        ...files.flatMap((file) => ["--out", file]),
      ],
      { cwd: work, lane: "small", seconds: 60 },
    );
    if (!run.ok) {
      console.error(`solidcraft: ${JSON.stringify(chosen)}: ${run.said}`);
      throw new ModelError("This part can't be made in these sizes. Try others.");
    }
    const { measure, holes, wall, overlaps } = await readChecks(join(work, "report.json"));
    const want = design.expect(chosen);
    const problems = [
      ...(wall !== null && wall < design.thinnest - 0.001
        ? [`A wall is only ${round(wall)} mm. It must be ${design.thinnest} mm or more.`]
        : []),
      ...(overlaps > 0 ? ["Some of its parts are inside each other."] : []),
      ...(measure.volume === null ? ["It isn't closed all the way round."] : []),
      ...(measure.parts.length !== want.bodies
        ? [`It came out as ${measure.parts.length} pieces, not ${want.bodies}.`]
        : []),
      ...(measure.size.some((side, axis) => Math.abs(side - (want.size[axis] ?? 0)) > 0.01)
        ? [`It came out ${measure.size.map(round).join(" × ")} mm, not ${want.size.join(" × ")}.`]
        : []),
      ...(count(holes) !== want.holes
        ? [`It came out with ${count(holes)} holes, not ${want.holes}.`]
        : []),
    ];
    return { ...measure, ...filesIn(home), id: basename(home), holes, wall, problems };
  });
}

function checkSizes(design: Design, sizes: Sizes): Sizes {
  const chosen: Sizes = {};
  for (const size of design.sizes) {
    const value = sizes[size.name] ?? size.start;
    if (!Number.isFinite(value) || value < size.min || value > size.max) {
      throw new ModelError(`${size.label} must be from ${size.min} to ${size.max} ${size.unit}.`);
    }
    if (size.whole && !Number.isInteger(value)) {
      throw new ModelError(`${size.label} must be a whole number.`);
    }
    chosen[size.name] = value;
  }
  const why = design.refuse?.(chosen);
  if (why) {
    throw new ModelError(why);
  }
  return chosen;
}

const inUnit = (size: Size, value: number) => `${value} ${size.unit}`.trim();
const round = (value: number) => Math.round(value * 100) / 100;
const count = (holes: Hole[]) => holes.reduce((sum, hole) => sum + hole.count, 0);

export type Change = Files & {
  id: string;
  before: Measure;
  after: Measure;
  holes: Hole[];
  wall: number | null;
};

// changeModel changes a STEP file, or a design (.sc). In a STEP file the
// bodies are in a component of their own, so a cut names the bodies it
// goes through: "targets": ["<name>"], as convertModel's parts have them.
// It throws when a step changes nothing: a hole beside the part is no hole.
export async function changeModel(
  original: string,
  steps: Command[],
  folder: string,
): Promise<Change> {
  const id = hashOf(await Bun.file(original).bytes(), JSON.stringify(steps));
  return keepWork(folder, id, async (work, home) => {
    const script = [{ command: "inspect.measure", params: {} }, ...steps, ...checks(1)];
    await Bun.write(join(work, "change.json"), JSON.stringify(script));
    const run = await runDesign(
      [
        "run",
        "change.json",
        "--in",
        original,
        "--param-check",
        "strict",
        "--quiet",
        "--results",
        "--json-out",
        "report.json",
        ...files.flatMap((file) => ["--out", file]),
      ],
      { cwd: work, lane: "large", seconds: 120 },
    );
    if (run.tooLong) {
      throw new ModelError("This model is too large to change here.");
    }
    const report = (await Bun.file(join(work, "report.json"))
      .json()
      .catch(() => null)) as Report | null;
    if (!run.ok || !Array.isArray(report)) {
      throw new ModelError(
        `The change can't be made: ${report && "error" in report ? report.error.error : run.said}`,
      );
    }
    if (run.broken.length > 0) {
      throw new ModelError(`The change breaks a step of the design: ${run.broken.join("; ")}`);
    }
    const idle = report
      .slice(1, 1 + steps.length)
      .findIndex((step) => step?.changed_bodies?.length === 0 && touched(step) === 0);
    if (idle >= 0) {
      throw new ModelError(`Step ${idle + 1} (${steps[idle]?.command}) changed nothing.`);
    }
    const before = measureOf(report[0] as Measured);
    if (!before) {
      throw new ModelError("There is no 3D shape in this file.");
    }
    const { measure, holes, wall } = await readChecks(join(work, "report.json"));
    return { ...filesIn(home), id: basename(home), before, after: measure, holes, wall };
  });
}

type Step = { changed_bodies?: string[]; created_bodies?: string[]; removed_bodies?: string[] };
// A list of what each step answered; when one failed, this instead.
type Report = Step[] | { error: { error: string } };

const touched = (step: Step) =>
  (step.created_bodies?.length ?? 0) + (step.removed_bodies?.length ?? 0);

// The last four steps of each run, which readChecks reads.
const checks = (thinnest: number): Command[] => [
  { command: "inspect.thickness", params: { min: `${thinnest} mm` } },
  { command: "inspect.interference", params: {} },
  { command: "inspect.holes", params: {} },
  { command: "inspect.measure", params: {} },
];

async function readChecks(file: string) {
  const results = (await Bun.file(file).json()) as unknown[];
  const [thickness, overlap, drilled, measured] = results.slice(-4) as [
    { thinnest?: { thickness?: number } | null },
    { count: number },
    { groups: { diameter: number; depth: number; through: boolean; quantity: number }[] },
    Measured,
  ];
  const measure = measureOf(measured);
  if (!measure) {
    throw new ModelError("Nothing is left of the part.");
  }
  return {
    measure,
    wall: thickness.thinnest?.thickness ?? null,
    overlaps: overlap.count,
    holes: drilled.groups.map(({ diameter, depth, through, quantity }) => ({
      diameter,
      depth,
      through,
      count: quantity,
    })),
  };
}
