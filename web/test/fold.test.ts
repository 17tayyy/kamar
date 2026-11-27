import assert from "node:assert/strict";
import { test } from "node:test";
import type { PullQuestions, PullView, Round, TaskView } from "../src/api.ts";
import { isOpen, pullLines, pullOpens, taskLines, taskOpens, type Words } from "../src/fold.ts";

// words says each piece in English, with the strings of the interface, so that a line reads as on the page.
const strings: Record<string, string> = {
  "fold.proofs": "{n} of {of}",
  "fold.approved": "approved",
  "fold.changesAsked": "changes asked",
  "fold.minorsN": "{n} minor findings",
  "fold.minorsN.one": "1 minor finding",
  "fold.lastAgo": "the last {when}",
  "fold.learnedN": "learned {n} notes",
  "fold.learnedN.one": "learned 1 note",
  "fold.toSettleN": "{n} to settle",
  "fold.settledN": "{n} settled",
  "fold.untoldN": "{n} decided without asking",
  "fold.risk.high.one": "1 high",
  "fold.risk.medium.one": "1 medium",
  "fold.risk.low": "{n} low",
  "fold.pointsN": "{n} points",
  "fold.filesN": "{n} files",
  "pull.newRisks.one": "1 new risk",
  "pull.noRisks": "no risks",
  "task.roundsN": "{n} rounds",
  "task.roundsN.one": "1 round",
  "task.part.findingsN.one": "1 finding",
  "task.part.noProofs": "No proofs yet",
  "task.part.noReview": "No review yet",
  "task.part.noActivity": "Nothing yet",
  "task.part.noMore": "Nothing more yet",
  "evidence.count": "{n} files of evidence",
  "task.resume": "Go on in Claude Code",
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

function task(more: Partial<TaskView> = {}): TaskView {
  return { id: "t1", repo: "acme/web", task: "Fix the pager", state: "done", source: "web", asked: "Fix the pager", wants_pr: true, ...more } as TaskView;
}

const round = (number: number, more: Partial<Round> = {}): Round => ({ number, turns: 3, ...more });

test("a task's lines say what each block holds", () => {
  const proofs = ["a", "b", "c", "d"].map((p) => ({ point: p, files: [p + ".png"] }));
  const t = task({
    rounds: [
      round(1, { ended: "r1", review: { approved: false, summary: "", findings: [{ file: "a.go", severity: "major", problem: "x" }] } }),
      round(2, { ended: "r2" }),
      round(3, {
        ended: "r3",
        proofs: proofs as Round["proofs"],
        evidence: proofs.map((p) => file(p.point + ".png")),
        review: { approved: true, summary: "ok", findings: [{ file: "b.go", severity: "minor", problem: "y" }] },
      }),
    ],
    notes: [{ name: "a", outcome: "kept" }, { name: "b", outcome: "waiting" }],
    cost: { usd: 4.2, parts: [] },
  });
  assert.deepEqual(taskLines(t, words), {
    resumen: "state:done",
    pruebas: "4 of 4",
    revisor: "approved, 1 minor finding",
    actividad: "3 rounds, the last ago(r3)",
    mas: "learned 2 notes · $4.20",
  });
});

test("a task's lines say when a block has nothing yet", () => {
  assert.deepEqual(taskLines(task({ state: "running", rounds: [] }), words), {
    resumen: "state:running",
    pruebas: "No proofs yet",
    revisor: "No review yet",
    actividad: "Nothing yet",
    mas: "Nothing more yet",
  });
  const one = taskLines(task({ rounds: [round(1, { worked: "w1", evidence: [file("a.log")], review: { approved: false, summary: "", findings: [{ file: "a", severity: "blocker", problem: "" }] } })] }), words);
  assert.equal(one.pruebas, "1 files of evidence");
  assert.equal(one.revisor, "changes asked, 1 finding");
  assert.equal(one.actividad, "1 round, ago(w1)");
});

test("the summary opens always, the reviewer when its findings or the task wait for the user", () => {
  const found = { approved: true, summary: "", findings: [{ file: "a", severity: "minor", problem: "" }] };
  assert.deepEqual(taskOpens(task({ rounds: [round(1, { review: { approved: true, summary: "" } })] })), { base: ["resumen"], attention: [] });
  assert.deepEqual(taskOpens(task({ can_go_on: true, rounds: [round(1, { review: found })] })).attention, ["revisor"]);
  assert.deepEqual(taskOpens(task({ state: "running", rounds: [round(1, { review: found })] })).attention, ["revisor"]);
  // Findings of a round the agent already went on from, or that nobody can send back, do not wait for anyone.
  assert.deepEqual(taskOpens(task({ can_go_on: true, rounds: [round(1, { review: found }), round(2)] })).attention, []);
  assert.deepEqual(taskOpens(task({ rounds: [round(1, { review: found })] })).attention, []);
  for (const state of ["waiting", "needs_human", "failed"] as const) assert.deepEqual(taskOpens(task({ state })).attention, ["revisor"]);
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
    questions: answered.map((a, i) => ({ id: "q" + i, decision: { what: "d" + i }, ask: { question: "", options: [], recommended: 1 }, answer: a ? { choice: "keep" } : undefined })),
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
    ficheros: "2 files · +15 −2",
  });
  const bare = pullLines(pull(undefined), undefined, words);
  assert.equal(bare.riesgos, "no risks");
  assert.equal(bare.decisiones, "");
  assert.equal(pullLines(pull({}), questions([true, true]), words).decisiones, "2 settled");
});

test("a pull request opens its decisions while one waits, and its risks when one is high or new", () => {
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "low", what: "" }] }), questions([true])), { base: [], attention: [] });
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "high", what: "" }] }), questions([false])).attention, ["decisiones", "riesgos"]);
  assert.deepEqual(pullOpens(pull({ risks: [{ level: "low", what: "", new: true }] })).attention, ["riesgos"]);
});
