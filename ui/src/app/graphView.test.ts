import { afterEach, expect, test, vi } from "vitest";
import { GraphView, laidOf, type GraphNote } from "./graphView";

afterEach(() => vi.useRealTimers());

const notes: GraphNote[] = ["a", "b", "c"].map((path) => ({ path, name: path, title: path, kind: "pitfall" }));

test("a graph that changes while it is laid out still shows once it is", () => {
  vi.useFakeTimers();
  const ready = vi.fn();
  const view = new GraphView(document.createElement("canvas"), () => true, { ready, touched: () => {} });
  const slow = laidOf(notes, [[0, 1]]);
  // Each step takes longer than what is given to a turn, so it needs several.
  const step = slow.layout.step;
  slow.layout.step = () => {
    vi.advanceTimersByTime(20);
    return step();
  };
  view.show(slow);
  expect(ready).not.toHaveBeenCalled();
  view.show(laidOf([{ ...notes[0], name: "another" }, notes[1], notes[2]], [[0, 1]]));
  vi.runAllTimers();
  expect(ready).toHaveBeenCalledTimes(1);
  view.end();
});

test("the room changing as a note opens does not cut the way to it short", () => {
  vi.useFakeTimers();
  const canvas = document.createElement("canvas");
  const pen = new Proxy({}, { get: (_, what) => () => (what === "measureText" ? { width: 10 } : undefined), set: () => true });
  canvas.getContext = (() => pen) as never;
  let width = 800;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width, height: 600 }) as DOMRect;
  const view = new GraphView(canvas, () => false, { ready: () => {}, touched: () => {} });
  const laid = laidOf(notes, [[0, 1]]);
  view.measure();
  view.show(laid);
  vi.runAllTimers();
  view.set({ shows: () => true, open: 0 });
  view.aim();
  width = 400;
  view.measure();
  view.fit();
  expect(view.under(200, 300, 1)).not.toBe(0);
  vi.runAllTimers();
  expect(view.under(200, 300, 1)).toBe(0);
  // With nothing on its way, a window that changes has it in its place at once.
  width = 500;
  view.measure();
  view.fit();
  expect(view.under(250, 300, 1)).toBe(0);
  view.end();
});
