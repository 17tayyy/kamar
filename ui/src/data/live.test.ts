import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Live } from "./live";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

// kamar answers each path with what answers holds for it, and counts how many times it was asked.
function kamar(answers: Record<string, unknown>) {
  const asked: string[] = [];
  const page = { hidden: false };
  const live = new Live(
    async (path) => {
      asked.push(path);
      const answer = answers[path];
      if (answer instanceof Error) throw answer;
      return structuredClone(answer);
    },
    () => page.hidden,
  );
  return { live, page, asked: (path: string) => asked.filter((p) => p === path).length };
}

test("a burst of changes asks for each list once per pace", async () => {
  const { live, asked } = kamar({ "/status": { now: "1" }, "/guards": [] });
  live.watch("/status", 2_000, () => {});
  live.watch("/guards", 20_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  expect([asked("/status"), asked("/guards")]).toEqual([1, 1]);

  for (let i = 0; i < 100; i++) {
    live.take({ type: "changed" });
    await vi.advanceTimersByTimeAsync(100);
  }
  expect(asked("/status")).toBe(6);
  expect(asked("/guards")).toBe(1);
  await vi.advanceTimersByTimeAsync(20_000);
  expect(asked("/guards")).toBe(2);
  expect(asked("/status")).toBe(6);
});

test("what the user did asks at once also for a list that waits for its pace", async () => {
  const { live, asked } = kamar({ "/guards": [] });
  live.watch("/guards", 20_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(1_000);
  expect(asked("/guards")).toBe(1);
  live.changed(true);
  await vi.advanceTimersByTimeAsync(200);
  expect(asked("/guards")).toBe(2);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked("/guards")).toBe(2);
});

test("what nothing shows is not asked for", async () => {
  const { live, asked } = kamar({ "/tasks": [] });
  const stop = live.watch("/tasks", 2_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  live.take({ type: "changed" });
  stop();
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked("/tasks")).toBe(1);
  live.watch("/tasks", 2_000, () => {});
  expect(asked("/tasks")).toBe(2);
});

test("a hidden page asks for nothing until it is seen again", async () => {
  const { live, page, asked } = kamar({ "/status": {} });
  live.watch("/status", 2_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  page.hidden = true;
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked("/status")).toBe(1);
  page.hidden = false;
  live.shown();
  await vi.advanceTimersByTimeAsync(1_000);
  expect(asked("/status")).toBe(2);
});

test("an answer that says the same wakes nobody", async () => {
  const answers: Record<string, unknown> = { "/status": { now: "10:00", running: [] } };
  const { live } = kamar(answers);
  const changed = vi.fn();
  live.watch("/status", 2_000, changed);
  await vi.advanceTimersByTimeAsync(0);
  expect(changed).toHaveBeenCalledTimes(1);

  answers["/status"] = { now: "10:01", running: [] };
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(5_000);
  expect(changed).toHaveBeenCalledTimes(1);

  answers["/status"] = { now: "10:02", running: [{ id: "a" }] };
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(5_000);
  expect(changed).toHaveBeenCalledTimes(2);
});

test("a failure keeps what was shown, says why and tries again", async () => {
  const answers: Record<string, unknown> = { "/status": { running: [] } };
  const { live } = kamar(answers);
  live.watch("/status", 2_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  answers["/status"] = new Error("down");
  live.take({ type: "changed" });
  await vi.advanceTimersByTimeAsync(2_000);
  expect(live.get("/status")).toEqual({ data: { running: [] }, error: "down" });
  answers["/status"] = { running: [] };
  await vi.advanceTimersByTimeAsync(2_000);
  expect(live.get("/status")).toEqual({ data: { running: [] } });
});

test("a failure that repeats draws nothing again, and who waits for the answer hears of it", async () => {
  const answers: Record<string, unknown> = { "/status": new Error("down") };
  const { live, asked } = kamar(answers);
  const changed = vi.fn();
  live.watch("/status", 2_000, changed);
  await vi.advanceTimersByTimeAsync(0);
  const failed = live.get("/status");
  expect(failed).toEqual({ error: "down" });
  await vi.advanceTimersByTimeAsync(10_000);
  expect(asked("/status")).toBe(6);
  expect(live.get("/status")).toBe(failed);
  expect(changed).toHaveBeenCalledTimes(6);

  answers["/status"] = new Error("gone");
  await vi.advanceTimersByTimeAsync(2_000);
  expect(live.get("/status")).toEqual({ error: "gone" });
});

test("what is shown is what kamar answered only with nothing of the user's over it", async () => {
  const { live } = kamar({ "/issue": { why: "old" }, "/board": {} });
  live.watch("/issue", 2_000, () => {});
  const answered = () => live.answers("/issue", live.get("/issue").data);
  expect(answered()).toBe(false);
  await vi.advanceTimersByTimeAsync(0);
  expect(answered()).toBe(true);
  live.apply((path, data) => (path === "/board" ? {} : data));
  expect(answered()).toBe(true);
  const to = (why: string) => live.apply((path, data) => (path === "/issue" ? { why } : data));
  const [first, second] = [to("new"), to("newer")];
  first.undo();
  expect(answered()).toBe(false);
  second.undo();
  expect(answered()).toBe(true);
  // One kamar took is over its answer until it is asked again.
  to("newest").done();
  expect(answered()).toBe(false);
  await vi.advanceTimersByTimeAsync(2_000);
  expect(answered()).toBe(true);
});

test("after the events come back, every list is asked for at once", async () => {
  const { live, asked } = kamar({ "/guards": [] });
  live.watch("/guards", 20_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  live.changed(true);
  await vi.advanceTimersByTimeAsync(200);
  expect(asked("/guards")).toBe(2);
});

test("what changes only the board asks for nothing else", async () => {
  const { live, asked } = kamar({ "/board": {}, "/frame": {} });
  live.watch("/board", 2_000, () => {});
  live.watch("/work/a1", 2_000, () => {});
  live.watch("/frame", 2_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
  live.take({ type: "board" });
  await vi.advanceTimersByTimeAsync(10_000);
  expect([asked("/board"), asked("/work/a1"), asked("/frame")]).toEqual([2, 2, 1]);
});
