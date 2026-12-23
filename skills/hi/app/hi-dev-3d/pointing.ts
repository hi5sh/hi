// What a person points at in a model, and what a change did to it, in words
// for a model and for people. design-chat.ts uses it. From hi's hi-dev-3d
// skill; change it freely.

import { type Measure, type Measured, measureOf } from "./solidcraft";

// Ray is a click on the model: where it goes in, and which way, in the
// file's own millimetres with Z up. viewer.ts gives it.
export type Ray = { origin: [number, number, number]; direction: [number, number, number] };

// Command runs one of SolidCraft's commands and gives its answer.
export type Command = (id: string, params: Record<string, unknown>) => Promise<unknown>;

type Face = {
  index: number;
  name: string;
  area: number;
  centroid: number[];
  surface_type: string;
  plane_normal?: number[] | null;
  cylinder?: { origin: number[]; axis: number[]; radius: number };
  cone?: { apex: number[]; axis: number[] };
};

type Hole = {
  body: string;
  center: number[];
  axis: number[];
  diameter: number;
  depth: number;
  through: boolean;
  counterbore?: { diameter: number; depth: number };
  countersink?: { diameter: number };
};

const mostNeighbours = 24;

// pointedAt says which face the click is on, and which feature it belongs
// to: all the faces of a hole, or the faces beside it. Without this a model
// searches a part of hundreds of faces, and often takes the wrong one. It
// is null when the click meets no part.
export async function pointedAt(run: Command, ray: Ray, holes: Hole[]): Promise<string | null> {
  const { hits } = (await run("view.pick", {
    rays: [{ origin: ray.origin, dir: ray.direction }],
  })) as { hits: ({ body: string | null; face: number | null; point: number[] } | null)[] };
  const hit = hits[0];
  if (!hit?.body || hit.face === null) {
    return null;
  }
  const { body, point } = hit;
  const answer = (await run("model.faces", { body })) as Face[] | { faces: Face[] };
  const faces = Array.isArray(answer) ? answer : answer.faces;
  const face = faces.find((one) => one.index === hit.face);
  if (!face) {
    return null;
  }
  const lines = [
    `The person points at body "${body}", at ${list(point)}, on this face: ${words(face)}.`,
  ];
  const hole = holes.find((one) => one.body === body && facesOf(one, faces).includes(face));
  if (hole) {
    const all = facesOf(hole, faces);
    lines.push(
      `It is part of a hole: ${holeWords(hole)}, from ${list(hole.center)} along ${list(hole.axis)}. All faces of the hole: ${JSON.stringify(all.map((one) => one.name))}.`,
      "To remove the hole, give all of them to one face.delete.",
    );
    return lines.join("\n");
  }
  const beside = (await run("model.select", {
    kind: "face",
    body,
    adjacent_to: [face.name],
  })) as { matches: { name: string }[] };
  const names = new Set(beside.matches.map((one) => one.name));
  const near = faces.filter((one) => names.has(one.name) && one !== face);
  lines.push(
    "It is not part of a round hole. The faces beside it:",
    ...near.slice(0, mostNeighbours).map((one) => `- ${words(one)}`),
    ...(near.length > mostNeighbours ? [`- and ${near.length - mostNeighbours} more`] : []),
  );
  return lines.join("\n");
}

// facesOf are the faces a hole is made of: round the hole's axis, inside
// its widest part, and between its two ends.
function facesOf(hole: Hole, faces: Face[]): Face[] {
  const wide =
    Math.max(hole.diameter, hole.counterbore?.diameter ?? 0, hole.countersink?.diameter ?? 0) / 2;
  // How far along the axis a point is, and how far from it.
  const place = (point: number[]) => {
    const from = point.map((value, i) => value - (hole.center[i] ?? 0));
    const along = dot(from, hole.axis);
    return { along, off: Math.hypot(...from.map((v, i) => v - along * (hole.axis[i] ?? 0))) };
  };
  // A drill's point goes a little deeper than the hole's depth.
  const deepest = hole.depth + hole.diameter / 2 + 0.01;
  return faces.filter((face) => {
    const { along, off } = place(face.centroid);
    if (along < -0.01 || along > deepest || off > wide + 0.01) {
      return false;
    }
    const round = face.cylinder ?? face.cone;
    if (round) {
      const on = place("origin" in round ? round.origin : round.apex);
      return on.off < 0.01 && Math.abs(Math.abs(dot(round.axis, hole.axis)) - 1) < 1e-4;
    }
    // A step or the bottom: across the axis, and no wider than the hole.
    return (
      face.plane_normal != null &&
      Math.abs(Math.abs(dot(face.plane_normal, hole.axis)) - 1) < 1e-4 &&
      along > 0.01 &&
      off < 0.01 &&
      face.area <= Math.PI * wide ** 2 + 0.01
    );
  });
}

const dot = (a: number[], b: number[]) => a.reduce((sum, v, i) => sum + v * (b[i] ?? 0), 0);
const round = (value: number) => Math.round(value * 100) / 100 || 0;
const list = (point: number[]) => `[${point.map(round).join(", ")}]`;

function words(face: Face): string {
  const how = face.cylinder
    ? `, radius ${round(face.cylinder.radius)}, axis ${list(face.cylinder.axis)}`
    : face.plane_normal
      ? `, facing ${list(face.plane_normal)}`
      : "";
  return `"${face.name}" (${face.surface_type}${how}, area ${round(face.area)}, middle ${list(face.centroid)})`;
}

function holeWords(hole: Hole): string {
  return [
    `${round(hole.diameter)} mm wide`,
    hole.through ? "through the part" : `${round(hole.depth)} mm deep`,
    ...(hole.counterbore
      ? [
          `with a wider part of ${round(hole.counterbore.diameter)} mm, ${round(hole.counterbore.depth)} mm deep`,
        ]
      : []),
    ...(hole.countersink ? [`with a cone of ${round(hole.countersink.diameter)} mm`] : []),
  ].join(", ");
}

export type State = { measure: Measure | null; holes: Hole[] };

// stateOf measures the part. Its holes take 11 seconds on a part of 1,900
// faces, so design-chat.ts keeps this from one answer to the next.
export async function stateOf(run: Command): Promise<State> {
  const measure = measureOf((await run("inspect.measure", {})) as Measured);
  const { holes } = measure
    ? ((await run("inspect.holes", {})) as { holes: Hole[] })
    : { holes: [] };
  return { measure, holes };
}

// changesOf says what a change did, from measuring the part before and
// after. A model can say "done" and be wrong: show people this too.
export function changesOf(before: State, after: State): string[] {
  const [was, is] = [before.measure, after.measure];
  if (!was || !is) {
    return is ? ["A new part."] : was ? ["Nothing is left of the part."] : [];
  }
  const said: string[] = [];
  if (was.size.some((side, i) => Math.abs(side - (is.size[i] ?? 0)) > 0.005)) {
    said.push(
      `The outer size is ${is.size.map(round).join(" × ")} mm. It was ${was.size.map(round).join(" × ")} mm.`,
    );
  }
  for (const [what, count] of tally(before.holes)) {
    const now = tally(after.holes).get(what) ?? 0;
    if (now < count) {
      said.push(`${count - now === 1 ? "1 hole" : `${count - now} holes`} gone: ${what}.`);
    }
  }
  for (const [what, count] of tally(after.holes)) {
    const old = tally(before.holes).get(what) ?? 0;
    if (count > old) {
      said.push(`${count - old === 1 ? "1 new hole" : `${count - old} new holes`}: ${what}.`);
    }
  }
  const parts = partChanges(was.parts, is.parts);
  said.push(...parts.slice(0, 8));
  if (parts.length > 8) {
    said.push(`${parts.length - 8} more changes to other parts.`);
  }
  return said.length > 0 ? said : ["Nothing changed in its size, holes, volume or surface."];
}

// partChanges compares part by part. A total would hide a change: one open
// surface in an assembly, and the whole has no volume.
function partChanges(before: Measure["parts"], after: Measure["parts"]): string[] {
  const said: string[] = [];
  const one = before.length === 1 && after.length === 1;
  const left = [...after];
  for (const was of before) {
    const at = one ? 0 : left.findIndex((part) => part.name === was.name);
    const is = left[at];
    if (!is) {
      said.push(`The part "${was.name}" is gone.`);
      continue;
    }
    left.splice(at, 1);
    const [The, of] = one ? ["The part", ""] : [`The part "${was.name}"`, ` of "${was.name}"`];
    if (was.volume !== null && is.volume !== null) {
      const more = is.volume - was.volume;
      if (Math.abs(more) > 0.005) {
        said.push(`The volume${of} is ${round(Math.abs(more))} mm³ ${more > 0 ? "more" : "less"}.`);
        continue;
      }
    } else if (was.volume !== null) {
      said.push(`${The} isn't closed any more, so it has no volume.`);
      continue;
    } else if (is.volume !== null) {
      said.push(`${The} is closed now: its volume is ${round(is.volume)} mm³.`);
      continue;
    }
    // The same volume, or none to compare.
    const area = (is.area ?? 0) - (was.area ?? 0);
    if (Math.abs(area) > 0.005) {
      said.push(`The surface${of} is ${round(Math.abs(area))} mm² ${area > 0 ? "more" : "less"}.`);
    }
  }
  return [...said, ...left.map((part) => `A new part: "${part.name}".`)];
}

function tally(holes: Hole[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const hole of holes) {
    const what = holeWords(hole);
    counts.set(what, (counts.get(what) ?? 0) + 1);
  }
  return counts;
}
