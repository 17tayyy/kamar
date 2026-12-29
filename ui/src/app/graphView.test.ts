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
