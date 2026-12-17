// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { describe, expect, it } from "vitest";
import { detectTrigger, startsPrompt } from "./trigger";

const at = (text: string) => detectTrigger(text, text.length);

describe("detectTrigger", () => {
  it("opens a menu after a Unicode space", () => {
    for (const [word, kind, query] of [
      ["@src", "mention", "src"],
      ["#123", "pull", "123"],
      ["/model", "slash", "model"],
    ]) {
      const before = "日本語\u3000";
      expect(at(before + word)).toEqual({ kind, query, start: before.length, end: before.length + word.length });
    }
  });

  it("finds the last space before a mention in long unbroken text", () => {
    const lengths = [1, 1022, 1023, 1024, 1025, 2047, 2048, 2049];
    for (const before of lengths) for (const after of lengths) expect(at(`${"b".repeat(before)} @${"a".repeat(after)}`)?.start).toBe(before + 1);
  });

  it.each(["Run /tmp/build.sh", "/etc/hosts"])("keeps the path in %j out of the slash menu", (text) => expect(at(text)).toBeNull());

  it("takes a word as a path also with the caret before its second slash", () => expect(detectTrigger("/etc/hosts", 4)).toBeNull());

  it.each([
    ["/model", 0],
    ["Use /review", 4],
  ])("offers the commands for %j", (text, start) => expect(at(text)).toEqual({ kind: "slash", query: text.slice(start + 1), start, end: text.length }));

  it.each(["https://example.com/review", "@app/_components/table.tsx:266-271???", "Check @terminal-1:12", "See @app.ts:42.", "me@example.com", "plain"])(
    "opens nothing for %j",
    (text) => expect(at(text)).toBeNull(),
  );
});

describe("startsPrompt", () => {
  it("does not count the spaces before the trigger", () => {
    expect(startsPrompt("  \n/compact", { start: 3 })).toBe(true);
    expect(startsPrompt("Use /review", { start: 4 })).toBe(false);
  });
});
