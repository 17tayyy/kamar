// What a pull request changes, as a code review app shows it: the files in a tree, each with its diff, unified or
// side by side, the ones the user has looked at marked as viewed until a new commit comes, and its commits.

export interface Patch {
  path: string;
  previous?: string;
  status: string;
  additions: number;
  deletions: number;
  patch?: string;
  // touched is when the file was last written, in the changes of a task that runs.
  touched?: string;
}

export interface Line {
  op: "same" | "added" | "removed" | "hunk";
  text: string;
  left?: number;
  right?: number;
}

// lines reads a unified diff's hunks into lines with the numbers they have on each side.
export function lines(patch: string): Line[] {
  const out: Line[] = [];
  let left = 0;
  let right = 0;
  for (const raw of patch.split("\n")) {
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(raw);
    if (m) {
      left = +m[1];
      right = +m[2];
      out.push({ op: "hunk", text: raw });
      continue;
    }
    if (raw.startsWith("\\")) continue;
    const c = raw[0];
    const text = raw.slice(1);
    if (c === "+") out.push({ op: "added", text, right: right++ });
    else if (c === "-") out.push({ op: "removed", text, left: left++ });
    else out.push({ op: "same", text, left: left++, right: right++ });
  }
  return out;
}

export interface Near {
  watch: (el: Element, show: () => void) => () => void;
}

export function makeNear(root: () => Element | null): Near | null {
  if (typeof IntersectionObserver === "undefined") return null;
  const waiting = new Map<Element, () => void>();
  const idle: (cb: (d: { timeRemaining: () => number }) => void) => void =
    typeof requestIdleCallback === "function" ? (cb) => requestIdleCallback(cb) : (cb) => window.setTimeout(() => cb({ timeRemaining: () => 12 }), 40);
  let io: IntersectionObserver | undefined;
  let pumping = false;
  const show = (el: Element) => {
    const f = waiting.get(el);
    if (!f) return;
    waiting.delete(el);
    io?.unobserve(el);
    f();
  };
  const pump = (d: { timeRemaining: () => number }) => {
    if (d.timeRemaining() > 8) {
      const first = waiting.keys().next();
      if (!first.done) show(first.value);
    }
    if (waiting.size) idle(pump);
    else pumping = false;
  };
  return {
    watch(el, f) {
      io ??= new IntersectionObserver((es) => es.forEach((e) => e.isIntersecting && show(e.target)), { root: root(), rootMargin: "1600px 0px" });
      waiting.set(el, f);
      io.observe(el);
      if (!pumping) {
        pumping = true;
        idle(pump);
      }
      return () => {
        waiting.delete(el);
        io?.unobserve(el);
      };
    },
  };
}
