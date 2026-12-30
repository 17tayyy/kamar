import { expect, test } from "vitest";
import type { Board, BoardWait } from "./board";
import { both, lineOf, ofProject, oneLess, taken, withOrder, withTasks } from "./board";

const board: Board = {
  ideas: [],
  issues: [
    { task: "a", title: "A", repo: "acme/shop", project: "shop", machine: "server", starts: "alone" },
    { title: "B", repo: "acme/blog", project: "blog", issue: "acme/blog#5", kind: "github", starts: "person" },
  ],
  working: [{ task: "c", title: "C", project: "shop", machine: "desk", state: "running", phase: "work", additions: 4, deletions: 1 }],
  waiting: [
    { key: "ask:d", kind: "question", task: "d", title: "D", project: "blog" },
    { key: "pull:1", kind: "pull", task: "p", title: "P", project: "shop" },
  ],
  ended: [{ task: "f", title: "F", project: "shop", kind: "failed", state: "failed" }],
  ended_yesterday: 5,
  yesterday_by: { shop: 5 },
  github: { state: "ok" },
  linear: { state: "none" },
};
const ids = (cards: { task?: string }[]) => cards.map((c) => c.task);

test("a task that goes to the queue leaves its column for the end of the one that runs", () => {
  for (const [id, from] of [
    ["a", "issues"],
    ["d", "waiting"],
    ["f", "ended"],
  ] as const) {
    const next = withTasks(board, [id], (t) => ({ ...t, state: "queued" }));
    expect(ids(next[from])).not.toContain(id);
    expect(next.working.at(-1)).toMatchObject({ task: id, state: "queued", additions: 0 });
  }
});

test("a task cancelled leaves, one that stops stays, and a change of none leaves the same board", () => {
  expect(withTasks(board, ["c"], (t) => ({ ...t, state: "cancelled" })).working).toEqual([]);
  expect(withTasks(board, ["c"], (t) => ({ ...t, state: "stopping" })).working[0]).toMatchObject({ state: "stopping", additions: 4 });
  expect(withTasks(board, ["a"], (t) => ({ ...t, machine: "desk" })).issues[0].machine).toBe("desk");
  expect(withTasks(board, ["zz"], (t) => ({ ...t, state: "queued" }))).toBe(board);
});

test("a pull request that waits is not its task, and only leaves with it once that goes on", () => {
  expect(lineOf({ column: "waiting", card: board.waiting[1] })).toBeUndefined();
  expect(withTasks(board, ["p"], (t) => ({ ...t, machine: "desk" }))).toBe(board);
  const next = withTasks(board, ["p"], (t) => ({ ...t, state: "queued" }));
  expect([ids(next.waiting), next.working.at(-1)]).toEqual([["d"], expect.objectContaining({ task: "p", title: "P", state: "queued" })]);
});

test("one that goes on leaves its pull request to review for later, and what that has to decide waits as such", () => {
  const pull = { pull: "acme/shop#7", number: 7, url: "", author: "me", state: "draft", additions: 1, deletions: 1 };
  const decisions = { pull: "acme/shop#7", number: 7, questions: [{ id: "q1" }] } as never;
  const waits = (more: Partial<BoardWait>) => {
    const of = {
      ...board,
      waiting: [
        { ...board.waiting[0], pull, ...more },
        { ...board.waiting[1], pull, ...more },
      ],
      ended: [{ ...board.ended[0], task: "p" }],
    };
    const next = withTasks(of, ["d", "p"], (t) => ({ ...t, state: "queued" }));
    // One that did not work out is queued once, though its pull request had a card too.
    expect([ids(next.working), ids(next.ended)]).toEqual([expect.toSatisfy((all: string[]) => all.toSorted().join() === "c,d,p"), []]);
    return next.waiting.map((w) => [w.task, w.kind, w.pull]);
  };
  expect(waits({})).toEqual([]);
  expect(waits({ decisions })).toEqual([
    ["d", "decisions", undefined],
    ["p", "decisions", undefined],
  ]);
});

test("an issue with no task starts under its reference, once", () => {
  const its = { issue: "acme/blog#5", kind: "github" } as const;
  const next = taken(its)("/board", board) as Board;
  expect(ids(next.issues)).toEqual(["a"]);
  expect(next.working.at(-1)).toMatchObject({ issue: "acme/blog#5", state: "queued" });
  expect(taken(its)("/board", next)).toBe(next);
  expect(taken(its)("/tasks", board)).toBe(board);
});

test("an issue of Linear starts, and not the one of kamar called the same", () => {
  const own = { title: "Of kamar", issue: "BLO-1", kind: "kamar", starts: "person" } as const;
  const linear = { title: "Of Linear", issue: "BLO-1", kind: "linear", starts: "person" } as const;
  const next = taken(linear)("/board", { ...board, issues: [own, linear] }) as Board;
  expect(next.issues).toEqual([own]);
  expect(next.working.at(-1)).toMatchObject({ title: "Of Linear", issue: "BLO-1" });
});

test("the count of what waits goes down by one and never under none", () => {
  const change = both(oneLess, oneLess);
  expect(change("/frame", { waiting: 1 })).toEqual({ waiting: 0 });
  expect(change("/board", board)).toBe(board);
});

test("a project has its own cards and what it finished yesterday", () => {
  const shop = ofProject(board, "shop");
  expect([ids(shop.issues), ids(shop.working), ids(shop.waiting), ids(shop.ended), shop.ended_yesterday]).toEqual([["a"], ["c"], ["p"], ["f"], 5]);
  expect(ofProject(board, "blog").ended_yesterday).toBe(0);
  expect(ofProject(board, "")).toBe(board);
});

test("an order that changes nothing leaves the same board", () => {
  expect(withOrder(board, (issues) => issues)).toBe(board);
});
