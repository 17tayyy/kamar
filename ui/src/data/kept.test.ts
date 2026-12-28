import { beforeEach, expect, test, vi } from "vitest";
import * as frame from "~/strings/frame";
import { fill, t, type Key } from "~/i18n";
import { passed, week } from "./frame";
import { forgetKept, keep, kept } from "./kept";

beforeEach(() => localStorage.clear());

test("an answer is kept without any field that would hold a secret", () => {
  keep("/x", { name: "a", token: "s3cret", deep: [{ api_key: "s3cret", github_token: "s3cret", secret: "STRIPE_KEY" }], tokens_used: 4 });
  expect(localStorage.getItem("kamar.kept:/x")).not.toContain("s3cret");
  expect(kept("/x")).toEqual({ name: "a", deep: [{ secret: "STRIPE_KEY" }], tokens_used: 4 });
});

test("the tokens a task used are a count and not a secret", () => {
  const used = { input: 4, output: 2 };
  keep("/x", { configs: [{ tokens: used }], total: { tokens: 6 }, tokens: ["s3cret"], cookies: { session: "s3cret" } });
  expect(kept("/x")).toEqual({ configs: [{ tokens: used }], total: { tokens: 6 } });
});

test("an answer of another version of kamar, a broken one or one too long is not read", () => {
  localStorage.setItem("kamar.kept:/old", JSON.stringify({ built: "before", data: 1 }));
  localStorage.setItem("kamar.kept:/broken", "{");
  keep("/long", { text: "x".repeat(1_100_000) });
  expect([kept("/old"), kept("/broken"), kept("/long"), kept("/none")]).toEqual([undefined, undefined, undefined, undefined]);
});

test("forgetting takes what was kept and leaves the choices of the device", () => {
  localStorage.setItem("kamar.project", "shop");
  keep("/a", 1);
  keep("/b", 2);
  forgetKept();
  expect(Object.keys(localStorage)).toEqual(["kamar.project"]);
});

test("a device with no room for it goes on", () => {
  const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  expect(() => keep("/a", 1)).not.toThrow();
  set.mockRestore();
  expect(kept("/a")).toBeUndefined();
});

test("the time gone of a window stays within it", () => {
  const now = Date.parse("2026-12-22T10:00:00Z");
  expect(passed(new Date(now + week / 4).toISOString(), week, now)).toBe(75);
  expect(passed(new Date(now - 1).toISOString(), week, now)).toBe(100);
  expect(passed(undefined, week, now)).toBeUndefined();
});

test("the frame's words are the app's, and no other file has them", () => {
  for (const key of Object.keys(frame.en) as (keyof typeof frame.en)[]) expect(t(key as Key)).toBe(fill(frame.en[key], {}));
});
