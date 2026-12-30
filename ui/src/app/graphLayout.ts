// The layout of the brain's graph. The notes that link most among themselves are a group, and each group has a place of its
// own, with room around it, so that thousands of notes read as a map and not as a ball. In a group links pull, notes push
// each other apart, and a weak gravity keeps it together. Far notes push as one, by a tree of squares, so that a step does
// not compare each with every other. Those with no links take no part: they are scattered around the groups.

export interface Layout {
  // x and y are where each note is, near how many links it has and group which group it is in.
  x: Float64Array;
  y: Float64Array;
  near: Uint32Array;
  group: Int32Array;
  // reach is how far from the middle the linked notes get.
  reach: () => number;
  // step moves the notes once, and says whether they still move.
  step: () => boolean;
  // settle takes them to the end at once.
  settle: () => void;
}

export interface Known {
  // from is where a note was drawn before, about its folder, and wide how much wider than high the room is.
  from?: (i: number) => { x: number; y: number } | undefined;
  about?: (i: number) => number;
  wide?: number;
}

const golden = Math.PI * (3 - Math.sqrt(5));
const long = 36;
const push = 115;
const theta2 = 0.9;
// Notes push each other less the farther they are, and from here on nothing.
const pushed = 300;
const inward = 0.09;
const cooling = 0.035;
const still = 0.012;
// gap is the room between two groups, and fine how small they are: more of it, more groups.
const gap = 72;
const fine = 1.6;
// One of fewer notes than these goes with another it is linked to.
const few = 5;
// most is how much more the groups are drawn to the middle one way than the other, at most.
const most = 4;

// groupsOf finds the groups: each note goes to the one it has most links with for its size, and then each group does the
// same as if it were a note, until none moves.
function groupsOf(n: number, links: [number, number][], about: (i: number) => number): Int32Array {
  let of = Int32Array.from({ length: n }, (_, i) => i);
  // A link out of the folder ties less.
  let ties = links.map(([a, b]): [number, number, number] => [a, b, about(a) === about(b) ? 1 : 0.4]);
  let size = n;
  while (true) {
    const beside: [number, number][][] = Array.from({ length: size }, () => []);
    const has = new Float64Array(size);
    let all = 0;
    for (const [a, b, w] of ties) {
      has[a] += w;
      has[b] += w;
      all += 2 * w;
      if (a === b) continue;
      beside[a].push([b, w]);
      beside[b].push([a, w]);
    }
    const group = Int32Array.from({ length: size }, (_, i) => i);
    const sum = has.slice();
    let moved = false;
    for (let [round, some] = [0, true]; some && round < 20; round++) {
      some = false;
      for (let i = 0; i < size; i++) {
        const mine = group[i];
        const to = new Map([[mine, 0]]);
        for (const [j, w] of beside[i]) to.set(group[j], (to.get(group[j]) ?? 0) + w);
        sum[mine] -= has[i];
        const gain = (g: number) => to.get(g)! - (fine * has[i] * sum[g]) / all;
        let [best, most] = [mine, gain(mine)];
        for (const g of to.keys()) if (gain(g) > most + 1e-9) [best, most] = [g, gain(g)];
        sum[best] += has[i];
        if (best !== mine) [group[i], some, moved] = [best, true, true];
      }
    }
    const numbers = new Map<number, number>();
    for (const g of group) if (!numbers.has(g)) numbers.set(g, numbers.size);
    of = of.map((g) => numbers.get(group[g])!);
    if (!moved) return of;
    const joined = new Map<number, [number, number, number]>();
    for (const [a, b, w] of ties) {
      const [p, q] = [numbers.get(group[a])!, numbers.get(group[b])!].sort((x, y) => x - y);
      const was = joined.get(p * size + q);
      if (was) was[2] += w;
      else joined.set(p * size + q, [p, q, w]);
    }
    ties = [...joined.values()];
    size = numbers.size;
  }
}

// whole has a few notes that were left on their own join the group they have most links with.
function whole(of: Int32Array, links: [number, number][]) {
  const linked = new Set(links.flat());
  while (true) {
    const size = new Map<number, number>();
    for (const i of linked) size.set(of[i], (size.get(of[i]) ?? 0) + 1);
    const to = new Map<number, Map<number, number>>();
    for (const [a, b] of links)
      for (const [p, q] of [
        [of[a], of[b]],
        [of[b], of[a]],
      ])
        if (p !== q && size.get(p)! < few) to.set(p, (to.get(p) ?? new Map<number, number>()).set(q, (to.get(p)?.get(q) ?? 0) + 1));
    // One at a time, the smallest first, for two may want each other.
    const [least] = [...to.keys()].sort((a, b) => size.get(a)! - size.get(b)! || a - b);
    if (least === undefined) return of;
    const [best] = [...to.get(least)!].sort(([a, n], [b, m]) => m - n || size.get(a)! - size.get(b)! || a - b)[0];
    for (const i of linked) if (of[i] === least) of[i] = best;
  }
}

export function layoutOf(n: number, links: [number, number][], { from, about = () => 0, wide = 1 }: Known = {}): Layout {
  const [x, y, vx, vy] = [new Float64Array(n), new Float64Array(n), new Float64Array(n), new Float64Array(n)];
  const near = new Uint32Array(n);
  for (const [a, b] of links) {
    near[a]++;
    near[b]++;
  }
  const tied: number[] = [];
  const alone: number[] = [];
  for (let i = 0; i < n; i++) (near[i] ? tied : alone).push(i);

  const group = whole(groupsOf(n, links, about), links);
  const members = new Map<number, number[]>();
  for (const i of tied) members.set(group[i], [...(members.get(group[i]) ?? []), i]);
  // The largest group first, and in each the most linked.
  const groups = [...members.values()].sort((a, b) => b.length - a.length);
  groups.forEach((all, g) => {
    all.sort((a, b) => near[b] - near[a]);
    for (const i of all) group[i] = g;
  });
  for (const i of alone) group[i] = -1;
  const [cx, cy, cr] = [new Float64Array(groups.length), new Float64Array(groups.length), new Float64Array(groups.length)];
  const between = new Map<number, number>();
  for (const [a, b] of links) {
    const [p, q] = [Math.min(group[a], group[b]), Math.max(group[a], group[b])];
    if (p !== q) between.set(p * groups.length + q, (between.get(p * groups.length + q) ?? 0) + 1);
  }

  // lean is how much more the groups are drawn to the middle one way than the other: what gives them the shape of the room.
  let lean = wide;
  const old = tied.map((i) => from?.(i));
  const placed = old.filter(Boolean).length;
  const again = tied.length > 0 && placed / tied.length > 0.8;
  // One that was already drawn only makes room for what is new.
  let heat = again ? 0.12 : 1;
  if (again) {
    old.forEach((was, k) => was && ([x[tied[k]], y[tied[k]]] = [was.x, was.y]));
    for (const all of groups) {
      const known = all.filter((i) => from!(i));
      const mean = (at: Float64Array) => known.reduce((s, i) => s + at[i], 0) / Math.max(1, known.length);
      const [mx, my] = [mean(x), mean(y)];
      all.forEach((i, k) => {
        if (!from!(i)) [x[i], y[i]] = [mx + 20 * Math.cos(k * golden), my + 20 * Math.sin(k * golden)];
      });
    }
  } else {
    let before = 0;
    groups.forEach((all, g) => {
      cr[g] = 34 * Math.sqrt(all.length);
      const r = 1.3 * Math.sqrt(before);
      before += (cr[g] + gap / 2) ** 2;
      [cx[g], cy[g]] = g ? [r * Math.cos(g * golden) * Math.sqrt(wide), (r * Math.sin(g * golden)) / Math.sqrt(wide)] : [0, 0];
    });
    for (let k = 0; k < 200; k++) spread(1 - k / 200, (g, dx, dy) => ([cx[g], cy[g]] = [cx[g] + dx, cy[g] + dy]));
    groups.forEach((all, g) =>
      all.forEach((i, k) => {
        const r = 28 * Math.sqrt(k);
        [x[i], y[i]] = [cx[g] + r * Math.cos(k * golden), cy[g] + r * Math.sin(k * golden)];
      }),
    );
  }

  // along is how much the groups take along one side.
  function along(at: Float64Array) {
    let [from, to] = [Infinity, -Infinity];
    for (let g = 0; g < groups.length; g++) [from, to] = [Math.min(from, at[g] - cr[g]), Math.max(to, at[g] + cr[g])];
    return to - from;
  }

  // spread moves the groups: those that share links come nearer, all go to the middle and none is over another.
  function spread(warm: number, move: (g: number, dx: number, dy: number) => void) {
    const m = groups.length;
    const [sx, sy] = [new Float64Array(m), new Float64Array(m)];
    // The links among them round them off, more the more there are: it leans until their shape is the one asked.
    if (warm && m > 2) lean = Math.min(most, Math.max(1 / most, lean * (wide / (along(cx) / along(cy))) ** 0.1));
    for (let g = 0; g < m; g++) {
      // Less towards the corners, which fills the room better than a circle.
      const [h, v] = [(cx[g] / lean) ** 2, cy[g] ** 2];
      sx[g] = (-cx[g] * 0.1 * warm * h) / (h + v || 1) / lean;
      sy[g] = ((-cy[g] * 0.1 * warm * v) / (h + v || 1)) * lean;
    }
    for (const [key, w] of between) {
      const [p, q] = [Math.floor(key / m), key % m];
      const [dx, dy] = [cx[q] - cx[p], cy[q] - cy[p]];
      const d = Math.hypot(dx, dy) || 1;
      const pull = (Math.max(0, d - cr[p] - cr[q] - gap) / d) * 0.06 * warm * Math.min(1, w / 8);
      const share = groups[p].length / (groups[p].length + groups[q].length);
      sx[p] += dx * pull * (1 - share);
      sy[p] += dy * pull * (1 - share);
      sx[q] -= dx * pull * share;
      sy[q] -= dy * pull * share;
    }
    for (let p = 0; p < m; p++)
      for (let q = p + 1; q < m; q++) {
        const [dx, dy] = [cx[q] - cx[p] || 1e-3, cy[q] - cy[p] || 1e-3];
        const d = Math.hypot(dx, dy);
        const over = cr[p] + cr[q] + gap - d;
        if (over <= 0) continue;
        const share = groups[p].length / (groups[p].length + groups[q].length);
        sx[p] -= (dx / d) * over * 0.7 * (1 - share);
        sy[p] -= (dy / d) * over * 0.7 * (1 - share);
        sx[q] += (dx / d) * over * 0.7 * share;
        sy[q] += (dy / d) * over * 0.7 * share;
      }
    for (let g = 0; g < m; g++) move(g, sx[g], sy[g]);
  }

  // middles finds where each group is and how much room it takes.
  function middles() {
    groups.forEach((all, g) => {
      let [sx, sy, far] = [0, 0, 0];
      for (const i of all) [sx, sy] = [sx + x[i], sy + y[i]];
      [cx[g], cy[g]] = [sx / all.length, sy / all.length];
      for (const i of all) far = Math.max(far, (x[i] - cx[g]) ** 2 + (y[i] - cy[g]) ** 2);
      cr[g] = Math.sqrt(far) + 8;
    });
  }
  const carry = (g: number, dx: number, dy: number) => {
    cx[g] += dx;
    cy[g] += dy;
    for (const i of groups[g]) [x[i], y[i]] = [x[i] + dx, y[i] + dy];
  };

  // The tree: each square has its four parts in kids, the notes in it as mass and their middle.
  const room = Math.max(64, tied.length * 8);
  const kids = new Int32Array(room * 4);
  const [mass, mx, my] = [new Float64Array(room), new Float64Array(room), new Float64Array(room)];
  const leaf = new Int32Array(room);
  const stack = new Int32Array(512);
  const sizes = new Float64Array(512);

  function plant() {
    let [left, top, right, bottom] = [Infinity, Infinity, -Infinity, -Infinity];
    for (const i of tied) {
      left = Math.min(left, x[i]);
      right = Math.max(right, x[i]);
      top = Math.min(top, y[i]);
      bottom = Math.max(bottom, y[i]);
    }
    const size = Math.max(right - left, bottom - top, 1) + 1;
    let used = 1;
    const fresh = (at: number) => {
      kids.fill(-1, at * 4, at * 4 + 4);
      mass[at] = mx[at] = my[at] = 0;
      leaf[at] = -1;
    };
    fresh(0);
    for (const i of tied) {
      let [at, cx, cy, half] = [0, left + size / 2, top + size / 2, size / 2];
      for (let deep = 0; ; deep++) {
        const was = leaf[at];
        const whole = mass[at] === 0;
        mx[at] += x[i];
        my[at] += y[i];
        mass[at]++;
        if (whole) {
          leaf[at] = i;
          break;
        }
        // Two in the same spot stay in one square.
        if (deep > 24 || used + 2 >= room) {
          leaf[at] = -1;
          break;
        }
        if (was >= 0) {
          const q = (x[was] >= cx ? 1 : 0) + (y[was] >= cy ? 2 : 0);
          fresh(used);
          kids[at * 4 + q] = used;
          leaf[used] = was;
          mass[used] = 1;
          mx[used] = x[was];
          my[used] = y[was];
          used++;
          leaf[at] = -1;
        }
        const q = (x[i] >= cx ? 1 : 0) + (y[i] >= cy ? 2 : 0);
        half /= 2;
        cx += q & 1 ? half : -half;
        cy += q & 2 ? half : -half;
        if (kids[at * 4 + q] < 0) {
          fresh(used);
          kids[at * 4 + q] = used++;
        }
        at = kids[at * 4 + q];
      }
    }
    return size;
  }

  function apart(size: number) {
    for (const i of tied) {
      let top = 0;
      stack[0] = 0;
      sizes[0] = size;
      while (top >= 0) {
        const at = stack[top];
        const wide = sizes[top--];
        const m = mass[at];
        if (!m || leaf[at] === i) continue;
        const dx = mx[at] / m - x[i];
        const dy = my[at] / m - y[i];
        const d2 = dx * dx + dy * dy;
        const parts = at * 4;
        const split = kids[parts] >= 0 || kids[parts + 1] >= 0 || kids[parts + 2] >= 0 || kids[parts + 3] >= 0;
        if (split && wide * wide > theta2 * d2) {
          for (let q = 0; q < 4; q++)
            if (kids[parts + q] >= 0) {
              stack[++top] = kids[parts + q];
              sizes[top] = wide / 2;
            }
          continue;
        }
        if (d2 > pushed * pushed) continue;
        const f = ((push * m * heat) / Math.max(d2, 30)) * (1 - d2 / (pushed * pushed));
        // Two in the same spot part by their numbers, the same way each time.
        vx[i] -= (d2 ? dx : Math.cos(i)) * f;
        vy[i] -= (d2 ? dy : Math.sin(i)) * f;
      }
    }
  }

  function step() {
    if (heat < still || !tied.length) return false;
    for (const [a, b] of links) {
      // A link to another group only leans the note towards it.
      const same = group[a] === group[b] ? 1 : 0.01;
      const dx = x[b] + vx[b] - x[a] - vx[a] || 1e-6;
      const dy = y[b] + vy[b] - y[a] - vy[a] || 1e-6;
      const d = Math.hypot(dx, dy);
      const pull = (((d - long) / d) * heat * same) / Math.min(near[a], near[b]);
      const share = near[a] / (near[a] + near[b]);
      vx[b] -= dx * pull * share;
      vy[b] -= dy * pull * share;
      vx[a] += dx * pull * (1 - share);
      vy[a] += dy * pull * (1 - share);
    }
    apart(plant());
    middles();
    for (const i of tied) {
      const g = group[i];
      vx[i] = (vx[i] - (x[i] - cx[g]) * inward * heat) * 0.6;
      vy[i] = (vy[i] - (y[i] - cy[g]) * inward * heat) * 0.6;
      x[i] += vx[i];
      y[i] += vy[i];
    }
    middles();
    spread(heat, carry);
    heat -= heat * cooling;
    if (heat >= still) return true;
    for (let k = 0; k < 60; k++) spread(0, carry);
    around();
    return false;
  }

  function reach() {
    let r = 0;
    for (const i of tied) r = Math.max(r, x[i] * x[i] + y[i] * y[i]);
    return Math.sqrt(r);
  }

  // around scatters those with no links in the room the groups leave, each by those of its folder.
  function around() {
    const folders = new Map<number, { left: number[]; x: number; y: number }>();
    for (const i of alone) {
      const f = folders.get(about(i));
      if (f) f.left.push(i);
      else folders.set(about(i), { left: [i], x: 0, y: 0 });
    }
    for (const [f, at] of folders) {
      const its = tied.filter((i) => about(i) === f);
      for (const i of its) [at.x, at.y] = [at.x + x[i] / its.length, at.y + y[i] / its.length];
    }
    // As far from each other as they can be without going out of the groups.
    const [mx, my] = [x, y].map((at) => tied.reduce((n, i) => n + at[i], 0) / Math.max(1, tied.length));
    const far = 0.82 * tied.reduce((n, i) => Math.max(n, Math.hypot(x[i] - mx, y[i] - my)), 0);
    let spots: [number, number][] = [];
    for (const apart of [34, 30, 26, 23, 20, 17, 14]) {
      spots = [];
      for (let k = 0; spots.length < alone.length; k++) {
        const [c, d, r] = [Math.cos(k * golden), Math.sin(k * golden), apart * Math.sqrt(k + 0.5)];
        if (r > far && apart > 14) break;
        const out = r / (c ** 4 + d ** 4) ** 0.25;
        // A little out of line, so that they read as a cloud and not as a drawing.
        const px = mx + (out * c + 0.5 * apart * Math.sin(k * 7.3)) * Math.sqrt(wide);
        const py = my + (out * d + 0.5 * apart * Math.sin(k * 3.7)) / Math.sqrt(wide);
        if (!groups.some((_, g) => Math.hypot(px - cx[g], py - cy[g]) < cr[g] + 24)) spots.push([px, py]);
      }
      if (spots.length === alone.length) break;
    }
    // Each folder takes by turns the nearest spot that is left.
    const free = new Set(spots.keys());
    const turns = [...folders.values()].map(({ left, x: fx, y: fy }) => {
      const far = spots.map(([px, py]) => Math.hypot(px - fx, py - fy));
      return { left, near: [...spots.keys()].sort((a, b) => far[a] - far[b]), at: 0 };
    });
    for (let k = 0; free.size; k++)
      for (const turn of turns) {
        if (k >= turn.left.length) continue;
        while (!free.has(turn.near[turn.at])) turn.at++;
        const spot = turn.near[turn.at];
        free.delete(spot);
        [x[turn.left[k]], y[turn.left[k]]] = spots[spot];
      }
  }
  if (!tied.length) around();

  return {
    x,
    y,
    near,
    group,
    reach,
    step,
    settle: () => {
      while (step());
    },
  };
}
