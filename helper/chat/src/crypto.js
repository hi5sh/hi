// The chat's locks, in the browser: the same shapes as
// internal/cli/chat_crypto.go. Both sides' tests read test/vectors.json.
import { argon2id } from "hash-wasm";
import wordsText from "./words.txt";

const encoder = new TextEncoder();
const decoder = new TextDecoder();
export const bytes = (text) => encoder.encode(text);
export const text = (data) => decoder.decode(data);
export const random = (n) => crypto.getRandomValues(new Uint8Array(n));
// An ID has 128 bits of chance, so two devices never make the same.
export const newID = () => hex(random(16));
export const hex = (data) => Array.from(data, (b) => b.toString(16).padStart(2, "0")).join("");

export function toBase64(data) {
  let out = "";
  for (let i = 0; i < data.length; i += 0x8000) out += String.fromCharCode.apply(null, data.subarray(i, i + 0x8000));
  return btoa(out);
}
export function fromBase64(value) {
  const raw = atob(value || "");
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}
function join(...parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) { out.set(p, at); at += p.length; }
  return out;
}

const hkdf = async (key, salt, info) => new Uint8Array(await crypto.subtle.deriveBits(
  { name: "HKDF", hash: "SHA-256", salt, info: bytes(info) },
  await crypto.subtle.importKey("raw", key, "HKDF", false, ["deriveBits"]), 256));
export const derive = (key, info) => hkdf(key, new Uint8Array(0), info);

// stretch is auth and wrap, from a PIN: auth goes to the server, wrap
// never does.
export async function stretch(pin, salt, kdf) {
  // A server that asks for less than this isn't the one we know.
  if (kdf.m < 19 * 1024 || kdf.t < 2 || kdf.p < 1 || kdf.m > 1024 * 1024 || kdf.t > 20) throw new Error("The server asked for a PIN lock that is too weak. Tell the IT team.");
  const out = await argon2id({ password: pin, salt, iterations: kdf.t, memorySize: kdf.m, parallelism: kdf.p, hashLength: 64, outputType: "binary" });
  return { auth: out.slice(0, 32), wrap: out.slice(32) };
}
export const pinLock = (wrap, part) => derive(join(wrap, part), "hi chat pin lock v1");
export const recoveryKeys = async (words) => ({ auth: await derive(words, "hi chat recovery auth v1"), lock: await derive(words, "hi chat recovery lock v1") });

export const about = (person, kind, id) => bytes("hi chat v1\n" + person + "\n" + kind + "\n" + id);

const aes = (key, use) => crypto.subtle.importKey("raw", key, "AES-GCM", false, use);

// lock is AES-256-GCM: version 1, 12 bytes nonce, box.
export async function lock(key, plain, what) {
  const nonce = random(12);
  const box = await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce, additionalData: what }, key instanceof CryptoKey ? key : await aes(key, ["encrypt"]), plain);
  return join(new Uint8Array([1]), nonce, new Uint8Array(box));
}
export async function open(key, box, what) {
  if (box.length < 29 || box[0] !== 1) throw new Error("This can't be opened.");
  try {
    return new Uint8Array(await crypto.subtle.decrypt({ name: "AES-GCM", iv: box.slice(1, 13), additionalData: what }, key instanceof CryptoKey ? key : await aes(key, ["decrypt"]), box.slice(13)));
  } catch {
    throw new Error("This can't be opened: another key locked it, or it was changed.");
  }
}
export const lockKey = (raw) => aes(raw, ["encrypt", "decrypt"]);

const curve = { name: "ECDH", namedCurve: "P-256" };
export async function newPair() {
  const pair = await crypto.subtle.generateKey(curve, true, ["deriveBits"]);
  return { public: new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey)), private: new Uint8Array(await crypto.subtle.exportKey("pkcs8", pair.privateKey)) };
}

// openSealed opens what the server locked for the person: version 2, 65
// bytes its key for this box, 12 bytes nonce, box.
export async function openSealed(privateKey, publicKey, box, what) {
  if (box.length < 1 + 65 + 12 + 16 || box[0] !== 2) throw new Error("This can't be opened.");
  const once = box.slice(1, 66);
  const mine = await crypto.subtle.importKey("pkcs8", privateKey, curve, false, ["deriveBits"]);
  const shared = new Uint8Array(await crypto.subtle.deriveBits({ name: "ECDH", public: await crypto.subtle.importKey("raw", once, curve, false, []) }, mine, 256));
  const key = await hkdf(shared, join(once, publicKey), "hi chat sealed v1");
  try {
    return new Uint8Array(await crypto.subtle.decrypt({ name: "AES-GCM", iv: box.slice(66, 78), additionalData: what }, await aes(key, ["decrypt"]), box.slice(78)));
  } catch {
    throw new Error("This can't be opened.");
  }
}

// ---- the recovery key: 24 words, 256 bits and an 8-bit checksum (BIP39)
const words = wordsText.trim().split(/\s+/);
export async function toWords(entropy) {
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", entropy));
  const all = join(entropy, sum.slice(0, 1));
  return Array.from({ length: 24 }, (_, i) => {
    let index = 0;
    for (let b = i * 11; b < i * 11 + 11; b++) index = index << 1 | (all[b >> 3] >> (7 - b % 8) & 1);
    return words[index];
  });
}
export async function fromWords(typed) {
  // As typed or pasted: numbers before the words don't matter.
  const list = typed.toLowerCase().replace(/[0-9]+[.):]?/g, " ").split(/[\s,;]+/).filter(Boolean);
  if (list.length !== 24) throw new Error("The recovery key has 24 words; this has " + list.length + ".");
  const all = new Uint8Array(33);
  list.forEach((word, i) => {
    const index = words.indexOf(word);
    if (index < 0) throw new Error("Word " + (i + 1) + ", “" + word + "”, isn't one of the recovery key's words.");
    for (let b = 0; b < 11; b++) if (index >> (10 - b) & 1) all[(i * 11 + b) >> 3] |= 1 << (7 - (i * 11 + b) % 8);
  });
  const entropy = all.slice(0, 32);
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", entropy));
  if (sum[0] !== all[32]) throw new Error("A word is wrong, or two have changed places.");
  return entropy;
}
