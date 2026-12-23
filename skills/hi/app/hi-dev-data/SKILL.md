---
name: hi-dev-data
description: See the hi app's data from its dev box, and give the preview a fresh fork of production's data. Use when the user asks about the app's data, its size, the preview showing old or wrong data, or wants to test against current production data. Covers hi dev data.
---

# The app's data

```bash
hi dev data          # production's and the preview's data: size, files, when it changed
hi dev data fork     # the preview gets a new fork of production's data now
```

The app keeps its data in a folder of its own (`$HI_DATA_DIR` in the app).
Production's is the people's. The preview runs on a **fork** of it: it
reads production's data as it was when forked, and what it writes stays
its own, so trying things on the preview never changes production.

- When new work goes on the preview, `hi dev preview` forks again if the
  fork is more than 1 hour old. It doesn't when the preview has data of its
  own that production lacks, or when the owners let it start empty. Use
  `hi dev data fork` when the data is stale or a test messed it up. It
  replaces what people tried on the preview.
- Production pauses for a few seconds while it is forked.
- The box can't change production's data. An owner copies the preview's
  data to production, on the dev page (Data).
- To see the data, use the app on the preview, or its API: the data
  isn't in the box.
