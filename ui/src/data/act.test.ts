import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Live } from "./live";
import type { TaskLine } from "./work";

const { api, live, said } = vi.hoisted(() => ({ api: vi.fn(), live: { now: undefined as unknown as import("./live").Live }, said: [] as { text: string; kind?: string }[] }));
vi.mock("./api", () => ({ api, apply: (c: import("./live").Change) => live.now.apply(c), changed: () => live.now.changed(true), outlive: (run: () => unknown) => run() }));
vi.mock("~/components/Toast", () => ({ toast: (text: string, o: { kind?: string; undo?: () => void } = {}) => said.push({ text, ...o }), dismiss: () => {} }));
const { act, deleteTasks, moved, onTasks, undoable } = await import("./act");

const task = (id: string, state: string, more = {}) => ({ id, state, ...more }) as TaskLine;
let server: TaskLine[];

beforeEach(async () => {
  vi.useFakeTimers();
  said.length = 0;
  server = [task("a", "backlog"), task("b", "running")];
  live.now = new Live(
    async () => structuredClone(server),
    () => false,
  );
  live.now.watch("/tasks?state=active", 2_000, () => {});
  await vi.advanceTimersByTimeAsync(0);
});
afterEach(() => vi.useRealTimers());

const states = () => (live.now.get("/tasks?state=active").data as TaskLine[]).map((t) => `${t.id}:${t.state}`);

test("an action shows as the user presses, and stays when kamar takes it", async () => {
  let answer = () => {};
  const done = act(() => new Promise<void>((r) => (answer = r)), { change: onTasks(["a"], (t) => ({ ...t, state: "queued" })) });
  expect(states()).toEqual(["a:queued", "b:running"]);
  server[0].state = "queued";
  answer();
  expect(await done).toBe(true);
  expect(states()).toEqual(["a:queued", "b:running"]);
  await vi.advanceTimersByTimeAsync(3_000);
  expect(states()).toEqual(["a:queued", "b:running"]);
});

test("a list that comes while kamar has not taken the action does not undo it", async () => {
  let answer = () => {};
  const done = act(() => new Promise<void>((r) => (answer = r)), { change: onTasks(["a"], (t) => ({ ...t, state: "queued" })) });
  server[1].state = "done";
  live.now.changed(true);
  await vi.advanceTimersByTimeAsync(500);
  expect(states()).toEqual(["a:queued", "b:done"]);
  answer();
  await done;
});

test("an action kamar does not take goes back, and says why", async () => {
  expect(await act(() => Promise.reject(new Error("no room")), { change: onTasks(["a"], (t) => ({ ...t, state: "queued" })), says: "Started" })).toBe(false);
  expect(states()).toEqual(["a:backlog", "b:running"]);
  expect(said.map((s) => [s.text, s.kind])).toEqual([
    ["Started", undefined],
    ["no room", "error"],
  ]);
});

test("what is deleted goes at once, and comes back when the user undoes it", async () => {
  deleteTasks(["a"], "Deleting a");
  expect(states()).toEqual(["b:running"]);
  (said[0] as unknown as { undo: () => void }).undo();
  expect(states()).toEqual(["a:backlog", "b:running"]);
  await vi.advanceTimersByTimeAsync(6_000);
  expect(api).not.toHaveBeenCalled();

  api.mockResolvedValue({});
  deleteTasks(["a"], "Deleting a");
  server = server.slice(1);
  await vi.advanceTimersByTimeAsync(8_000);
  expect(api).toHaveBeenCalledWith("/tasks/a/delete", {});
  expect(states()).toEqual(["b:running"]);
});

test("what can be undone is done as the page goes away, and only once", async () => {
  api.mockReset().mockResolvedValue({});
  deleteTasks(["a", "b"], "Deleting both");
  window.dispatchEvent(new Event("pagehide"));
  expect(api.mock.calls.map((c) => c[0])).toEqual(["/tasks/a/delete", "/tasks/b/delete"]);
  await vi.advanceTimersByTimeAsync(6_000);
  window.dispatchEvent(new Event("pagehide"));
  expect(api).toHaveBeenCalledTimes(2);

  const run = vi.fn(async (_: boolean) => {});
  undoable("Undone", run);
  (said.at(-1) as unknown as { undo: () => void }).undo();
  window.dispatchEvent(new Event("pagehide"));
  expect(run).not.toHaveBeenCalled();
  undoable("Left", run);
  window.dispatchEvent(new Event("pagehide"));
  expect(run.mock.calls).toEqual([[true]]);
  undoable("Waited", run);
  await vi.advanceTimersByTimeAsync(6_000);
  expect(run.mock.calls).toEqual([[true], [false]]);
});

test("a task of the backlog moves to where the user leaves it", () => {
  const backlog = ["a", "b", "c"].map((id, position) => task(id, "backlog", { position }));
  const order = (to: Parameters<typeof moved>[1]) =>
    (moved("b", to)("/tasks?state=active", backlog) as TaskLine[])
      .sort((x, y) => x.position! - y.position!)
      .map((t) => t.id)
      .join("");
  expect(order("top")).toBe("bac");
  expect(order("down")).toBe("acb");
  expect(order("bottom")).toBe("acb");
  expect(order({ before: "a" })).toBe("bac");
});
