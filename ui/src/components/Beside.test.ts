import { describe, expect, it } from "vitest";
import { besideOf } from "./Beside";

describe("besideOf", () => {
  it("shows a conversation beside another page, never on a phone nor twice", () => {
    expect(besideOf("a b", "/tasks", false)).toBe("a b");
    expect(besideOf("a b", "/chat/b", false)).toBe("a b");
    expect(besideOf("a b", "/chat/a%20b", false)).toBe("");
    expect(besideOf("a b", "/tasks", true)).toBe("");
    expect(besideOf("", "/tasks", false)).toBe("");
  });
});
