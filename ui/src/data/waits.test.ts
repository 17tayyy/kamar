import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { waitsOf } from "./waits";

test("what waits for the user is what kamar's summary counts", () => {
  const { keys, ...from } = JSON.parse(readFileSync("../internal/api/testdata/waits.json", "utf8"));
  expect(waitsOf(from).map((w) => w.key)).toEqual(keys);
});
