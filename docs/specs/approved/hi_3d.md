# 3D models in apps, with SolidCraft

Status: Approved (2026-12-23). All three releases are built: 1 in v2.6.493
and v2.6.495, 2 in v2.6.496, 3 in v2.6.497. Chatting with an uploaded model
came in v2.6.498, and pictures before and after a change in v2.6.500.
SolidCraft 0.70.0 was tried in hi's box image; see [Findings](#findings).

Dependencies: the app boxes and their skills
([hi_app_dev.md](hi_app_dev.md)), the app's long work
([hi_app_jobs.md](hi_app_jobs.md)), bills of materials
([hi_watch.md](hi_watch.md)). Related:
[hi_app_downloads.md](../ideas/hi_app_downloads.md), and the `cad` bundle in
[hi_box_desktop.md](../ideas/hi_box_desktop.md).

## Goal

An app can show a 3D model, read CAD files, measure them, and make or
change parts, without each app's agent choosing and installing its own
CAD library.

Most apps never need this. It is one more capability hi offers to app
developers, like the web reader: there when an app wants it, and nothing
to see, run or pay for when it doesn't.

## What SolidCraft is

[SolidCraft](https://github.com/tangency-labs/solidcraft) is an open-source
parametric CAD program in Rust (MIT or Apache-2.0). The same modelling
commands come in four forms:

| Form | What it is | Use in hi |
|---|---|---|
| `solidcraft-cli` | One program, no window: convert, measure, draw a PNG, run a script, change parameters | **Yes, the base of this spec** |
| `solidcraft-cli mcp` | The same program as an MCP server, over stdio or loopback HTTP | Only for an app with its own AI modelling feature |
| Web app | The whole CAD program as WebAssembly; can sit in an iframe | Only for an app whose people edit CAD |
| Desktop app | For a person's computer | Not in hi |

It has no hosted API and needs no account. It is not a small viewer
library for web pages.

## Proposal

**A program in each app's box, not a server beside the apps.** hi installs
one pinned copy on the machine and mounts it read-only in the app boxes.
The app runs it as a command, and it ends when the work is done.

```text
machine   /<hi's folder>/solidcraft/0.70.0/solidcraft-cli   one copy, SHA-256 checked
             | mounted read-only
app box   upload.step -> solidcraft-cli -> model.glb in $HI_DATA_DIR
browser   three.js shows model.glb
```

Why not one shared server, like the web box (`hi-web`):

- A conversion takes about a second and starts at once, so there is
  nothing to keep warm.
- A shared server would hold several apps' files in one place.
- SolidCraft's HTTP mode answers only on loopback, keeps at most eight
  separate designs, and runs calls one at a time.

Why not let each app install it: it is 446 MB unpacked, and the PyPI
package downloads it on first run, which no lockfile checks.

### Which part an app uses

| The app wants to | It uses |
|---|---|
| Show GLB, STL or OBJ | three.js alone. No SolidCraft. |
| Show STEP, IGES, FreeCAD or Rhino files | SolidCraft makes a GLB once, at upload; three.js shows it |
| Give volume, size, mass, or a picture | `solidcraft-cli eval`, `snapshot` |
| Offer a part in sizes people choose | A `.sc` design with parameters, and `run --param width=80mm` |
| Have an agent model or change a part | A command script and `run`, checked by measuring |
| Let people model by chat in the app | `solidcraft-cli mcp --headless`, one process per session |
| Let people edit CAD by hand in the app | SolidCraft's web app in a frame |

SolidWorks files (`.SLDPRT`) can't be read, by SolidCraft or by
OpenCascade, and Fusion files are not in its list of formats. The app
refuses them at upload and asks for STEP: SolidCraft's own message doesn't
say what is wrong.

### The skill: `hi-dev-3d`

A new skill in every dev box, beside `hi-dev-read`. It loads when someone
mentions a 3D model, CAD, STEP, STL or GLB, and before an agent installs a
CAD library. It holds:

- The table above, and a small three.js viewer to start from.
- Convert at upload, keep the result by the file's SHA-256, and never
  convert while a page waits.
- Always pass `--param-check strict`. Without it an unknown key is
  ignored: 200 plates in the test landed on one spot, with no error.
- An imported STEP file sits in a component of its own. A cut must name
  its body (`targets`), or it is refused.
- Measure after every change. A cut that meets no material still reports
  success.
- Run it as a job, with a time limit, and one at a time.
- Show a person the numbers. Don't call a part ready to manufacture.
- For modelling, read `solidcraft-cli skill solidcraft-modeling`. These
  guides are in the program, so they always match its version.

**No MCP server in dev boxes by default.** SolidCraft measured its tool
list at about 6,800 tokens on every request, and scripts at 60-66% less
cost than MCP. Agents in a dev box have a shell.

### Settings hi gives the boxes

`SOLIDCRAFT_CLI` (its path), and `SOLIDCRAFT_NO_DOWNLOAD=1`, so that
SolidCraft's Python and TypeScript packages don't download a copy of their
own. Its settings against usage counts and update checks are for the
desktop app: the command line does neither.

## Findings

Tried on 2026-12-23 in hi's current box image: no network, no GPU, no
capabilities. Nothing had to be installed in the box.

| Test | Result |
|---|---|
| STEP to GLB, five small files | 0.05-2.1 s, under 200 MB |
| STEP to GLB, 1,500 simple bodies (8.5 MB) | 2.4 s, 416 MB |
| Eight conversions at once, 4 CPUs | 1.7 s, 195 MB |
| FreeCAD, IGES, GLB and STL to GLB | Worked |
| PNG without a GPU | Worked, 0.24 s, on the CPU |
| A broken and a cut-off STEP file | Refused, exit 1, clear message |
| Change a parameter over MCP | The part rebuilt in 0.03 s |
| MCP writing outside its folder | Refused |
| Eight HTTP sessions | Separate designs; the ninth got 503 |

**Against OpenCascade** (`occt-import-js`), four closed parts: SolidCraft's
exact volumes were within 0.2% of OpenCascade's meshes. The GLB meshes
were within 0.5%.

**In the browser** (Chromium, software drawing):

| | three.js with a GLB | SolidCraft's web app |
|---|---|---|
| Code to download | about 0.2 MB | about 77-97 MB compressed (278 MB of WebAssembly) |
| First picture | 0.4-1.0 s | about 2.5 s to start, on the same machine |
| Edit the model | No | Yes; a design went out and back in |

SolidCraft's viewer link showed a `.sc` design. With a STEP file it
stayed empty for 18 s, with no error; its docs promise only `.sc`.

### Real supplier files

Seven files from the owner: five STEP files (24 KB to 3.4 MB, from CATIA,
SolidWorks and part catalogues, 2006 to 2021) and two SolidWorks files.

| File | Time | Memory | Exact volume, against OpenCascade's mesh |
|---|---|---|---|
| Small clip, 0.2 MB | 0.7 s | 45 MB | the same |
| Valve with 4 bodies, 0.7 MB | 2.3 s | 158 MB | +0.01% |
| Pin, 24 KB | 0.6 s | 42 MB | +0.09% |
| Rail, 0.1 MB | 1.0 s | 65 MB | -0.01% |
| I/O module, 3.4 MB | 6.9 s | 459 MB | +0.003% |
| Two `.SLDPRT` files | refused | | refused by OpenCascade too |

Times include writing GLB, STL and `.sc`. Outer sizes were the same to
0.01 mm, and colours came through. The GLB files were 0.07-1.7 MB.

**Editing, the whole way round**, on four of them: STEP to a design with
the CLI, into the embedded editor, a body added, back out, and to STEP
with the CLI. OpenCascade read all four results, with the added body.
Opening took 1.2-2.9 s, and 8.8 s for the I/O module; the page is frozen
meanwhile. A hole cut in the imported rail with the CLI was right too.

### An agent with only the skill

A fresh agent in a box got an ordinary request: buyers upload suppliers'
part files, see them in 3D, read size and volume, and keep a list. The
request named no tool and no skill.

- It found the skill, used `$SOLIDCRAFT_CLI` and three.js, and installed no
  CAD library. It took 6 minutes and $2.08 at API prices.
- In a browser, the five STEP files showed with the right size and volume.
  The two SolidWorks files and a broken one were refused in plain words.
- Its checks passed, with no network, in hi's box image.
- Two things it did better went back into the skill: the viewer gives its
  graphics context back, and a file with no shape is refused.

**Not tested:** IGES, FreeCAD and Rhino files from a real supplier, a phone,
and an app on a real machine with it turned on.

### Making parts (release 2)

Tried on 2026-12-23 with the skill's own code.

- **Chosen sizes:** a plate with rounded corners and two holes took 0.8 s
  the first time and 0.25 s in other sizes, with GLB, STEP and STL. Its
  volume was the hand-worked one to 11 digits.
- **Sizes change on the built design, not by running the script again.**
  Picked edges follow their part then; a script run again with another
  width finds no edge at the old place.
- **What the checks find:** a wall of 1 mm where 1.5 was the least, and a
  hole so large that it cut the plate in three. Both runs reported success.
- **A cut that misses** is an error in `changeModel`.
- **By chat:** the org's own Qwen4 35B made a plate with four holes from one
  sentence in 16 s, and made it longer in 12 s, with the holes still 8 mm
  from the edges. Both volumes were right. Not tried: harder parts, and
  other models.
- The chat's tools were refused a file outside its folder. SolidCraft gets
  none of the app's keys.

### Chatting with an uploaded model

Tried on 2026-12-23 (v2.6.498), on supplier STEP files, with the org's own
Qwen4 35B.

| Asked, of a rail with three stepped holes | Before | With `pointing.ts` |
|---|---|---|
| "Remove the middle hole", in words | Right, 71 s | Right, 26 s |
| "Remove this", with a click in the hole | Gave up after 42 steps | Right, 16 s, 4 steps |
| Make the outer holes' wide part 1 mm less deep | Wrong: it plugged them, and said it was done | Right, 34 s |

- `view.pick` names the exact face on a ray. `inspect.holes` gives a hole's
  axis and size, and the faces on that axis are the hole's.
- A click in each hole of three parts, and `face.delete` with the faces
  hi names: 13 holes went, each with nothing else changed. SolidCraft
  refused 2, between curved faces. 4 clicks met another face first.
- The part is measured before and after each answer, since the model's own
  report was wrong once.
- A boss, a pocket, a height and a rounding on a plate of our own: each
  right, in about 20 s.
- A Pi 5 case with 99 bodies: a screw hole in the case and one in the board
  went in 20 to 23 s. A blind hole that `inspect.holes` doesn't list took 78
  s once, and wasn't done after 150 s in a second try.
- SolidCraft writes that case back with one more level at the top. A
  sliver on the Ethernet port becomes an open surface, without a volume. So
  changes are compared body by body (v2.6.499), and an app that saves parts
  by their place in the file must match them again after a change.

#### Pictures before and after (v2.6.500)

The user's decision, 2026-12-23: the skill prefers no model. The model must
read pictures, and it looks at the part before and after a change.

- The model gets one picture from where the person looks, and one from the
  same view after a change, with what was measured. Two views at once made
  a model take "left" from the wrong one.
- The page also says which way left and right are in the file. "Close the
  narrow slot furthest to the left", asked from the back of a case, closed
  the slot on the other side before that. With it, Qwen4 35B was right in 2
  of 3 tries, so it is better and not certain.
- In Chromium, the picture and the page showed the same view.
- `list_openings` gives the slots, vents and windows of a part with all
  their walls. It stops after 5 seconds: a part of 1,867 faces took 40.

Tried with 21 models, 3 runs each, on a Raspberry Pi 5 case with 99 bodies.
Two requests in one chat: "remove vent holes on the top lid", then "add
honey comb vent holes on the top lid where the fan is". A run stopped after
6 minutes for one request. The scores are measured, not the model's words.

| Model | Vents | Honeycomb | Cost of both |
|---|---|---|---|
| Claude Haiku 5.5 | 3 of 3 | 3 of 3 | $0.03 |
| DeepSeek V4.1 Flash | 3 of 3 | 3 of 3 | $0.07 |
| GPT-6.1 Terra | 3 of 3 | 3 of 3 | $0.19 |
| Gemini 3.8 Flash | 3 of 3 | 3 of 3 | $0.23 |
| Claude Sonnet 5.6 | 3 of 3 | 3 of 3 | $0.33 |
| Gemini Helium | 3 of 3 | 3 of 3 | $0.34 |
| GPT-6.2 Sol | 3 of 3 | 3 of 3 | $0.36 |
| GLM 5.4 | 3 of 3 | 3 of 3 | $0.80 |
| GPT-6.3 Astra | 3 of 3 | 3 of 3 | $1.05 |
| 12 others | 27 of 36 | 23 of 36 | $0.01 to $1.04 |

- Most failures were time: 10 of the 13 wrong honeycombs were not done after
  6 minutes. 5 of the 9 wrong vents closed every opening in the lid.
- Three runs on one part don't show which of the nine is best.
- All 21, with the time of each, are in the guide (`site/guide/app/3d.md`,
  "Choose an AI model") and, with their OpenRouter names, in the skill
  (`models.md`). They show what was measured and prefer none.

### Editing by hand (release 3)

Tried on 2026-12-23: SolidCraft's editor from its release, hi's own relay,
a small Bun app with the skill's code, and Chromium with software drawing.

| Part | Opened in | Volume after adding a 24 mm³ block and saving |
|---|---|---|
| A plate with its history, 2 KB | 3.8 s | 24 mm³ more |
| Small clip, 0.2 MB of STEP | 3.0 s | 24 mm³ more |
| Connector box, 3.4 MB, 1,557 faces | 9.8 s | 24 mm³ more |
| Raspberry Pi 5, 17 MB | Refused: too large | |

- **A design can link other files by path.** Opening one with a planted
  link read another file on the server, and one more command showed its
  shapes. `saveDesign` refuses every design with a link.
- **With `--allow-errors`, SolidCraft says nothing of a step that failed.**
  `saveDesign` and `changeModel` ask without it first, and name the step.
- The editor asked nothing of any other address. hi's policy for the page
  (`connect-src 'self'`) keeps it so.
- A save the server refuses leaves the design marked as changed.
- Not tried: a graphics card, Firefox, Safari, and long sessions.

### A large assembly

A case for a Raspberry Pi 5, from the owner: a STEP file of 17.5 MB, 43
placements and 93 solid bodies. Tried on 2026-12-23, on the machine itself.

| | SolidCraft | OpenCascade (`occt-wasm`) |
|---|---|---|
| STEP to GLB | 26 s, 2.3 GB | 6 s, 1.2 GB |
| Triangles, each at the settings used | 270,000 | 132,000 |
| Parts | 99 bodies, in groups by part | 36 parts |
| Names, structure and colours | Kept | Kept |

- The times don't compare the same work: SolidCraft's mesh is finer.
- 26 s is the first read. SolidCraft keeps what it read, by the file's
  contents, in its home: the next command on that file took 1 to 4 s. On
  4 CPUs the first read took 23 s and 1.9 GB.
- SolidCraft gives each loose body a mesh of its own, inside its part's
  group: 37 pins for one pin header. The skill says to explode, pick and
  hide by group.
- SolidCraft left out 5 faces of one connector, and said so. Their outline
  encloses no area, so nothing visible is missing, but the connector is
  then a surface with no known volume. `convertModel` gives a warning.
- An app box has 4 GB. A file about twice this size may not fit: the app
  needs a time limit and a clear message, as the skill has.

### Against Mitcad

[Mitcad](https://github.com/mitcad/Mitcad) (MIT) is as young as SolidCraft
and does much the same, on Open CASCADE's geometry engine. Compared on
2026-12-29: Mitcad 0.98.0 and SolidCraft 0.76.0, in a sandbox with no
network and no display. SolidCraft was kept: see
[decision 5](#decisions-2026-12-23).

| | SolidCraft | Mitcad |
|---|---|---|
| Works without a window, as a command and over MCP | Yes, 11 tools (0.70.0) | Yes, 12 tools |
| A plate, the same plate made longer, and a shelled box | The hand-worked volumes | The hand-worked volumes |
| I/O module, 3.4 MB of STEP, to GLB | 4.3 s, 605 MB | 1.9 s, 300 MB |
| Features removed from three supplier parts | 29 of 42 | 10 of 42 |
| Editor in the browser | Yes | No, only a page that shows a model |
| Linux on ARM | Yes | No download |
| Unpacked | 490 MB, the command line only | 1.9 GB, the whole program |
| Open issues labelled bug | 3,755 | 38, with far fewer users |
| Who builds it | Many contributors | One public account; it merges no pull requests |

- **Removing a feature** is what the chat does with "remove this". Both got
  the same faces: 14 places on each of the valve, the rail and the I/O
  module. On the valve each did 10 of 14. Mitcad did none of the 28 on the
  other two.
- After SolidCraft had saved those two files as STEP again, Mitcad did 21 of
  the 28. Saving them again with Mitcad did not help. So the likely cause is
  how Mitcad reads some files, which its makers could mend.
- Where both removed a feature, the volumes agreed.
- On the five supplier STEP files, both read the same bodies, with volumes
  within 0.002%. SolidCraft 0.76.0 gave the same volumes as 0.70.0. It read
  the I/O module in 4.3 s, not 6.4 s, with 605 MB, not 440 MB.
- **Mitcad's engine is better at chamfers.** In
  [ModelRift's comparison](https://modelrift.com/blog/solidcraft-vs-mitcad/)
  of 2026-12-02, SolidCraft's engine (0.51.2) did 12 of 41 chamfer cases and
  got 18 wrong. Open CASCADE without Mitcad's patches did 37.
- In the same comparison an agent made ten parts in each, once. All were
  right, and SolidCraft took about 20% less time.
- Mitcad's documents say it opens Fusion (`.f3d`), Inventor (`.ipt`) and
  SolidCraft files with their history.

**Not tested:** an AI model with either program, Mitcad with `.f3d` or
`.ipt` files, and the large assembly in Mitcad.

## Risks

- **It is very young.** The repository dates from 2026-10-07. There were 30
  stable releases from 2026-11-24 to 2026-12-23, and 1,984 open issues are
  labelled bug. Its docs call it "early but usable for simple parts".
  Open reports include wrong volumes from some STEP files.
  *So:* pin it, move it only with a hi release, and compare a fixed set of
  files first.
- **Large files.** One open report has a large STEP file using 7.1 GB; an
  app box has 4 GB. *So:* a job, a time limit, and a clear failure.
- **Uploaded CAD files are untrusted.** The program parses them inside the
  app's box, which is the boundary. Five security advisories are
  published, one of them high.
- **Its own file format changes.** Keep the original STEP beside any `.sc`.
- **The name and icons have their own licence.** Running it unmodified is
  allowed. A modified copy given to others under its name needs written
  permission.

**The way out:** the app keeps STEP and GLB, which are standard. If
SolidCraft disappoints, OpenCascade does the conversion and the viewer
stays. `occt-import-js` is 7 MB, but only reads files; it cannot model.

## Releases

1. **Read, show and measure.** The pinned copy, the mount, the settings,
   the `hi-dev-3d` skill with its viewer, and SolidCraft in the app's bill
   of materials. Built (v2.6.493); the switch on the admin page's Machine
   came with v2.6.495.
2. **Make and change parts.** Parametric designs and agent modelling in
   the skill, with checks; MCP for apps with an AI modelling feature.
   Built (v2.6.496): `makePart`, `changeModel` and `DesignChat`.
3. **Edit by hand.** For any app whose developers want it. hi keeps
   SolidCraft's web app, unmodified, beside the CLI (292 MB), and the
   app's relay serves it to the app's own pages, so no app carries it.
   The skill shows the frame, and how the app loads and saves a design.
   It loads only when someone opens the editor. The skill says to show
   that it is loading: the first visit downloads 77-97 MB, and a design
   with 124 features is reported to freeze the page for about 50 s.
   Built (v2.6.497): `/__hi/cad/` on each app's address, and `designs.ts`
   and `editor.ts` in the skill. On disk it is 113 MB: hi keeps the
   release's own compressed data, and sends it as it is.

## Verify before building

1. **Done:** real STEP files, against OpenCascade (above). SolidCraft does
   the conversion.
2. **Done:** an agent with only the skill added a STEP viewer to a test
   app (above).
3. **Done:** a large assembly, for the time and memory (above).

## Decisions (2026-12-23)

1. **Every app box gets it**, on a machine where an admin turned it on.
   There is no switch per app.
2. **Editing in the browser is a capability for any app**, not tied to
   one team's need. Release 3 stays.

3. **One version per machine**, as proposed, with the copy before it kept.
   Boxes that run keep the copy they started with; when a new one can't be
   downloaded, new boxes get the one that is here.
4. **SolidCraft is hi's 3D solution for the long term**, for reading as
   for the rest, so that apps get what it learns. `occt-wasm` is an
   exception: for an app that must read files in the browser, or a file
   SolidCraft can't read.
5. **SolidCraft was kept over Mitcad** (2026-12-29), and hi will compare
   them again in the future. SolidCraft removes features from uploaded parts
   more reliably, has an editor for the browser, and runs on ARM. No date is
   set. Good reasons to look again: Mitcad mends the files it can't change
   today and has a build for Linux on ARM, or apps mostly make new parts
   with difficult chamfers. Apps keep STEP files, so a change stays
   possible. The numbers are in [Against Mitcad](#against-mitcad).
