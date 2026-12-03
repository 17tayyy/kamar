import assert from "node:assert/strict";
import { test } from "node:test";
import {
  addDelta,
  askSubject,
  boxState,
  askWhy,
  diffOf,
  orbitOf,
  kamarRef,
  mcpName,
  pendingAsk,
  questionsOf,
  saidOf,
  toMessages,
  toolCounts,
  turnOf,
  type ChatEvent,
} from "../src/chat.ts";

const at = (s: number) => new Date(Date.UTC(2026, 0, 1, 10, 0, s)).toISOString();

// turn is a whole turn: the user asks, Claude thinks, runs a command, gets its output and answers.
const turn: ChatEvent[] = [
  { seq: 1, kind: "user", at: at(0), text: "LIST the files" },
  { seq: 2, kind: "thinking", at: at(6), text: "Let me look." },
  { seq: 3, kind: "tool_use", at: at(7), tool: "Bash", tool_id: "t1", input: { command: "ls" } },
  { seq: 4, kind: "tool_result", at: at(8), tool_id: "t1", text: "a.txt\nb.txt" },
  { seq: 5, kind: "text", at: at(9), text: "Two **files**." },
  { seq: 6, kind: "cost", at: at(9), cost_usd: 0.25 },
  { seq: 7, kind: "turn_end", at: at(10), subtype: "success" },
];

test("a turn is the user's message and one message of Claude's with its reasoning, tool and text, in order", () => {
  const msgs = toMessages(turn);
  assert.equal(msgs.length, 2);
  assert.deepEqual(msgs[0], { id: "u1", role: "user", content: [{ type: "text", text: "LIST the files" }], createdAt: new Date(at(0)) });
  const a = msgs[1];
  assert.equal(a.id, "t1");
  assert.equal(a.role, "assistant");
  assert.deepEqual(a.status, { type: "complete", reason: "stop" });
  assert.deepEqual(
    (a.content as any[]).map((p) => p.type),
    ["reasoning", "tool-call", "text"],
  );
  assert.equal((a.content as any[])[0].text, "Let me look.");
  assert.equal((a.content as any[])[2].text, "Two **files**.");
  const k = turnOf(a as any)!;
  assert.equal(k.thought[0], 6, "it thought from the user's message to the end of its reasoning");
  assert.equal(k.seconds, 10);
  assert.equal(k.cost, 0.25);
});

test("a tool call carries its arguments and, once it comes, its result", () => {
  const tool = (toMessages(turn.slice(0, 3), { running: true })[1].content as any[])[1];
  assert.equal(tool.type, "tool-call");
  assert.equal(tool.toolCallId, "t1");
  assert.equal(tool.toolName, "Bash");
  assert.deepEqual(tool.args, { command: "ls" });
  assert.equal(tool.result, undefined, "no result before it comes");

  const done = (toMessages(turn)[1].content as any[])[1];
  assert.equal(done.result, "a.txt\nb.txt");
  assert.equal(done.isError, false);
  assert.equal(turnOf(toMessages(turn)[1] as any)!.took.t1, 1);

  const failed = toMessages([...turn.slice(0, 3), { seq: 4, kind: "tool_result", at: at(8), tool_id: "t1", text: "no such file", is_error: true }]);
  assert.equal((failed[1].content as any[])[1].isError, true);
});

test("a skill's instructions go in its card after its result, not as a notice of the turn", () => {
  const msgs = toMessages([
    { seq: 1, kind: "user", at: at(0), text: "greet me" },
    { seq: 2, kind: "tool_use", at: at(1), tool: "Skill", tool_id: "s1", input: { skill: "greet" } },
    { seq: 3, kind: "tool_result", at: at(2), tool_id: "s1", text: "Launching skill: greet" },
    { seq: 4, kind: "tool_detail", at: at(2), tool_id: "s1", text: "# Greet\n\nSay hello." },
    { seq: 5, kind: "turn_end", at: at(3), subtype: "success" },
  ]);
  assert.equal((msgs[1].content as any[])[0].result, "Launching skill: greet\n\n# Greet\n\nSay hello.");
  assert.equal(turnOf(msgs[1] as any)!.notices.length, 0);
});

test("what Claude is writing now goes on the turn it is in, after what was kept, and the turn runs", () => {
  const msgs = toMessages(turn.slice(0, 4), {
    running: true,
    draft: { after: 4, parts: [{ kind: "delta", block: "text", at: at(9), text: "Two fi" }] },
  });
  assert.equal(msgs.length, 2);
  assert.deepEqual(msgs[1].status, { type: "running" });
  assert.deepEqual((msgs[1].content as any[]).at(-1), { type: "text", text: "Two fi" });

  // Before anything was kept, a running turn still has its message, under the same id it keeps once it has more.
  const early = toMessages(turn.slice(0, 1), { running: true, draft: { after: 1, parts: [{ kind: "delta", block: "thinking", at: at(1), text: "Hm" }] } });
  assert.equal(early[1].id, "t1");
  assert.deepEqual(early[1].content, [{ type: "reasoning", text: "Hm" }]);
  assert.equal(toMessages(turn.slice(0, 1), { running: true })[1].id, "t1");
});

test("a turn the user stopped is cancelled, not an error", () => {
  const stopped = toMessages([
    { seq: 1, kind: "user", at: at(0), text: "SLOW" },
    { seq: 2, kind: "text", at: at(2), text: "Working" },
    { seq: 3, kind: "notice", at: at(3), code: "interrupted" },
    { seq: 4, kind: "cost", at: at(3), cost_usd: 0.01 },
    { seq: 5, kind: "turn_end", at: at(3), subtype: "error_during_execution" },
  ]);
  assert.deepEqual(stopped[1].status, { type: "incomplete", reason: "cancelled" });
  assert.deepEqual(turnOf(stopped[1] as any)!.notices, [], "the stop is the status, not a notice");
});

test("a turn cut by kamar ends with its notice, and one that failed with its error", () => {
  const cut = toMessages([
    { seq: 1, kind: "user", at: at(0), text: "hi" },
    { seq: 2, kind: "notice", at: at(1), code: "restarted" },
  ]);
  assert.deepEqual(cut[1].status, { type: "incomplete", reason: "error" });
  assert.deepEqual(turnOf(cut[1] as any)!.notices, [{ code: "restarted", text: undefined }]);

  const failed = toMessages([
    { seq: 1, kind: "user", at: at(0), text: "hi" },
    { seq: 2, kind: "turn_end", at: at(1), subtype: "error_during_execution", is_error: true, text: "API error" },
  ]);
  assert.deepEqual(failed[1].status, { type: "incomplete", reason: "error", error: "API error" });
});

test("a permission asked leaves the turn waiting until it is answered", () => {
  const asked: ChatEvent[] = [
    ...turn.slice(0, 3),
    { seq: 4, kind: "permission", at: at(8), tool: "Bash", request: "p1", permission: { id: "p1", tool: "Bash", input: { command: "touch x" } } },
  ];
  const waiting = turnOf(toMessages(asked, { running: true })[1] as any)!.waiting!;
  assert.equal(waiting.request, "p1");
  assert.equal(waiting.tool, "Bash");
  assert.deepEqual(waiting.input, { command: "touch x" });
  const answered = toMessages([...asked, { seq: 5, kind: "permission_answer", at: at(9), request: "p1", decision: "allow" }], { running: true });
  assert.equal(turnOf(answered[1] as any)!.waiting, undefined);
});

test("messages keep their ids and their signature changes only when they do", () => {
  const before = toMessages(turn.slice(0, 5), { running: true });
  const after = toMessages(turn, { running: false });
  assert.deepEqual(
    before.map((m) => m.id),
    after.map((m) => m.id),
  );
  assert.notEqual(turnOf(before[1] as any)!.sig, turnOf(after[1] as any)!.sig);
  assert.equal(turnOf(toMessages(turn)[1] as any)!.sig, turnOf(toMessages(turn)[1] as any)!.sig);
});

test("what the user sent and kamar has not shown back yet comes last", () => {
  const msgs = toMessages(turn, { pending: [{ text: "and now?" }] });
  assert.equal(msgs.length, 3);
  assert.equal(msgs[2].role, "user");
  assert.deepEqual(msgs[2].content, [{ type: "text", text: "and now?" }]);
});

test("tools are told apart by what they do, and kamar's own are known by their server", () => {
  assert.deepEqual(toolCounts(["Bash", "Bash", "Read", "Edit", "mcp__kamar__add_task", "mcp__plugin_kamar_kamar__get_task", "mcp__linear__list"]), {
    command: 2,
    read: 1,
    edit: 1,
    kamar: 2,
    mcp: 1,
  });
  assert.deepEqual(mcpName("mcp__plugin_kamar_kamar__add_task"), { server: "kamar", tool: "add_task", kamar: true });
  assert.equal(mcpName("Bash"), null);
});

test("an edit is the lines it takes out and puts in", () => {
  assert.deepEqual(diffOf("Edit", { old_string: "a\nb", new_string: "a\nc\n" }), [
    { sign: "-", text: "a" },
    { sign: "-", text: "b" },
    { sign: "+", text: "a" },
    { sign: "+", text: "c" },
  ]);
  assert.deepEqual(diffOf("Write", { content: "x" }), [{ sign: "+", text: "x" }]);
  assert.equal(diffOf("Bash", { command: "ls" }), null);
});

test("a call to kamar's tools points at its task or its pull request", () => {
  assert.deepEqual(kamarRef("add_task", { repo: "demo", task: "x" }, '{"id":"dd182fee","state":"backlog"}'), { task: "dd182fee" });
  assert.deepEqual(kamarRef("get_task", { id: "abc12345" }, ""), { task: "abc12345" });
  assert.deepEqual(kamarRef("get_pull", { repo: "o/r", number: 7 }, ""), { pull: "/pulls/o/r/7" });
  assert.deepEqual(kamarRef("status", {}, ""), {});
});

test("fragments join the part of their block, and a draft of before the latest kept event is dropped", () => {
  let d = addDelta(null, 4, { kind: "delta", block: "thinking", at: at(1), text: "Hm" });
  d = addDelta(d, 4, { kind: "delta", block: "thinking", at: at(2), text: "m." });
  d = addDelta(d, 4, { kind: "delta", block: "text", at: at(3), text: "So" });
  assert.deepEqual(
    d.parts.map((p) => [p.block, p.text]),
    [
      ["thinking", "Hmm."],
      ["text", "So"],
    ],
  );
  assert.deepEqual(addDelta(d, 5, { kind: "delta", block: "text", at: at(4), text: "Next" }).parts.length, 1);
});

test("the list's mark says whether a conversation waits, uses a tool, thinks or failed", () => {
  const c = { state: "idle" } as any;
  assert.equal(orbitOf({ ...c, state: "waiting" }), "waiting");
  assert.equal(orbitOf({ ...c, state: "answering" }, "Bash"), "tool");
  assert.equal(orbitOf({ ...c, state: "answering" }), "thinking");
  assert.equal(orbitOf({ ...c, failed: true }), "error");
  assert.equal(orbitOf(c), null);
});

test("permissions asked at once are answered one after another, and each tool says how it was answered", () => {
  const asked: ChatEvent[] = [
    { seq: 1, kind: "user", at: at(0), text: "Make two files" },
    { seq: 2, kind: "tool_use", at: at(1), tool: "Bash", tool_id: "t1", input: { command: "touch a" } },
    { seq: 3, kind: "tool_use", at: at(1), tool: "Write", tool_id: "t2", input: { file_path: "/w/b.txt", content: "b" } },
    {
      seq: 4,
      kind: "permission",
      at: at(2),
      tool: "Bash",
      tool_id: "t1",
      request: "p1",
      permission: { id: "p1", tool: "Bash", input: { command: "touch a", description: "Make a" } },
    },
    { seq: 5, kind: "permission", at: at(2), tool: "Write", tool_id: "t2", request: "p2", permission: { id: "p2", tool: "Write", input: { file_path: "/w/b.txt" } } },
  ];
  assert.equal(pendingAsk(asked)?.request, "p1");
  assert.equal(turnOf(toMessages(asked, { running: true })[1] as any)!.waiting!.request, "p1");
  const one: ChatEvent[] = [...asked, { seq: 6, kind: "permission_answer", at: at(3), request: "p1", decision: "deny", text: "use b" }];
  const turn = turnOf(toMessages(one, { running: true })[1] as any)!;
  assert.equal(turn.waiting!.request, "p2");
  assert.deepEqual(turn.decided.t1, { decision: "deny", text: "use b", answers: undefined });
  assert.equal(pendingAsk(one)?.request, "p2");
  const both: ChatEvent[] = [...one, { seq: 7, kind: "permission_answer", at: at(4), request: "p2", decision: "allow_always" }];
  assert.equal(pendingAsk(both), undefined);
  assert.equal(turnOf(toMessages(both, { running: true })[1] as any)!.decided.t2.decision, "allow_always");
  assert.equal(pendingAsk([...asked, { seq: 6, kind: "turn_end", at: at(5), subtype: "success" }]), undefined);
});

test("the box says what the conversation waits on from its state, not from its turn still running", () => {
  const question = { tool: "AskUserQuestion" };
  assert.equal(boxState({ state: "waiting", running: true } as any, question), "asks");
  assert.equal(boxState({ state: "waiting", running: true } as any, { tool: "Bash" }), "permission");
  assert.equal(boxState({ state: "waiting", running: true } as any, undefined), "waiting");
  assert.equal(boxState({ state: "answering", running: true } as any, undefined), "answering");
  assert.equal(boxState({ state: "idle", running: true } as any, question), "");
  assert.equal(boxState(undefined, undefined), "");
});

test("a permission says what it is about and why, as Claude gave it", () => {
  assert.equal(askSubject({ tool: "Bash", input: { command: "touch a" } }), "touch a");
  assert.equal(askSubject({ tool: "Edit", input: { file_path: "/w/a.go" } }), "/w/a.go");
  assert.equal(askSubject({ tool: "Other", input: {}, blocked: "/etc" }), "/etc");
  assert.equal(askWhy({ input: { command: "x", description: " Make a " } }), "Make a");
  assert.equal(askWhy({ input: {}, description: "From the request" }), "From the request");
  assert.equal(askWhy({ input: {} }), "");
});

test("the questions of AskUserQuestion say the option Claude recommends", () => {
  const qs = questionsOf({
    questions: [
      { question: "Which way?", header: "Way", options: [{ label: "Left (Recommended)", description: "Short" }, { label: "Right" }] },
      { question: " ", options: [{ label: "x" }] },
      { question: "¿Cuáles?", multiSelect: true, options: [{ label: "Una" }, { label: "Otra (recomendada)" }, { nolabel: 1 }] },
    ],
  });
  assert.equal(qs.length, 2);
  assert.deepEqual(qs[0].options[0], { label: "Left (Recommended)", name: "Left", description: "Short", recommended: true });
  assert.equal(qs[0].options[1].recommended, false);
  assert.equal(qs[1].multi, true);
  assert.deepEqual(
    qs[1].options.map((o) => [o.name, o.recommended]),
    [
      ["Una", false],
      ["Otra", true],
    ],
  );
  assert.deepEqual(questionsOf({ command: "ls" }), []);
  assert.deepEqual(questionsOf(undefined), []);
});

test("the files attached to a message go with it, also before kamar shows it back", () => {
  const shot = { id: "ab12-shot.png", name: "shot.png", type: "image/png", size: 2048 };
  const msgs = toMessages([{ seq: 1, kind: "user", at: at(0), text: "what is this?", files: [shot] }], {
    pending: [{ text: "", files: [{ name: "log.txt", type: "text/plain", size: 5 }] }],
  });
  assert.deepEqual(saidOf(msgs[0] as any), { files: [shot] });
  assert.deepEqual(saidOf(msgs[1] as any), { files: [{ name: "log.txt", type: "text/plain", size: 5 }] });
  assert.equal((msgs[1].metadata as any).isOptimistic, true);
  assert.equal(saidOf(toMessages(turn)[0] as any), undefined);
});
