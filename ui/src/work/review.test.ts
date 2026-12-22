import assert from "node:assert/strict";
import { test } from "vitest";
import type { PullLine, PullQuestions, TaskLine } from "~/data/work";
import type { Wait } from "~/pages/NowPage";
import {
  answersTo,
  itemOf,
  landed,
  noticeOf,
  pending,
  questionsOf,
  run,
  StepFailed,
  stillWaiting,
  splitOf,
  stepsOf,
  tally,
  type ReviewDecision,
  type ReviewOption,
} from "./review";

const now = Date.parse("2026-11-26T12:00:00Z");

function pull(n: number, more: Partial<PullLine> = {}): Wait {
  const p: PullLine = {
    pull: "acme/web#" + n,
    title: "fix " + n,
    author: "bo",
    state: "open",
    created: "2026-11-26T10:00:00Z",
    url: "https://github.com/acme/web/pull/" + n,
    head_sha: "sha" + n,
    files: 2,
    additions: 10,
    deletions: 3,
    brief_status: "fresh",
    ...more,
  };
  return { key: `pull:${p.pull}:10:3:open`, type: p.task ? "kamar" : "others", repo: "acme/web", kind: "pull", at: p.created, pull: p };
}

function asks(): Wait {
  const task: TaskLine = {
    id: "t1",
    state: "waiting",
    repo: "acme/web",
    task: "Rename the table\nmore",
    created: "2026-11-26T09:00:00Z",
    question: "Rename it?",
    decision: {
      question: "Rename it?",
      options: [
        { option: 1, label: "Yes", effect: "renames it" },
        { option: 2, label: "No" },
      ],
      recommended: 2,
    },
  };
  return { key: "ask:t1:Rename it?", type: "questions", repo: "acme/web", kind: "ask", at: task.created, task };
}

const option = (does: ReviewOption["does"], more: Partial<ReviewOption> = {}): ReviewOption => ({ label: does, effect: "", does, ...more });

test("a wait is read as the review's server takes it", () => {
  const p = itemOf(pull(7, { brief: { summary: "Signs it.", why: "An audit.", high_risks: ["old widgets"] }, overlaps_with: [9] }), now);
  assert.equal(p.id, "pull:acme/web#7:10:3:open");
  assert.equal(p.lines, 13);
  assert.equal(p.age, "2h");
  assert.deepEqual(p.high_risks, ["old widgets"]);
  assert.deepEqual(p.overlaps, [9]);
  assert.equal(p.mine, false);
  const a = itemOf(asks(), now);
  assert.equal(a.title, "Rename the table");
  assert.deepEqual(a.options, ["Yes: renames it", "No"]);
  assert.equal(a.picked, 2);
});

test("merging merges at the head the user saw", () => {
  const steps = stepsOf(option("merge"), [pull(7)], "", "rebase");
  assert.deepEqual(steps, [{ call: "/pulls/acme/web/7/act", body: { action: "merge", method: "rebase", sha: "sha7" }, item: "pull:acme/web#7:10:3:open" }]);
  assert.throws(() => stepsOf(option("merge"), [pull(8, { head_sha: "" })]));
  assert.throws(() => stepsOf(option("merge"), [pull(8, { state: "draft" })]));
  assert.throws(() => stepsOf(option("merge"), [asks()]));
});

test("a batch merges each of its pull requests", () => {
  const steps = stepsOf(option("merge"), [pull(1), pull(2), pull(3)]);
  assert.deepEqual(
    steps.map((s) => ("call" in s ? s.call : "")),
    ["/pulls/acme/web/1/act", "/pulls/acme/web/2/act", "/pulls/acme/web/3/act"],
  );
});

test("an answer goes to the task as its own option", () => {
  assert.deepEqual(stepsOf(option("answer", { answer: 2 }), [asks()]), [{ call: "/tasks/t1/answer", body: { option: 2 }, item: "ask:t1:Rename it?" }]);
  assert.throws(() => stepsOf(option("answer", { answer: 3 }), [asks()]));
  assert.deepEqual(stepsOf(option("reply"), [asks()], " keep it "), [{ call: "/tasks/t1/answer", body: { answer: "keep it" }, item: "ask:t1:Rename it?" }]);
  assert.throws(() => stepsOf(option("reply"), [asks()], "  "));
});

test("leaving for later or taking a batch apart does nothing", async () => {
  for (const does of ["later", "split"] as const) {
    const steps = stepsOf(option(does), [pull(1), asks()]);
    assert.deepEqual(steps, []);
    const calls: string[] = [];
    await run(steps, async (p) => void calls.push(p));
    assert.deepEqual(calls, []);
  }
});

test("asking for changes on someone else's pull request publishes nothing: it drafts a review comment that waits", async () => {
  const steps = stepsOf(option("changes", { draft: "Add a test" }), [pull(7)], "Add a test, please");
  assert.deepEqual(steps, [{ call: "/pulls/acme/web/7/changes", body: { body: "Add a test, please" }, item: "pull:acme/web#7:10:3:open" }]);
  const calls: string[] = [];
  await run(steps, async (p) => void calls.push(p));
  assert.deepEqual(calls, ["/pulls/acme/web/7/changes"], "only the draft, which waits for the user's OK; nothing goes to /act");
});

test("asking for changes on a task's pull request tells its agent", () => {
  assert.deepEqual(stepsOf(option("changes"), [pull(7, { task: "t9" })], "Rename the flag"), [
    { call: "/tasks/t9/answer", body: { answer: "Rename the flag" }, item: "pull:acme/web#7:10:3:open" },
  ]);
});

test("a proposal is approved whole, its tasks left waiting as the inbox's own button leaves them, or rejected", () => {
  const p: Wait = {
    key: "proposal:p1",
    type: "questions",
    kind: "proposal",
    at: "",
    proposal: { id: "p1", why: "Two tasks", items: [{ kind: "task" }, { kind: "note" }], created: "" },
  };
  assert.deepEqual(stepsOf(option("approve"), [p]), [{ call: "/proposals/p1/decide", body: { keep: [1, 2], start: false }, item: "proposal:p1" }]);
  assert.deepEqual(stepsOf(option("reject"), [p]), [{ call: "/proposals/p1/decide", body: { keep: [] }, item: "proposal:p1" }]);
});

test("a batch taken apart is a decision for each, with its own options", () => {
  const waits = new Map([pull(1), pull(2, { state: "draft" })].map((w) => [w.key, w]));
  const batch: ReviewDecision = {
    items: [...waits.keys()],
    title: "2 fixes",
    summary: "",
    why: "",
    unasked: "",
    facts: [],
    question: "",
    options: [option("merge"), option("split")],
    recommended: 1,
  };
  const one = splitOf(batch, waits);
  assert.equal(one.length, 2);
  assert.deepEqual(one[0].items, ["pull:acme/web#1:10:3:open"]);
  assert.deepEqual(
    one[0].options.map((o) => o.does),
    ["merge", "changes", "later"],
  );
  assert.deepEqual(
    one[1].options.map((o) => o.does),
    ["look", "later"],
  );
});

test("the summary counts what each decision did, a batch by its size", () => {
  const got = tally(
    [
      { does: "merge", label: "" },
      { does: "answer", label: "" },
      { does: "later", label: "" },
      { does: "changes", label: "", draft: true },
    ],
    [8, 1, 1, 1],
  );
  assert.equal(got.merged, 8);
  assert.equal(got.answered, 1);
  assert.equal(got.later, 1);
  assert.equal(got.drafts, 1);
});

test("a notice goes with its key, which is what the review is kept by", () => {
  const n = noticeOf({ key: "notice:run:t1", group: "run", title: "«x» runs", at: "2026-11-26T11:00:00Z" }, now);
  assert.equal(n.key, "notice:run:t1");
  assert.equal(n.age, "1h");
});

test("a batch that fails half way says which failed and which merged, and a second go skips those", async () => {
  const batch = [pull(1), pull(2), pull(3)];
  const steps = stepsOf(option("merge"), batch);
  let failed: StepFailed | undefined;
  await run(steps, async (path) => {
    if (path.includes("/2/")) throw new Error("not mergeable");
  }).catch((e) => (failed = e));
  assert.ok(failed instanceof StepFailed);
  assert.equal(failed!.item, batch[1].key);
  assert.deepEqual(failed!.done, [batch[0].key]);
  assert.equal(failed!.message, "not mergeable");
  const now = [batch[1], batch[2]];
  assert.deepEqual(
    stillWaiting(batch, now).map((w) => w.key),
    [batch[1].key, batch[2].key],
  );
});

test("the decisions of a pull request are read by what each says", () => {
  const w = {
    key: "decisions:acme/web#8:q1,q2",
    type: "others",
    repo: "acme/web",
    kind: "decisions",
    at: "2026-11-26T10:00:00Z",
    decisions: {
      pull: "acme/web#8",
      repo: "acme/web",
      number: 8,
      title: "Greet in uppercase",
      author: "bo",
      public: false,
      updated: "",
      questions: [
        { id: "q1", decision: { what: "Uppercase" } },
        { id: "q2", decision: { what: "Three marks" } },
      ],
    },
  } as unknown as Wait;
  const it = itemOf(w, now);
  assert.equal(it.summary, "Uppercase · Three marks");
  assert.equal(it.title, "Greet in uppercase");
});

function decisionsWait(): Wait {
  const pq = {
    pull: "acme/web#8",
    repo: "acme/web",
    number: 8,
    title: "Greet in uppercase",
    author: "bo",
    public: false,
    updated: "",
    questions: [
      {
        id: "q1",
        decision: { what: "Uppercase", instead: "lowercase" },
        ask: {
          question: "Uppercase",
          options: [
            { label: "", do: "keep" },
            { label: "", do: "change" },
            { label: "", do: "talk" },
          ],
          recommended: 2,
        },
      },
      { id: "q2", decision: { what: "Three marks" }, ask: { question: "Three marks", options: [], recommended: 1 }, answer: { choice: "keep" } },
      { id: "changes-1", decision: { what: "The changes you ask for" }, ask: { question: "", options: [], recommended: 1 }, answer: { choice: "change", draft: "Add a test" } },
    ],
  } as unknown as PullQuestions;
  return { key: "decisions:acme/web#8:q1,changes-1", type: "others", repo: "acme/web", kind: "decisions", at: "", decisions: pq };
}

test("each decision of a pull request that waits is a decision of the review, answered where it is", () => {
  const w = decisionsWait();
  if (w.kind !== "decisions") throw new Error();
  const ds = questionsOf(w.key, w.decisions);
  assert.deepEqual(
    ds.map((d) => d.part),
    ["q1", "changes-1"],
    "the one answered is left out",
  );
  const [q1, draft] = ds;
  assert.deepEqual(
    q1.options.map((o) => o.does + (o.pd ? ":" + o.pd : "")),
    ["decide:keep", "decide:change", "decide:talk", "later"],
  );
  assert.equal(q1.recommended, 2, "as kamar recommends");
  assert.deepEqual(stepsOf(q1.options[1], [w]), [{ call: "/pulls/acme/web/8/decisions/q1", body: { option: 2 }, item: w.key }]);
  assert.deepEqual(
    draft.options.map((o) => o.does),
    ["publish", "drop", "later"],
  );
  assert.equal(draft.options[0].draft, "Add a test");
  assert.deepEqual(stepsOf(draft.options[0], [w], "Add a test, please"), [
    { call: "/pulls/acme/web/8/decisions/changes-1/draft", body: { action: "publish", body: "Add a test, please" }, item: w.key },
  ]);
  assert.deepEqual(stepsOf(draft.options[1], [w]), [{ call: "/pulls/acme/web/8/decisions/changes-1/draft", body: { action: "drop" }, item: w.key }]);
  assert.ok(!pending(w.decisions.questions[1]));
});

test("what went to kamar as the page closed is taken once the inbox no longer waits for it", () => {
  const d = (items: string[], part?: string): ReviewDecision => ({ title: "", why: "", items, options: [], part }) as unknown as ReviewDecision;
  const did = (does: ReviewOption["does"], draft?: boolean, sent: string[] = []) => ({ does, label: "", draft, sent });
  const batch = [pull(1), pull(2)];
  const both = d(batch.map((w) => w.key));
  assert.equal(landed(did("merge"), both, batch, [asks()]), true);
  assert.equal(landed(did("merge"), both, batch, [pull(2)]), false);
  // One pushed to since is another wait of the same pull request, still to merge.
  assert.equal(landed(did("merge"), both, batch, [{ ...pull(2), key: "pull:acme/web#2:11:3:open" }]), false);
  assert.equal(landed(did("answer"), d([asks().key]), [asks()], [asks()]), false);
  assert.equal(landed(did("answer"), d([asks().key]), [asks()], []), true);

  const row = (id: string, answer?: object): Wait =>
    ({ key: `decisions:acme/web#1:${id}`, type: "questions", kind: "decisions", at: "", decisions: { pull: "acme/web#1", questions: [{ id, answer }] } }) as unknown as Wait;
  const one = d([row("q1").key], "q1");
  assert.equal(landed(did("decide"), one, [row("q1")], [row("q1")]), false);
  assert.equal(landed(did("decide"), one, [row("q1")], [row("q1", { choice: "talk", at: "10:00" })]), true);
  // One that was left to talk over has that answer until kamar takes the new one, also once its proposal is written.
  const talked = row("q1", { choice: "talk", at: "09:00" });
  const said = answersTo(one, [talked], [talked]);
  assert.equal(landed(did("decide", false, said), one, [talked], [talked]), false);
  assert.equal(landed(did("decide", false, said), one, [talked], [row("q1", { choice: "talk", at: "09:00", proposal: "Split it" })]), false);
  assert.equal(landed(did("decide", false, said), one, [talked], [row("q1", { choice: "change", draft: "Split it", at: "10:00" })]), true);

  // Changes stay on their pull request: as a draft that waits, or with its task's agent, which the inbox does not show.
  const draft = (id: string, n = 1): Wait => {
    const w = row(id, { choice: "change", draft: "Shorter", at: "10:00" }) as Extract<Wait, { kind: "decisions" }>;
    return { ...w, decisions: { ...w.decisions, pull: "acme/web#" + n } };
  };
  const changes = d([pull(1).key]);
  assert.equal(landed(did("changes", true), changes, [pull(1)], [pull(1)]), false);
  assert.equal(landed(did("changes", true), changes, [pull(1)], [pull(1), draft("changes-1")]), true);
  assert.equal(landed(did("changes"), changes, [pull(1)], [pull(1)]), true);
  // A draft that waited already is not the one that was sent.
  const drafts = answersTo(changes, [pull(1)], [pull(1), draft("changes-1")]);
  assert.equal(landed(did("changes", true, drafts), changes, [pull(1)], [pull(1), draft("changes-1")]), false);
  assert.equal(landed(did("changes", true, drafts), changes, [pull(1)], [pull(1), draft("changes-2")]), true);
  // In a batch, each that waits needs its own.
  assert.equal(landed(did("changes", true), both, batch, [...batch, draft("changes-1")]), false);
  assert.equal(landed(did("changes", true), both, batch, [...batch, draft("changes-1"), draft("changes-2", 2)]), true);
  assert.equal(landed(did("changes", true), both, batch, [pull(1), draft("changes-1")]), true);
});
