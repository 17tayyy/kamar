import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Live } from "./live";
import type { TaskLine } from "./work";

const { api, live, said } = vi.hoisted(() => ({
  api: vi.fn(),
  live: { now: undefined as unknown as import("./live").Live },
  said: [] as { text: string; kind?: string; sub?: string }[],
}));
vi.mock("./api", () => ({ api, apply: (c: import("./live").Change) => live.now.apply(c), changed: () => live.now.changed(true), outlive: (run: () => unknown) => run() }));
vi.mock("~/components/Toast", () => ({ toast: (text: string, o: { kind?: string; undo?: () => void } = {}) => said.push({ text, ...o }), dismiss: () => {} }));
const { act, deleteTasks, duplicateTask, moved, onTasks, sayOverlaps, startTask, undoable } = await import("./act");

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

test("starting a task says the other work on its files, when there is some", async () => {
  api.mockResolvedValueOnce({ id: "a" });
  await startTask(server[0]);
  expect(said).toEqual([]);
  api.mockResolvedValueOnce({
    id: "a",
    overlaps: [
      { pull: 7, title: "Page once", files: ["pager.go"] },
      { task: "b", title: "Log it", files: ["pager.go"] },
      { task: "c", title: "Page twice", queued: true, files: ["pager.go"] },
    ],
  });
  expect(await startTask(server[0])).toBe(true);
  expect(said.map((s) => [s.kind, s.sub])).toEqual([["info", "#7 Page once, b Log it, c Page twice (queued)"]]);
});

test("trying a task again says the other work on its files, and a copy left in the backlog does not", async () => {
  api.mockResolvedValueOnce({ id: "c", overlaps: [{ pull: 7, title: "Page once", files: ["pager.go"] }] });
  await duplicateTask({ id: "a", task: "Page" }, true);
  expect(api).toHaveBeenLastCalledWith("/tasks/a/duplicate", { start: true });
  expect(said.filter((s) => s.kind === "info").map((s) => s.sub)).toEqual(["#7 Page once"]);
  said.length = 0;
  api.mockResolvedValueOnce({ id: "d" });
  await duplicateTask({ id: "a", task: "Page" }, false);
  expect(said.filter((s) => s.kind)).toEqual([]);
});

test("the other work on the files of a task left in the backlog does not say it started", () => {
  const overlaps = [{ pull: 7, title: "Page once" }];
  sayOverlaps({ state: "queued", overlaps });
  sayOverlaps({ state: "backlog", overlaps });
  expect(said.map((s) => [s.text, s.sub])).toEqual([
    ["Started, but other work touches the same files", "#7 Page once"],
    ["Other work touches the same files", "#7 Page once"],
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
