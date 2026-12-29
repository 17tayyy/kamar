import { expect, test } from "vitest";
import { layoutOf } from "./graphLayout";

// brain is a brain of n notes, almost half with no links, where some have many.
export function brain(n: number, ties: number): [number, number][] {
  const linked = Math.floor(n * 0.55);
  const seen = new Set<string>();
  const out: [number, number][] = [];
  for (let i = 0; out.length < ties; i++) {
    const a = (i * 7919) % linked;
    const b = Math.floor((((i * 104729) % 1000) / 1000) ** 2 * linked);
    const key = Math.min(a, b) + " " + Math.max(a, b);
    if (a === b || seen.has(key)) continue;
    seen.add(key);
    out.push([a, b]);
  }
  return out;
}

test("the linked notes stay together and those with no links go around them", () => {
  const links = brain(300, 400);
  const l = layoutOf(300, links);
  l.settle();
  const far = (i: number) => Math.hypot(l.x[i], l.y[i]);
  const linked = Array.from(l.near, (n, i) => (n ? i : -1)).filter((i) => i >= 0);
  for (let i = 0; i < 300; i++) {
    expect(Number.isFinite(far(i))).toBe(true);
    if (l.near[i]) expect(far(i)).toBeLessThanOrEqual(l.reach() + 0.001);
    // None is among the notes of a group.
    else expect(Math.min(...linked.map((j) => Math.hypot(l.x[i] - l.x[j], l.y[i] - l.y[j])))).toBeGreaterThan(20);
  }
  const gap = ([a, b]: [number, number]) => Math.hypot(l.x[a] - l.x[b], l.y[a] - l.y[b]);
  const mean = (all: number[]) => all.reduce((n, x) => n + x, 0) / all.length;
  expect(mean(links.map(gap))).toBeLessThan(0.7 * mean(links.map(([a], i) => gap([a, links[(i + 57) % links.length][1]]))));
});

test("two linked only to each other stay near the rest", () => {
  const links = brain(600, 1200);
  const alone = layoutOf(600, links);
  const l = layoutOf(602, [...links, [600, 601]]);
  alone.settle();
  l.settle();
  expect(Math.hypot(l.x[600], l.y[600])).toBeLessThan(1.7 * alone.reach());
});

test("no two linked notes end in the same spot", () => {
  const l = layoutOf(120, brain(120, 150));
  l.settle();
  const spots = new Set(Array.from(l.x, (x, i) => Math.round(x) + "," + Math.round(l.y[i])));
  expect(spots.size).toBeGreaterThan(115);
});

test("the same notes come out in the same place, and one more leaves the others about where they were", () => {
  const links = brain(200, 260);
  const [a, b] = [layoutOf(200, links), layoutOf(200, links)];
  a.settle();
  b.settle();
  expect([...a.x]).toEqual([...b.x]);
  const more = layoutOf(201, [...links, [0, 200]], { from: (i) => (i < 200 && a.near[i] ? { x: a.x[i], y: a.y[i] } : undefined) });
  more.settle();
  const moved = Array.from({ length: 110 }, (_, i) => (a.near[i] ? Math.hypot(more.x[i] - a.x[i], more.y[i] - a.y[i]) : 0));
  expect(moved.reduce((n, x) => n + x, 0) / moved.length).toBeLessThan(a.reach() / 4);
});

test("a brain of 1,500 notes and 3,000 links settles in far less than comparing every pair would take", () => {
  const l = layoutOf(1500, brain(1500, 3000));
  const from = performance.now();
  l.settle();
  const took = performance.now() - from;
  console.log(`1,500 notes and 3,000 links settle in ${took.toFixed(0)} ms`);
  expect(took).toBeLessThan(4000);
});

test("with no notes, or none linked, there is nothing to wait for", () => {
  expect(layoutOf(0, []).step()).toBe(false);
  expect(layoutOf(5, []).step()).toBe(false);
});

test("with only a part of the notes left where they were, those with no links go around that part", () => {
  const links: [number, number][] = [];
  for (let s = 0; s < 20; s++) for (let k = 1; k < 10; k++) links.push([s * 10, s * 10 + k]);
  const whole = layoutOf(200, links);
  whole.settle();
  // The four groups farthest to the right stay, with forty more that have no links.
  const right = Array.from({ length: 20 }, (_, s) => s).sort((a, b) => whole.x[b * 10] - whole.x[a * 10]);
  const kept = right.slice(0, 4).flatMap((s) => Array.from({ length: 10 }, (_, k) => s * 10 + k));
  const part = layoutOf(
    80,
    Array.from({ length: 36 }, (_, i): [number, number] => [Math.floor(i / 9) * 10, Math.floor(i / 9) * 10 + (i % 9) + 1]),
    {
      from: (i) => (i < 40 ? { x: whole.x[kept[i]], y: whole.y[kept[i]] } : undefined),
    },
  );
  part.settle();
  const middle = (from: number, to: number) => [part.x, part.y].map((at) => at.slice(from, to).reduce((n, v) => n + v, 0) / (to - from));
  const [a, b] = [middle(0, 40), middle(40, 80)];
  expect(Math.hypot(...a)).toBeGreaterThan(200);
  expect(Math.hypot(a[0] - b[0], a[1] - b[1])).toBeLessThan(120);
});

// tangled is a brain of 1,300 notes with few large subjects and almost half of the links from one to another, or with none.
function tangled(subjects: number, across: number): [number, [number, number][]] {
  let seed = 7;
  const random = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
  const linked = 700;
  const links: [number, number][] = [];
  for (let i = subjects; i < linked; i++) links.push([i, random() < 0.6 ? i % subjects : (i % subjects) + subjects * Math.floor(random() * Math.floor(i / subjects))]);
  while (links.length < 2000) {
    const a = Math.floor(random() * linked);
    const b = random() < across ? Math.floor(random() * linked) : (a % subjects) + subjects * Math.floor((random() * linked) / subjects);
    if (a !== b && b < linked) links.push([a, b]);
  }
  return [1300, links];
}

test.each([
  ["few large subjects with almost half of the links across", 9, 0.45],
  ["links at random", 1, 1],
])("with %s, the groups still have room around them and none takes it all", (_, subjects, across) => {
  const [n, links] = tangled(subjects, across);
  const l = layoutOf(n, links, { wide: 1.2 });
  l.settle();
  const linked = Array.from({ length: n }, (_, i) => i).filter((i) => l.near[i]);
  const sizes = new Map<number, number>();
  for (const i of linked) sizes.set(l.group[i], (sizes.get(l.group[i]) ?? 0) + 1);
  expect(sizes.size).toBeGreaterThan(7);
  expect(Math.max(...sizes.values())).toBeLessThan(0.25 * linked.length);
  let nearest = Infinity;
  for (const i of linked) for (const j of linked) if (l.group[i] !== l.group[j]) nearest = Math.min(nearest, Math.hypot(l.x[i] - l.x[j], l.y[i] - l.y[j]));
  expect(nearest).toBeGreaterThan(50);
});

// starred is forty subjects of twenty notes, with a link in six to another.
function starred(): [number, [number, number][]] {
  const links: [number, number][] = [];
  for (let i = 40; i < 800; i++) {
    links.push([i, i % 40]);
    if (i % 6 === 0) links.push([i, (i * 7) % 40]);
  }
  return [1500, links];
}

test.each([
  ["few links across", starred()],
  ["many links across", tangled(35, 0.3)],
])("with %s, the groups take the shape of the room and leave no strip for those with no links", (_, [n, links]) => {
  for (const wide of [0.55, 0.85, 1.4, 1.8]) {
    const l = layoutOf(n, links, { wide });
    l.settle();
    const linked = Array.from({ length: n }, (_, i) => i).filter((i) => l.near[i]);
    const size = (at: Float64Array) => Math.max(...linked.map((i) => at[i])) - Math.min(...linked.map((i) => at[i]));
    expect(Math.abs(Math.log(size(l.x) / size(l.y) / wide)), `in a room ${wide} times wider than high`).toBeLessThan(0.2);
  }
});
