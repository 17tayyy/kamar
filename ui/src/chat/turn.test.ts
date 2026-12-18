import { expect, test } from "vitest";
import { chaptersOf, nextStepOf, stepsOf } from "./turn";
import type { ChatEvent } from "./types";

let seq = 0;
const event = (e: Omit<ChatEvent, "at" | "seq">): ChatEvent => ({ seq: ++seq, at: "2026-12-18T12:00:00Z", ...e });

test("TodoWrite writes the whole list, and the next call replaces it", () => {
  const todos = (status: string[]) =>
    event({
      kind: "tool_use",
      tool: "TodoWrite",
      tool_id: "w" + seq,
      input: { todos: status.map((s, i) => ({ content: "Step " + i, activeForm: "Doing " + i, status: s })) },
    });
  expect(stepsOf([todos(["in_progress", "pending"])])).toEqual([
    { id: "1", text: "Step 0", doing: "Doing 0", status: "in_progress" },
    { id: "2", text: "Step 1", doing: "Doing 1", status: "pending" },
  ]);
  expect(stepsOf([todos(["in_progress", "pending"]), todos(["completed", "in_progress"])]).map((s) => s.status)).toEqual(["completed", "in_progress"]);
});

test("TaskCreate adds a step with the id its result gives, and TaskUpdate changes or deletes it", () => {
  const events = [
    event({ kind: "tool_use", tool: "TaskCreate", tool_id: "c1", input: { subject: "Read", activeForm: "Reading" } }),
    event({ kind: "tool_result", tool_id: "c1", text: "Task #4 created successfully: Read" }),
    event({ kind: "tool_use", tool: "TaskCreate", tool_id: "c2", input: { subject: "Write" } }),
    event({ kind: "tool_use", tool: "TaskUpdate", tool_id: "u1", input: { taskId: "4", status: "in_progress" } }),
  ];
  expect(stepsOf(events)).toEqual([
    { id: "4", text: "Read", doing: "Reading", status: "in_progress" },
    { id: "2", text: "Write", doing: "Write", status: "pending" },
  ]);
  const gone = [...events, event({ kind: "tool_use", tool: "TaskUpdate", tool_id: "u2", input: { taskId: "4", status: "deleted" } })];
  expect(stepsOf(gone).map((s) => s.text)).toEqual(["Write"]);
});

test("a list the agent left before the user last wrote is an earlier turn's, until the agent touches it again", () => {
  const made = [
    event({ kind: "tool_use", tool: "TaskCreate", tool_id: "c1", input: { subject: "Read" } }),
    event({ kind: "tool_result", tool_id: "c1", text: "Task #1 created successfully: Read" }),
    event({ kind: "tool_use", tool: "TaskCreate", tool_id: "c2", input: { subject: "Write" } }),
    event({ kind: "tool_result", tool_id: "c2", text: "Task #2 created successfully: Write" }),
    event({ kind: "tool_use", tool: "TaskUpdate", tool_id: "u1", input: { taskId: "1", status: "completed" } }),
  ];
  const asked = [...made, event({ kind: "user", text: "Now something else" }), event({ kind: "tool_use", tool: "Bash", tool_id: "b", input: {} })];
  expect(stepsOf(asked)).toEqual([]);
  const again = [...asked, event({ kind: "tool_use", tool: "TaskUpdate", tool_id: "u2", input: { taskId: "2", status: "in_progress" } })];
  expect(stepsOf(again).map((s) => s.status)).toEqual(["completed", "in_progress"]);
});

test("a subagent's list is its own", () => {
  const events = [event({ kind: "tool_use", tool: "TodoWrite", tool_id: "s", parent: "task1", input: { todos: [{ content: "Theirs", status: "pending" }] } })];
  expect(stepsOf(events)).toEqual([]);
});

test("the next step shows until the user writes, with two buttons at most", () => {
  const call = event({
    kind: "tool_use",
    tool: "mcp__kamar__next_step",
    tool_id: "n1",
    input: { summary: "Done the first half.", question: "Go on?", buttons: ["Go on", " ", "Stop", "Third"] },
  });
  const events = [event({ kind: "user", text: "Do it" }), call, event({ kind: "turn_end" })];
  expect(nextStepOf(events)).toEqual({ key: String(call.seq), summary: "Done the first half.", question: "Go on?", buttons: ["Go on", "Stop"] });
  expect(nextStepOf([...events, event({ kind: "user", text: "Go on" })])).toBeNull();
  expect(nextStepOf([...events, event({ kind: "tool_result", tool_id: "n1", text: "bad", is_error: true })])).toBeNull();
  expect(nextStepOf([event({ kind: "tool_use", tool: "mcp__other__next_step", input: { summary: "x" } })])).toBeNull();
});

test("the chapters are the phases the agent marked, without those whose call failed", () => {
  const events = [
    event({ kind: "tool_use", tool: "mcp__kamar__chapter", tool_id: "c1", input: { title: "Reading" } }),
    event({ kind: "tool_use", tool: "mcp__kamar__chapter", tool_id: "c2", input: { title: "Bad" } }),
    event({ kind: "tool_result", tool_id: "c2", text: "no", is_error: true }),
    event({ kind: "tool_use", tool: "mcp__plugin_kamar_kamar__chapter", tool_id: "c3", input: { title: " Testing " } }),
  ];
  expect(chaptersOf(events)).toEqual([
    { call: "c1", title: "Reading" },
    { call: "c3", title: "Testing" },
  ]);
});
