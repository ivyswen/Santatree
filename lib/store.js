// Storage for the Vercel deployment:
//   Upstash Redis  trees, ornaments, rate limits
//   Vercel Blob    ornament photos
// Env vars are injected by the Vercel Marketplace integrations:
//   KV_REST_API_URL / KV_REST_API_TOKEN        (Upstash via Marketplace)
//   UPSTASH_REDIS_REST_URL / _TOKEN            (Upstash direct)
//   BLOB_STORE_ID                              (Vercel Blob, OIDC — default
//                                               for stores connected since
//                                               2026-06; no long-lived token)
//   BLOB_READ_WRITE_TOKEN                      (Vercel Blob, token auth)
// With SANTATREE_MEMORY=1 everything falls back to in-process memory
// (local tests only; data dies with the process).
import { Redis } from "@upstash/redis";
import { put, del } from "@vercel/blob";
import { randomHex, extFor } from "./core.js";

const redisURL = process.env.UPSTASH_REDIS_REST_URL || process.env.KV_REST_API_URL || "";
const redisToken = process.env.UPSTASH_REDIS_REST_TOKEN || process.env.KV_REST_API_TOKEN || "";
const blobToken = process.env.BLOB_READ_WRITE_TOKEN || "";
const blobStoreId = process.env.BLOB_STORE_ID || "";
const useMemory = process.env.SANTATREE_MEMORY === "1";

// Which Blob credential the deployment carries: "token", "oidc", or null.
// OIDC stores inject only BLOB_STORE_ID; @vercel/blob then picks the
// short-lived OIDC token up from the request / VERCEL_OIDC_TOKEN itself.
export function blobAuthFromEnv(env) {
  if (env.BLOB_READ_WRITE_TOKEN) return "token";
  if (env.BLOB_STORE_ID) return "oidc";
  return null;
}

export const storageStatus = {
  redis: Boolean(redisURL && redisToken),
  blob: blobAuthFromEnv(process.env) !== null,
  blobAuth: blobAuthFromEnv(process.env),
  memory: useMemory,
};

// Never pass an empty token: an explicit `token` option wins over OIDC in
// @vercel/blob, so token:"" would break an OIDC-connected store.
function blobOptions() {
  if (blobToken) return { token: blobToken };
  if (blobStoreId) return { storeId: blobStoreId };
  return {};
}

export function storageReady() {
  return useMemory || (storageStatus.redis && storageStatus.blob);
}

const redis = storageStatus.redis ? new Redis({ url: redisURL, token: redisToken }) : null;

// ---- in-memory fallback (tests / local) ----
const mem = { trees: new Map(), ornaments: new Map(), limits: new Map() };

const treeKey = id => `tree:${id}`;
const ornKey = id => `ornaments:${id}`;

export async function createTree(tree) {
  if (useMemory) {
    if (mem.trees.has(tree.id)) return false;
    mem.trees.set(tree.id, tree);
    mem.ornaments.set(tree.id, new Map());
    return true;
  }
  const res = await redis.set(treeKey(tree.id), JSON.stringify(tree), { nx: true });
  return res === "OK";
}

export async function getTree(id) {
  if (useMemory) return mem.trees.get(id) || null;
  const raw = await redis.get(treeKey(id));
  if (!raw) return null;
  return typeof raw === "string" ? JSON.parse(raw) : raw;
}

export async function deleteTree(id) {
  if (useMemory) {
    mem.trees.delete(id);
    mem.ornaments.delete(id);
    return;
  }
  await redis.del(treeKey(id), ornKey(id));
}

export async function listOrnaments(treeId) {
  let list;
  if (useMemory) {
    list = [...(mem.ornaments.get(treeId)?.values() || [])];
  } else {
    const hash = await redis.hgetall(ornKey(treeId));
    list = Object.values(hash || {}).map(v => (typeof v === "string" ? JSON.parse(v) : v));
  }
  return list.sort((a, b) => String(a.createdAt).localeCompare(String(b.createdAt)));
}

export async function addOrnament(treeId, orn) {
  if (useMemory) {
    mem.ornaments.get(treeId)?.set(orn.id, orn);
    return;
  }
  await redis.hset(ornKey(treeId), { [orn.id]: JSON.stringify(orn) });
}

export async function deleteOrnament(treeId, ornId) {
  if (useMemory) return mem.ornaments.get(treeId)?.delete(ornId) || false;
  return (await redis.hdel(ornKey(treeId), ornId)) > 0;
}

// Fixed-window hourly rate limit. Returns true when allowed.
export async function rateAllow(action, ip, limit) {
  const bucket = Math.floor(Date.now() / 3600000);
  const key = `rl:${action}:${ip}:${bucket}`;
  if (useMemory) {
    const n = (mem.limits.get(key) || 0) + 1;
    mem.limits.set(key, n);
    return n <= limit;
  }
  const n = await redis.incr(key);
  if (n === 1) await redis.expire(key, 3700);
  return n <= limit;
}

export async function putPhoto(buffer, contentType) {
  if (useMemory) {
    return `data:${contentType};base64,${buffer.toString("base64")}`;
  }
  const pathname = `photos/${randomHex(16)}.${extFor(contentType)}`;
  const blob = await put(pathname, buffer, {
    access: "public",
    contentType,
    addRandomSuffix: false,
    ...blobOptions(),
  });
  return blob.url;
}

export async function deletePhoto(url) {
  if (useMemory || !url || url.startsWith("data:")) return;
  try {
    await del(url, blobOptions());
  } catch (err) {
    console.error("blob delete failed:", err?.message || err);
  }
}
