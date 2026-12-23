# People edit a part by hand

SolidCraft's own editor runs in the page: sketches, holes, roundings,
assemblies, and undo. hi serves it at `/__hi/cad/` on the app's own
address, while SolidCraft is on. Don't copy it into the app.

Use it for people who know CAD. For anyone else, `makePart` with a few
fields, or a chat, is easier ([making.md](making.md)).

## The code

Copy `solidcraft.ts`, `designs.ts` and `editor.ts` into the app.

On the server:

```ts
// The text the editor opens. After the first save, give saved.design's text instead.
const text = await designText("/data/uploads/bracket.step", folder);

// What the editor gave. Makes the GLB, the STEP file, the size and the volume.
const saved = await saveDesign(await request.text(), folder);
```

In the page:

```ts
const editor = await openEditor(element, text, "Bracket");
saveButton.onclick = () => editor.save((text) => post("/api/parts/7", text));
closeButton.onclick = async () => {
  if (!(await editor.changed()) || confirm("Close without saving?")) editor.close();
};
```

`post` must throw when the server doesn't answer with success: only then
does the editor keep the change as unsaved.

## The page

- **The app has the Save and Close buttons**, outside the frame. The
  editor has none.
- Give the frame the whole window: at least 1000 by 600. It is not for
  phones: show those the viewer.
- **Load it only when someone chooses Edit.** The first visit downloads
  about 100 MB. It shows its own progress. After that it took 3 seconds
  for a small part, and 10 for one of 3 MB.
- Show the warnings of `saveDesign`: a step that doesn't work is left out.
- After a save, show the new GLB with `viewer.ts`, and its numbers.

## The rules

- **Keep the original STEP file.** Keep each save too, so people can go
  back: `saveDesign` never writes over one.
- Keep `saved.design`, and open that one next time. It has the history and
  the sizes. A STEP file has only the shape.
- **Two people can edit at once, and the last save wins.** Keep the `id` of
  the save each person opened. When it isn't the newest any more, tell
  them, and don't save over it.
- A design of more than 16 MB as text can't be edited here: about 15 MB of
  STEP. `designText` says so in words for people.
- `saveDesign` refuses a design that links other design files. A link is a
  path on the server, and could name another person's file. Leave this in.
- Check who may save, as for any other change in the app. The text comes
  from the browser, and can be anything.
- **Don't change the editor's files or its name.** Its licence allows the
  program as it is.

## Test it

The editor is on the app's Stage and production addresses. A server you
start in this box doesn't have it: `openEditor` says so there. Test
`designText` and `saveDesign` here with a real file: the volume before
and after must be the same when nothing changed. Then ask the user to
open the editor on Stage, change something, save, and open it again.
