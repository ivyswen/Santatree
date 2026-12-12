import { randomID, randomHex, hashToken, cleanText, LIMITS } from "../lib/core.js";
import { createTree, rateAllow } from "../lib/store.js";
import { sendJSON, sendError, requireStorage, clientIP, readJSON } from "../lib/http.js";

export default async function handler(req, res) {
  if (req.method !== "POST") return sendError(res, 405, "method not allowed");
  if (!requireStorage(res)) return;
  if (!(await rateAllow("create", clientIP(req), 20))) {
    return sendError(res, 429, "种得太快啦，稍后再试");
  }
  let body;
  try {
    body = await readJSON(req);
  } catch {
    return sendError(res, 400, "请求格式不对");
  }
  const name = cleanText(body?.name, LIMITS.nameRunes);
  if (!name) return sendError(res, 400, "名字要在 1–20 个字之间");

  const token = randomHex(16);
  const tree = {
    id: randomID(8),
    name,
    ownerHash: hashToken(token),
    createdAt: new Date().toISOString(),
  };
  while (!(await createTree(tree))) {
    tree.id = randomID(8);
  }
  sendJSON(res, 201, {
    id: tree.id,
    name: tree.name,
    ownerToken: token,
    sharePath: "/t/" + tree.id,
  });
}
