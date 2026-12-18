import { expect, test } from "vitest";
import { attach, nameOf, sizeText } from "./files";

test("a file is read whole, and an image has a preview", async () => {
  const { added, left } = await attach([new File(["hello"], "a.txt", { type: "text/plain" }), new File(["x"], "b.png", { type: "image/png" })], []);
  expect(left).toEqual([]);
  expect(added.map((f) => [f.name, f.size, atob(f.data), f.preview])).toEqual([
    ["a.txt", 5, "hello", undefined],
    ["b.png", 1, "x", "data:image/png;base64,eA=="],
  ]);
});

test("what does not fit with the files already there is left out by name", async () => {
  const first = await attach([new File(["12345"], "a.txt")], [], 8);
  const more = await attach([new File(["12345"], "big.txt"), new File(["1"], "small.txt")], first.added, 8);
  expect(more.left).toEqual(["big.txt"]);
  expect(more.added.map((f) => f.name)).toEqual(["small.txt"]);
});

test("every file of a message has a name of its own", () => {
  expect(nameOf({ name: "", type: "image/png" }, [])).toBe("file.png");
  expect(nameOf({ name: "image.png", type: "image/png" }, ["image.png", "image-2.png"])).toBe("image-3.png");
  expect(nameOf({ name: "Makefile", type: "" }, ["Makefile"])).toBe("Makefile-2");
});

test("sizes are short", () => {
  expect([sizeText(12), sizeText(2048), sizeText(3 * 1024 * 1024)]).toEqual(["12 B", "2 KB", "3.0 MB"]);
});
