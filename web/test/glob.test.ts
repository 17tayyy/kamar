import { test } from "node:test";
import assert from "node:assert/strict";
import { globs } from "../src/glob.ts";

test("the default globs close lockfiles, snapshots, minified and built files", () => {
  const closed = globs(["**/pnpm-lock.yaml", "**/dist/**", "**/*.min.js", "**/*.snap"]);
  for (const p of ["pnpm-lock.yaml", "web/pnpm-lock.yaml", "dist/a.js", "web/dist/x/y.js", "app.min.js", "a/b.test.ts.snap"]) assert.ok(closed(p), p);
  for (const p of ["src/main.ts", "distance.go", "my-pnpm-lock.yaml", "app.min.json", "redist/a.js"]) assert.ok(!closed(p), p);
});

test("a star stays within a folder and a question mark is one character", () => {
  const closed = globs(["gen/*.go", "v?.txt"]);
  assert.ok(closed("gen/a.go"));
  assert.ok(!closed("gen/sub/a.go"));
  assert.ok(closed("v1.txt"));
  assert.ok(!closed("v10.txt"));
});

test("no globs close nothing", () => {
  assert.ok(!globs([])("any"));
  assert.ok(!globs(["  "])("any"));
});
