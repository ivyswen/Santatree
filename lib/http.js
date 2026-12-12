// Small HTTP helpers shared by the API functions.
import Busboy from "busboy";
import { storageReady } from "./store.js";

export function sendJSON(res, code, value) {
  res.statusCode = code;
  res.setHeader("Content-Type", "application/json; charset=utf-8");
  res.end(JSON.stringify(value));
}

export function sendError(res, code, message) {
  sendJSON(res, code, { error: message });
}

// Returns true when storage is configured; otherwise answers 503.
export function requireStorage(res) {
  if (storageReady()) return true;
  sendError(res, 503, "存储未配置：请在 Vercel 项目的 Storage 里添加 Upstash Redis 和 Vercel Blob，然后重新部署");
  return false;
}

export function clientIP(req) {
  const xff = req.headers["x-forwarded-for"];
  if (xff) return String(xff).split(",")[0].trim();
  return req.socket?.remoteAddress || "unknown";
}

export async function readJSON(req, maxBytes = 4096) {
  const chunks = [];
  let size = 0;
  for await (const chunk of req) {
    size += chunk.length;
    if (size > maxBytes) throw new Error("body too large");
    chunks.push(chunk);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8"));
}

// Parses multipart/form-data into { fields, photo } where photo is
// { buffer, filename, mimeType } or null. Rejects oversized photos.
export function readMultipart(req, maxPhotoBytes) {
  return new Promise((resolve, reject) => {
    const fields = {};
    let photo = null;
    let photoTooLarge = false;
    const bb = Busboy({
      headers: req.headers,
      limits: { fileSize: maxPhotoBytes, files: 1, fields: 10, fieldSize: 4096 },
    });
    bb.on("field", (name, value) => {
      fields[name] = value;
    });
    bb.on("file", (name, stream, info) => {
      const chunks = [];
      stream.on("data", c => chunks.push(c));
      stream.on("limit", () => {
        photoTooLarge = true;
      });
      stream.on("end", () => {
        if (name === "photo" && chunks.length) {
          photo = { buffer: Buffer.concat(chunks), filename: info.filename, mimeType: info.mimeType };
        }
      });
    });
    bb.on("error", reject);
    bb.on("close", () => {
      if (photoTooLarge) reject(Object.assign(new Error("photo too large"), { code: "PHOTO_TOO_LARGE" }));
      else resolve({ fields, photo });
    });
    req.pipe(bb);
  });
}
