// Files put in a chat or a project: read here in the browser as far as it
// can, so the server gets only text or a smaller picture, and only when a
// question is asked.
import { ask } from "./api.js";
import * as c from "./crypto.js";

export const accept = "image/*,.pdf,.txt,.md,.csv,.tsv,.json,.xml,.yaml,.yml,.toml,.ini,.log,.html,.css,.js,.jsx,.ts,.tsx,.py,.go,.rs,.java,.c,.h,.cpp,.cs,.rb,.php,.sh,.sql,.r,.tex,.docx,.xlsx,.pptx";
const most = 40e6, textMost = 400000;

// picture makes one no larger than a model looks at.
async function picture(file) {
  let image;
  try { image = await createImageBitmap(file); } catch { throw new Error(file.name + " isn't a picture this browser can read."); }
  const size = Math.min(1, 2048 / Math.max(image.width, image.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(image.width * size)); canvas.height = Math.max(1, Math.round(image.height * size));
  const g = canvas.getContext("2d");
  const flat = file.type !== "image/png" || file.size > 3e6;
  if (flat) { g.fillStyle = "#fff"; g.fillRect(0, 0, canvas.width, canvas.height); }
  g.drawImage(image, 0, 0, canvas.width, canvas.height);
  return blobPart(file.name, await new Promise((ok) => canvas.toBlob(ok, flat ? "image/jpeg" : "image/png", 0.88)));
}
async function blobPart(name, blob) {
  const data = new Uint8Array(await blob.arrayBuffer());
  return { t: "image", name, mime: blob.type, size: data.length, data, url: "data:" + blob.type + ";base64," + c.toBase64(data) };
}

// readPDF gives a PDF's text, and pictures of the pages that have none.
async function readPDF(file, tell) {
  const pdf = await import("pdfjs-dist");
  pdf.GlobalWorkerOptions.workerSrc = __PDF_WORKER__;
  let doc, job;
  try { job = pdf.getDocument({ data: new Uint8Array(await file.arrayBuffer()), isEvalSupported: false, enableXfa: false, disableFontFace: true, useSystemFonts: false }); doc = await job.promise; } catch (e) {
    throw new Error(file.name + (e?.name === "PasswordException" ? " has a password. Save a copy without one." : " can't be read as a PDF."));
  }
  const texts = [], pictures = [];
  let letters = 0;
  for (let n = 1; n <= doc.numPages && letters < textMost; n++) {
    tell?.("page " + n + " of " + doc.numPages);
    const page = await doc.getPage(n);
    let text = "", last = null;
    for (const item of (await page.getTextContent()).items) {
      if (item.str === undefined) continue;
      if (last && Math.abs(item.transform[5] - last.transform[5]) > 2 && !text.endsWith("\n")) text += "\n";
      text += item.str + (item.hasEOL ? "\n" : "");
      last = item;
    }
    text = text.trim();
    if (text.replace(/\s/g, "").length < 40 && pictures.length < 20) {
      const size = page.getViewport({ scale: 1 }), view = page.getViewport({ scale: Math.min(2, 1600 / Math.max(size.width, size.height)) });
      const canvas = document.createElement("canvas");
      canvas.width = Math.ceil(view.width); canvas.height = Math.ceil(view.height);
      await page.render({ canvasContext: canvas.getContext("2d"), viewport: view, canvas }).promise;
      pictures.push(await blobPart(file.name + ", page " + n, await new Promise((ok) => canvas.toBlob(ok, "image/jpeg", 0.85))));
    }
    if (text) { texts.push("[page " + n + "]\n" + text); letters += text.length; }
    page.cleanup();
  }
  await job.destroy();
  return { text: texts.join("\n\n"), pictures };
}

const office = /\.(docx|xlsx|pptx)$/i;
// readFile is a file as the parts of a message.
export async function readFile(file, tell) {
  if (file.size > most) throw new Error(file.name + " is larger than 40 MB.");
  if (file.type.startsWith("image/") && file.type !== "image/svg+xml") return [await picture(file)];
  let text = "", pictures = [];
  if (file.type === "application/pdf" || /\.pdf$/i.test(file.name)) ({ text, pictures } = await readPDF(file, tell));
  else if (office.test(file.name)) {
    tell?.("reading");
    const kind = file.name.match(office)[1].toLowerCase();
    text = (await (await ask("/api/read?kind=" + kind, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: file })).json()).text;
  } else {
    const data = new Uint8Array(await file.arrayBuffer());
    if (data.subarray(0, 8000).includes(0)) throw new Error(file.name + " isn't a kind of file Chat can read.");
    text = new TextDecoder().decode(data);
  }
  if (text.length > textMost) text = text.slice(0, textMost) + "\n\n[the file goes on; the rest is left out]";
  if (!text.trim() && !pictures.length) throw new Error("There is no text in " + file.name + ".");
  return [...(text.trim() ? [{ t: "file", name: file.name, size: file.size, mime: file.type, text }] : []), ...pictures];
}
