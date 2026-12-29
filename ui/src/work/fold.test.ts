import assert from "node:assert/strict";
import { test } from "vitest";
import { plain } from "./fold";

test("a line of markdown loses its marks, and keeps the names it says as they are", () => {
  const lines: [string, string][] = [
    ["The answers go in `pull_answers`, since #186.", "The answers go in pull_answers, since #186."],
    ["Moves pull_answers and review_notes out of a -> b", "Moves pull_answers and review_notes out of a -> b"],
    ["#186 and `*.go` with *.ts, 2 * 3 * 4", "#186 and *.go with *.ts, 2 * 3 * 4"],
    ["**Renames** the _old_ [`page_of`](x), ***now***", "Renames the old page_of, now"],
    ["**Keeps `pull_answers`**: _pull_answers_ and `__init__`", "Keeps pull_answers: pull_answers and __init__"],
    ["## What it does", "What it does"],
    ["> * quoted", "quoted"],
    ["Fix the CI of `main` in **acme/shop**", "Fix the CI of main in acme/shop"],
    ["Read KAMAR_RELEASE_TEST_TOKEN from task_replies", "Read KAMAR_RELEASE_TEST_TOKEN from task_replies"],
    // Cut, the mark that lost its pair goes too.
    ["Fix the CI of `main and the rest…", "Fix the CI of main and the rest…"],
    ["Keeps `a` and **what is bold…", "Keeps a and what is bold…"],
    ["Runs *.go and more…", "Runs *.go and more…"],
  ];
  for (const [md, text] of lines) assert.equal(plain(md), text);
});
