// Bytes, text, and new numbers.
const encoder = new TextEncoder();
export const bytes = (text) => encoder.encode(text);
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
// newID has 128 bits of chance, so two devices never make the same.
export const newID = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
