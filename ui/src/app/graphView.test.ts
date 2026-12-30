import { afterEach, expect, test, vi } from "vitest";
import { GraphView, laidOf, shapeOf, type GraphNote } from "./graphView";

afterEach(() => vi.useRealTimers());

const notes: GraphNote[] = ["a", "b", "c"].map((path) => ({ path, name: path, title: path, kind: "pitfall" }));

test("a graph that changes while it is laid out still shows once it is", () => {
  vi.useFakeTimers();
  const ready = vi.fn();
  const view = new GraphView(document.createElement("canvas"), () => true, ready);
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
  const view = new GraphView(
    canvas,
    () => false,
    () => {},
  );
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

// subjects is a brain of 1,300 notes in 34 subjects: a main note in each, those that hang from it and some links between
// subjects. The other half has no links.
const each = 20;
const [many, ties] = (() => {
  const all: GraphNote[] = Array.from({ length: 1300 }, (_, i) => ({ path: "n" + i, name: `Subject ${i} by its name`, title: "", kind: "how", folder: i % 5 }));
  const links: [number, number][] = [];
  for (let s = 0; s < 34; s++)
    for (let k = 1; k < each; k++) {
      links.push([s * each, s * each + k], [s * each + k, s * each + ((k * 7) % (each - 1)) + 1]);
      if (k % 3 === 0) links.push([s * each + k, ((s * 5 + k) % 34) * each]);
    }
  return [all, links.filter(([a, b]) => a !== b)];
})();

test("with 1,300 notes each subject is a group of its own, with room around it", () => {
  const { layout: l } = laidOf(many, ties, 1.2);
  l.settle();
  const places = many.map((_, i) => i);
  const linked = places.filter((i) => l.near[i]);
  // Nearly all the notes of a subject are together, and no two subjects are.
  const groups = new Set<number>();
  for (let s = 0; s < 34; s++) {
    const its = Array.from({ length: each }, (_, k) => l.group[s * each + k]);
    const most = Math.max(...its.map((g) => its.filter((h) => h === g).length));
    expect(most).toBeGreaterThan(0.8 * each);
    groups.add(its.find((g) => its.filter((h) => h === g).length === most)!);
  }
  expect(groups.size).toBeGreaterThan(30);
  // Two notes of different groups are never as near as two linked ones.
  let nearest = Infinity;
  for (const i of linked) for (const j of linked) if (l.group[i] !== l.group[j]) nearest = Math.min(nearest, Math.hypot(l.x[i] - l.x[j], l.y[i] - l.y[j]));
  expect(nearest).toBeGreaterThan(50);
  // They take the shape of the room and not that of a ring: most of those with no links are among the groups.
  const alone = places.filter((i) => !l.near[i]);
  expect(alone.filter((i) => Math.hypot(l.x[i], l.y[i]) < l.reach()).length).toBeGreaterThan(0.8 * alone.length);
});

test.each([
  [950, 840, 25],
  [390, 680, 15],
])("with 1,300 notes in %i by %i px the groups say their name, none over another nor cut by the edge", (width, height, least) => {
  vi.useFakeTimers();
  const names: { x: number; y: number; w: number }[] = [];
  const canvas = document.createElement("canvas");
  const pen: Record<string, unknown> = { clearRect: () => (names.length = 0), measureText: (s: string) => ({ width: s.length * 6 }) };
  pen.fillText = (s: string, x: number, y: number) => names.push({ x, y, w: s.length * 6 });
  canvas.getContext = (() => new Proxy(pen, { get: (all, what: string) => all[what] ?? (() => {}), set: () => true })) as never;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width, height }) as DOMRect;
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  const laid = laidOf(many, ties, shapeOf(width, height));
  laid.layout.settle();
  view.show(laid);
  vi.runAllTimers();
  view.draw(true);
  expect(view.heads.size).toBeGreaterThan(25);
  expect(names.length).toBeGreaterThan(least);
  for (const a of names) expect(a.x - a.w / 2 >= 0 && a.x + a.w / 2 <= width).toBe(true);
  for (const a of names) for (const b of names) if (a !== b) expect(Math.abs(a.x - b.x) >= (a.w + b.w) / 2 || Math.abs(a.y - b.y) >= 11).toBe(true);
  view.end();
});

test("an open note with many links is looked at near enough to read them, and no name hides one of them", () => {
  vi.useFakeTimers();
  const names: { text: string; x: number; y: number; w: number }[] = [];
  let [path, lit]: [{ x: number; y: number }[], { x: number; y: number }[]] = [[], []];
  let alpha = 1;
  const canvas = document.createElement("canvas");
  const pen: Record<string, unknown> = {
    clearRect: () => ([names.length, lit] = [0, []]),
    measureText: (s: string) => ({ width: s.length * 6 }),
    fillText: (text: string, x: number, y: number) => names.push({ text, x, y, w: text.length * 6 }),
    beginPath: () => (path = []),
    arc: (x: number, y: number) => path.push({ x, y }),
    fill: () => alpha === 1 && lit.push(...path),
  };
  canvas.getContext = (() =>
    new Proxy(pen, {
      get: (all, what: string) => all[what] ?? (() => {}),
      set: (_, what, to) => {
        if (what === "globalAlpha") alpha = to;
        return true;
      },
    })) as never;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: 446, height: 840 }) as DOMRect;
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  const laid = laidOf(many, ties, shapeOf(446, 840));
  laid.layout.settle();
  view.set({ shows: () => true, open: 100 });
  view.show(laid);
  vi.runAllTimers();
  view.draw(true);
  const linked = new Set(laid.beside[100]).size;
  expect(linked).toBeGreaterThan(15);
  // Most are in sight, and with room between them.
  expect(lit.length).toBeGreaterThan(0.6 * linked);
  const [middle, ...others] = lit.sort((a, b) => Math.hypot(a.x - 223, a.y - 420) - Math.hypot(b.x - 223, b.y - 420));
  expect(Math.hypot(middle.x - 223, middle.y - 420)).toBeLessThan(1);
  expect(others.map((d) => Math.hypot(d.x - 223, d.y - 420)).sort((a, b) => a - b)[Math.floor(linked / 2)]).toBeGreaterThan(90);
  expect(names[0].text).toBe(many[100].name);
  expect(names.length).toBeGreaterThan(4);
  for (const n of names.slice(1)) for (const d of lit) expect(Math.abs(d.x - n.x) < n.w / 2 && d.y > n.y && d.y < n.y + 12).toBe(false);
  view.end();
});

test("a few links to far notes do not take the look away from those that are near", () => {
  vi.useFakeTimers();
  const canvas = document.createElement("canvas");
  canvas.getContext = (() => new Proxy({}, { get: () => () => ({ width: 10 }), set: () => true })) as never;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: 446, height: 840 }) as DOMRect;
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  // The open note has five linked beside it and three in other groups.
  const nine: GraphNote[] = Array.from({ length: 9 }, (_, i) => ({ path: "f" + i, name: "f" + i, title: "", kind: "how" }));
  const laid = laidOf(
    nine,
    nine.slice(1).map((_, i) => [0, i + 1]),
  );
  laid.layout.settle();
  [0, 40, -40, 0, 0, 30, 600, 600, -600].forEach((x, i) => (laid.layout.x[i] = x));
  [0, 0, 0, 40, -40, 30, 0, 600, 600].forEach((y, i) => (laid.layout.y[i] = y));
  view.set({ shows: () => true, open: 0 });
  view.show(laid);
  vi.runAllTimers();
  expect(view.under(223, 420, 1)).toBe(0);
  expect(view.under(223 + 80, 420, 1)).toBe(1);
  view.end();
});

test("what a search found says its name wherever there is room, however many are together", () => {
  vi.useFakeTimers();
  const names: string[] = [];
  const canvas = document.createElement("canvas");
  const pen: Record<string, unknown> = { clearRect: () => (names.length = 0), measureText: (s: string) => ({ width: s.length * 6 }), fillText: (s: string) => names.push(s) };
  canvas.getContext = (() => new Proxy(pen, { get: (all, what: string) => all[what] ?? (() => {}), set: () => true })) as never;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: 950, height: 840 }) as DOMRect;
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  const laid = laidOf(many, ties, shapeOf(950, 840));
  laid.layout.settle();
  // Those of a subject answer best, and after them come others with no links.
  const loose = [700, 760, 820, 880, 940, 1000, 1060, 1120, 1180, 1240];
  view.set({ shows: () => true, open: -1, found: new Set([...Array.from({ length: each }, (_, k) => k), ...Array.from({ length: each }, (_, k) => each + k), ...loose]) });
  view.show(laid);
  vi.runAllTimers();
  view.draw(true);
  expect(loose.filter((i) => names.includes(many[i].name)).length).toBeGreaterThan(6);
  view.end();
});

// drawing is a canvas of this size that keeps the names it is told to write.
function drawing(width: number, height: number) {
  const names: string[] = [];
  const canvas = document.createElement("canvas");
  const pen: Record<string, unknown> = { clearRect: () => (names.length = 0), measureText: (s: string) => ({ width: s.length * 6 }), fillText: (s: string) => names.push(s) };
  canvas.getContext = (() => new Proxy(pen, { get: (all, what: string) => all[what] ?? (() => {}), set: () => true })) as never;
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width, height }) as DOMRect;
  return { canvas, names };
}

test("a group whose main note is of a type that is off goes by the main one of those that show", () => {
  vi.useFakeTimers();
  const { canvas, names } = drawing(950, 840);
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  const laid = laidOf(many, ties, shapeOf(950, 840));
  laid.layout.settle();
  view.show(laid);
  vi.runAllTimers();
  const groups = new Set([...view.heads].map((i) => laid.layout.group[i]));
  // The main note of each subject goes, and with it those that named their group.
  view.set({ shows: (i) => i % each !== 0, open: -1 });
  view.draw(true);
  expect([...view.heads].every((i) => i % each !== 0)).toBe(true);
  expect(new Set([...view.heads].map((i) => laid.layout.group[i]))).toEqual(groups);
  const said = new Set(names);
  expect([...view.heads].filter((i) => said.has(many[i].name)).length).toBeGreaterThan(0.7 * view.heads.size);
  view.end();
});

test("the graph takes the shape of the room it has: in one of another shape it is laid out anew, and in one alike it stays", () => {
  const shape = (l: { x: Float64Array; y: Float64Array; near: Uint32Array }) => {
    const its = many.flatMap((_, i) => (l.near[i] ? [i] : []));
    const size = (at: Float64Array) => Math.max(...its.map((i) => at[i])) - Math.min(...its.map((i) => at[i]));
    return size(l.x) / size(l.y);
  };
  const tall = laidOf(many, ties, shapeOf(430, 840));
  tall.layout.settle();
  expect(shape(tall.layout)).toBeLessThan(0.85);
  const whole = laidOf(many, ties, shapeOf(1190, 840));
  whole.layout.settle();
  expect(shape(whole.layout)).toBeGreaterThan(1.15);
  expect(laidOf(many, ties, shapeOf(1100, 840)).layout).toBe(whole.layout);
});

test("all of the graph is seen with a note open when asked, over what covers its foot", () => {
  vi.useFakeTimers();
  const { canvas } = drawing(600, 600);
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.low = 100;
  view.measure();
  const laid = laidOf(notes, [
    [0, 1],
    [1, 2],
  ]);
  laid.layout.settle();
  [-400, 0, 400].forEach((x, i) => (laid.layout.x[i] = x));
  [-400, 0, 400].forEach((y, i) => (laid.layout.y[i] = y));
  view.set({ shows: () => true, open: 0 });
  view.show(laid);
  vi.runAllTimers();
  expect(view.under(300, 300, 1)).toBe(0);
  view.aim(true, true);
  // The middle note is in the middle of what is left over the foot.
  expect(view.under(300, 250, 1)).toBe(1);
  view.fit();
  expect(view.under(300, 250, 1)).toBe(1);
  view.aim();
  expect(view.under(300, 300, 1)).toBe(0);
  view.end();
});

test("a type that goes, with the whole graph looked at and a note open, does not take the look back to the note", () => {
  vi.useFakeTimers();
  const { canvas } = drawing(600, 600);
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  view.measure();
  const four: GraphNote[] = ["p", "q", "r", "s"].map((path) => ({ path, name: path, title: path, kind: "pitfall" }));
  const links: [number, number][] = [0, 1, 2].map((i) => [i, i + 1]);
  const laid = laidOf(four, links);
  laid.layout.settle();
  [-400, 0, 400, 800].forEach((at, i) => (laid.layout.x[i] = laid.layout.y[i] = at));
  const show = (open: number, shows = (_: number) => true) => {
    view.set({ shows, open });
    view.show(laidOf(four, links));
    vi.runAllTimers();
    return view.under(300, 300, 1);
  };
  expect(show(0)).toBe(0);
  view.aim(true, true);
  // Of the three that are left, the second is in the middle.
  expect(show(0, (i) => i !== 3)).toBe(1);
  // Another note that opens is looked at, and with it a type that goes changes nothing.
  expect(show(2)).toBe(2);
  expect(show(2, (i) => i !== 3)).toBe(2);
  view.end();
});

test.each([
  [390, 680, 58, 144],
  [950, 840, 42, 96],
])("in %i by %i px what is over the graph covers no name and, with all of it seen, its buttons cover no note", (width, height, w, h) => {
  vi.useFakeTimers();
  const drawnAt: { left: number; right: number; y: number }[] = [];
  let dots: { x: number; y: number }[] = [];
  const { canvas } = drawing(width, height);
  const pen: Record<string, unknown> = {
    clearRect: () => ([drawnAt.length, dots] = [0, []]),
    measureText: (s: string) => ({ width: s.length * 6 }),
    fillText: (s: string, x: number, y: number) => drawnAt.push({ left: x - s.length * 3, right: x + s.length * 3, y }),
    arc: (x: number, y: number) => dots.push({ x, y }),
  };
  canvas.getContext = (() => new Proxy(pen, { get: (all, what: string) => all[what] ?? (() => {}), set: () => true })) as never;
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  const foot = [14, height - 100, 330, height - 12];
  [view.low, view.foot, view.corner] = [100, [foot], { w, h }];
  view.measure();
  const laid = laidOf(many, ties, shapeOf(width, height - 100));
  laid.layout.settle();
  view.show(laid);
  vi.runAllTimers();
  view.draw(true);
  const covered = () => [dots.filter((d) => d.x > width - w && d.y < h).length, drawnAt.filter((n) => n.right > width - w && n.y < h && n.y > -14).length];
  expect([dots.length, drawnAt.length > 10]).toEqual([1300, true]);
  expect(covered()).toEqual([0, 0]);
  // Dragged, the notes go under them, and the names do not.
  view.pan(120, -160);
  view.draw(true);
  expect(covered()[0]).toBeGreaterThan(0);
  expect(covered()[1]).toBe(0);
  // Nor under the types, at the foot.
  view.pan(0, 320);
  view.draw(true);
  const [left, top, right, bottom] = foot;
  expect(dots.filter((d) => d.x > left && d.x < right && d.y > top && d.y < bottom).length).toBeGreaterThan(5);
  expect(drawnAt.filter((n) => n.right > left && n.left < right && n.y + 14 > top && n.y < bottom)).toEqual([]);
  view.end();
});

test("a room that is measured while the graph is laid out does not take it from the note that was open on coming in", () => {
  vi.useFakeTimers();
  const { canvas } = drawing(600, 600);
  const view = new GraphView(
    canvas,
    () => true,
    () => {},
  );
  const its: GraphNote[] = ["g", "h", "i", "j"].map((path) => ({ path, name: path, title: path, kind: "pitfall" }));
  const laid = laidOf(its, [
    [0, 1],
    [1, 2],
    [2, 3],
  ]);
  // Each step takes longer than what is given to a turn, so it needs several.
  const step = laid.layout.step;
  laid.layout.step = () => {
    vi.advanceTimersByTime(20);
    return step();
  };
  view.set({ shows: () => true, open: 0 });
  view.measure();
  view.show(laid);
  expect(laid.done).toBe(false);
  view.measure();
  view.fit();
  vi.runAllTimers();
  expect([laid.done, view.under(300, 300, 1)]).toEqual([true, 0]);
  view.end();
});

test("a project chosen has its graph laid out for its notes alone, and one note more does not lay all of them out anew", () => {
  const whole = laidOf(many, ties, 1.2);
  whole.layout.settle();
  // With one more, the others start from where they were.
  expect(laidOf([...many, { ...many[0], path: "one-more" }], [...ties, [many.length, 0]], 1.2).anew).toBe(false);

  // Of each subject the project has a third.
  const its = many.flatMap((_, i) => (i % 3 ? [] : [i]));
  const place = new Map(its.map((i, k) => [i, k]));
  const between = ties.flatMap(([a, b]): [number, number][] => (place.has(a) && place.has(b) ? [[place.get(a)!, place.get(b)!]] : []));
  const project = its.map((i) => many[i]);
  const { layout: l, anew } = laidOf(project, between, 1.2);
  l.settle();
  expect(anew).toBe(true);
  // Those with no links go among the groups, and not in a ball in the middle of them.
  const size = (at: Float64Array, linked: boolean) => {
    const all = project.flatMap((_, i) => (l.near[i] > 0 === linked ? [at[i]] : []));
    return Math.max(...all) - Math.min(...all);
  };
  expect(size(l.x, false) / size(l.x, true)).toBeGreaterThan(0.8);
  expect(size(l.y, false) / size(l.y, true)).toBeGreaterThan(0.8);
});
