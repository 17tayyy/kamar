import assert from "node:assert/strict";
import { test } from "vitest";
import type { PullQuestions, PullView, Round } from "~/data/work";
import { isOpen, plain, proofCount, pullLines, pullOpens, type Words } from "./fold";

// words says each piece in English, with the strings of the interface, so that a line reads as on the page.
const strings: Record<string, string> = {
  "fold.toSettleN": "{n} to settle",
  "fold.settledN": "{n} settled",
  "fold.untoldN": "{n} decided without asking",
  "fold.risk.high.one": "1 high",
  "fold.risk.medium.one": "1 medium",
  "fold.risk.low": "{n} low",
  "fold.pointsN": "{n} points",
  "pull.newRisks.one": "1 new risk",
  "pull.noRisks": "no risks",
};
const say = (key: string, vars: Record<string, string | number> = {}) => (strings[key] ?? key).replace(/\{(\w+)\}/g, (_, k) => String(vars[k]));
const words: Words = {
  t: say,
  tn: (key, n, vars = {}) => say(n === 1 && key + ".one" in strings ? key + ".one" : key, { n, ...vars }),
  usd: (n) => "$" + n.toFixed(2),
  ago: (when) => "ago(" + when + ")",
  state: (s) => "state:" + s,
};

const file = (name: string) => ({ name, kind: "image" as const, size: 1, url: "" });

const round = (number: number, more: Partial<Round> = {}): Round => ({ number, turns: 3, ...more });

test("a point of when a task is done counts as proven only with every file kept and no reason it could not", () => {
  const r = round(1, {
    proofs: [{ point: "a", files: ["a.png"] }, { point: "b", files: ["b.png", "gone.png"] }, { point: "c", files: ["c.png"], not_done: "no screen" }, { point: "d" }],
    evidence: [file("a.png"), file("b.png"), file("c.png")],
  });
  assert.deepEqual(proofCount(r), [1, 4]);
});

test("a block is open as the user left it, else when it needs them, else as they keep it, else by default", () => {
  const opens = { base: ["resumen"], attention: ["revisor"] };
  assert.equal(isOpen("resumen", opens, {}, {}), true);
  assert.equal(isOpen("pruebas", opens, {}, {}), false);
  assert.equal(isOpen("pruebas", opens, { pruebas: true }, {}), true);
  assert.equal(isOpen("resumen", opens, { resumen: false }, {}), false);
  assert.equal(isOpen("revisor", opens, { revisor: false }, {}), true);
  assert.equal(isOpen("revisor", opens, { revisor: false }, { revisor: false }), false);
  assert.equal(isOpen("pruebas", opens, { pruebas: true }, { pruebas: false }), false);
});

function pull(brief: Partial<NonNullable<PullView["brief"]>> | undefined): PullView {
  return {
    pull: "acme/web#7",
    title: "Fix the pager",
    files_touched: [
      { path: "a.go", status: "modified", additions: 10, deletions: 2 },
      { path: "b.go", status: "added", additions: 5, deletions: 0 },
    ],
    brief: brief && { summary: "It fixes the pager.", why: "", read_commit: "abc", ...brief },
  } as PullView;
}

const questions = (answered: boolean[]): PullQuestions =>
  ({
    questions: answered.map((a, i) => ({
      id: "q" + i,
      decision: { what: "d" + i },
      ask: { question: "", options: [], recommended: 1 },
      answer: a ? { choice: "keep" } : undefined,
    })),
  }) as unknown as PullQuestions;

test("a pull request's lines say what each block holds", () => {
  const p = pull({
    risks: [
      { level: "low", what: "a" },
      { level: "medium", what: "b", new: true },
      { level: "low", what: "c" },
    ],
    decisions: [{ what: "d0" }, { what: "d1" }, { what: "d2" }],
    check: ["one", "two", "three"],
    changes: [
      { area: "api", what: "" },
      { area: "web", what: "" },
    ],
    beyond: "\n**Renames** the [pager](x) too.\nAnd more.",
  });
  assert.deepEqual(pullLines(p, questions([false, true]), words), {
    decisiones: "1 to settle, 1 decided without asking",
    mirar: "3 points",
    riesgos: "1 medium, 2 low, 1 new risk",
    zonas: "api, web",
    demas: "Renames the pager too.",
  });
  const bare = pullLines(pull(undefined), undefined, words);
  assert.equal(bare.riesgos, "no risks");
  assert.equal(bare.decisiones, "");
  assert.equal(pullLines(pull({}), questions([true, true]), words).decisiones, "2 settled");
});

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

test("a pull request opens its decisions while one waits, and its risks when one is high or new", () => {
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "low", what: "" }] }), questions([true])), { base: [], attention: [] });
  const drafted = { questions: [{ id: "q0", decision: { what: "d0" }, answer: { choice: "change", draft: "Add a test" } }] } as unknown as PullQuestions;
  assert.deepEqual(pullOpens(pull({}), drafted).attention, ["decisiones"], "a comment that waits for the user's OK");
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "high", what: "" }] }), questions([false])).attention, ["decisiones", "riesgos"]);
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "low", what: "", new: true }] })).attention, ["riesgos"]);
});
