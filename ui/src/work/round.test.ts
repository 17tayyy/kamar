import { expect, test } from "vitest";
import type { Round, TaskView } from "~/data/work";
import { roundText } from "./round";

const round = (r: Partial<Round>) => ({ number: 1, turns: 0, ...r }) as Round;

test("the round under way says what it does, and not that it finished", () => {
  const rounds = [round({ turns: 12, worked: "2026-01-01T10:00:00Z", ended: "2026-01-01T10:05:00Z" }), round({ number: 2 })];
  const task: Pick<TaskView, "state" | "rounds" | "phase"> = { state: "running", phase: "gates", rounds };
  expect(roundText(task, rounds[0])).toBe("finished round 1 in 12 turns");
  expect(roundText(task, rounds[1])).toBe("is on round 2: running the checks");
  expect(roundText({ ...task, state: "stopping" }, rounds[1])).toBe("is stopping in round 2");
});

test("the last round of a task that ended says how it ended", () => {
  const rounds = [round({ turns: 3, cut: true })];
  expect(roundText({ state: "failed", rounds }, rounds[0])).toBe("finished round 1 in 3 turns");
});
