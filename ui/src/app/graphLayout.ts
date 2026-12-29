// The layout of the brain's graph: links pull, notes push each other apart, and a weak gravity keeps it all together. Far
// notes push as one, by a tree of squares, so that a step of thousands of notes does not compare each with every other.
// Those with no links take no part: they go around, in rings.

export interface Layout {
  // x and y are where each note is, and near how many links it has.
  x: Float64Array;
  y: Float64Array;
  near: Uint32Array;
  // reach is how far from the middle the linked notes get.
  reach: () => number;
  // step moves the notes once, and says whether they still move.
  step: () => boolean;
  // settle takes them to the end at once.
  settle: () => void;
}

const golden = Math.PI * (3 - Math.sqrt(5));
const long = 34;
const push = 95;
const theta2 = 0.9;
// Notes push each other less the farther they are, and from here on nothing, or a few linked only to each other would end
// far from all the rest.
const pushed = 600;
const cooling = 0.025;
const still = 0.012;

export function layoutOf(n: number, links: [number, number][], from?: (i: number) => { x: number; y: number } | undefined): Layout {
  const [x, y, vx, vy] = [new Float64Array(n), new Float64Array(n), new Float64Array(n), new Float64Array(n)];
  const near = new Uint32Array(n);
  for (const [a, b] of links) {
    near[a]++;
    near[b]++;
  }
  const tied: number[] = [];
  const alone: number[] = [];
  for (let i = 0; i < n; i++) (near[i] ? tied : alone).push(i);
  // The most linked begin in the middle.
  let placed = 0;
  [...tied]
    .sort((a, b) => near[b] - near[a])
    .forEach((i, k) => {
      const was = from?.(i);
      if (was) placed++;
      const r = 13 * Math.sqrt(k + 0.5);
      x[i] = was ? was.x : r * Math.cos(k * golden);
      y[i] = was ? was.y : r * Math.sin(k * golden);
    });
  // One that was already drawn only makes room for what is new.
  let heat = tied.length && placed / tied.length > 0.8 ? 0.12 : 1;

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
      const dx = x[b] + vx[b] - x[a] - vx[a] || 1e-6;
      const dy = y[b] + vy[b] - y[a] - vy[a] || 1e-6;
      const d = Math.hypot(dx, dy);
      const pull = (((d - long) / d) * heat) / Math.min(near[a], near[b]);
      const share = near[a] / (near[a] + near[b]);
      vx[b] -= dx * pull * share;
      vy[b] -= dy * pull * share;
      vx[a] += dx * pull * (1 - share);
      vy[a] += dy * pull * (1 - share);
    }
    apart(plant());
    for (const i of tied) {
      vx[i] = (vx[i] - x[i] * 0.045 * heat) * 0.6;
      vy[i] = (vy[i] - y[i] * 0.045 * heat) * 0.6;
      x[i] += vx[i];
      y[i] += vy[i];
    }
    heat -= heat * cooling;
    around();
    return heat >= still;
  }

  let far = 0;
  function reach() {
    let r = 0;
    for (const i of tied) r = Math.max(r, x[i] * x[i] + y[i] * y[i]);
    return Math.sqrt(r);
  }

  // around puts those with no links in rings, out of the reach of the others.
  function around() {
    far = reach();
    let [r, k] = [far + 34, 0];
    while (k < alone.length) {
      const fits = Math.max(6, Math.floor((2 * Math.PI * r) / 13));
      const here = Math.min(fits, alone.length - k);
      for (let j = 0; j < here; j++, k++) {
        const turn = (j / here) * 2 * Math.PI + r;
        // A little out of line, so that they read as a cloud and not as a drawing.
        const out = r + 4 * Math.sin(k * 7.3);
        x[alone[k]] = out * Math.cos(turn);
        y[alone[k]] = out * Math.sin(turn);
      }
      r += 14;
    }
  }
  around();

  return {
    x,
    y,
    near,
    reach: () => far,
    step,
    settle: () => {
      while (step());
    },
  };
}
