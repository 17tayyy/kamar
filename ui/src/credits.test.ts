import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "vitest";

const credit = "Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.";

test("NOTICE names every file adapted from T3 Code, and each carries its credit on top", () => {
  const notice = readFileSync("../NOTICE", "utf8");
  const named = [...notice.matchAll(/^ {2}(ui\/src\/\S+)/gm)].map((m) => m[1]).sort();
  const credited = readdirSync("src", { recursive: true, encoding: "utf8" })
    .filter((f) => /\.(tsx?|css)$/.test(f))
    .filter((f) => readFileSync(join("src", f), "utf8").split("\n")[0].includes(credit))
    .map((f) => "ui/src/" + f.replaceAll("\\", "/"))
    .sort();
  expect(credited.length).toBeGreaterThan(0);
  expect(named).toEqual(credited);
});
