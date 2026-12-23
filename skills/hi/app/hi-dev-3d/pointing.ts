// What a person points at in a model, and what a change did to it, in words
// for a model and for people. design-chat.ts uses it. From hi's hi-dev-3d
// skill; change it freely.

import { type Measure, type Measured, measureOf } from "./solidcraft";

// Ray is a click on the model: where it goes in, and which way, in the
// file's own millimetres with Z up. viewer.ts gives it.
export type Ray = { origin: [number, number, number]; direction: [number, number, number] };

// Look is where the person looks from, in the file's millimetres with Z up:
// viewer.ts gives it. "Left" and "behind" in a message mean in this view.
export type Look = {
  eye: [number, number, number];
  target: [number, number, number];
  up: [number, number, number];
  fov?: number; // radians, from top to bottom
};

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
const mostFlats = 6; // faces looked at for openings, the largest first
const smallestFlat = 20; // mm²
const longestLook = 5_000; // milliseconds: a part of 2,000 faces would take 40 s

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
  const opening = (await openingsOf(run, body))
    .flatMap((one) => one.openings)
    .find((one) => one.faces.includes(face.name));
  if (opening) {
    lines.push(
      `It is a wall of an opening of ${round(opening.width)} × ${round(opening.length)} mm. All walls of the opening: ${JSON.stringify(opening.faces)}.`,
      "To close the opening, give all of them to one face.delete.",
    );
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

// An opening in a flat face of a body: a slot, a vent, a window, a pocket.
export type Opening = {
  // Across and along, whichever way it lies in the face.
  width: number;
  length: number;
  along: number[];
  middle: number[];
  faces: string[];
  // Slots of about one width that lie side by side have the same number.
  row?: number;
};

// openingsOf finds the openings in a body's flat faces, with all the walls
// of each. inspect.holes knows round holes only, and a model that sees the
// round ends of a slot takes them for small holes, and can't close it.
export async function openingsOf(
  run: Command,
  body: string,
): Promise<{ face: string; facing: number[]; openings: Opening[] }[]> {
  const answer = (await run("model.faces", { body })) as Face[] | { faces: Face[] };
  const faces = Array.isArray(answer) ? answer : answer.faces;
  const named = new Map(faces.map((face) => [face.name, face]));
  const known = new Map<string, Face[]>();
  const beside = async (face: Face) => {
    let near = known.get(face.name);
    if (!near) {
      const { matches } = (await run("model.select", {
        kind: "face",
        body,
        adjacent_to: [face.name],
      })) as { matches: { name: string }[] };
      near = matches.flatMap((one) => named.get(one.name) ?? []);
      known.set(face.name, near);
    }
    return near;
  };
  const found: { face: string; facing: number[]; openings: Opening[] }[] = [];
  const until = Date.now() + longestLook;
  const flat = faces
    .filter((face) => face.plane_normal && face.area >= smallestFlat)
    .sort((a, b) => b.area - a.area)
    .slice(0, mostFlats);
  for (const face of flat) {
    if (Date.now() > until) {
      break;
    }
    const normal = face.plane_normal ?? [0, 0, 1];
    // The walls go round an edge of the face; what is parallel to it is a
    // floor, or the other side.
    const wall = (one: Face) =>
      one !== face && !(one.plane_normal && Math.abs(dot(one.plane_normal, normal)) > 0.999);
    const seen = new Set<Face>();
    const rings: Face[][] = [];
    for (const first of await beside(face)) {
      if (seen.has(first) || !wall(first)) {
        continue;
      }
      seen.add(first);
      const ring = [first];
      // The list grows while it is read.
      for (const one of ring) {
        if (Date.now() > until) {
          return found; // this face isn't known whole
        }
        for (const next of await beside(one)) {
          if (wall(next) && !seen.has(next)) {
            seen.add(next);
            ring.push(next);
          }
        }
      }
      rings.push(ring);
    }
    // The widest ring is the outside of the part.
    const across = [0, 1, 2].filter((i) => Math.abs(normal[i] ?? 0) < 0.9).slice(0, 2);
    const spans = rings.map((ring) =>
      across.map((i) => {
        const at = ring.map((one) => one.centroid[i] ?? 0);
        return Math.max(...at) - Math.min(...at);
      }),
    );
    const wide = spans.map((span) => Math.hypot(...span));
    const outside = wide.indexOf(Math.max(...wide));
    const openings = rings.flatMap((ring, i): Opening[] => {
      // A boss stands on the face; an opening goes into it.
      const into = ring.every(
        (one) =>
          dot(
            one.centroid.map((v, axis) => v - (face.centroid[axis] ?? 0)),
            normal,
          ) < 0.01,
      );
      if (i === outside || !into) {
        return [];
      }
      const middle = [0, 1, 2].map((axis) => {
        const at = ring.map((one) => one.centroid[axis] ?? 0);
        return (Math.max(...at) + Math.min(...at)) / 2;
      });
      return [{ ...shapeOf(ring, normal), middle, faces: ring.map((one) => one.name) }];
    });
    // One that goes through is in two faces: it is told once.
    const told = found.flatMap((one) => one.openings.map((opening) => opening.faces[0]));
    const fresh = openings.filter((one) => !one.faces.some((name) => told.includes(name)));
    if (fresh.length > 0) {
      markRows(fresh);
      found.push({ face: face.name, facing: normal, openings: fresh });
    }
  }
  return found;
}

// shapeOf measures an opening along its longest straight wall, so a slot
// that lies aslant has its true width.
function shapeOf(ring: Face[], normal: number[]) {
  const straight = ring.filter((one) => one.plane_normal).sort((a, b) => b.area - a.area)[0];
  const across = straight?.plane_normal;
  if (!across) {
    // Round: the widest part of a hole.
    const wide = 2 * Math.max(0, ...ring.map((one) => one.cylinder?.radius ?? 0));
    return { width: wide, length: wide, along: [0, 0, 0] };
  }
  const along = [
    (normal[1] ?? 0) * (across[2] ?? 0) - (normal[2] ?? 0) * (across[1] ?? 0),
    (normal[2] ?? 0) * (across[0] ?? 0) - (normal[0] ?? 0) * (across[2] ?? 0),
    (normal[0] ?? 0) * (across[1] ?? 0) - (normal[1] ?? 0) * (across[0] ?? 0),
  ];
  const span = (way: number[], round = 0) => {
    // A slot's round end reaches its radius past the end of the walls.
    const at = ring.flatMap((one) => {
      const end = one.cylinder;
      const middle = end && dot(end.origin, way);
      return end && middle !== undefined && end.radius <= round
        ? [middle - end.radius, middle + end.radius]
        : [dot(one.centroid, way)];
    });
    return Math.max(...at) - Math.min(...at);
  };
  const one = span(across);
  const other = span(along, one * 0.51);
  return one <= other
    ? { width: one, length: other, along }
    : { width: other, length: one, along: across };
}

// markRows numbers the slots that lie side by side, as in a grille: the
// same way, about as wide, and nearer than four widths.
function markRows(openings: Opening[]) {
  let rows = 0;
  for (const first of openings) {
    if (first.row !== undefined || first.length < first.width * 1.5) {
      continue;
    }
    const row = [first];
    for (const one of row) {
      for (const next of openings) {
        const apart = next.middle.map((v, i) => v - (one.middle[i] ?? 0));
        const far = Math.hypot(...apart);
        const ahead = Math.abs(dot(apart, one.along));
        if (
          !row.includes(next) &&
          next.row === undefined &&
          Math.abs(dot(next.along, one.along)) > 0.99 &&
          Math.abs(next.width - one.width) < one.width * 0.25 &&
          Math.sqrt(Math.max(0, far ** 2 - ahead ** 2)) < one.width * 4 &&
          ahead < one.length / 2
        ) {
          row.push(next);
        }
      }
    }
    if (row.length > 1) {
      rows += 1;
      for (const one of row) {
        one.row = rows;
      }
    }
  }
}

// axesOf are the directions of the person's picture, in the file.
function axesOf(look: Look) {
  const cross = (a: number[], b: number[]) =>
    [0, 1, 2].map((i) => {
      const [j, k] = [(i + 1) % 3, (i + 2) % 3];
      return (a[j] ?? 0) * (b[k] ?? 0) - (a[k] ?? 0) * (b[j] ?? 0);
    });
  const unit = (a: number[]) => a.map((v) => v / (Math.hypot(...a) || 1));
  const ahead = unit(look.target.map((v, i) => v - (look.eye[i] ?? 0)));
  const right = unit(cross(ahead, look.up));
  return { ahead, right, up: cross(right, ahead) };
}

// placeIn says where a point is in the picture of what the person sees, in
// percent from the left and from the top; null when it is outside.
export function placeIn(look: Look, point: number[]): { left: number; top: number } | null {
  const { ahead, right, up } = axesOf(look);
  const from = point.map((v, i) => v - (look.eye[i] ?? 0));
  const half = Math.tan((look.fov ?? 0.8) / 2) * dot(from, ahead);
  const left = Math.round(50 + (50 * dot(from, right)) / (half * (4 / 3)));
  const top = Math.round(50 - (50 * dot(from, up)) / half);
  return half > 0 && left >= 0 && left <= 100 && top >= 0 && top <= 100 ? { left, top } : null;
}

// lookWords says which way the file's axes go on the person's screen: a
// model otherwise takes +X for "right", from whichever side they look.
export function lookWords(look: Look): string {
  const { right, up } = axesOf(look);
  const way = (to: number[]) => {
    const most = to.reduce((best, v, i) => (Math.abs(v) > Math.abs(to[best] ?? 0) ? i : best), 0);
    return `${(to[most] ?? 0) > 0 ? "+" : "-"}${"XYZ"[most]}`;
  };
  const back = (to: number[]) => to.map((v) => -v);
  return `On the person's screen, left is about ${way(back(right))} in the file, right ${way(right)}, up ${way(up)}, down ${way(back(up))}. Their words mean this, not the file's axes.`;
}

// openingWords is the list for a model.
export function openingWords(found: Awaited<ReturnType<typeof openingsOf>>, look?: Look): string {
  if (found.length === 0) {
    return "No openings found in this body's largest flat faces. A part with very many faces isn't searched whole: look at a picture too.";
  }
  return found
    .map(({ face, facing, openings }) => {
      const line = ({ width, length, middle, faces }: Opening) => {
        const at = look && placeIn(look, middle);
        const seen = at
          ? `on their screen ${at.left}% from the left, ${at.top}% from the top: `
          : "";
        return `- ${seen}${round(width)} × ${round(length)} mm, middle in the file ${list(middle)}, walls ${JSON.stringify(faces)}`;
      };
      const rows = new Set(openings.flatMap((one) => one.row ?? []));
      return [
        `In face "${face}", facing ${list(facing)}, ${openings.length} openings:`,
        ...[...rows].flatMap((row) => {
          const slots = openings.filter((one) => one.row === row);
          return [
            `${slots.length} slots side by side${slots.length > 2 ? ", a grille (vents, as people call it)" : ""}:`,
            ...slots.map(line),
          ];
        }),
        ...(rows.size > 0 ? ["By themselves:"] : []),
        ...openings.filter((one) => one.row === undefined).map(line),
      ].join("\n");
    })
    .join("\n");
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

// sameState is whether nothing was changed that can be measured.
export function sameState(before: State, after: State): boolean {
  return JSON.stringify(before) === JSON.stringify(after);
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
