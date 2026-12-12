import {
  randomID, cleanText, ornamentPos, sniffImage,
  nextChristmasUnlock, VISIBILITIES, LIMITS,
} from "../../../lib/core.js";
import { getTree, listOrnaments, addOrnament, rateAllow, putPhoto, deletePhoto } from "../../../lib/store.js";
import { sendJSON, sendError, requireStorage, clientIP, readMultipart } from "../../../lib/http.js";

export default async function handler(req, res) {
  if (req.method !== "POST") return sendError(res, 405, "method not allowed");
  if (!requireStorage(res)) return;
  if (!(await rateAllow("ornament", clientIP(req), 60))) {
    return sendError(res, 429, "挂得太快啦，稍后再试");
  }
  const tree = await getTree(req.query.id);
  if (!tree) return sendError(res, 404, "这棵树不存在");

  let form;
  try {
    form = await readMultipart(req, LIMITS.photoBytes);
  } catch (err) {
    if (err.code === "PHOTO_TOO_LARGE") return sendError(res, 400, "照片太大了，换一张小一点的");
    return sendError(res, 400, "表单格式不对");
  }
  const author = cleanText(form.fields.author, LIMITS.authorRunes);
  if (!author) return sendError(res, 400, "昵称要在 1–20 个字之间");
  const message = cleanText(form.fields.message, LIMITS.messageRunes);
  if (!message) return sendError(res, 400, "留言要在 1–200 个字之间");
  const visibility = form.fields.visibility || "whisper";
  if (!VISIBILITIES.includes(visibility)) return sendError(res, 400, "可见范围不对");
  if (!form.photo) return sendError(res, 400, "先选一张照片吧 📷");
  const contentType = sniffImage(form.photo.buffer);
  if (!contentType) return sendError(res, 400, "照片读不出来，换一张试试");

  const existing = await listOrnaments(tree.id);
  if (existing.length >= LIMITS.ornamentsPerTree) {
    return sendError(res, 409, "这棵树已经挂满啦");
  }

  const photoURL = await putPhoto(form.photo.buffer, contentType);
  const { x, y } = ornamentPos(existing.length);
  const orn = {
    id: randomID(10),
    author,
    message,
    visibility,
    photo: photoURL,
    x,
    y,
    color: Math.floor(Math.random() * 6),
    createdAt: new Date().toISOString(),
  };
  if (visibility === "christmas") orn.unlockAt = nextChristmasUnlock();
  try {
    await addOrnament(tree.id, orn);
  } catch (err) {
    await deletePhoto(photoURL);
    throw err;
  }
  sendJSON(res, 201, orn);
}
