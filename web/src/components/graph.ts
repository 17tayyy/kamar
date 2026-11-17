// The brain as a graph, as wong drew it: a force layout in the manner of d3-force, where links pull, notes push each
// other apart and a weak gravity keeps the notes without links near.

export interface GraphNode {
  p: string;
  n: string;
  s: string;
  k?: string;
  t?: string[];
  st?: string;
}

export interface GraphData {
  nodes: GraphNode[];
  edges: [number, number][];
}

export interface Filter {
  s?: string;
  k?: string;
  t?: string;
  orphans: boolean;
  tags: boolean;
}

export interface LegendEntry {
  label: string;
  value?: string;
  color: string;
}

interface Node {
  p?: string;
  n: string;
  s?: string;
  k?: string;
  t?: string[];
  st?: string;
  tag?: string;
  near: Set<Node>;
  i: number;
  x: number;
  y: number;
  vx: number;
  vy: number;
  deg: number;
}

interface Edge {
  a: Node;
  b: Node;
  tag?: boolean;
}

export interface Graph {
  filter(by: Filter): [number, number];
  find(text: string): Node[];
  center(n: { x: number; y: number }): void;
  color(by: "shelf" | "kind" | "tag", labels: { other: string; otherProjects: string; me: string; noKind: string }): LegendEntry[];
  destroy(): void;
}

const SLOTS = 3;
const css = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();

export function drawGraph(
  canvas: HTMLCanvasElement,
  data: GraphData,
  opts: { local?: boolean; focus?: string; onOpen: (path: string, newTab: boolean) => void; onTag?: (tag: string) => void; onRepaint?: () => void },
): Graph {
  const ctx = canvas.getContext("2d")!;
  const notes: Node[] = data.nodes.map((n) => ({ ...n, near: new Set(), i: 0, x: 0, y: 0, vx: 0, vy: 0, deg: 0 }));
  const edges: Edge[] = data.edges.map(([a, b]) => ({ a: notes[a], b: notes[b] }));
  const tagNodes = new Map<string, Node>();
  for (const n of notes) {
    for (const t of n.t || []) {
      const key = t.toLowerCase();
      if (!tagNodes.has(key)) tagNodes.set(key, { tag: key, n: "#" + key, near: new Set(), i: 0, x: 0, y: 0, vx: 0, vy: 0, deg: 0 });
      edges.push({ a: n, b: tagNodes.get(key)!, tag: true });
    }
  }
  const nodes = [...notes, ...tagNodes.values()];
  nodes.forEach((n, i) => {
    const angle = i * Math.PI * (3 - Math.sqrt(5));
    const r = 12 * Math.sqrt(i + 0.5);
    Object.assign(n, { i, x: r * Math.cos(angle), y: r * Math.sin(angle) });
  });
  for (const e of edges) {
    e.a.near.add(e.b);
    e.b.near.add(e.a);
  }
  const focus = notes.find((n) => n.p === opts.focus);
  let shown = new Set<Node>(notes);
  let found = new Set<Node>();
  let colors: Record<string, string> & { series?: never } = {};
  let series: string[] = [];
  let colorBy: "shelf" | "kind" | "tag" = "shelf";
  let top: string[] = [];
  const view = { x: 0, y: 0, k: opts.local ? 1.4 : 1 };
  let hover: Node | null = null;
  let drag: { node?: Node; pan?: boolean; px: number; py: number; x?: number; y?: number } | null = null;
  let alpha = 1;
  let frame = 0;
  let touched = false;
  let width = 0;
  let height = 0;
  const dpr = () => window.devicePixelRatio || 1;
  const radius = (n: Node) => (opts.local ? 4.5 : 3) + Math.sqrt(n.deg) * (opts.local ? 1.6 : 1.6);
  const steps = () => Math.round(Math.min(300, Math.max(80, 60000 / Math.max(1, shown.size))));
  const live = (e: Edge) => shown.has(e.a) && shown.has(e.b);

  function degrees() {
    for (const n of nodes) n.deg = 0;
    for (const e of edges) {
      if (!live(e)) continue;
      e.a.deg++;
      e.b.deg++;
    }
  }

  function groupOf(n: Node): string {
    if (colorBy === "shelf") return n.s || "";
    if (colorBy === "kind") return n.k || "";
    const tags = (n.t || []).map((t) => t.toLowerCase());
    return top.find((t) => tags.includes(t)) || tags[0] || "";
  }

  function rank() {
    const count = new Map<string, number>();
    for (const n of notes) {
      const values = colorBy === "tag" ? (n.t || []).map((t) => t.toLowerCase()) : [groupOf(n)];
      for (const v of values) if (v && !(colorBy === "shelf" && v === "me")) count.set(v, (count.get(v) || 0) + 1);
    }
    top = [...count.keys()].sort((a, b) => count.get(b)! - count.get(a)! || a.localeCompare(b)).slice(0, SLOTS);
  }

  function colorOf(n: Node) {
    if (n.tag) return colors.muted;
    const g = groupOf(n);
    if (colorBy === "shelf" && g === "me") return colors.text;
    const slot = top.indexOf(g);
    return slot >= 0 ? series[slot] : colors.other;
  }

  function palette() {
    colors = {
      bg: css("--panel"),
      text: css("--text"),
      muted: css("--text-3"),
      line: css("--line-2"),
      accent: css("--accent"),
      red: css("--red"),
      yellow: css("--yellow"),
      font: css("--font"),
      other: css("--text-4"),
    };
    series = [css("--blue"), css("--purple"), css("--green")];
  }

  function resize() {
    const box = canvas.getBoundingClientRect();
    width = box.width;
    height = box.height;
    canvas.width = Math.round(width * dpr());
    canvas.height = Math.round(height * dpr());
    if (touched) draw();
    else fit();
  }

  function tick() {
    const visible = nodes.filter((n) => shown.has(n));
    for (const e of edges) {
      if (!live(e)) continue;
      const dx = e.b.x + e.b.vx - e.a.x - e.a.vx || 1e-6;
      const dy = e.b.y + e.b.vy - e.a.y - e.a.vy || 1e-6;
      const l = Math.hypot(dx, dy);
      const strength = 1 / Math.max(1, Math.min(e.a.deg, e.b.deg));
      const pull = ((l - (opts.local ? 60 : e.tag ? 36 : 46)) / l) * alpha * strength;
      const bias = e.a.deg / (e.a.deg + e.b.deg || 1);
      e.b.vx -= dx * pull * bias;
      e.b.vy -= dy * pull * bias;
      e.a.vx += dx * pull * (1 - bias);
      e.a.vy += dy * pull * (1 - bias);
    }
    const charge = opts.local ? -220 : -70;
    for (let i = 0; i < visible.length; i++) {
      const a = visible[i];
      for (let j = i + 1; j < visible.length; j++) {
        const b = visible[j];
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        let l2 = dx * dx + dy * dy;
        if (l2 > 160000) continue;
        if (l2 < 1) {
          dx = Math.random() - 0.5;
          dy = Math.random() - 0.5;
          l2 = 1;
        }
        const f = (charge * alpha) / l2;
        a.vx += dx * f;
        a.vy += dy * f;
        b.vx -= dx * f;
        b.vy -= dy * f;
      }
    }
    for (const n of visible) {
      n.vx -= n.x * 0.04 * alpha;
      n.vy -= n.y * 0.04 * alpha;
      if (n === drag?.node) {
        n.vx = n.vy = 0;
        continue;
      }
      n.vx *= 0.6;
      n.vy *= 0.6;
      n.x += n.vx;
      n.y += n.vy;
    }
    alpha += (0 - alpha) * 0.0228;
  }

  function run() {
    cancelAnimationFrame(frame);
    const step = () => {
      tick();
      // Until the user moves it, the graph keeps itself framed as it settles.
      if (!touched && !drag) fit();
      else draw();
      if (alpha > 0.005 || drag) frame = requestAnimationFrame(step);
    };
    frame = requestAnimationFrame(step);
  }

  function heat(to: number) {
    alpha = Math.max(alpha, to);
    run();
  }

  const screen = (n: Node): [number, number] => [width / 2 + view.x + n.x * view.k, height / 2 + view.y + n.y * view.k];

  function draw() {
    const s = dpr();
    ctx.setTransform(s, 0, 0, s, 0, 0);
    ctx.fillStyle = colors.bg;
    ctx.fillRect(0, 0, width, height);
    const lit = hover || (found.size ? null : focus) || null;
    const near = lit ? lit.near : null;
    const dim = (n: Node) => (lit && n !== lit && !near!.has(n)) || (found.size > 0 && !found.has(n));
    ctx.lineWidth = 1;
    for (const e of edges) {
      if (!live(e)) continue;
      const on = lit && (e.a === lit || e.b === lit);
      ctx.globalAlpha = on ? 1 : dim(e.a) || dim(e.b) ? 0.12 : e.tag ? 0.45 : 0.75;
      ctx.strokeStyle = on ? colors.accent : colors.line;
      const [x1, y1] = screen(e.a);
      const [x2, y2] = screen(e.b);
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      ctx.lineTo(x2, y2);
      ctx.stroke();
    }
    const size = (n: Node) => radius(n) * Math.min(1.6, Math.max(0.7, view.k));
    for (const n of nodes) {
      if (!shown.has(n)) continue;
      const [x, y] = screen(n);
      if (x < -40 || y < -40 || x > width + 40 || y > height + 40) continue;
      const r = size(n);
      ctx.globalAlpha = dim(n) ? 0.18 : 1;
      ctx.fillStyle = n === lit || found.has(n) ? colors.accent : colorOf(n);
      ctx.beginPath();
      if (n.tag) ctx.rect(x - r * 0.85, y - r * 0.85, r * 1.7, r * 1.7);
      else ctx.arc(x, y, r, 0, Math.PI * 2);
      ctx.fill();
      if (n.st) {
        ctx.lineWidth = 2;
        ctx.strokeStyle = n.st === "stale" ? colors.red : colors.yellow;
        ctx.beginPath();
        ctx.arc(x, y, r + 2.5, 0, Math.PI * 2);
        ctx.stroke();
        ctx.lineWidth = 1;
      }
    }
    ctx.font = `${opts.local ? 11 : 12}px ${colors.font}`;
    ctx.textAlign = "center";
    ctx.textBaseline = "top";
    const placed: number[][] = [];
    const wanted = (n: Node) => n === lit || (hover !== null && near !== null && near.has(n)) || found.has(n);
    const order = nodes.filter((n) => shown.has(n)).sort((a, b) => Number(wanted(b)) - Number(wanted(a)) || b.deg - a.deg);
    for (const n of order) {
      const must = wanted(n);
      if (!must && !opts.local && view.k < 0.8 && n.deg < 4) continue;
      const [x, y] = screen(n);
      const name = n.n.length > 28 ? n.n.slice(0, 27) + "…" : n.n;
      const w = ctx.measureText(name).width;
      const offset = size(n) + (n.st ? 5 : 3);
      const box = [x - w / 2 - 2, y + offset - 1, x + w / 2 + 2, y + offset + 14];
      if (!must && placed.some((o) => box[0] < o[2] && box[2] > o[0] && box[1] < o[3] && box[3] > o[1])) continue;
      placed.push(box);
      ctx.globalAlpha = dim(n) ? 0.25 : 1;
      // The background's colour behind a name keeps it readable where a line crosses it.
      const a = ctx.globalAlpha;
      ctx.globalAlpha = a * 0.88;
      ctx.fillStyle = colors.bg;
      ctx.fillRect(box[0], box[1] + 1, box[2] - box[0], box[3] - box[1] - 1);
      ctx.globalAlpha = a;
      ctx.fillStyle = n === lit ? colors.text : colors.muted;
      ctx.fillText(name, x, y + offset);
    }
    ctx.globalAlpha = 1;
  }

  function at(px: number, py: number): Node | null {
    let best: Node | null = null;
    let bestD = Infinity;
    for (const n of nodes) {
      if (!shown.has(n)) continue;
      const [x, y] = screen(n);
      const d = Math.hypot(px - x, py - y);
      if (d < Math.max(8, radius(n) * view.k + 4) && d < bestD) {
        best = n;
        bestD = d;
      }
    }
    return best;
  }

  const pointers = new Map<number, [number, number]>();
  let pinch: { d: number; k: number } | null = null;
  let moved = false;
  const local = (e: { clientX: number; clientY: number }): [number, number] => {
    const box = canvas.getBoundingClientRect();
    return [e.clientX - box.left, e.clientY - box.top];
  };

  const down = (e: PointerEvent) => {
    canvas.setPointerCapture(e.pointerId);
    const [px, py] = local(e);
    pointers.set(e.pointerId, [px, py]);
    moved = false;
    if (pointers.size === 2) {
      const [[ax, ay], [bx, by]] = [...pointers.values()];
      pinch = { d: Math.hypot(ax - bx, ay - by), k: view.k };
      drag = null;
      return;
    }
    const n = at(px, py);
    drag = n ? { node: n, px, py } : { pan: true, px, py, x: view.x, y: view.y };
    touched = true;
    if (n) heat(0.3);
  };
  const move = (e: PointerEvent) => {
    const [px, py] = local(e);
    if (pointers.has(e.pointerId)) pointers.set(e.pointerId, [px, py]);
    if (pinch && pointers.size === 2) {
      const [[ax, ay], [bx, by]] = [...pointers.values()];
      view.k = Math.min(4, Math.max(0.2, (pinch.k * Math.hypot(ax - bx, ay - by)) / pinch.d));
      moved = true;
      draw();
      return;
    }
    if (drag) {
      if (Math.hypot(px - drag.px, py - drag.py) > 3) moved = true;
      if (drag.node) {
        drag.node.x = (px - width / 2 - view.x) / view.k;
        drag.node.y = (py - height / 2 - view.y) / view.k;
      } else {
        view.x = drag.x! + px - drag.px;
        view.y = drag.y! + py - drag.py;
        draw();
      }
      return;
    }
    const n = at(px, py);
    if (n !== hover) {
      hover = n;
      canvas.style.cursor = n ? "pointer" : "grab";
      canvas.title = n ? (n.tag ? n.n : n.n + " · " + n.s) : "";
      draw();
    }
  };
  const end = (e: PointerEvent) => {
    pointers.delete(e.pointerId);
    if (pointers.size < 2) pinch = null;
    const d = drag;
    drag = null;
    if (!d || !d.node || moved) return;
    if (d.node.tag) opts.onTag?.(d.node.tag);
    else opts.onOpen(d.node.p!, e.ctrlKey || e.metaKey || e.button === 1);
  };
  const leave = () => {
    if (!drag && hover) {
      hover = null;
      draw();
    }
  };
  const wheel = (e: WheelEvent) => {
    e.preventDefault();
    touched = true;
    const [px, py] = local(e);
    const k = Math.min(4, Math.max(0.2, view.k * Math.exp(-e.deltaY * 0.0015)));
    view.x = px - width / 2 - ((px - width / 2 - view.x) * k) / view.k;
    view.y = py - height / 2 - ((py - height / 2 - view.y) * k) / view.k;
    view.k = k;
    draw();
  };
  const key = (e: KeyboardEvent) => {
    const pan = ({ ArrowLeft: [40, 0], ArrowRight: [-40, 0], ArrowUp: [0, 40], ArrowDown: [0, -40] } as Record<string, number[]>)[e.key];
    if (pan) {
      view.x += pan[0];
      view.y += pan[1];
    } else if (e.key === "+" || e.key === "=") view.k = Math.min(4, view.k * 1.2);
    else if (e.key === "-") view.k = Math.max(0.2, view.k / 1.2);
    else return;
    e.preventDefault();
    draw();
  };
  canvas.addEventListener("pointerdown", down);
  canvas.addEventListener("pointermove", move);
  canvas.addEventListener("pointerup", end);
  canvas.addEventListener("pointercancel", end);
  canvas.addEventListener("pointerleave", leave);
  canvas.addEventListener("wheel", wheel, { passive: false });
  canvas.addEventListener("keydown", key);

  function fit() {
    const list = nodes.filter((n) => shown.has(n));
    if (!list.length || !width) return;
    const xs = list.map((n) => n.x);
    const ys = list.map((n) => n.y);
    const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
    const pad = opts.local ? 40 : 70;
    view.k = Math.min(opts.local ? 1.6 : 2.2, Math.max(0.2, Math.min((width - pad * 2) / (x1 - x0 || 1), (height - pad * 2) / (y1 - y0 || 1))));
    view.x = -((x0 + x1) / 2) * view.k;
    view.y = -((y0 + y1) / 2) * view.k;
    draw();
  }

  function settle(ticks: number) {
    for (let i = 0; i < ticks; i++) tick();
    fit();
    run();
  }

  function filter(by: Filter): [number, number] {
    const pass = (n: Node) => (!by.s || n.s === by.s) && (!by.k || n.k === by.k) && (!by.t || (n.t || []).some((t) => t.toLowerCase() === by.t));
    touched = false;
    let keep = new Set(notes.filter(pass));
    if (by.tags) {
      for (const t of tagNodes.values()) if ([...t.near].some((m) => keep.has(m))) keep.add(t);
    }
    if (!by.orphans) {
      const linked = (n: Node) => [...n.near].some((m) => keep.has(m) && !(m.tag && !by.tags));
      keep = new Set([...keep].filter(linked));
    }
    shown = keep;
    degrees();
    const links = edges.filter((e) => !e.tag && live(e)).length;
    alpha = 0.6;
    settle(steps());
    return [[...keep].filter((n) => !n.tag).length, links];
  }

  function find(text: string) {
    const q = text.trim().toLowerCase();
    found = new Set(q ? nodes.filter((n) => shown.has(n) && (n.n.toLowerCase().includes(q) || (n.p || "").toLowerCase().includes(q))) : []);
    draw();
    return [...found];
  }

  function center(n: { x: number; y: number }) {
    view.x = -n.x * view.k;
    view.y = -n.y * view.k;
    draw();
  }

  function color(by: "shelf" | "kind" | "tag", labels: { other: string; otherProjects: string; me: string; noKind: string }): LegendEntry[] {
    colorBy = by;
    rank();
    draw();
    const legend: LegendEntry[] = top.map((v, i) => ({ label: colorBy === "tag" ? "#" + v : v || labels.noKind, value: v, color: series[i] }));
    if (notes.some((n) => colorOf(n) === colors.other)) legend.push({ label: colorBy === "shelf" ? labels.otherProjects : labels.other, color: colors.other });
    if (colorBy === "shelf" && notes.some((n) => n.s === "me")) legend.push({ label: labels.me, value: "me", color: colors.text });
    return legend;
  }

  const scheme = matchMedia("(prefers-color-scheme: dark)");
  const repaint = () => {
    palette();
    opts.onRepaint?.();
    draw();
  };
  palette();
  rank();
  degrees();
  const observer = new ResizeObserver(resize);
  observer.observe(canvas);
  scheme.addEventListener("change", repaint);
  resize();
  settle(steps());
  return {
    filter,
    find,
    center,
    color,
    destroy() {
      cancelAnimationFrame(frame);
      observer.disconnect();
      scheme.removeEventListener("change", repaint);
      canvas.removeEventListener("pointerdown", down);
      canvas.removeEventListener("pointermove", move);
      canvas.removeEventListener("pointerup", end);
      canvas.removeEventListener("pointercancel", end);
      canvas.removeEventListener("pointerleave", leave);
      canvas.removeEventListener("wheel", wheel);
      canvas.removeEventListener("keydown", key);
    },
  };
}
