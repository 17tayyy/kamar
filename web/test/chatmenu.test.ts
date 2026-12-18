import assert from "node:assert/strict";
import { test } from "node:test";
import type { ClaudeChat } from "../src/chat.ts";
import { byPlace, chatActions, closeAsks, plainText, resumeCommand, toolCopies, toolsOf } from "../src/chatmenu.ts";

const chat = (over: Partial<ClaudeChat> = {}): ClaudeChat => ({
  id: "c1",
  title: "Fix the build",
  machine: "",
  repo: "",
  model: "",
  permission: "auto",
  state: "idle",
  running: true,
  cost_usd: 0,
  created: "2026-01-01T10:00:00Z",
  updated: "2026-01-01T10:00:00Z",
  ...over,
});

test("a conversation offers to open, rename, pin, copy, archive and close, by how it stands", () => {
  assert.deepEqual(chatActions(chat({ session: "s1" })), ["open-tab", "rename", "pin", "-", "copy-resume", "copy-link", "-", "archive", "close"]);
  assert.deepEqual(chatActions(chat({ pinned: true, archived: true, state: "closed" })), ["open-tab", "rename", "unpin", "-", "copy-link", "-", "unarchive"]);
});

test("closing asks first only while Claude answers or waits", () => {
  assert.equal(closeAsks(chat({ state: "answering" })), true);
  assert.equal(closeAsks(chat({ state: "waiting" })), true);
  assert.equal(closeAsks(chat({ state: "idle" })), false);
  assert.equal(closeAsks(chat({ state: "closed" })), false);
});

test("the resume command is the session's, and nothing without one", () => {
  assert.equal(resumeCommand(chat({ session: "abc-1" })), "claude --resume abc-1");
  assert.equal(resumeCommand(chat()), "");
});

test("the resume command names the Claude Code configuration the session is in", () => {
  const at = (claude_config: string) => resumeCommand(chat({ session: "abc-1", claude_config }));
  assert.equal(at("/home/me/.claude-chats"), "CLAUDE_CONFIG_DIR=/home/me/.claude-chats claude --resume abc-1");
  assert.equal(at("/home/me/it's mine"), "CLAUDE_CONFIG_DIR='/home/me/it'\\''s mine' claude --resume abc-1");
  assert.equal(resumeCommand(chat({ claude_config: "/home/me/.claude-chats" })), "");
});

test("the pinned conversations go apart, each part in the order it came", () => {
  const { pinned, rest } = byPlace([chat({ id: "a" }), chat({ id: "b", pinned: true }), chat({ id: "c" }), chat({ id: "d", pinned: true })]);
  assert.deepEqual(
    pinned.map((c) => c.id),
    ["b", "d"],
  );
  assert.deepEqual(
    rest.map((c) => c.id),
    ["a", "c"],
  );
});

test("a tool offers what it is about: the command, the file, the page, what it searched, else its input; and its output", () => {
  assert.deepEqual(toolCopies("Bash", { command: "ls -la" }, "a.txt"), [
    { what: "command", text: "ls -la" },
    { what: "output", text: "a.txt" },
  ]);
  assert.deepEqual(toolCopies("Read", { file_path: "/src/a.go" }, "package a"), [
    { what: "path", text: "/src/a.go" },
    { what: "output", text: "package a" },
  ]);
  assert.deepEqual(toolCopies("Edit", { file_path: "/src/a.go", old_string: "a", new_string: "b" }, "ok"), [{ what: "path", text: "/src/a.go" }]);
  assert.deepEqual(toolCopies("NotebookEdit", { notebook_path: "/n.ipynb" }, ""), [{ what: "path", text: "/n.ipynb" }]);
  assert.deepEqual(toolCopies("Grep", { pattern: "TODO", path: "src" }, "src/a.go:1"), [
    { what: "pattern", text: "TODO" },
    { what: "path", text: "src" },
    { what: "output", text: "src/a.go:1" },
  ]);
  assert.deepEqual(toolCopies("WebFetch", { url: "https://example.com", prompt: "x" }, "page"), [
    { what: "url", text: "https://example.com" },
    { what: "output", text: "page" },
  ]);
  assert.deepEqual(toolCopies("mcp__svc__lookup", { id: 3 }, ""), [{ what: "input", text: '{\n  "id": 3\n}' }]);
  assert.deepEqual(toolCopies("Bash", { command: "  " }, ""), []);
});

test("a message's text reads without its Markdown marks", () => {
  const md = [
    "## Two **files**",
    "",
    "Run `make test` and see [the docs](https://example.com/docs), *not* ~~that~~.",
    "* one",
    "- [x] done",
    "> a quote",
    "---",
    "| a | b |",
    "|---|---|",
    "| 1 | 2 |",
    "```sh",
    "echo **as is**",
    "```",
    "snake_case_name stays, 2*3*4 too",
  ].join("\n");
  assert.equal(
    plainText(md),
    ["Two files", "", "Run make test and see the docs, not that.", "- one", "done", "a quote", "a\tb", "1\t2", "echo **as is**", "snake_case_name stays, 2*3*4 too"].join("\n"),
  );
});

test("the tool each one uses comes from the list and from the archived ones, which may still run", () => {
  const list = [chat({ id: "a", tool: "Bash" }), chat({ id: "b" })];
  const archived = [chat({ id: "c", archived: true, tool: "Read" })];
  assert.deepEqual(toolsOf(list, archived), { a: "Bash", c: "Read" });
  assert.deepEqual(toolsOf(list, undefined), { a: "Bash" });
});
