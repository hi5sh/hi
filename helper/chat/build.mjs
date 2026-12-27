// Builds the chat's page into dist/, which hi has in its binary:
//   npm ci --ignore-scripts && node build.mjs
// The same sources give the same files, so a test can compare them.
import { build } from "esbuild";
import { createHash } from "node:crypto";
import { gzipSync } from "node:zlib";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url)), out = path.join(here, "dist"), assets = path.join(out, "assets");
fs.rmSync(out, { recursive: true, force: true });
fs.mkdirSync(assets, { recursive: true });
const hash = (data) => createHash("sha256").update(data).digest("hex").slice(0, 10);
const common = { absWorkingDir: here, bundle: true, minify: true, format: "esm", target: ["chrome111", "firefox114", "safari16.4"], legalComments: "none", define: { "process.env.NODE_ENV": '"production"' } };

const worker = fs.readFileSync(path.join(here, "node_modules/pdfjs-dist/build/pdf.worker.min.mjs"));
const workerName = "pdf.worker-" + hash(worker) + ".js";
fs.writeFileSync(path.join(assets, workerName), worker);

const made = await build({ ...common, entryPoints: { chat: "src/main.jsx" }, outdir: assets, splitting: true, entryNames: "[name]-[hash]", chunkNames: "[name]-[hash]", assetNames: "[name]-[hash]", jsx: "automatic", loader: { ".txt": "text", ".woff2": "empty", ".woff": "empty", ".ttf": "empty" }, external: ["/geist.woff2", "/geist-mono.woff2"], metafile: true, logLevel: "warning",
  define: { ...common.define, __PDF_WORKER__: JSON.stringify("/assets/" + workerName) } });
const entry = Object.entries(made.metafile.outputs).find(([, o]) => o.entryPoint === "src/main.jsx");
const js = path.basename(entry[0]), css = path.basename(entry[1].cssBundle);
fs.writeFileSync(path.join(out, "index.html"), `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, interactive-widget=resizes-content"><meta name="robots" content="noindex"><meta name="referrer" content="same-origin"><title>Chat</title>
<link rel="icon" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Cpath d='M4 4h16v12H9l-5 4z' fill='%23d97757'/%3E%3C/svg%3E">
<link rel="stylesheet" href="/assets/${css}"><script type="module" src="/assets/${js}"></script></head><body><div id="root"></div><noscript>Chat needs JavaScript: it opens your chats in this browser.</noscript></body></html>
`);
for (const name of fs.readdirSync(assets)) {
  const data = fs.readFileSync(path.join(assets, name));
  if (data.length > 2000) { const z = gzipSync(data, { level: 9 }); z[9] = 255; fs.writeFileSync(path.join(assets, name + ".gz"), z); }
}

// The licence of each package that is in the page, which asks to be with it.
const packages = new Map();
for (const input of [...Object.keys(made.metafile.inputs), "node_modules/pdfjs-dist/build/pdf.worker.min.mjs"]) {
  const at = input.lastIndexOf("node_modules/");
  if (at < 0) continue;
  const folder = input.slice(0, at) + "node_modules/" + input.slice(at + 13).split("/").slice(0, input[at + 13] === "@" ? 2 : 1).join("/");
  if (packages.has(folder)) continue;
  const about = JSON.parse(fs.readFileSync(path.join(here, folder, "package.json"), "utf8"));
  const file = fs.readdirSync(path.join(here, folder)).filter((f) => /^(licen[cs]e|copying|notice)(\.|-|$)/i.test(f)).sort()[0];
  const author = typeof about.author === "string" ? about.author : about.author?.name || "";
  packages.set(folder, { name: about.name + " " + about.version, licence: about.license, text: file ? fs.readFileSync(path.join(here, folder, file), "utf8").trim() : "(its package has no licence file; " + about.license + (author ? ", " + author : "") + ")" });
}
const known = /^(MIT|ISC|BSD-[23]-Clause|Apache-2\.0|0BSD|CC0-1\.0|Unlicense|\(MIT AND Zlib\)|\(MIT OR CC0-1\.0\))$/;
for (const p of packages.values()) if (!known.test(p.licence)) throw new Error(p.name + " has the licence " + p.licence + ": look at it before it goes in the page");
const byName = [...new Map([...packages.values()].map((p) => [p.name, p])).values()].sort((a, b) => (a.name < b.name ? -1 : 1));
fs.writeFileSync(path.join(out, "licenses.txt"), "Chat's page is made with these packages.\n\n" + byName.map((p) => "=== " + p.name + " (" + p.licence + ")\n\n" + p.text + "\n").join("\n"));

// What dist was made from: the test in Go compares it.
const files = ["build.mjs", "package-lock.json", ...fs.readdirSync(path.join(here, "src")).sort().map((f) => "src/" + f)];
const sum = createHash("sha256");
for (const f of files) sum.update(f + "\0").update(fs.readFileSync(path.join(here, f))).update("\0");
fs.writeFileSync(path.join(out, "sources.txt"), sum.digest("hex") + "\n");
if (process.argv.includes("--meta")) fs.writeFileSync(process.argv[process.argv.indexOf("--meta") + 1], JSON.stringify(made.metafile));
for (const name of fs.readdirSync(assets).filter((n) => !n.endsWith(".gz"))) console.log(name, (fs.statSync(path.join(assets, name)).size / 1e3).toFixed(0) + " kB");
