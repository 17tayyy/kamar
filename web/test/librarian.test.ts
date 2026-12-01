import assert from "node:assert/strict";
import { test } from "node:test";
import type { LibrarianRun } from "../src/api.ts";
import { applied, proposed, runSays, type Words } from "../src/librarian.ts";

const strings: Record<string, string> = {
  "librarian.title": "The librarian kept {n} notes",
  "librarian.title.one": "The librarian kept 1 note",
  "librarian.titleProposes": "proposes {n} changes",
  "librarian.titleProposes.one": "proposes 1 change",
  "librarian.onlyProposes": "The librarian proposes {n} changes",
  "librarian.onlyProposes.one": "The librarian proposes 1 change",
  "librarian.went": "The librarian went through the brain",
  "librarian.keys": "keys for {n}",
  "librarian.described": "{n} descriptions",
  "librarian.described.one": "1 description",
  "librarian.archived": "{n} archived",
  "librarian.topics": "a map of {n} subjects",
  "librarian.core": "a core of {n}",
  "librarian.read": "{n} most read",
  "librarian.merges": "{n} merges",
  "librarian.merges.one": "1 merge",
  "librarian.fixes": "{n} fixes",
  "librarian.states": "{n} notes of state",
  "librarian.failed": "{n} failed",
  "librarian.held": "the plan held its agents: {why}",
  "librarian.undone": "undone",
  "memory.me": "You",
};
const say = (key: string, vars: Record<string, string | number> = {}) => (strings[key] ?? key).replace(/\{(\w+)\}/g, (_, k) => String(vars[k]));
const words: Words = { t: say, tn: (key, n, vars = {}) => say(n === 1 && key + ".one" in strings ? key + ".one" : key, { n, ...vars }) };

test("a run of the librarian says what it wrote and what it proposes, shelf by shelf", () => {
  const run: LibrarianRun = {
    at: "2026-12-01T04:00:00Z",
    by: "time",
    shelves: [
      { shelf: "acme", keys: ["a", "b"], described: ["c"], archived: ["d", "e"], topics: 6, core: 4, read: 7, ops: ["x", "y"], merges: 1, states: 2 },
      { shelf: "me", keys: ["f"], ops: ["z"] },
    ],
  };
  assert.deepEqual(runSays(run, words), {
    title: "The librarian kept 6 notes · proposes 3 changes",
    detail: "acme: keys for 2, 1 description, 2 archived, a map of 6 subjects, a core of 4, 7 most read, 1 merge, 2 notes of state · You: keys for 1",
  });
  assert.equal(applied(run), true);
  assert.equal(proposed(run), 3);
});

test("a run that only proposes, held by the plan and undone, says so", () => {
  const run: LibrarianRun = { at: "x", by: "hand", held: "the plan is at 95% of the week", undone: "y", shelves: [{ shelf: "acme", fixes: 1 }] };
  assert.deepEqual(runSays(run, words), {
    title: "The librarian proposes 1 change",
    detail: "acme: 1 fixes · the plan held its agents: the plan is at 95% of the week · undone",
  });
  assert.equal(applied(run), false);
  assert.equal(runSays({ at: "x", by: "time", shelves: [{ shelf: "acme", topics: 3, ops: ["m"] }] }, words).title, "The librarian went through the brain");
});
