import { describe, expect, it } from "vitest";
import { findMessage, messageHash, seqOf } from "./find";

describe("findMessage", () => {
  it("finds the message of the user's or the turn that has the event", () => {
    const thread = document.createElement("div");
    thread.innerHTML = `<article data-seq="1"></article><article data-seq-from="2" data-seq-to="6"></article><article data-seq="7"></article>`;
    expect(findMessage(thread, 1)?.dataset.seq).toBe("1");
    expect(findMessage(thread, 4)?.dataset.seqTo).toBe("6");
    expect(findMessage(thread, 9)).toBeNull();
    expect(findMessage(null, 1)).toBeNull();
  });

  it("reads the event an address points at", () => {
    expect(seqOf(messageHash(42))).toBe(42);
    expect(seqOf("#other")).toBe(0);
  });
});
