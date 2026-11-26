import assert from "node:assert/strict";
import { test } from "node:test";
import { base64Of, fileSize, isImage, pastedName, tooMuch } from "../src/attach.ts";

test("images show as thumbnails and other files as chips", () => {
  assert.ok(isImage("image/png"));
  assert.ok(isImage("image/webp"));
  assert.ok(!isImage("image/svg+xml"), "an SVG could run scripts: it is a file");
  assert.ok(!isImage("text/plain"));
  assert.ok(!isImage(undefined));
});

test("a message carries up to the megabytes the settings say", () => {
  assert.ok(!tooMuch([{ size: 1 << 20 }, { size: 1 << 20 }], 2));
  assert.ok(tooMuch([{ size: 1 << 20 }, { size: (1 << 20) + 1 }], 2));
});

test("a file's bytes go as the base64 of its data: address", () => {
  assert.equal(base64Of("data:image/png;base64,iVBORw0KGgo="), "iVBORw0KGgo=");
  assert.equal(base64Of("data:,plain"), "");
});

test("a screenshot pasted without a name gets one by when it was taken", () => {
  const at = new Date(2026, 10, 26, 9, 5, 7);
  assert.equal(pastedName("image.png", "image/png", at), "screenshot-20261126-090507.png");
  assert.equal(pastedName("", "image/jpeg", at), "screenshot-20261126-090507.jpg");
  assert.equal(pastedName("app.log", "text/plain", at), "app.log");
  assert.equal(fileSize(512), "512 B");
  assert.equal(fileSize(2048), "2 KB");
  assert.equal(fileSize(3 * (1 << 20)), "3 MB");
  assert.equal(fileSize(1.5 * (1 << 20)), "1.5 MB");
});
