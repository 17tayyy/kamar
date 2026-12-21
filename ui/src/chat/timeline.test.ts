import { expect, test } from "vitest";
import { entryLabel, formatDuration, relative, summary, turnRows, type Entry, type Turn } from "./timeline";
import type { Item } from "./thread";

const tool = (
  key: string,
  tool: string,
  kind: string,
  input: Record<string, unknown> = {},
  more: Partial<Extract<Item, { type: "tool" }>> = {},
): Extract<Item, { type: "tool" }> => ({
  type: "tool",
  key,
  id: "c" + key,
  tool,
  kind,
  input,
  result: "",
  ...more,
});
const view = { chat: "c1", live: false, waits: false, groups: new Set<string>(), open: false };

test("a duration reads as T3 Code says it", () => {
  expect(formatDuration(850)).toBe("850ms");
  expect(formatDuration(4_240)).toBe("4.2s");
  expect(formatDuration(24_000)).toBe("24s");
  expect(formatDuration(62_000)).toBe("1m 2s");
  expect(formatDuration(3_723_000)).toBe("1h 2m 3s");
});

test("a group of steps is summed up by the two things that matter most, and the rest counted", () => {
  const entries: Entry[] = [
    tool("1", "Read", "read", { file_path: "/data/chats/c1/a.go" }),
    tool("2", "Read", "read", { file_path: "/data/chats/c1/a.go" }),
    tool("3", "Read", "read", { file_path: "/data/chats/c1/b.go" }),
    tool("4", "Bash", "execute", { command: "go test ./..." }),
    tool("5", "Grep", "search", { pattern: "x" }),
  ];
  expect(summary(entries, "c1").summary).toBe("Read 2 files, ran 1 command, and performed 1 other action");
  expect(summary([tool("1", "Edit", "edit", { file_path: "a" })], "c1").summary).toBe("Changed 1 file");
  expect(summary([{ type: "thinking", key: "1", text: "Hm", seconds: 0 }], "c1").summary).toBe("Thought");
});

test("each step says what it did, a command by what it is for, and a path from the conversation's worktree", () => {
  expect(entryLabel(tool("1", "Bash", "execute", { command: "go test ./...", description: "Run the tests" }), "c1")).toBe("Run the tests");
  expect(entryLabel(tool("1", "Bash", "execute", { command: "go test ./...", description: "Run the tests" }, { open: true }), "c1")).toBe("Running · Run the tests");
  expect(entryLabel(tool("1", "Bash", "execute", { command: "go test ./..." }, { open: true }), "c1")).toBe("Running go");
  expect(entryLabel(tool("1", "Read", "read", { file_path: "/data/chats/c1/ui/a.ts" }), "c1")).toBe("Read ui/a.ts");
  expect(entryLabel(tool("1", "ToolSearch", "search", { query: "select:mcp__plugin_kamar_kamar__get_task" }), "c1")).toBe("Loaded kamar · get task");
  expect(relative("/data/chats/c2/a.ts", "c1")).toBe("/data/chats/c2/a.ts");
});

test("a turn that ended folds its work behind how long it took, and keeps its last message with what to copy", () => {
  const turn: Turn = {
    type: "turn",
    key: "t1",
    running: false,
    stop: "end_turn",
    seconds: 62,
    cost: 0.25,
    at: "2026-12-21T10:00:00Z",
    ended: "2026-12-21T10:01:02Z",
    items: [
      { type: "text", key: "2", text: "Let me look" },
      tool("3", "Read", "read", { file_path: "a" }),
      tool("4", "Bash", "execute", { command: "ls" }),
      { type: "text", key: "5", text: "Done" },
    ],
  };
  const folded = turnRows(turn, view);
  expect(folded.map((r) => r.kind)).toEqual(["turn-fold", "assistant"]);
  expect(folded[0]).toMatchObject({ label: "Worked for 1m 2s", expanded: false });
  expect(folded[1]).toMatchObject({ text: "Done", meta: { text: "Done", seq: 5, cost: 0.25 } });
  const open = turnRows(turn, { ...view, open: true });
  expect(open.map((r) => r.kind)).toEqual(["turn-fold", "assistant", "work-toggle", "assistant"]);
  expect(open[2]).toMatchObject({ summary: "Read 1 file and ran 1 command" });
  const groups = new Set(["g3"]);
  expect(turnRows(turn, { ...view, open: true, groups }).map((r) => r.kind)).toEqual(["turn-fold", "assistant", "work-toggle", "work", "assistant"]);
});

test("a turn that goes on says it works, shows the step that runs, and thinks when nothing moves", () => {
  const turn: Turn = {
    type: "turn",
    key: "t1",
    running: true,
    at: "2026-12-21T10:00:00Z",
    items: [tool("1", "Read", "read", { file_path: "a" }), tool("2", "Bash", "execute", { command: "make" }, { open: true })],
  };
  const rows = turnRows(turn, { ...view, live: true });
  expect(rows.map((r) => r.kind)).toEqual(["working", "work-live"]);
  expect(rows[1]).toMatchObject({ entry: { key: "2" } });
  const still = turnRows({ ...turn, items: [tool("1", "Read", "read", { file_path: "a" })] }, { ...view, live: true });
  expect(still.map((r) => r.kind)).toEqual(["working", "work", "thinking"]);
  expect(still[1]).toMatchObject({ continues: true });
  expect(turnRows({ ...turn, items: [] }, { ...view, live: true, waits: true }).map((r) => r.kind)).toEqual(["working"]);
});

test("what failed, a stop and the files a turn changed come after its work, and the copy and fork under them", () => {
  const turn: Turn = {
    type: "turn",
    key: "t1",
    running: false,
    stop: "failed",
    error: "boom",
    items: [{ type: "text", key: "1", text: "Hi" }],
    changed: { seq: 9, files: [{ path: "a", additions: 1, deletions: 0 }], more: 0, unread: false },
  };
  expect(turnRows(turn, view).map((r) => r.kind)).toEqual(["assistant", "stop", "changes", "assistant-meta"]);
});
