// Every name the pages' scripts use is there: the browser's, the
// script's own, or one that hi serves with it. There is no build step to
// say so, and a name that isn't there stops the page only when someone
// gets to that line.
import { expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { parse } from "acorn";
import { analyze } from "eslint-scope";

const helper = join(import.meta.dir, "..");
const read = (...files) => files.map((file) => readFileSync(join(helper, file), "utf8")).join("\n");
const terminal = ["Terminal", "FitAddon", "Unicode11Addon", "WebLinksAddon", "ImageAddon", "SearchAddon", "WebglAddon"];

// The browser's, which happy-dom doesn't have.
const browser = ["AudioContext", "AudioWorkletNode", "FontFace", "Notification", "Path2D", "indexedDB"];

// missing are the names a script uses that nothing defines, with their lines.
function missing(source, served = []) {
  const tree = parse(source, { ecmaVersion: 2024, sourceType: "script", locations: true, ranges: true });
  return analyze(tree, { ecmaVersion: 2024, sourceType: "script" }).globalScope.through
    .map((use) => use.identifier)
    .filter((name) => !(name.name in globalThis) && !browser.includes(name.name) && !served.includes(name.name))
    .map((name) => name.name + " on line " + name.loc.start.line);
}

test("a name that nothing defines is found", () => {
  expect(missing("const a = 1;\nfunction f() { return a + b; }")).toEqual(["b on line 2"]);
});

const pages = {
  "the admin page": [readdirSync(join(helper, "admin/js")).sort().map((file) => "admin/js/" + file), ["hiPresence", ...terminal]],
  "the wall": [["admin/wall.js"], []],
  "the dev page": [["dev/dev.js"], ["hiPresence", "hiCanvas", "hiTalk", ...terminal]],
  "the dev page's board": [["dev/canvas.js"], []],
  "who is on a page": [["dev/presence.js"], []],
  "a talk": [["talk/talk.js"], []],
  "a talk's microphone": [["talk/talk-mic.js"], ["AudioWorkletProcessor", "registerProcessor", "sampleRate"]],
  "the helper": [["../third_party/finder/finder.js", "helper.js"], ["DEV_PAGES"]],
};
for (const [page, [files, served]] of Object.entries(pages)) {
  test("every name is there: " + page, () => expect(missing(read(...files).replace(/^export /gm, ""), served)).toEqual([]));
}
