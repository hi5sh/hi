---
name: hi-dev-3d
description: Show, read, measure, make, or change 3D models and CAD files in this hi app - STEP, STP, IGES, FreeCAD, Rhino, STL, OBJ, 3MF, GLB, and glTF - with SolidCraft, a CAD program hi puts in the app's boxes, and three.js in the page. Use when the user wants a 3D viewer, a part, assembly, enclosure, or drawing file shown or uploaded, a model's size or volume, a picture of a part, a file converted for 3D printing or the web, a part in sizes people choose, or a model edited, when someone mentions CAD, STEP, STL, GLB, SolidWorks, Fusion, or 3D, and before installing a CAD or 3D library (OpenCascade, occt-import-js, CadQuery, build123d, trimesh, Blender) or a viewer package.
---

# 3D models in the app

Two parts, and most apps need only the first:

- **three.js in the page** shows a model. It reads GLB, STL and OBJ.
- **SolidCraft on the server** (`$SOLIDCRAFT_CLI`, one program, no window)
  reads CAD files, which browsers can't: it turns them into GLB, measures
  them, draws pictures, and makes or changes parts.

`$SOLIDCRAFT_CLI` is the same program in the dev box, the preview and
production. Don't install it, download it, or put it in the repository.
If it is empty, this machine doesn't have it: tell the user an admin turns
it on with `hi server solidcraft on`, on the app's machine.

| The user wants | Do |
|---|---|
| A GLB, STL or OBJ shown | three.js alone |
| STEP, IGES, FreeCAD (`.FCStd`), Rhino (`.3dm`) or 3MF shown | Make a GLB once, at upload; three.js shows it |
| Size, volume, number of parts | The report the same run gives |
| A picture (a list, an email, Slack) | `snapshot` |
| A part in sizes people choose | A design with parameters, and `--param` |
| A part made or changed | A command script, checked by measuring |
| People to edit CAD by hand in the page | Not here yet: say so |

**SolidWorks (`.SLDPRT`, `.SLDASM`) and Fusion (`.f3d`) files can't be
read**, by this or by other open libraries. Refuse them at upload, and ask
for a STEP export. The last ending counts: `part.stp.SLDPRT` is a
SolidWorks file.

## Show a CAD file

Two files beside this one do it. Copy them into the app and change them as
it needs; they have no other dependency than three.js (`bun add three` and
`bun add -d @types/three`).

- `convert.ts`, on the server: `convertModel(bytes, name, folder)` gives
  the GLB's path, the outer size, the volume and the parts. It keeps each
  file once by its contents, runs one conversion at a time, stops one that
  takes too long, and throws `ModelError` with a sentence for people.
- `viewer.ts`, in the page: `showModel(element, url)` draws the GLB, fits
  it, and lets people turn it. Call what it returns when the element goes.

**An assembly keeps its structure in the GLB:** a group for each
subassembly and part, by its name in the file, with its bodies inside. One
part can have many loose bodies: a pin header has one for each pin. So an
exploded view, a part list, a click on a part and hiding one work on the
**groups that hold meshes, not on the meshes**. Else the pins fly apart
one by one. The same part used twice is two groups.

**Tell people when something was left out.** SolidCraft can leave out a
face or a body it can't read, and still make the model. `convertModel`
gives these as `warnings`: show the page's own short sentence, such as "5
faces could not be read, so the model has gaps", near the model.

Keep the folder in `$HI_DATA_DIR`, and keep the original file: it is the
truth, and the GLB can be made again.

A small part takes about a second and 50 MB; a 3 MB one took 7 seconds and
460 MB; an assembly of 17 MB with 93 bodies took 26 seconds and 2.3 GB.
SolidCraft keeps what it read, in its home: the next command on the same
file took 1 to 4 seconds. So:

- Never convert while a page loads. Convert at upload, and show that it is
  working.
- A big assembly can take minutes. When people will upload those, answer
  the upload at once, convert after it, and report it as a job ($HI_JOBS_DIR).
- The app's box has a memory limit, 4 GB unless an admin changed it.

## Commands

```bash
"$SOLIDCRAFT_CLI" run --in part.step --allow-errors --quiet --out part.glb --json-out part.json
"$SOLIDCRAFT_CLI" snapshot part.step --out part.png --no-grid --no-axes --transparent
"$SOLIDCRAFT_CLI" run design.sc --param "width=80 mm" --out part.step --out part.stl
"$SOLIDCRAFT_CLI" run change.json --in part.step --param-check strict --out new.step --json-out new.json
```

- `--out` can be given several times: `.glb`, `.stl`, `.3mf`, `.obj`,
  `.step`. `.sc` is SolidCraft's own design, with its history.
- The endings decide the format, for reading and writing. A file saved as
  `upload` or `part.glb.tmp` is refused.
- The report has `bodies` (each `name`, `bbox`, `volume_mm3`, `closed`) and
  `total`, in millimetres. The GLB is in metres, with Y up.
- **Don't show `mass_g`** unless the user gave the material: for an
  imported file it comes from a default density that means nothing.
- STL and OBJ files don't say their unit: the sizes are right only if the
  file was drawn in millimetres. Say so in the page.
- A body with `closed: false` is only a surface: it has no volume. Say
  "unknown", not 0.

## Make or change a part

Read the program's own guide first: `"$SOLIDCRAFT_CLI" skill
solidcraft-modeling`, then `"$SOLIDCRAFT_CLI" skill solidcraft-modeling
reference.md`. `"$SOLIDCRAFT_CLI" commands hole` finds a command, and
`commands --id solid.hole` gives its settings. A script is a JSON list of
`{"command": ..., "params": {...}}`. Don't add its MCP server to the box:
the commands do the same for less.

- **Always `--param-check strict`.** Without it a misspelt setting is
  ignored, and the part comes out wrong with no error.
- **Measure after every change**, against a number you worked out first. A
  cut that meets no material reports success.
- An imported file's bodies sit in a component of their own: a cut names
  its body, `"targets": ["<body>"]`.
- Look at a `snapshot` too, from more than one side (`--view front`).
- STEP keeps the shape, `.sc` also keeps the history and parameters. Keep
  both for a part people will change again.

Say what you checked, and that a person must check a part before it is
made or relied on. SolidCraft is young, and it can be wrong.

## Test it

The viewer needs a browser, which this box may not have. Test the server
side on a real file: the GLB is there, the size and volume are right, a
SolidWorks file and a broken file are refused in words people understand.
Then give the preview link, and ask the user to look at the model.
