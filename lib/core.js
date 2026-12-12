// Shared domain logic for the Vercel API. Mirrors main.go (self-hosted).
import crypto from "node:crypto";

export const LIMITS = {
  nameRunes: 20,
  authorRunes: 20,
  messageRunes: 200,
  ornamentsPerTree: 300,
  photoBytes: 4 * 1024 * 1024, // Vercel Functions cap request bodies at ~4.5MB
};

export const VISIBILITIES = ["whisper", "christmas", "public"];

const ID_ALPHABET = "abcdefghijklmnopqrstuvwxyz0123456789";

export function randomID(n) {
  const bytes = crypto.randomBytes(n);
  return [...bytes].map(b => ID_ALPHABET[b % ID_ALPHABET.length]).join("");
}

export function randomHex(nBytes) {
  return crypto.randomBytes(nBytes).toString("hex");
}

export function hashToken(token) {
  return crypto.createHash("sha256").update(token).digest("hex");
}

export function isOwner(tree, token) {
  if (!tree || !token) return false;
  const a = Buffer.from(hashToken(token));
  const b = Buffer.from(tree.ownerHash || "");
  return a.length === b.length && crypto.timingSafeEqual(a, b);
}

export function cleanText(value, maxRunes) {
  if (typeof value !== "string") return null;
  const s = value.trim();
  if (!s || [...s].length > maxRunes) return null;
  return s;
}

// Next Dec 25 00:00 in UTC+8, strictly after now. Returns ISO string.
export function nextChristmasUnlock(now = new Date()) {
  const offsetMs = 8 * 3600 * 1000;
  const local = new Date(now.getTime() + offsetMs);
  let unlockLocal = Date.UTC(local.getUTCFullYear(), 11, 25, 0, 0, 0);
  if (local.getTime() >= unlockLocal) {
    unlockLocal = Date.UTC(local.getUTCFullYear() + 1, 11, 25, 0, 0, 0);
  }
  return new Date(unlockLocal - offsetMs).toISOString();
}

// Copy of the ornament with the message withheld when this viewer
// may not see it yet (whisper for non-owners, christmas before unlock).
export function ornamentForViewer(orn, owner, now = new Date()) {
  const view = { ...orn };
  if (orn.visibility === "whisper" && !owner) {
    view.message = "";
    view.locked = true;
  } else if (orn.visibility === "christmas" && now < new Date(orn.unlockAt)) {
    view.message = "";
    view.locked = true;
  }
  return view;
}

// Spot inside the tree triangle (x, y in % of the tree box).
export function ornamentPos(existing) {
  const angle = existing * 2.399963;
  let radius = 8 + 34 * Math.sqrt((existing + 1) / 40);
  if (radius > 42) radius = 42;
  let y = 52 + radius * Math.sin(angle) * 0.92;
  if (y < 14) y = 14 + Math.random() * 8;
  if (y > 92) y = 84 + Math.random() * 8;
  const half = 6 + (y - 10) * 0.42;
  let x = 50 + radius * Math.cos(angle) * 0.8;
  if (x < 50 - half) x = 50 - half + Math.random() * 6;
  if (x > 50 + half) x = 50 + half - Math.random() * 6;
  return { x, y };
}

// Magic-byte image sniffing; returns content type or null.
export function sniffImage(buf) {
  if (buf.length < 12) return null;
  if (buf[0] === 0xff && buf[1] === 0xd8 && buf[2] === 0xff) return "image/jpeg";
  if (buf.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))) return "image/png";
  if (buf.subarray(0, 6).toString("ascii").startsWith("GIF8")) return "image/gif";
  if (buf.subarray(0, 4).toString("ascii") === "RIFF" && buf.subarray(8, 12).toString("ascii") === "WEBP") return "image/webp";
  return null;
}

export function extFor(contentType) {
  return { "image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp" }[contentType] || "bin";
}
