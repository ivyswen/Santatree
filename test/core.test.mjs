import { test } from "node:test";
import assert from "node:assert/strict";
import {
  randomID, hashToken, isOwner, cleanText,
  nextChristmasUnlock, ornamentForViewer, sniffImage,
} from "../lib/core.js";

test("randomID charset and length", () => {
  const id = randomID(8);
  assert.match(id, /^[a-z0-9]{8}$/);
});

test("owner token check", () => {
  const tree = { ownerHash: hashToken("secret-token") };
  assert.equal(isOwner(tree, "secret-token"), true);
  assert.equal(isOwner(tree, "wrong"), false);
  assert.equal(isOwner(tree, ""), false);
});

test("cleanText bounds", () => {
  assert.equal(cleanText("  小明 ", 20), "小明");
  assert.equal(cleanText("   ", 20), null);
  assert.equal(cleanText("长".repeat(21), 20), null);
  assert.equal(cleanText(42, 20), null);
});

test("christmas unlock is next Dec 25 00:00 UTC+8", () => {
  // Dec 12 in Beijing -> unlock Dec 25 00:00 Beijing = Dec 24 16:00 UTC
  assert.equal(nextChristmasUnlock(new Date("2026-12-12T12:00:00Z")), "2026-12-24T16:00:00.000Z");
  // Dec 26 in Beijing -> next year
  assert.equal(nextChristmasUnlock(new Date("2026-12-26T12:00:00Z")), "2027-12-24T16:00:00.000Z");
});

test("visibility filtering", () => {
  const whisper = { visibility: "whisper", message: "secret" };
  assert.equal(ornamentForViewer(whisper, false).message, "");
  assert.equal(ornamentForViewer(whisper, false).locked, true);
  assert.equal(ornamentForViewer(whisper, true).message, "secret");

  const xmas = { visibility: "christmas", message: "later", unlockAt: "2999-12-24T16:00:00.000Z" };
  assert.equal(ornamentForViewer(xmas, true).message, "");
  const opened = { ...xmas, unlockAt: "2000-12-24T16:00:00.000Z" };
  assert.equal(ornamentForViewer(opened, false).message, "later");

  const pub = { visibility: "public", message: "hi" };
  assert.equal(ornamentForViewer(pub, false).message, "hi");
});

test("sniffImage", () => {
  assert.equal(sniffImage(Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0, 0, 0, 0, 0])), "image/jpeg");
  assert.equal(sniffImage(Buffer.from("not an image at all")), null);
});
