import assert from "node:assert/strict";
import { test } from "node:test";
import { mergeLog, noteOf, taskMessages, turnOf, type ChatEvent, type LogStep } from "../src/chat.ts";

// What /tasks/{id}/log?events gives: a run's log has no times, only what the user said has one.
const zero = "0001-01-01T00:00:00Z";
const ev = (kind: string, more: Partial<ChatEvent> = {}): ChatEvent => ({ kind, at: zero, ...more });

const implement1 = [
  ev("thinking", { text: "Where is the pager?" }),
  ev("tool_use", { tool: "Bash", tool_id: "b1", input: { command: "go test ./..." } }),
  ev("tool_result", { tool_id: "b1", text: "FAIL pager", is_error: true }),
  ev("tool_use", { tool: "Edit", tool_id: "e1", input: { file_path: "pager.go", old_string: "a", new_string: "b" } }),
  ev("tool_result", { tool_id: "e1", text: "ok" }),
  ev("user", { text: "Keep the old flag", at: "2026-01-01T10:00:00Z" }),
  ev("text", { text: "Fixed **the pager**." }),
  ev("cost", { cost_usd: 0.5 }),
  ev("turn_end", { subtype: "success" }),
];
const review1 = [
  ev("tool_use", { tool: "mcp__github__get_pull", tool_id: "m1", input: { number: 3 } }),
  ev("tool_result", { tool_id: "m1", text: "{}" }),
  ev("tool_use", { tool: "StructuredOutput", tool_id: "s1", input: { approved: false } }),
  ev("tool_result", { tool_id: "s1", text: "ok" }),
  ev("turn_end", { subtype: "success" }),
];
const implement2 = [ev("text", { text: "On it." }), ev("tool_use", { tool: "Bash", tool_id: "b2", input: { command: "make" } })];

const log = (): LogStep[] =>
  mergeLog(
    [],
    [
      { name: "implement-1", from: 0, size: 100, events: implement1 },
      { name: "review-1", from: 0, size: 50, events: review1 },
      { name: "implement-2", from: 0, size: 20, events: implement2 },
    ],
  );

const task = {
  asked: "Fix the pager",
  rounds: [
    { number: 1, turns: 3, gates: [{ name: "test", passed: false }], review: { approved: false, summary: "Not yet" } },
    { number: 2, turns: 1, user_said: "Use the new flag" },
  ],
};

const textOf = (m: ReturnType<typeof taskMessages>[number]) => (typeof m.content === "string" ? m.content : m.content.map((p) => (p.type === "text" ? p.text : "")).join(""));

const shape = (msgs: ReturnType<typeof taskMessages>) =>
  msgs.map((m) => {
    const n = noteOf(m as never);
    if (n) return "note " + Object.values(n).join(":");
    const content = typeof m.content === "string" ? [] : m.content;
    return m.role + " " + content.map((p) => (p.type === "tool-call" ? p.toolName : p.type)).join(",");
  });

test("a task's log becomes the chat's messages: what it asks, each round with its line, turns, checks and verdict", () => {
  const msgs = taskMessages(task, log(), { running: true, pending: [{ text: "And the docs", queued: "way" }] });
  assert.deepEqual(shape(msgs), [
    "user text",
    "note round:1:changes",
    "assistant reasoning,Bash,Edit",
    "user text",
    "assistant text",
    "note checks:1",
    "note step:1:review",
    "assistant mcp__github__get_pull",
    "note verdict:1",
    "note round:2:running",
    "user text",
    "assistant text,Bash",
    "user text",
  ]);
  assert.equal(msgs[0].metadata?.custom?.asked, true);
  assert.equal(textOf(msgs[3]), "Keep the old flag");
  assert.equal(textOf(msgs[10]), "Use the new flag");
  assert.equal(msgs[12].metadata?.isOptimistic, true);
  assert.equal(msgs[12].metadata?.custom?.queued, "way");
});

test("the tools keep their input and result, for the cards: Bash its output, Edit its diff, MCP its server", () => {
  const msgs = taskMessages(task, log());
  const calls = msgs.flatMap((m) => (typeof m.content === "string" ? [] : m.content)).filter((p) => p.type === "tool-call");
  const bash = calls.find((p) => p.toolName === "Bash" && p.toolCallId === "b1")!;
  assert.equal(bash.result, "FAIL pager");
  assert.equal(bash.isError, true);
  const edit = calls.find((p) => p.toolName === "Edit")!;
  assert.deepEqual(edit.args, { file_path: "pager.go", old_string: "a", new_string: "b" });
  assert.ok(calls.some((p) => p.toolName === "mcp__github__get_pull"));
  assert.ok(!calls.some((p) => p.toolName === "StructuredOutput"), "the reviewer's answer shows as its verdict");
});

test("only the last run runs while the task does, and a finished task's rounds say how they ended", () => {
  const running = taskMessages(task, log(), { running: true });
  const statuses = running.filter((m) => m.role === "assistant").map((m) => m.status?.type);
  assert.deepEqual(statuses, ["incomplete", "complete", "complete", "running"]);
  const done = taskMessages({ ...task, rounds: [task.rounds[0], { number: 2, turns: 1, review: { approved: true, summary: "" } }] }, log());
  assert.deepEqual(
    done.map((m) => noteOf(m as never)).filter((n) => n?.kind === "round"),
    [
      { kind: "round", round: 1, end: "changes" },
      { kind: "round", round: 2, end: "approved" },
    ],
  );
  // Times a log does not have count as none, not as a long thought.
  assert.equal(turnOf(running[2] as never)?.thought[0], 0);
});

test("a note that changes how its round ended keeps its id and changes its text, so the thread renders it again", () => {
  const a = taskMessages(task, log(), { running: true }).find((m) => m.id === "n:round:2:");
  const b = taskMessages(task, log()).find((m) => m.id === "n:round:2:");
  assert.ok(a && b);
  assert.notDeepEqual(a.content, b.content);
});

test("mergeLog grows a run read from where it was, replaces one read again, and keeps seqs unique", () => {
  const first = log();
  assert.equal(
    mergeLog(
      first,
      first.map((s) => ({ name: s.name, from: s.size, size: s.size, events: [] })),
    ),
    first,
    "nothing new keeps it as it was",
  );
  const next = mergeLog(first, [
    { name: "implement-1", from: 100, size: 100, events: [] },
    { name: "review-1", from: 0, size: 60, events: [ev("text", { text: "again" })] },
    { name: "implement-2", from: 20, size: 40, events: [ev("tool_result", { tool_id: "b2", text: "built" })] },
  ]);
  assert.equal(next[0], first[0]);
  assert.equal(next[1].events.length, 1);
  assert.equal(next[2].events.length, 3);
  assert.equal(next[2].size, 40);
  const seqs = next.flatMap((s) => s.events.map((e) => e.seq));
  assert.equal(new Set(seqs).size, seqs.length);
  assert.deepEqual(next[2].events.slice(0, 2), first[2].events);
});

test("what kamar itself told a task's agent shows as kamar's, not as something the user said", () => {
  const msgs = taskMessages(task, log(), {
    running: true,
    pending: [{ text: "And the docs", queued: "way" }],
    told: ["kamar: the tracker saw another error of the same incident."],
  });
  const shapes = shape(msgs);
  assert.deepEqual(shapes.slice(-2), ["note kamar:2:kamar: the tracker saw another error of the same incident.", "user text"]);
  assert.equal(msgs.filter((m) => m.role === "user" && textOf(m).startsWith("kamar:")).length, 0);
});
