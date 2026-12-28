import { expect, test } from "vitest";
import { pullStanding, taskStanding } from "./StateIcon";

test("a task stands where the board has it", () => {
  const at = (task: Parameters<typeof taskStanding>[0]) => {
    const { state, place } = taskStanding(task);
    return `${state} in ${place}`;
  };
  expect([
    at({ state: "backlog", start: "manual" }),
    at({ state: "backlog", start: "ask" }),
    at({ state: "queued" }),
    at({ state: "running", phase: "try" }),
    at({ state: "waiting" }),
    at({ state: "waiting", secret: "STRIPE_KEY" }),
    at({ state: "done", pr_state: "draft" }),
    at({ state: "done", pr_state: "merged" }),
    at({ state: "done", pr_state: "closed" }),
    at({ state: "done" }),
    at({ state: "done", report_only: true }),
    at({ state: "needs_human" }),
  ]).toEqual([
    "issue in issues",
    "asks in waiting",
    "queued in running",
    "running in running",
    "asks in waiting",
    "key in waiting",
    "review in waiting",
    "merged in done",
    "failed in done",
    "done in done",
    "report in done",
    "failed in done",
  ]);
  expect(taskStanding({ state: "running" }).phase).toBe("setup");
});

test("an open pull request of the user's own, or that undoes another, is to review too", () => {
  expect([pullStanding({ state: "open", own: true }), pullStanding({ state: "open", reverts: 4 }), pullStanding({ state: "merged", own: true })].map((s) => s.state)).toEqual([
    "review",
    "review",
    "merged",
  ]);
});

test("an open pull request is one of kamar's to review or somebody else's", () => {
  expect(
    [pullStanding({ state: "open", task: "t1" }), pullStanding({ state: "draft" }), pullStanding({ state: "merged" }), pullStanding({ state: "closed" })].map((s) => s.state),
  ).toEqual(["review", "other", "merged", "failed"]);
});
