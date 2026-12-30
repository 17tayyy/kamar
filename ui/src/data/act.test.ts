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
const { act, below, duplicateTask, moved, onTasks, sayOverlaps, undoable } = await import("./act");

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

test("a copy of a task and the other work on its files are said without marks", async () => {
  api.mockResolvedValueOnce({ id: "c", overlaps: [{ pull: 7, title: "Page `main` once", files: ["pager.go"] }] });
  await duplicateTask({ id: "a", task: "Read `main` from task_replies" }, true);
  expect(new Set(said.map((s) => s.sub))).toEqual(new Set(["Read main from task_replies", "#7 Page main once"]));
});

test("the other work on the files of a task is a pull request by its number, or a task by its name and whether it is queued", () => {
  sayOverlaps({ state: "queued", overlaps: undefined });
  expect(said).toEqual([]);
  const overlaps = [
    { pull: 7, title: "Page once" },
    { task: "b", title: "Log it" },
    { task: "c", title: "Page twice", queued: true },
  ];
  sayOverlaps({ state: "queued", overlaps });
  expect(said.map((s) => [s.kind, s.sub])).toEqual([["info", "#7 Page once, b Log it, c Page twice (queued)"]]);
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

test("what is held waits as it shows, and then starts its time again, is dropped or stays undone", async () => {
  const run = vi.fn(async () => {});
  const start = () => undoable("a goes", run, { change: onTasks(["a"], () => undefined) });
  const undo = () => (said.at(-1) as { undo?: () => void }).undo!();
  let hold = start();
  await vi.advanceTimersByTimeAsync(4_000);
  const held = hold()!;
  await vi.advanceTimersByTimeAsync(10_000);
  expect([states(), run.mock.calls.length]).toEqual([["b:running"], 0]);
  held.again();
  expect(said.map((s) => s.text)).toEqual(["a goes", "a goes"]);
  await vi.advanceTimersByTimeAsync(4_000);
  expect(run).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1_000);
  expect(run).toHaveBeenCalledTimes(1);
  expect(hold()).toBeUndefined();

  // Dropped, it is not done, and what kamar says next is what shows.
  hold = start();
  hold()!.drop();
  await vi.advanceTimersByTimeAsync(10_000);
  expect([states(), run.mock.calls.length]).toEqual([["a:backlog", "b:running"], 1]);

  // Undone while it was held, it does not start again.
  hold = start();
  const late = hold()!;
  undo();
  late.again();
  await vi.advanceTimersByTimeAsync(10_000);
  expect([states(), run.mock.calls.length]).toEqual([["a:backlog", "b:running"], 1]);
});

test("held by two, it goes on only once both let it, and what one drops the other does not start", async () => {
  const run = vi.fn(async () => {});
  const start = () => undoable("a goes", run, { change: onTasks(["a"], () => undefined) });
  const undo = () => (said.at(-1) as { undo?: () => void }).undo!();
  for (const order of ["first", "last"]) {
    const hold = start();
    const [one, two] = [hold()!, hold()!];
    if (order === "first") expect(two.drop()).toBe(true);
    one.again();
    if (order === "last") expect(two.drop()).toBe(true);
    await vi.advanceTimersByTimeAsync(10_000);
    expect([states(), run.mock.calls.length], order).toEqual([["a:backlog", "b:running"], 0]);
  }
  const hold = start();
  const [one, two] = [hold()!, hold()!];
  one.again();
  await vi.advanceTimersByTimeAsync(10_000);
  expect(run).not.toHaveBeenCalled();
  two.again();
  await vi.advanceTimersByTimeAsync(5_000);
  expect(run).toHaveBeenCalledTimes(1);
  // Dropped once its time runs again, that time stops too; and undone, there is nothing left to drop.
  const more = start();
  const late = more()!;
  late.again();
  expect(more()!.drop()).toBe(true);
  const undone = start()()!;
  undo();
  expect(undone.drop()).toBe(false);
  await vi.advanceTimersByTimeAsync(10_000);
  expect(run).toHaveBeenCalledTimes(1);
});

test("what can be undone is done as the page goes away, and only once", async () => {
  const run = vi.fn(async (_: boolean) => {});
  const leave = () => window.dispatchEvent(new Event("pagehide"));
  undoable("a goes", run, { change: onTasks(["a"], () => undefined) });
  leave();
  expect(run).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(6_000);
  leave();
  expect(run).toHaveBeenCalledTimes(1);

  // Undone, or done in its time, there is nothing left to do then.
  undoable("Undone", run);
  (said.at(-1) as unknown as { undo: () => void }).undo();
  leave();
  expect(run).toHaveBeenCalledTimes(1);
  undoable("Waited", run);
  await vi.advanceTimersByTimeAsync(6_000);
  leave();
  expect(run).toHaveBeenCalledTimes(2);

  // Held, what takes its place is on its way: it goes with the page only once it waits again.
  const held = undoable("Held", run)()!;
  leave();
  expect(run).toHaveBeenCalledTimes(2);
  held.again();
  leave();
  expect(run.mock.calls).toEqual([[true], [false], [true]]);
});

test("a task of the backlog moves to where the user leaves it", () => {
  const backlog = ["a", "b", "c"].map((id, position) => task(id, "backlog", { position }));
  const order = (to: Parameters<typeof moved>[1]) =>
    (moved("b", to)("/tasks?state=active", backlog) as TaskLine[])
      .sort((x, y) => x.position! - y.position!)
      .map((t) => t.id)
      .join("");
  expect(order("top")).toBe("bac");
  expect(order(below("b", backlog)!)).toBe("acb");
  expect(order("bottom")).toBe("acb");
  expect(order({ before: "a" })).toBe("bac");
  expect(order({ below: "a" })).toBe("abc");
});

test("one place down is under the next task of the list, and the last has none", () => {
  const list = ["a", "b", "c"].map((id) => ({ id }));
  expect(["a", "b", "c", "d"].map((id) => below(id, list))).toEqual([{ below: "b" }, { below: "c" }, undefined, undefined]);
});
