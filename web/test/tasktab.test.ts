import assert from "node:assert/strict";
import { test } from "node:test";
import { tabOf, taskPath } from "../src/tasktab.ts";

test("an old link to a part of a task's review opens its tab", () => {
  assert.equal(tabOf("review", "revisor"), "reviewer");
  assert.equal(tabOf("review", "pruebas"), "proofs");
  assert.equal(tabOf("review", "actividad"), "rounds");
  assert.equal(tabOf("review", "mas"), "session");
  assert.equal(tabOf("review", "resumen"), "summary");
  assert.equal(tabOf("review", ""), "summary");
  assert.equal(tabOf("", "revisor"), "reviewer");
});

test("a tab opens by its name, and an unknown one opens the summary", () => {
  assert.equal(tabOf("", ""), "summary");
  assert.equal(tabOf("changes", ""), "changes");
  assert.equal(tabOf("session", ""), "session");
  assert.equal(tabOf("reviewer", ""), "reviewer");
  assert.equal(tabOf("nope", ""), "summary");
});

test("a task's path names its tab, and the summary has none", () => {
  assert.equal(taskPath("t1"), "/tasks/t1");
  assert.equal(taskPath("t1", "summary"), "/tasks/t1");
  assert.equal(taskPath("t1", "reviewer"), "/tasks/t1?tab=reviewer");
  assert.equal(tabOf(new URLSearchParams(taskPath("t1", "proofs").split("?")[1]).get("tab") || "", ""), "proofs");
});
