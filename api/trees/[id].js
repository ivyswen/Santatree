import { isOwner, ornamentForViewer } from "../../lib/core.js";
import { getTree, listOrnaments, deleteTree, deletePhoto } from "../../lib/store.js";
import { sendJSON, sendError, requireStorage } from "../../lib/http.js";

export default async function handler(req, res) {
  if (!requireStorage(res)) return;
  const tree = await getTree(req.query.id);
  if (!tree) return sendError(res, 404, "这棵树不存在");
  const owner = isOwner(tree, req.headers["x-owner-token"]);

  if (req.method === "GET") {
    const ornaments = (await listOrnaments(tree.id)).map(o => ornamentForViewer(o, owner));
    return sendJSON(res, 200, {
      id: tree.id,
      name: tree.name,
      createdAt: tree.createdAt,
      isOwner: owner,
      ornaments,
    });
  }
  if (req.method === "DELETE") {
    if (!owner) return sendError(res, 403, "只有树的主人能删除");
    for (const orn of await listOrnaments(tree.id)) {
      await deletePhoto(orn.photo);
    }
    await deleteTree(tree.id);
    res.statusCode = 204;
    return res.end();
  }
  return sendError(res, 405, "method not allowed");
}
