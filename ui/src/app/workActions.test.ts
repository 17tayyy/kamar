import { expect, test } from "vitest";
import type { Work } from "~/data/whole";
import type { Decision, PullQuestion, PullQuestions, PullView, TaskState, TaskView } from "~/data/work";
import { choicesOf, deedsOf, nextOf, optionsOf, sureOf, unsettled, type Deed } from "./workActions";

const decision: Decision = {
  question: "Who first?",
  recommended: 2,
  options: [
    { option: 1, label: "All at once" },
    { option: 2, label: "The first of the list" },
    { option: 3, label: "Leave it there", does: "cancel" },
  ],
};
const task = (state: TaskState, more: Partial<TaskView> = {}) => ({ id: "a1", state, task: "A task", can_go_on: true, ...more }) as TaskView;
const pull = (state: PullView["state"], more: Partial<PullView> = {}) => ({ pull: "acme/shop#7", state, title: "A pull", ...more }) as PullView;
const waits_turn = { base: "main", behind: 6 };

const cases: [string, Work, Deed[]][] = [
  ["one of the backlog starts, or is discarded", { task: task("backlog") }, ["start", "drop"]],
  ["one in the queue leaves it", { task: task("queued") }, ["stop"]],
  ["a running one is told something or stopped", { task: task("running") }, ["tell", "stop"]],
  ["a running one with its pull request open is not merged under its agent", { task: task("running"), pull: pull("open") }, ["tell", "stop"]],
  ["one that stops has nothing to do", { task: task("stopping") }, []],
  ["a question is answered", { task: task("waiting", { decision }) }, ["answer"]],
  ["a question in words is answered", { task: task("waiting", { question: "Which color?" }) }, ["answer"]],
  ["a question in words whose agent cannot go on takes none", { task: task("waiting", { question: "Which color?", can_go_on: false }) }, []],
  ["a key is given, or gone on without", { task: task("waiting", { secret: "MAIL_KEY" }) }, ["secret", "without"]],
  ["a key whose agent cannot go on is only given", { task: task("waiting", { secret: "MAIL_KEY", can_go_on: false }) }, ["secret"]],
  ["one done is merged or changed", { task: task("done"), pull: pull("open") }, ["merge", "changes"]],
  ["one done whose agent cannot go on is only merged", { task: task("done", { can_go_on: false }), pull: pull("open") }, ["merge"]],
  ["a draft is merged with the same button", { task: task("done"), pull: pull("draft") }, ["merge", "changes"]],
  ["one merged has nothing to do", { task: task("done"), pull: pull("merged") }, []],
  ["one closed has nothing to do", { task: task("done"), pull: pull("closed") }, []],
  ["one done with no pull request is changed", { task: task("done") }, ["changes"]],
  ["one done with no pull request whose agent cannot go on has nothing to do", { task: task("done", { can_go_on: false }) }, []],
  ["one that did not work out is taken up again", { task: task("failed") }, ["resume"]],
  ["one not done is taken up again", { task: task("not_done") }, ["resume"]],
  ["one that needs a person is taken up again", { task: task("needs_human") }, ["resume"]],
  ["one of kamar's own stops is answered", { task: task("needs_human", { decision }) }, ["answer"]],
  ["one that did not work out with its pull request open goes on, or is merged", { task: task("needs_human"), pull: pull("open") }, ["resume", "merge"]],
  ["one that cannot go on starts over", { task: task("failed", { can_go_on: false }) }, ["anew"]],
  ["one that cannot go on with its pull request open starts over, or is merged", { task: task("not_done", { can_go_on: false }), pull: pull("open") }, ["anew", "merge"]],
  ["one that cannot go on whose pull request got in all the same has nothing to do", { task: task("needs_human", { can_go_on: false }), pull: pull("merged") }, []],
  ["one that went in with its pull request has nothing to do, whatever kamar tried after", { task: task("failed"), pull: pull("merged"), went_in: true }, []],
  ["what the user asked after the merge is taken up again", { task: task("failed", { unheard: "And in blue" }), pull: pull("merged") }, ["resume"]],
  [
    "what the user asked after the merge is asked for apart once its agent cannot go on",
    { task: task("failed", { can_go_on: false, unheard: "And in blue" }), pull: pull("merged") },
    ["apart"],
  ],
  ["one that cannot go on whose pull request was closed starts over", { task: task("failed", { can_go_on: false }), pull: pull("closed") }, ["anew"]],
  ["a cancelled one is taken up again", { task: task("cancelled") }, ["resume"]],
  ["a cancelled one with its pull request open is merged too", { task: task("cancelled"), pull: pull("open") }, ["merge", "resume"]],
  ["a cancelled one that cannot go on starts over", { task: task("cancelled", { can_go_on: false }) }, ["anew"]],
  ["someone else's is merged or changed", { pull: pull("open") }, ["merge", "changes"]],
  ["someone else's draft is merged or changed", { pull: pull("draft") }, ["merge", "changes"]],
  ["someone else's merged has nothing to do", { pull: pull("merged") }, []],
  ["one of the user without a task takes no review", { pull: pull("open"), own: true }, ["merge"]],
  ["one that goes in once its checks pass can be held", { task: task("done"), pull: pull("open"), auto: "user" }, ["hold", "changes"]],
  ["one that still goes in on its own is merged now, or held", { task: task("done"), pull: pull("open"), stayed: "review", marked: true }, ["merge", "hold", "changes"]],
  ["one that waits for its turn is put next", { task: task("done"), pull: { ...pull("open"), waits_turn } }, ["merge", "changes"]],
  [
    "one that waits for its turn and goes in on its own is put next, or held",
    { task: task("done"), pull: { ...pull("open"), waits_turn }, auto: "kamar" },
    ["merge", "hold", "changes"],
  ],
  ["someone else's closed has nothing to do", { pull: pull("closed") }, []],
];

test.each(cases)("%s", (_, work, deeds) => {
  expect(deedsOf(work)).toEqual(deeds);
});

test("one behind another does not start, but is discarded", () => {
  expect(deedsOf({ task: task("backlog") }, true)).toEqual(["drop"]);
});

test("the options come with the recommended one first, and those that need an agent that cannot go on are off", () => {
  expect(optionsOf(task("waiting", { decision })).map((o) => [o.option, o.recommended, o.off])).toEqual([
    [2, true, false],
    [1, false, false],
    [3, false, false],
  ]);
  expect(optionsOf(task("waiting", { decision, can_go_on: false })).map((o) => o.off)).toEqual([true, true, false]);
  expect(optionsOf(task("running", { decision }))).toEqual([]);
});

test("a decision's options come with the recommended one first too, and what is talked over waits for last", () => {
  const ask = { question: "", options: (["keep", "change", "talk"] as const).map((o) => ({ label: o, do: o })), recommended: 2 };
  const question = (id: string, answer?: "keep" | "talk") => ({ id, ask, decision: { what: id, instead: "a week" }, answer: answer && { choice: answer } }) as PullQuestion;
  const pq = { pull: "acme/shop#7", questions: [question("d1", "keep"), question("d2", "talk"), question("d3")] } as PullQuestions;
  expect(unsettled(pq).map((q) => q.id)).toEqual(["d2", "d3"]);
  expect(nextOf(pq)?.id).toBe("d3");
  expect(choicesOf(pq, question("d3")).map((o) => [o.option, o.do])).toEqual([
    [2, "change"],
    [1, "keep"],
    [3, "talk"],
  ]);
  expect(choicesOf(pq, question("d2", "talk")).map((o) => o.option)).toEqual([2, 1]);
});

const check = (name: string, conclusion: string) => ({ name, status: "completed", conclusion });

test("a merge asks first only for a high risk or a red check", () => {
  const risk = (level: string) => pull("open", { brief: { summary: "", why: "", read_commit: "", risks: [{ level, what: "" }] } });
  const gates = (passed: boolean) => task("done", { rounds: [{ number: 1, turns: 1, gates: [{ name: "test", passed }] }] });
  expect(
    sureOf({ task: gates(true), pull: risk("medium") }, { checks: [check("ci", "success"), check("docs", "skipped"), { name: "slow", status: "in_progress" }] }),
  ).toBeUndefined();
  expect(sureOf({ pull: risk("high") }, { checks: [] })).toEqual({ high: true, red: [] });
  expect(sureOf({ pull: pull("open") }, { checks: [check("ci", "failure")] })).toEqual({ high: false, red: ["ci"] });
  expect(sureOf({ task: gates(false), pull: pull("open") }, { checks: [] })).toEqual({ high: false, red: ["test"] });
});
