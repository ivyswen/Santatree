import { isOwner } from "../../../../lib/core.js";
import { getTree, listOrnaments, deleteOrnament, deletePhoto } from "../../../../lib/store.js";
import { sendError, requireStorage } from "../../../../lib/http.js";

export default async function handler(req, res) {
  if (req.method !== "DELETE") return sendError(res, 405, "method not allowed");
  if (!requireStorage(res)) return;
  const tree = await getTree(req.query.id);
  if (!tree) return sendError(res, 404, "这棵树不存在");
  if (!isOwner(tree, req.headers["x-owner-token"])) {
    return sendError(res, 403, "只有树的主人能摘下装饰");
  }
  const orn = (await listOrnaments(tree.id)).find(o => o.id === req.query.oid);
  if (!orn) return sendError(res, 404, "这个装饰不存在");
  await deleteOrnament(tree.id, orn.id);
  await deletePhoto(orn.photo);
  res.statusCode = 204;
  res.end();
}
