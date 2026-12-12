import { storageStatus, storageReady } from "../lib/store.js";
import { sendJSON } from "../lib/http.js";

export default function handler(req, res) {
  sendJSON(res, 200, { ok: true, storageReady: storageReady(), storage: storageStatus });
}
