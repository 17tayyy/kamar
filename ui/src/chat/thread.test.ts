import { describe, expect, test } from "vitest";
import { nothing, tell } from "./live";
import { addDelta, answerText, changesOf, questionsOf, subjectOf, threadOf, toolName, type Row } from "./thread";
import type { ChatEvent } from "./types";

let seq = 0;
const at = (second: number) => new Date(Date.UTC(2026, 11, 17, 12, 0, second)).toISOString();
const event = (second: number, e: Omit<ChatEvent, "at" | "seq">): ChatEvent => ({ seq: ++seq, at: at(second), ...e });
const turns = (rows: Row[]) => rows.filter((r) => r.type === "turn");

const asked = () => [
  event(0, { kind: "user", text: "Make it", files: [{ id: "1", name: "a.txt", size: 3 }] }),
  event(4, { kind: "thinking", text: "How?" }),
  event(5, { kind: "tool_use", tool: "Bash", tool_kind: "execute", tool_id: "t1", input: { command: "touch made" } }),
  event(5, { kind: "permission", request: "p1", tool: "Bash", tool_kind: "execute", tool_id: "t1", permission: { id: "p1", input: { command: "touch made" }, suggestions: [{}] } }),
];

describe("threadOf", () => {
  test("a turn that changed files says which at its end, by the seq the panel asks its diffs with", () => {
    const { rows } = threadOf([
      event(0, { kind: "user", text: "Edit it" }),
      event(1, { kind: "text", text: "Edited." }),
      event(2, { kind: "files_changed", changes: { files: [{ path: "greet.sh", status: "modified", additions: 2, deletions: 1 }], more: 3 } }),
      event(2, { kind: "turn_end", stop: "end_turn" }),
      event(3, { kind: "user", text: "And now?" }),
      event(4, { kind: "text", text: "Nothing to change." }),
      event(4, { kind: "turn_end", stop: "end_turn" }),
    ]);
    const [first, second] = turns(rows);
    expect(first).toMatchObject({ changed: { seq: seq - 4, files: [{ path: "greet.sh", additions: 2, deletions: 1 }], more: 3, unread: false } });
    expect(second).not.toHaveProperty("changed");
  });

  test("a turn has what Claude thought, did and wrote, and how long and how much it took", () => {
    const { rows, asks } = threadOf([
      ...asked(),
      event(60, { kind: "permission_answer", request: "p1", decision: "allow" }),
      event(62, { kind: "tool_result", tool_id: "t1", text: "done" }),
      event(64, { kind: "text", text: "Made." }),
      event(65, { kind: "cost", cost_usd: 0.5, tokens: { input: 3, output: 7 } }),
      event(65, { kind: "turn_end", stop: "end_turn" }),
    ]);
    expect(asks).toEqual([]);
    expect(rows[0]).toMatchObject({ type: "user", text: "Make it", files: [{ name: "a.txt" }] });
    expect(rows[1]).toMatchObject({ type: "turn", running: false, cost: 0.5, tokens: 10, seconds: 65, stop: "end_turn" });
    const items = turns(rows)[0].items;
    expect(items.map((i) => i.type)).toEqual(["thinking", "tool", "text"]);
    expect(items[0]).toMatchObject({ seconds: 4 });
    expect(items[1]).toMatchObject({ result: "done", failed: false, seconds: 2, answered: { decision: "allow" } });
    expect(items[1]).not.toHaveProperty("open");
  });

  test("a call that ends after its turn, as of a subagent in the background, has its result", () => {
    const made = [
      event(0, { kind: "user", text: "Go" }),
      event(1, { kind: "tool_use", tool: "Bash", tool_kind: "execute", tool_id: "b1", parent: "a1", input: { command: "make" } }),
      event(2, { kind: "turn_end", stop: "end_turn" }),
    ];
    const call = (events: ChatEvent[]) => turns(threadOf(events).rows)[0].items[0];
    expect(call(made)).not.toHaveProperty("result");
    expect(call(made)).not.toHaveProperty("open");
    const ended = event(9, { kind: "tool_result", tool_id: "b1", parent: "a1", text: "made" });
    expect(call([...made, ended])).toMatchObject({ result: "made", failed: false, seconds: 8 });
    expect(call([...made, event(5, { kind: "user", text: "And?" }), ended])).toMatchObject({ result: "made" });
    expect(threadOf([...made, ended]).rows).toHaveLength(2);
  });

  test("a permission waits only while the turn runs", () => {
    const events = asked();
    expect(threadOf(events, null, true).asks).toMatchObject([{ request: "p1", tool: "Bash", always: true, input: { command: "touch made" } }]);
    expect(threadOf(events, null, false).asks).toEqual([]);
    expect(threadOf([...events, event(9, { kind: "turn_end", stop: "cancelled" })], null, true).asks).toEqual([]);
  });

  test("the cost of a turn is what it adds to the conversation's", () => {
    const turn = (usd: number) => [event(1, { kind: "user", text: "go" }), event(2, { kind: "cost", cost_usd: usd }), event(2, { kind: "turn_end", stop: "end_turn" })];
    const costs = turns(threadOf([...turn(0.5), ...turn(0.75), ...turn(0.25)]).rows).map((t) => t.cost);
    expect(costs).toEqual([0.5, 0.25, 0.25]);
  });

  test("what Claude writes now goes at the end of its turn", () => {
    const events = [event(0, { kind: "user", text: "Hi" })];
    const draft = { after: 1, parts: [{ kind: "delta", block: "text", at: at(1), text: "Hel" }] };
    expect(turns(threadOf(events, draft, true).rows)).toMatchObject([{ running: true, items: [{ type: "text", text: "Hel", live: true }] }]);
    expect(turns(threadOf(events, null, false).rows)).toEqual([]);
  });

  test("a failed turn says why, and a notice stays in its turn", () => {
    const { rows } = threadOf([
      event(0, { kind: "user", text: "Hi" }),
      event(1, { kind: "notice", code: "ended", text: "it broke" }),
      event(1, { kind: "turn_end", stop: "failed", text: "no credit" }),
    ]);
    expect(rows[1]).toMatchObject({ error: "no credit", items: [{ type: "notice", code: "ended", text: "it broke" }] });
  });
});

describe("tell", () => {
  const told = (seq: number, text: string) => ({ type: "event" as const, data: { seq, kind: "text", at: at(seq), text } });

  test("an event said twice, as after the stream opens again, is taken once", () => {
    const s = [told(1, "a"), told(2, "b"), told(1, "a"), told(2, "b"), told(3, "c")].reduce(tell, nothing);
    expect(s.events.map((e) => e.text)).toEqual(["a", "b", "c"]);
  });

  test("the draft goes once its event comes whole, or the turn ends", () => {
    const delta = { type: "event" as const, data: { kind: "delta", block: "text", after: 0, at: at(1), text: "Hel" } };
    const s = [delta, { ...delta, data: { ...delta.data, text: "lo" } }].reduce(tell, nothing);
    expect(s.draft?.parts.map((p) => p.text)).toEqual(["Hello"]);
    expect(tell(s, told(1, "Hello")).draft).toBeNull();
    expect(tell(s, { type: "chat", data: { id: "c", title: "", repo: "", updated: "", state: "idle" } }).draft).toBeNull();
  });

  test("a fragment of another block starts a part of its own", () => {
    const part = (block: string, text: string) => ({ kind: "delta", block, after: 4, at: at(1), text });
    const d = addDelta(addDelta(null, part("thinking", "Hm")), part("text", "So"));
    expect(d).toMatchObject({ after: 4, parts: [{ text: "Hm" }, { text: "So" }] });
    expect(addDelta(d, { ...part("text", "Next"), after: 5 }).parts).toHaveLength(1);
  });
});

test("the questions come without the mark of the recommended option, which goes back to Claude as it was", () => {
  const input = {
    questions: [
      { question: "Which way?", header: "Way", multiSelect: true, options: [{ label: "Left (Recommended)", description: "Short" }, { label: "Right" }] },
      { question: " " },
    ],
  };
  expect(questionsOf(input)).toEqual([
    {
      question: "Which way?",
      header: "Way",
      multi: true,
      options: [
        { label: "Left (Recommended)", name: "Left", description: "Short", recommended: true },
        { label: "Right", name: "Right", description: "", recommended: false },
      ],
    },
  ]);
  expect(questionsOf({})).toEqual([]);
  expect(answerText("Left (Recommended)")).toBe("Left");
});

test("a call to a tool is named by its tool and what it is about", () => {
  expect(toolName("mcp__plugin_kamar_kamar__get_task")).toBe("kamar · get task");
  expect(toolName("Bash")).toBe("Bash");
  expect(subjectOf({ description: "List", command: "ls\npwd" })).toBe("ls");
  expect(changesOf({ old_string: "a", new_string: "b\nc" })).toEqual([
    { sign: "-", text: "a" },
    { sign: "+", text: "b" },
    { sign: "+", text: "c" },
  ]);
});

test("what a commit, a push or a merge did shows in the thread where it happened", () => {
  const rows = threadOf([
    { seq: 1, kind: "user", at: "2026-12-21T10:00:00Z", text: "Hi" },
    { seq: 2, kind: "text", at: "2026-12-21T10:00:01Z", text: "Done" },
    { seq: 3, kind: "turn_end", at: "2026-12-21T10:00:02Z", stop: "end_turn" },
    { seq: 4, kind: "git", at: "2026-12-21T10:01:00Z", code: "committed", git: { sha: "abc1234def", subject: "Greet by name" } },
  ]).rows;
  const last = rows.at(-1)!;
  expect(last.type === "turn" && last.items).toEqual([{ type: "notice", key: "4", code: "git.committed", text: "", git: { sha: "abc1234def", subject: "Greet by name" } }]);
});
