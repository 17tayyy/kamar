import { expect, test } from "vitest";
import type { Round } from "~/data/work";
import { noteOf, taskMessages, type LogStep } from "./session";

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

test("what kamar told the agent to go on is a note of kamar's, and what the user said is theirs", () => {
  const steps = [1, 2, 3, 4, 5].map((n) => ({ name: "implement-" + n, events: [] }) as unknown as LogStep);
  const rounds = [
    { number: 1 },
    { number: 2, user_said: "Use tabs." },
    { number: 3, kamar_said: "Kamar: the CI of your pull request #7 failed." },
    { number: 4, kamar_said: "On reviewing the pull request, kamar found one.", user_said: "Make it green." },
    { number: 5 },
  ] as unknown as Round[];
  const out = taskMessages({ asked: "Do it", rounds }, steps).slice(1);
  const says = out.map((m) => {
    const note = noteOf(m as never);
    if (!note) return m.role + ": " + (m.content as { text: string }[])[0].text;
    return note.kind === "kamar" ? `kamar in ${note.round}: ${note.text}` : `${note.kind} ${note.round}`;
  });
  expect(says).toEqual([
    "round 1",
    "round 2",
    "user: Use tabs.",
    "round 3",
    "kamar in 3: Kamar: the CI of your pull request #7 failed.",
    "round 4",
    "kamar in 4: On reviewing the pull request, kamar found one.",
    "user: Make it green.",
    "round 5",
  ]);
  expect(new Set(out.map((m) => m.id)).size).toBe(out.length);
});
