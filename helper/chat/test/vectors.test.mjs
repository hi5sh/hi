// The browser's half of the known answers in vectors.json; the server's is
// internal/cli/chat_crypto_test.go. node --test test/vectors.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { build } from "esbuild";

const made = await build({ entryPoints: [new URL("../src/crypto.js", import.meta.url).pathname], bundle: true, write: false, format: "esm", platform: "browser", loader: { ".txt": "text" } });
const c = await import("data:text/javascript;base64," + Buffer.from(made.outputFiles[0].contents).toString("base64"));
const v = JSON.parse(readFileSync(new URL("vectors.json", import.meta.url), "utf8"));
const b = c.fromBase64;

test("the PIN's lock", async () => {
  const { auth, wrap } = await c.stretch(v.pin, b(v.salt), v.kdf);
  assert.equal(c.toBase64(auth), v.auth);
  assert.equal(c.toBase64(wrap), v.wrap);
  assert.equal(c.toBase64(await c.pinLock(wrap, b(v.part))), v.lock);
  await assert.rejects(c.stretch(v.pin, b(v.salt), { m: 1024, t: 1, p: 1 }), /too weak/);
});

test("the recovery key", async () => {
  assert.equal((await c.toWords(b(v.entropy))).join(" "), v.words);
  assert.equal(c.toBase64(await c.fromWords(v.words)), v.entropy);
  assert.equal((await c.toWords(new Uint8Array(32))).join(" "), v.old_words);
  const numbered = v.words.split(" ").map((word, i) => i + 1 + ". " + word.toUpperCase()).join("\n");
  assert.equal(c.toBase64(await c.fromWords(numbered)), v.entropy);
  const { auth, lock } = await c.recoveryKeys(b(v.entropy));
  assert.equal(c.toBase64(auth), v.recovery_auth);
  assert.equal(c.toBase64(lock), v.recovery_lock);
  const list = v.words.split(" ");
  await assert.rejects(c.fromWords(list.slice(1).join(" ")), /24 words/);
  await assert.rejects(c.fromWords(["hammmer", ...list.slice(1)].join(" ")), /Word 1/);
  await assert.rejects(c.fromWords(["zoo", ...list.slice(1)].join(" ")), /wrong/);
});

test("the boxes", async () => {
  const what = c.about(v.person, v.kind, v.id);
  assert.equal(c.text(await c.open(b(v.lock), b(v.box), what)), v.plain);
  assert.equal(c.text(await c.openSealed(b(v.private), b(v.public), b(v.sealed), what)), v.plain);
  await assert.rejects(c.open(b(v.lock), b(v.box), c.about(v.person, "file", v.id)));
  const again = await c.lock(b(v.lock), c.bytes(v.plain), what);
  assert.equal(c.text(await c.open(b(v.lock), again, what)), v.plain);
});
