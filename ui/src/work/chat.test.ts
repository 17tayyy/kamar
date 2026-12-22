import { expect, test } from "vitest";
import type { Round } from "~/data/work";
import { noteOf, roundEnd, taskMessages, type LogStep } from "./chat";

test.each([
  [["implement-1", "review-1", "review-1-confirm", "implement-2", "review-2"], "1:review 1:confirm 1:verdict 2:review 2:verdict"],
  [["implement-1", "review-1", "implement-2", "review-1-confirm", "review-2"], "1:review 1:confirm 1:verdict 2:review 2:verdict"],
])("a review whose findings were read again says its verdict once, after the second reading: %j", (names, says) => {
  const steps = names.map((name) => ({ name, events: [] }) as unknown as LogStep);
  const rounds = [1, 2].map((number) => ({ number, review: { approved: number === 2 } }) as unknown as Round);
  const out = taskMessages({ asked: "Do it", rounds }, steps);
  const notes = out.map((m) => noteOf(m as never)).filter((n) => n && n.kind !== "round");
  expect(notes.map((n) => [n!.round, n!.kind === "step" ? n!.step : n!.kind].join(":")).join(" ")).toBe(says);
  const ids = out.map((m) => m.id);
  expect(new Set(ids).size).toBe(ids.length);
});

test("a round whose reviewer gave no verdict ended, neither approved nor sent back", () => {
  const ended = (review: object) => roundEnd({ number: 1, review: { summary: "", ...review } } as unknown as Round, false);
  expect(ended({ approved: false, problem: "the reviewer did not finish" })).toBe("ended");
  expect(ended({ approved: false })).toBe("changes");
  expect(ended({ approved: true })).toBe("approved");
});
