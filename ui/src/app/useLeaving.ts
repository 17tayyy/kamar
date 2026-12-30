import { useEffect, useRef, useState } from "react";

// lasts is how long what leaves a list takes to be out of sight, which is that of app-leave in index.css.
const lasts = 260;

export interface Leaving<T> {
  key: string;
  item: T;
  // out says it left and is on its way out of sight, and fresh that it came with the list already there.
  out: boolean;
  fresh: boolean;
}

// useLeaving is a list with what has just left it, in the place it had, for as long as it takes to go. With another of, as
// when another project is chosen, it is another list: nothing of the one before goes with it.
export function useLeaving<T>(items: T[], keyOf: (item: T) => string, of: string): Leaving<T>[] {
  const now = items.map((item) => ({ key: keyOf(item), item }));
  const [was, setWas] = useState({ of, rows: now.map((r): Leaving<T> => ({ ...r, out: false, fresh: false })) });
  const has = new Map(now.map((r) => [r.key, r.item]));
  const here = was.rows.filter((r) => !r.out);
  let rows = was.rows;
  if (was.of !== of) rows = now.map((r) => ({ ...r, out: false, fresh: false }));
  else if (here.length !== now.length || here.some((r, i) => r.key !== now[i].key)) {
    const known = new Set(here.map((r) => r.key));
    rows = now.map((r) => ({ ...r, out: false, fresh: !known.has(r.key) }));
    // What leaves goes after the one it was under.
    for (const [i, r] of was.rows.entries()) {
      if (has.has(r.key)) continue;
      const over = was.rows.slice(0, i).findLast((x) => rows.some((y) => y.key === x.key));
      rows.splice(over ? rows.findIndex((x) => x.key === over.key) + 1 : 0, 0, { ...r, out: true });
    }
  }
  if (rows !== was.rows) setWas({ of, rows });
  const gone = rows
    .filter((r) => r.out)
    .map((r) => r.key)
    .join("\n");
  const timer = useRef<number>(undefined);
  useEffect(() => {
    if (!gone) return;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setWas((w) => ({ ...w, rows: w.rows.filter((r) => !r.out) })), lasts);
    return () => window.clearTimeout(timer.current);
  }, [gone]);
  return rows.map((r) => (r.out ? r : { ...r, item: has.get(r.key) ?? r.item }));
}
