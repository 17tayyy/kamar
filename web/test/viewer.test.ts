import assert from "node:assert/strict";
import { test } from "node:test";
import type { EvidenceFile } from "../src/api.ts";
import { at, clamp, keyStep, pinched, pointed, released, sequence, step, tapped, unzoomed } from "../src/viewer.ts";

const file = (name: string, kind: EvidenceFile["kind"]): EvidenceFile => ({ name, kind, size: 1, url: "" });

const round = [
  file("home.png", "image"),
  file("log.md", "log"),
  file("flow.webm", "video"),
  file("menu.png", "image"),
  file("gates.json", "log"),
  file("dark.png", "image"),
];

test("the viewer passes through the photos and videos in the order the round lists them, without its logs", () => {
  assert.deepEqual(
    sequence(round).map((f) => f.name),
    ["home.png", "flow.webm", "menu.png", "dark.png"],
  );
  assert.deepEqual(sequence(undefined), []);
});

test("→ and ← pass to the next and the previous, and stop at the ends", () => {
  const n = sequence(round).length;
  let i = 0;
  const press = (key: string) => (i = step(i, keyStep(key), n));
  press("ArrowRight");
  assert.equal(i, 1);
  press("ArrowRight");
  press("ArrowRight");
  assert.equal(i, 3);
  press("ArrowRight");
  assert.equal(i, 3, "the last stays the last");
  press("ArrowLeft");
  assert.equal(i, 2);
  press("Enter");
  press("ArrowUp");
  assert.equal(i, 2, "other keys do not pass");
  i = 0;
  press("ArrowLeft");
  assert.equal(i, 0, "the first stays the first");
});

test("a point of when the task is done opens the viewer on its file, among all the round's photos and videos", () => {
  const seq = sequence(round);
  const media = pointed(seq, ["log.md", "menu.png", "flow.webm", "gone.png"]);
  assert.deepEqual(
    media.map((f) => f.name),
    ["menu.png", "flow.webm"],
    "in the point's order, without its logs or files the round did not keep",
  );
  assert.equal(at(seq, media[0].name), 2);
  assert.equal(at(seq, media[1].name), 1);
  assert.equal(at(seq, "log.md"), -1);
});

test("a swipe sideways passes, one down closes, and a short slow one stays", () => {
  assert.equal(released(-120, 4, 300, 390), "next");
  assert.equal(released(120, -4, 300, 390), "prev");
  assert.equal(released(-40, 0, 60, 390), "next", "a quick flick passes though short");
  assert.equal(released(-40, 0, 400, 390), "stay");
  assert.equal(released(4, 140, 300, 390), "close");
  assert.equal(released(0, -140, 300, 390), "stay", "up does not close");
  assert.equal(released(3, 2, 80, 390), "stay");
});

test("a zoomed photo moves only as far as its edges reach the viewer's, and back to whole it does not move", () => {
  assert.deepEqual(clamp({ scale: 2, x: 500, y: -500 }, 390, 220, 390, 700), { scale: 2, x: 195, y: 0 });
  assert.deepEqual(clamp({ scale: 0.6, x: 40, y: 40 }, 390, 220, 390, 700), unzoomed);
  assert.equal(clamp({ scale: 9, x: 0, y: 0 }, 390, 220, 390, 700).scale, 4);
});

test("a pinch keeps the point under the fingers where it was, and a double tap zooms there and back", () => {
  const v = pinched(unzoomed, 100, [50, 20], 200, [50, 20]);
  assert.equal(v.scale, 2);
  assert.deepEqual([v.x, v.y], [-50, -20]);
  assert.deepEqual([v.x + 50 * v.scale, v.y + 20 * v.scale], [50, 20]);
  assert.equal(pinched(unzoomed, 200, [0, 0], 50, [0, 0]).scale, 1, "a pinch does not shrink a photo below whole");

  const z = tapped(unzoomed, [40, -10]);
  assert.equal(z.scale, 2.5);
  assert.deepEqual([z.x + 40 * z.scale, z.y - 10 * z.scale], [40, -10]);
  assert.deepEqual(tapped(z, [0, 0]), unzoomed);
});
