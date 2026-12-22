import { expect, test } from "vitest";
import { mergeLog, taskMessages, turnOf, unlogged, type ChatEvent, type LogStep } from "./chat";

const at = (s: number) => new Date(Date.UTC(2026, 11, 22, 9, 0, s)).toISOString();
const event = (kind: string, s: number, more: Partial<ChatEvent> = {}): ChatEvent => ({ kind, at: at(s), ...more });
const step = (from: number, size: number, events: ChatEvent[], draft?: ChatEvent[]) => ({ name: "implement-1", from, size, events, draft });
const texts = (steps: LogStep[], running = true) =>
  taskMessages({ asked: "Greet" }, steps, { running })
    .filter((m) => m.role === "assistant")
    .flatMap((m) => m.content.map((p) => ("text" in p ? p.text : p.toolName)));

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
