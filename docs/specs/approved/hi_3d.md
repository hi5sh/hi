# 3D models in apps, with SolidCraft

Status: Approved (2026-12-23). Release 1 is built; 2 and 3 are not.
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
| Let people edit CAD by hand in the app | SolidCraft's web app in a frame (release 3) |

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

**Not tested:** large assemblies, IGES, FreeCAD and Rhino files from a real
supplier, a phone, and an app on a real machine with it turned on.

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
   of materials. Built. Turned on by command only: the admin page has no
   switch yet.
2. **Make and change parts.** Parametric designs and agent modelling in
   the skill, with checks; MCP for apps with an AI modelling feature.
3. **Edit by hand.** For any app whose developers want it. hi keeps
   SolidCraft's web app, unmodified, beside the CLI (292 MB), and the
   app's relay serves it to the app's own pages, so no app carries it.
   The skill shows the frame, and how the app loads and saves a design.
   It loads only when someone opens the editor. The skill says to show
   that it is loading: the first visit downloads 77-97 MB, and a design
   with 124 features is reported to freeze the page for about 50 s.

## Verify before building

1. **Done:** real STEP files, against OpenCascade (above). SolidCraft does
   the conversion.
2. **Done:** an agent with only the skill added a STEP viewer to a test
   app (above).
3. **When there is one:** a large assembly, for the time and memory.

## Decisions (2026-12-23)

1. **Every app box gets it**, on a machine where an admin turned it on.
   There is no switch per app.
2. **Editing in the browser is a capability for any app**, not tied to
   one team's need. Release 3 stays.

3. **One version per machine**, as proposed, with the copy before it kept.
   Boxes that run keep the copy they started with; when a new one can't be
   downloaded, new boxes get the one that is here.
