import { describe, expect, it } from "vitest";
import { fileName, toMarkdown } from "./export";
import type { ChatEvent } from "./types";

const at = "2026-12-18T10:00:00Z";

describe("toMarkdown", () => {
  it("writes the turns of the user and Claude, without what it thought", () => {
    const events: ChatEvent[] = [
      { kind: "user", at, text: "Fix the build", files: [{ name: "log.txt", size: 3 }] },
      { kind: "thinking", at, text: "secret thoughts" },
      { kind: "text", at, text: "Looking." },
      { kind: "tool_use", at, tool: "Bash" },
      { kind: "tool_result", at, text: "ok" },
      { kind: "text", at, text: "Done." },
      { kind: "turn_end", at },
      { kind: "user", at, text: "Thanks" },
    ];
    expect(toMarkdown("Build", events)).toBe("# Build\n\n## User\n\nFix the build\n\n- 📎 log.txt\n\n## Claude\n\nLooking.\n\n> Bash\n\nDone.\n\n## User\n\nThanks\n");
  });

  it("names a conversation without a title and skips empty messages", () => {
    expect(toMarkdown(" ", [{ kind: "text", at, text: "  " }])).toBe("# Conversation\n");
  });
});

describe("fileName", () => {
  it("keeps the title to what every system takes", () => {
    expect(fileName("Arreglar la compilación / CI")).toBe("arreglar-la-compilacion-ci.md");
    expect(fileName("¿?")).toBe("conversation.md");
  });
});
