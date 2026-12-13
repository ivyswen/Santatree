import { test } from "node:test";
import assert from "node:assert/strict";

process.env.SANTATREE_MEMORY = "1";
const { blobAuthFromEnv } = await import("../lib/store.js");

test("blob auth detection: token, oidc, none", () => {
  assert.equal(blobAuthFromEnv({ BLOB_READ_WRITE_TOKEN: "vercel_blob_rw_x" }), "token");
  // OIDC-connected store (default since 2026-06): only BLOB_STORE_ID is set.
  assert.equal(blobAuthFromEnv({ BLOB_STORE_ID: "store_abc" }), "oidc");
  assert.equal(blobAuthFromEnv({}), null);
  assert.equal(blobAuthFromEnv({ BLOB_READ_WRITE_TOKEN: "", BLOB_STORE_ID: "" }), null);
});
