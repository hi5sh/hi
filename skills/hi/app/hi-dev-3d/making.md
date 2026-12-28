# Make and change parts

`parts.ts` and `design-chat.ts` do the three things below. Both need
`solidcraft.ts`, and the chat needs `pointing.ts` too. SolidCraft works in millimetres and degrees, with Z up.

| The user wants | Use |
|---|---|
| People choose sizes and get a part | `makePart(design, sizes, folder)` |
| The app, or an agent, changes a model in a fixed way | `changeModel(file, steps, folder)` |
| People describe a part or a change in words | `DesignChat` |

Prefer the first. It is exact, takes under a second, and costs nothing. A
chat is for shapes nobody thought of before.

## Write a design

Read the program's own guide first: `"$SOLIDCRAFT_CLI" skill
solidcraft-modeling`, then `"$SOLIDCRAFT_CLI" skill solidcraft-modeling
reference.md`. `"$SOLIDCRAFT_CLI" commands hole` finds a command, and
`commands --id solid.hole` gives its settings.

```ts
const plate: Design = {
  script: [
    { command: "solid.box", params: { length: "width", width: "depth", height: "thick", body_name: "Plate" } },
    { command: "solid.fillet", params: { edges: [[0, 0, 3], [80, 0, 3], [0, 40, 3], [80, 40, 3]], radius: "4 mm" } },
    ...["10 mm", "width - 10 mm"].map((x) => ({
      command: "solid.cylinder",
      params: { base: [x, "depth/2", "0 mm"], diameter: "bore", height: "thick", operation: "cut" },
    })),
  ],
  sizes: [
    { name: "width", label: "Width", unit: "mm", min: 40, max: 300, start: 80 },
    { name: "depth", label: "Depth", unit: "mm", min: 20, max: 200, start: 40 },
    { name: "thick", label: "Thickness", unit: "mm", min: 2, max: 20, start: 6 },
    { name: "bore", label: "Hole", unit: "mm", min: 2, max: 12, start: 5 },
  ],
  thinnest: 1.5,
  expect: ({ width = 0, depth = 0, thick = 0 }) => ({ size: [width, depth, thick], bodies: 1, holes: 2 }),
  refuse: ({ depth = 0, bore = 0 }) => (bore > depth - 6 ? "The hole is too large for this depth." : null),
};
```

- **A place that must follow a size is an expression**, `"width - 10 mm"`.
  A plain number stays where it is. Only edge and face picks are numbers:
  give them for the start sizes, and they follow their edge after that.
- `expect` is what the part must be, **worked out by hand**. A number taken
  from SolidCraft checks nothing. A cut that meets no material reports
  success, and `expect` is what finds it.
- `makePart` also measures the thinnest wall, whether bodies overlap, and
  whether each is closed. What is wrong is in `problems`: show it, and
  don't offer the files.
- Keep the design in the repository. Its sizes make the form: `min`, `max`
  and `label` for each field.
- **Test the smallest, the largest and the start sizes**, each with a
  volume you worked out, before people use it.

## Change a model

`changeModel(file, steps, folder)` takes a STEP file or a `.sc` design, and
gives the new files with the size, volume and holes before and after.

- In a STEP file the bodies are in a component of their own. A cut names
  its body: `"targets": ["Plate"]`, a name from `convertModel`'s `parts`.
- A step that changes nothing is an error. So is one that breaks an
  earlier step.
- **Compare before and after with a number you worked out.** A 4 mm hole
  through 8 mm takes away π × 2² × 8 = 100.5 mm³.
- STEP keeps the shape. `.sc` also keeps the history and sizes: save it
  too for a part people change again.

## Design by chat

`DesignChat` starts SolidCraft for one conversation, gives a model its
tools, and keeps the design, the files and the conversation in the chat's
folder after each answer.

- **Each chat has a folder of its own** in `$HI_DATA_DIR`. The tools can
  only read and write there. Never give two people's chats one folder.
- An answer takes 10 seconds to some minutes. Show what `onStep` says, and
  let people leave the page: run it on the server, and save the answer.
- **The model must read pictures and call tools.** A text-only model can't
  see what a person means, or what it made. Which model it is, is the
  user's choice: this skill prefers none. [models.md](models.md) has what
  21 models did with the same part, with cost and time. Keep the name in one
  setting, so that it can change. Before people use it, try two or three on
  the app's own parts, a few times each: one right answer can be luck.
- It calls models through `$OPENROUTER_BASE_URL`, so it costs what the
  model costs: `cost` has it.
- Three chats are open at once, each a few hundred MB. An unused one
  closes after ten minutes, and `open` goes on from what was kept.
- `chat.undo()` takes back the last answer, also the next day.
- When an answer fails or takes too many steps, the part is as it was.
- Test it with a model of your own that answers from a list, and once with
  a real one.

### Pictures before and after

The model gets a picture of the part with each message. When it changed
something, it gets one from the same view, with what was measured, and
compares the two before it answers. It can take more pictures itself.

- **Pictures show which feature, and where. Measuring shows whether it is
  right.** Keep both: a hole 0.2 mm too small looks the same.
- **Send where the person looks from**, `look`: `close.look()` of
  `showModel` gives it. Then the picture is what they see, and "left" and
  "behind" mean the same to both.
- Only the newest message's pictures are sent. None are kept in the
  conversation.
- The pictures go to the model's provider, as the words do. Tell the user
  when their parts are secret.
- When you build another chat or an agent for 3D, do the same: a picture
  before, one after from the same view, and a comparison with what was
  asked.

### Chat with a model people uploaded

People click on a hole, a rounding or a boss, and say "remove this" or
"make it 2 mm wider". It works on a STEP file, which has no history.

```ts
// In the page: remember the click, and send it with the message, with
// where the person looks from.
let at: Pick["ray"] | undefined;
const shown = await showModel(element, glb, (pick) => { at = pick?.ray; });
const look = shown.look(); // when they press Send

// On the server.
const chat = await DesignChat.open(folder, { from: "/data/uploads/rail.step" });
const answer = await chat.ask("Remove this", { model, at, look });
```

- **Send the click.** `pointing.ts` finds the face, and all faces of its
  hole, and tells the model. Without this a model can search for minutes
  and take the wrong one.
- **Without a click**, the model has `list_openings`: the slots, vents,
  windows and pockets of a part, each with its size, its place on the
  person's screen, and all its walls. "Remove the vents" needs all walls
  at once.
- **Show `answer.changes` beside the model's text.** They are measured: "1
  hole gone: 3.5 mm wide", "The volume is 151.29 mm³ more". A model can
  say "done" and be wrong. "Not checked in a picture" is among them when the
  model didn't see its last change.
- Show the new GLB after each answer, and an Undo button.
- **Match an assembly's parts again after a change**, by name and place.
  SolidCraft adds a level at the top, and can split a part in two, so a
  part's number in the file changes.
- **With another viewer**, give the ray yourself: where the click goes in,
  just outside the surface, and its direction, in the file's millimetres
  with Z up. In an exploded view, first take off how far the part moved.
  The ray must be where the part is in the file. Give `look` in the same
  millimetres.
- Keep the uploaded file. Each answer gives a new `step` and `glb`: copy
  them when the app keeps versions, because the next answer writes over
  them.
- SolidCraft can't close every gap. A hole between curved faces, or a
  rounding that runs into a free-form face, can be refused. The chat says
  so, and the part stays as it was.
- A part of 1,900 faces needs about 11 seconds more for each answer, to
  measure its holes.

## What to say to people

Show the sizes and what was checked. Say that **a person must check a part
before it is made or relied on**. SolidCraft is young, and it can be wrong.
Never call a part safe, strong enough, or ready to make.
