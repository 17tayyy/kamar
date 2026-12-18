import { describe, expect, it } from "vitest";
import type { Chat } from "./types";
import { isUnread, markSeen, markUnread, prune, readSeen } from "./unread";

const chat = (id: string, state: string, settled: string, updated = settled): Chat => ({ id, title: id, repo: "", state, updated, settled });
const since = "2026-12-18T09:00:00Z";

describe("isUnread", () => {
  it("marks one that ended a turn or waits since the user saw it", () => {
    const seen = { a: "2026-12-18T10:00:00Z" };
    expect(isUnread(chat("a", "idle", "2026-12-18T11:00:00Z"), seen, since)).toBe(true);
    expect(isUnread(chat("a", "waiting", "2026-12-18T11:00:00Z"), seen, since)).toBe(true);
    expect(isUnread(chat("a", "idle", "2026-12-18T10:00:00Z"), seen, since)).toBe(false);
  });

  it("does not mark one that changed without ending a turn, as when kamar restarts", () => {
    const seen = { a: "2026-12-18T10:00:00Z" };
    expect(isUnread(chat("a", "idle", "2026-12-18T10:00:00Z", "2026-12-18T12:00:00Z"), seen, since)).toBe(false);
    expect(isUnread({ ...chat("a", "idle", ""), settled: undefined, updated: "2026-12-18T12:00:00Z" }, seen, since)).toBe(false);
  });

  it("does not mark one that is still answering", () => {
    expect(isUnread(chat("a", "answering", "2026-12-18T11:00:00Z"), {}, since)).toBe(false);
  });

  it("counts one never seen on this device as seen until it changes", () => {
    expect(isUnread(chat("a", "idle", "2026-12-18T08:00:00Z"), {}, since)).toBe(false);
    expect(isUnread(chat("a", "idle", "2026-12-18T09:30:00Z"), {}, since)).toBe(true);
  });

  it("keeps the mark by hand until the user sees it", () => {
    let seen = markUnread({}, "a");
    const a = chat("a", "answering", "2026-12-18T08:00:00Z");
    expect(isUnread(a, seen, since)).toBe(true);
    seen = markSeen(seen, a);
    expect(isUnread(a, seen, since)).toBe(false);
  });
});

describe("readSeen and prune", () => {
  it("reads what the device keeps and drops what is gone", () => {
    expect(readSeen("nonsense")).toEqual({});
    expect(readSeen('{"a":"x","b":3}')).toEqual({ a: "x" });
    expect(prune({ a: "x", b: "y" }, [chat("b", "idle", since)])).toEqual({ b: "y" });
  });
});
