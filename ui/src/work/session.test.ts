import { expect, test } from "vitest";
import type { Round } from "~/data/work";
import { mergeLog, noteOf, roundEnd, taskMessages, turnOf, unlogged, type LogEvent, type LogStep } from "./session";

const at = (s: number) => new Date(Date.UTC(2026, 11, 22, 9, 0, s)).toISOString();
const event = (kind: string, s: number, more: Partial<LogEvent> = {}): LogEvent => ({ kind, at: at(s), ...more });
const step = (from: number, size: number, events: LogEvent[], draft?: LogEvent[]) => ({ name: "implement-1", from, size, events, draft });
const texts = (steps: LogStep[], running = true) =>
  taskMessages({ asked: "Greet" }, steps, { running })
    .filter((m) => m.role === "assistant")
    .flatMap((m) => m.content.map((p) => ("text" in p ? p.text : p.toolName)));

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

test("the session says when each turn started, how long the agent thought and what each tool took", () => {
  const log = mergeLog(
    [],
    [
      step(0, 90, [
        event("thinking", 0, { text: "Hm" }),
        event("tool_use", 4, { tool: "Bash", tool_id: "b" }),
        event("tool_result", 11, { tool_id: "b", text: "ok" }),
        event("thinking", 14, { text: "Fine" }),
      ]),
    ],
  );
  const turn = taskMessages({ asked: "Greet" }, log).at(-1)!;
  expect(turn.createdAt?.toISOString()).toBe(at(0));
  expect(turnOf(turn)?.took).toEqual({ b: 7 });
  expect(turnOf(turn)?.thought).toEqual({ 0: 0, 2: 3 });
});

test("a log of before kamar kept the times says none", () => {
  const old = mergeLog([], [step(0, 9, [event("text", 0, { text: "Hi", at: "0001-01-01T00:00:00Z" })])]);
  expect(taskMessages({ asked: "Greet" }, old).at(-1)!.createdAt).toBeUndefined();
});

test("what the agent is writing shows as it grows, and once when it is whole", () => {
  const draft = (text: string) => [event("delta", 2, { block: "text", text })];
  let log = mergeLog([], [step(0, 50, [event("text", 0, { text: "First." })], draft("The gree"))]);
  expect(texts(log)).toEqual(["First.", "The gree"]);
  const same = mergeLog(log, [step(50, 50, [], draft("The gree"))]);
  expect(same).toBe(log);
  log = mergeLog(log, [step(50, 50, [], draft("The greeting now"))]);
  expect(texts(log)).toEqual(["First.", "The greeting now"]);
  log = mergeLog(log, [step(50, 200, [event("text", 3, { text: "The greeting now says hola." })])]);
  expect(texts(log)).toEqual(["First.", "The greeting now says hola."]);
  // A run cut halfway leaves what it was writing out.
  expect(texts(mergeLog([], [step(0, 50, [], draft("The gree"))]), false)).toEqual([]);
});

test("what the user says while the agent writes shows once, before what it is writing", () => {
  const said = event("user", 2, { text: "In Spanish" });
  const draft = (text: string) => [said, event("delta", 1, { block: "text", text })];
  const all = (steps: LogStep[], running = true) =>
    taskMessages({ asked: "Greet" }, steps, { running }).flatMap((m) => (m.role === "system" ? [] : [m.role + ": " + (m.content as { text: string }[]).map((p) => p.text).join()]));
  const ids = (steps: LogStep[]) => taskMessages({ asked: "Greet" }, steps, { running: true }).map((m) => m.id);
  let log = mergeLog([], [step(0, 50, [event("text", 0, { text: "First." })], draft("The gree"))]);
  const first = ids(log);
  for (const text of ["The greeting ", "The greeting now "]) {
    log = mergeLog(log, [step(50, 50, [], draft(text))]);
    expect(all(log)).toEqual(["user: Greet", "assistant: First.", "user: In Spanish", "assistant: " + text]);
    expect(ids(log)).toEqual(first);
  }
  // A run cut there leaves out what it was writing, not what the user said.
  expect(all(log, false)).toEqual(["user: Greet", "assistant: First.", "user: In Spanish"]);
  log = mergeLog(log, [step(50, 200, [said, event("text", 3, { text: "It says hola." })])]);
  expect(all(log)).toEqual(["user: Greet", "assistant: First.", "user: In Spanish", "assistant: It says hola."]);
  expect(ids(log)).toEqual(first);
});

test("what was said to an agent waits for its log, one by one", () => {
  const says = (text: string, delivered?: number) => ({ text, delivered: delivered === undefined ? undefined : at(delivered) });
  const log = (...texts: string[]) =>
    mergeLog(
      [],
      [
        step(
          0,
          90,
          texts.map((text) => event("user", 5, { text })),
        ),
      ],
    );
  const left = (said: { text: string; delivered?: string }[], steps: LogStep[]) => unlogged(said, steps, at(3)).map((m) => m.text);
  const twice = [says("Go on", 4), says("Go on", 6)];
  expect(left(twice, log())).toEqual(["Go on", "Go on"]);
  expect(left(twice, log("Go on"))).toEqual(["Go on"]);
  expect(left(twice, log("Go on", "Go on"))).toEqual([]);
  // The log can come before kamar says the agent read it, and has its secrets by their names.
  expect(left([says("Use s3cr3t, now")], log("Use [secret KEY], now"))).toEqual([]);
  expect(left([says("Use s3cr3t, now")], log("Use [secret KEY], later"))).toEqual(["Use s3cr3t, now"]);
  // What an agent read before its last start is not waited for: that log may be gone.
  expect(left([says("Before", 1), says("After", 4)], log())).toEqual(["After"]);
});

test("a round whose reviewer gave no verdict ended, neither approved nor sent back", () => {
  const ended = (review: object) => roundEnd({ number: 1, review: { summary: "", ...review } } as unknown as Round, false);
  expect(ended({ approved: false, problem: "the reviewer did not finish" })).toBe("ended");
  expect(ended({ approved: false })).toBe("changes");
  expect(ended({ approved: true })).toBe("approved");
});
