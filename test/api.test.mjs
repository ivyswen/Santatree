import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import http from "node:http";

process.env.SANTATREE_MEMORY = "1";

let server, base;
before(async () => {
  const { default: trees } = await import("../api/trees.js");
  const { default: treeById } = await import("../api/trees/[id].js");
  const { default: ornaments } = await import("../api/trees/[id]/ornaments.js");
  const { default: ornamentById } = await import("../api/trees/[id]/ornaments/[oid].js");
  server = http.createServer(async (req, res) => {
    const url = new URL(req.url, "http://localhost");
    req.query = Object.fromEntries(url.searchParams);
    try {
      let m;
      if (url.pathname === "/api/trees") return await trees(req, res);
      if ((m = url.pathname.match(/^\/api\/trees\/([^/]+)\/ornaments\/([^/]+)$/))) {
        req.query.id = m[1]; req.query.oid = m[2];
        return await ornamentById(req, res);
      }
      if ((m = url.pathname.match(/^\/api\/trees\/([^/]+)\/ornaments$/))) {
        req.query.id = m[1];
        return await ornaments(req, res);
      }
      if ((m = url.pathname.match(/^\/api\/trees\/([^/]+)$/))) {
        req.query.id = m[1];
        return await treeById(req, res);
      }
      res.statusCode = 404; res.end();
    } catch (err) {
      res.statusCode = 500; res.end(String(err));
    }
  });
  await new Promise(r => server.listen(0, r));
  base = `http://127.0.0.1:${server.address().port}`;
});

after(() => server.close());

const JPEG = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 0x4a, 0x46, 0x49, 0x46, 0, 1, 1, 0, 0, 1, 0, 1, 0, 0, 0xff, 0xd9]);

async function createTree() {
  const resp = await fetch(base + "/api/trees", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: "小明" }),
  });
  assert.equal(resp.status, 201);
  return resp.json();
}

async function hang(id, fields, withPhoto = true) {
  const fd = new FormData();
  for (const [k, v] of Object.entries(fields)) fd.append(k, v);
  if (withPhoto) fd.append("photo", new Blob([JPEG], { type: "image/jpeg" }), "photo.jpg");
  return fetch(`${base}/api/trees/${id}/ornaments`, { method: "POST", body: fd });
}

test("full flow: create, hang, visibility, owner delete", async () => {
  const { id, ownerToken, sharePath } = await createTree();
  assert.match(id, /^[a-z0-9]{8}$/);
  assert.equal(sharePath, "/t/" + id);

  // photo mandatory
  let resp = await hang(id, { author: "朋友", message: "hi" }, false);
  assert.equal(resp.status, 400);

  resp = await hang(id, { author: "朋友", message: "悄悄话内容", visibility: "whisper" });
  assert.equal(resp.status, 201);
  const orn = await resp.json();
  assert.ok(orn.photo.startsWith("data:image/jpeg"));

  resp = await hang(id, { author: "朋友", message: "公开内容", visibility: "public" });
  assert.equal(resp.status, 201);

  // guest view hides whisper
  let view = await (await fetch(`${base}/api/trees/${id}`)).json();
  assert.equal(view.isOwner, false);
  assert.equal(view.ornaments.length, 2);
  assert.ok(!JSON.stringify(view).includes("悄悄话内容"));
  assert.ok(JSON.stringify(view).includes("公开内容"));

  // owner view sees whisper
  view = await (await fetch(`${base}/api/trees/${id}`, { headers: { "X-Owner-Token": ownerToken } })).json();
  assert.equal(view.isOwner, true);
  assert.ok(JSON.stringify(view).includes("悄悄话内容"));

  // delete without token forbidden, with token ok
  resp = await fetch(`${base}/api/trees/${id}/ornaments/${orn.id}`, { method: "DELETE" });
  assert.equal(resp.status, 403);
  resp = await fetch(`${base}/api/trees/${id}/ornaments/${orn.id}`, {
    method: "DELETE", headers: { "X-Owner-Token": ownerToken },
  });
  assert.equal(resp.status, 204);
});

test("validation and 404", async () => {
  let resp = await fetch(base + "/api/trees", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: "" }),
  });
  assert.equal(resp.status, 400);
  resp = await fetch(base + "/api/trees/nope1234");
  assert.equal(resp.status, 404);
});
