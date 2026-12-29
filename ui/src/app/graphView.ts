import type { Kind } from "~/data/brainPage";
import { layoutOf, type Layout } from "./graphLayout";
import { glideEase, glideTime } from "./look";

// The brain's graph on a canvas: what it draws, where the user looks and what is under their pointer.

export interface GraphNote {
  path: string;
  name: string;
  title: string;
  kind: Kind;
  // folder is the number of its first one.
  folder?: number;
}

export interface GraphLook {
  // shows says which notes are drawn, by their places, and found those the search found, when there is one.
  shows: (i: number) => boolean;
  found?: Set<number>;
  open: number;
}

interface Laid {
  key: string;
  notes: GraphNote[];
  links: [number, number][];
  layout: Layout;
  beside: number[][];
  // most are the linked notes, the most linked first, wide the shape of the room they were laid out for, and anew says that
  // none took the place it had before.
  most: number[];
  wide: number;
  anew: boolean;
  done: boolean;
}

const tokens: Record<Kind, string> = { pitfall: "--app-amber", decision: "--app-violet", preference: "--app-blue", how: "--app-green" };
const kindsDrawn = Object.keys(tokens) as Kind[];

// The last graph laid out: coming back to the page finds it as it was, and a note more only makes room for itself.
let last: Laid | undefined;

// alike says whether what is laid out for a room of one shape goes well in one of the other.
const alike = (a: number, b: number) => Math.abs(Math.log(a / b)) < 0.3;

// shapeOf is how many times wider than high a room is, within what a graph can take the shape of. One that is hidden has no
// size, and keeps the shape it had.
export const shapeOf = (w: number, h: number, was = 1) => (w > 0 && h > 0 ? Math.min(1.8, Math.max(0.55, w / h)) : was);

// laidOf lays the notes out for a room this many times wider than high, all of them anew in one of another shape or when
// many come or go: with a project chosen, its groups would be left as far apart as they were among all the others.
export function laidOf(notes: GraphNote[], links: [number, number][], wide = 1): Laid {
  const key = notes.map((n) => n.path).join("\n") + "\n" + links.join(" ");
  if (last?.key === key && alike(last.wide, wide)) return (last = { ...last, notes, anew: false });
  const at = new Map(last?.notes.map((n, i) => [n.path, i]));
  const stay = notes.filter((n) => at.has(n.path)).length;
  const was = last && alike(last.wide, wide) && at.size + notes.length - 2 * stay <= Math.max(5, notes.length / 5) ? last : undefined;
  const layout = layoutOf(notes.length, links, {
    from: (i) => {
      const old = at.get(notes[i].path);
      return was && old !== undefined && was.layout.near[old] ? { x: was.layout.x[old], y: was.layout.y[old] } : undefined;
    },
    about: (i) => notes[i].folder ?? -1,
    wide,
  });
  const beside: number[][] = notes.map(() => []);
  for (const [a, b] of links) {
    beside[a].push(b);
    beside[b].push(a);
  }
  const most = notes.flatMap((_, i) => (layout.near[i] ? [i] : [])).sort((a, b) => layout.near[b] - layout.near[a]);
  return (last = { key, notes, links, layout, beside, most, wide, anew: !was, done: false });
}

const radius = (near: number) => 2.7 + 1.45 * Math.sqrt(near);
const [least, most] = [0.08, 5];

export class GraphView {
  private laid?: Laid;
  private look: GraphLook = { shows: () => true, open: -1 };
  private at = { x: 0, y: 0, k: 1 };
  private box = { left: 0, top: 0, w: 0, h: 0 };
  private hover = -1;
  private frame = 0;
  private gliding?: { from: { x: number; y: number; k: number }; to: { x: number; y: number; k: number }; since: number };
  private colors: Record<string, string> = {};
  // said is how each name is written in the room there is, and how wide.
  private said = new Map<string, { text: string; w: number }>();
  private timer = 0;
  // heads are the notes that name their group, the most linked of those that show, and ranked the order names are said in.
  heads = new Set<number>();
  private ranked: number[] = [];
  // all says that it looks at the whole graph, and of the note that was open then.
  private all = true;
  private of?: string;
  // low is how much of the room is covered at its foot, foot where each of the types is there, by its left, top, right and
  // bottom, and corner what its buttons cover at the top right.
  low = 0;
  foot: number[][] = [];
  corner = { w: 0, h: 0 };
  // shown says it has drawn a graph: one that changes while it is laid out is still the first.
  private shown = false;
  // touched says the user moved it, and it stays where they left it.
  touched = false;

  constructor(
    private canvas: HTMLCanvasElement,
    private still: () => boolean,
    private ready: () => void,
  ) {
    this.paint();
  }

  // paint reads the colors of the theme.
  paint() {
    const css = getComputedStyle(document.documentElement);
    const of = (name: string) => css.getPropertyValue(name).trim();
    this.colors = Object.fromEntries(
      [...Object.entries(tokens), ["bg", "--app-bg"], ["fg", "--app-fg"], ["fg2", "--app-fg2"], ["line", "--app-line2"], ["mut", "--app-mut"]].map(([k, v]) => [k, of(v)]),
    );
    this.draw();
  }

  // show has it draw these notes, once they are laid out: a few milliseconds at a time, so that the page never waits.
  show(laid: Laid) {
    if (this.laid === laid) return;
    // Where the user was looking is nowhere once all is laid out anew.
    if (laid.anew) this.touched = false;
    this.laid = laid;
    this.rank();
    this.hover = -1;
    window.clearTimeout(this.timer);
    const go = () => {
      const from = performance.now();
      while (!laid.done && performance.now() - from < 14) laid.done = !laid.layout.step();
      if (!laid.done) {
        this.timer = window.setTimeout(go);
        return;
      }
      const first = !this.shown;
      this.shown = true;
      if (first) this.ready();
      // With the same note open it goes on looking at what it did.
      if (!this.touched) this.aim(!first, this.of === this.opened() ? this.all : undefined);
      this.draw();
    };
    go();
  }

  set(look: GraphLook) {
    this.look = look;
    this.rank();
    this.draw();
  }

  private opened = () => this.laid?.notes[this.look.open]?.path;

  private rank() {
    const { most, layout } = this.laid ?? { most: [] };
    const shown = most.filter((i) => this.look.shows(i));
    const of = new Map<number, number>();
    for (const i of shown) if (!of.has(layout!.group[i])) of.set(layout!.group[i], i);
    this.heads = new Set([...of].sort(([a], [b]) => a - b).map(([, i]) => i));
    this.ranked = [...new Set([...this.heads, ...shown])];
  }

  // suits says whether what it has was laid out for a room of about this shape.
  suits(wide: number) {
    return !this.laid || alike(this.laid.wide, wide);
  }

  // measure takes the room the canvas has now. What is drawn stays where it was on the screen. One of the same size has not
  // moved: the page comes up as it shows, and for a moment it is a little lower.
  measure() {
    const r = this.canvas.getBoundingClientRect();
    const was = this.box;
    if (!r.width || !r.height) return;
    if (was.w === r.width && was.h === r.height) return;
    if (was.w) {
      this.at.x += (r.left + r.width / 2 - was.left - was.w / 2) / this.at.k;
      this.at.y += (r.top + r.height / 2 - was.top - was.h / 2) / this.at.k;
    }
    this.box = { left: r.left, top: r.top, w: r.width, h: r.height };
    this.said.clear();
    const dense = Math.min(2, window.devicePixelRatio || 1);
    this.canvas.width = Math.round(r.width * dense);
    this.canvas.height = Math.round(r.height * dense);
    this.draw(true);
  }

  // aim looks at the open note with those linked to it or, with none open or when asked, at all of the graph.
  aim(glides = true, all = this.look.open < 0) {
    this.touched = false;
    [this.all, this.of] = [all, this.opened()];
    const { laid, box, corner } = this;
    if (!laid?.done || !box.w) return;
    const { x, y } = laid.layout;
    const open = this.look.open;
    let to: { x: number; y: number; k: number };
    if (!all) {
      // Those of its group are near. Those of others may be far, and would leave the near ones too small to read.
      const all = laid.beside[open].map((i) => Math.hypot(x[i] - x[open], y[i] - y[open])).sort((a, b) => a - b);
      const far = all[all.length >> 1] ?? 0;
      to = { x: x[open], y: y[open], k: Math.min(2, Math.max(0.8, Math.min(box.w, box.h) / 2 / (far + 46))) };
    } else {
      let [l, t, r, b] = [Infinity, Infinity, -Infinity, -Infinity];
      const shown = laid.notes.flatMap((_, i) => (this.look.shows(i) ? [i] : []));
      for (const i of shown) [l, r, t, b] = [Math.min(l, x[i]), Math.max(r, x[i]), Math.min(t, y[i]), Math.max(b, y[i])];
      if (l > r) return;
      const within = (right: number, top: number) => {
        const k = Math.max(least, Math.min(1.7, (box.w - right - 48) / (r - l + 30), (box.h - this.low - top - 48) / (b - t + 30)));
        return { x: (l + r) / 2 + right / 2 / k, y: (t + b) / 2 + (this.low - top) / 2 / k, k };
      };
      const clear = (at: typeof to) => !shown.some((i) => box.w / 2 + (x[i] - at.x) * at.k > box.w - corner.w - 8 && box.h / 2 + (y[i] - at.y) * at.k < corner.h + 8);
      // It steps aside from its buttons, or down, only as much as it takes for them to cover no note.
      const ways = Array.from({ length: 11 }, (_, n) => n / 10).flatMap((part) => [within(part * corner.w, 0), within(0, part * corner.h)]);
      to = ways.filter(clear).sort((a, b) => b.k - a.k)[0] ?? ways[0];
    }
    if (glides && !this.still()) this.gliding = { from: { ...this.at }, to, since: performance.now() };
    else [this.at, this.gliding] = [to, undefined];
    this.draw();
  }

  // fit looks at the same in the room there is now. On its way to a note that has just opened, it goes on gliding. Until it is
  // laid out it looks at nothing yet, and show says at what.
  fit() {
    if (!this.touched && this.laid?.done) this.aim(!!this.gliding, this.all);
  }

  private moved() {
    this.gliding = undefined;
    this.touched = true;
    this.draw();
  }

  pan(dx: number, dy: number) {
    this.at = { ...this.at, x: this.at.x - dx / this.at.k, y: this.at.y - dy / this.at.k };
    this.moved();
  }

  // zoom comes nearer or goes farther, around a point of the canvas or around its middle.
  zoom(by: number, px = this.box.w / 2, py = this.box.h / 2) {
    const k = Math.min(most, Math.max(least, this.at.k * by));
    const [dx, dy] = [px - this.box.w / 2, py - this.box.h / 2];
    this.at = { x: this.at.x + dx / this.at.k - dx / k, y: this.at.y + dy / this.at.k - dy / k, k };
    this.moved();
  }

  // under is the note at a point of the canvas, or -1.
  under(px: number, py: number, reach = 6): number {
    const { laid, box, at } = this;
    if (!laid?.done) return -1;
    let [best, near] = [-1, Infinity];
    for (let i = 0; i < laid.notes.length; i++) {
      if (!this.look.shows(i)) continue;
      const d = Math.hypot(box.w / 2 + (laid.layout.x[i] - at.x) * at.k - px, box.h / 2 + (laid.layout.y[i] - at.y) * at.k - py) - this.size(i);
      if (d < reach && d < near) [best, near] = [i, d];
    }
    return best;
  }

  point(i: number) {
    if (this.hover === i) return;
    this.hover = i;
    this.draw();
  }

  private size = (i: number) => Math.max(1.6, radius(this.laid!.layout.near[i]) * Math.min(1.6, this.at.k ** 0.75));

  draw(now = false) {
    if (now) {
      cancelAnimationFrame(this.frame);
      this.frame = 0;
      this.paintNow();
    } else if (!this.frame)
      this.frame = requestAnimationFrame(() => {
        this.frame = 0;
        this.paintNow();
      });
  }

  private paintNow() {
    const ctx = this.canvas.getContext("2d");
    const { laid, box, look, colors } = this;
    if (!ctx || !laid?.done || !box.w) return;
    if (this.gliding) {
      const { from, to, since } = this.gliding;
      const t = Math.min(1, (performance.now() - since) / glideTime);
      const e = glideEase(t);
      this.at = { x: from.x + (to.x - from.x) * e, y: from.y + (to.y - from.y) * e, k: from.k * (to.k / from.k) ** e };
      if (t < 1) this.draw();
      else this.gliding = undefined;
    }
    const { x, y, near } = laid.layout;
    const { x: cx, y: cy, k } = this.at;
    const px = (i: number) => box.w / 2 + (x[i] - cx) * k;
    const py = (i: number) => box.h / 2 + (y[i] - cy) * k;
    const dense = this.canvas.width / box.w;
    ctx.setTransform(dense, 0, 0, dense, 0, 0);
    ctx.clearRect(0, 0, box.w, box.h);

    // One pointed at or open lights those linked to it, and a search what it found.
    const center = this.hover >= 0 ? this.hover : look.open;
    const lit = center >= 0 ? new Set([center, ...laid.beside[center]]) : look.found;

    ctx.lineWidth = 1;
    const lines = (which: (a: number, b: number) => boolean, color: string, alpha: number) => {
      ctx.beginPath();
      for (const [a, b] of laid.links) {
        if (!look.shows(a) || !look.shows(b) || !which(a, b)) continue;
        ctx.moveTo(px(a), py(a));
        ctx.lineTo(px(b), py(b));
      }
      ctx.globalAlpha = alpha;
      ctx.strokeStyle = color;
      ctx.stroke();
    };
    const strong = (a: number, b: number) => a === center || b === center;
    // Those from a group to another are fainter, or they would hide the groups.
    const { group } = laid.layout;
    lines((a, b) => !strong(a, b) && group[a] === group[b], colors.line, lit ? 0.3 : 1);
    lines((a, b) => !strong(a, b) && group[a] !== group[b], colors.line, lit ? 0.1 : 0.3);
    if (center >= 0) lines(strong, colors.mut, 0.9);

    const seen = (i: number) => px(i) > -20 && px(i) < box.w + 20 && py(i) > -20 && py(i) < box.h + 20;
    const dots = (kind: Kind, which: (i: number) => boolean, alpha: number) => {
      ctx.beginPath();
      for (let i = 0; i < laid.notes.length; i++) {
        if (laid.notes[i].kind !== kind || !look.shows(i) || !which(i) || !seen(i)) continue;
        const r = this.size(i);
        ctx.moveTo(px(i) + r, py(i));
        ctx.arc(px(i), py(i), r, 0, 2 * Math.PI);
      }
      ctx.globalAlpha = alpha;
      ctx.fillStyle = colors[kind];
      ctx.fill();
    };
    for (const kind of kindsDrawn) {
      if (lit) {
        dots(kind, (i) => !lit.has(i), 0.16);
        dots(kind, (i) => lit.has(i), 1);
      } else {
        dots(kind, (i) => !near[i], 0.34);
        dots(kind, (i) => near[i] > 0, 0.95);
      }
    }
    if (look.open >= 0 && look.shows(look.open)) {
      ctx.beginPath();
      ctx.arc(px(look.open), py(look.open), this.size(look.open) + 3.5, 0, 2 * Math.PI);
      ctx.globalAlpha = 1;
      ctx.lineWidth = 1.5;
      ctx.strokeStyle = colors.fg;
      ctx.stroke();
    }

    // The names: those lit, or those with most links, as many as there is room for, under their point or over it. Only the
    // open one and, with none lit, the first of a group may hide others. What covers it has its room taken.
    const some = Math.round(Math.min(140, 60 * Math.max(0.6, k) ** 0.8, (box.w * box.h) / 11000));
    const { corner } = this;
    const covered = [[box.w - corner.w, 0, box.w, corner.h], ...this.foot];
    const taken = [...covered];
    ctx.font = `500 11px ${getComputedStyle(this.canvas).fontFamily || "sans-serif"}`;
    ctx.textAlign = "center";
    ctx.textBaseline = "top";
    ctx.lineJoin = "round";
    const drawn = (lit ? [...lit].filter(look.shows) : this.ranked).filter(seen);
    const [dotX, dotY] = [Float64Array.from(drawn, px), Float64Array.from(drawn, py)];
    const hides = (l: number, t: number, w: number) => {
      let n = 0;
      for (let j = 0; j < dotX.length; j++) if (dotX[j] > l - 3 && dotX[j] < l + w + 3 && dotY[j] > t - 4 && dotY[j] < t + 17) n++;
      return n;
    };
    for (const i of drawn) {
      if (taken.length >= some + covered.length) break;
      const { text, w } = this.say(ctx, laid.notes[i].name, i === center);
      // One by the edge goes in whole.
      const x0 = px(i) > 0 && px(i) < box.w ? Math.max(w / 2 + 6, Math.min(box.w - w / 2 - 6, px(i))) : px(i);
      const left = x0 - w / 2 - 3;
      const over = (top: number, its: number[][]) => its.some(([l, t, r, b]) => left < r && left + w + 6 > l && top < b && top + 14 > t);
      const spots = [py(i) + this.size(i) + 3, py(i) - this.size(i) - 16]
        .filter((top) => i === center || !over(top, taken))
        .map((top) => ({ top, hidden: hides(left, top, w + 6) + (over(top, covered) ? 1e3 : 0) }));
      const best = spots.sort((a, b) => a.hidden - b.hidden)[0];
      if (!best || (best.hidden && i !== center && (lit || !this.heads.has(i)))) continue;
      taken.push([left, best.top, left + w + 6, best.top + 14]);
      ctx.globalAlpha = 1;
      ctx.lineWidth = 4;
      ctx.strokeStyle = colors.bg;
      ctx.strokeText(text, x0, best.top);
      ctx.fillStyle = i === center ? colors.fg : colors.fg2;
      ctx.fillText(text, x0, best.top);
    }
    ctx.globalAlpha = 1;
  }

  // say writes a name whole or, when it would take too much of the room, as many of its first words as fit.
  private say(ctx: CanvasRenderingContext2D, name: string, whole: boolean) {
    const key = (whole ? "+" : "-") + name;
    let said = this.said.get(key);
    if (!said) {
      const most = whole ? this.box.w - 12 : Math.max(165, this.box.w * 0.18);
      const words = name.split(" ");
      let text = name;
      while (words.length > 1 && ctx.measureText(text).width > most) {
        words.pop();
        text = words.join(" ") + "…";
      }
      this.said.set(key, (said = { text, w: ctx.measureText(text).width }));
    }
    return said;
  }

  end() {
    cancelAnimationFrame(this.frame);
    window.clearTimeout(this.timer);
  }
}
