import type { LibrarianRun, ShelfKept } from "~/data/work";

// Words are how the summary of the librarian says each piece, in the user's language.
export interface Words {
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
  t: (key: string, vars?: Record<string, string | number>) => string;
}

// applied says whether the librarian wrote anything on its own in a run.
export function applied(r: LibrarianRun): boolean {
  return r.shelves.some((k) => (k.ops?.length || 0) > 0);
}

// proposed is how many changes the librarian proposed in a run.
export function proposed(r: LibrarianRun): number {
  return r.shelves.reduce((n, k) => n + (k.merges || 0) + (k.fixes || 0) + (k.states || 0), 0);
}

// shelfSays is what the librarian did on a shelf, in a line: what it wrote, then what it proposes.
export function shelfSays(k: ShelfKept, w: Words): string {
  const parts: string[] = [];
  if (k.keys?.length) parts.push(w.tn("librarian.keys", k.keys.length));
  if (k.described?.length) parts.push(w.tn("librarian.described", k.described.length));
  if (k.archived?.length) parts.push(w.tn("librarian.archived", k.archived.length));
  if (k.topics) parts.push(w.tn("librarian.topics", k.topics));
  if (k.core) parts.push(w.tn("librarian.core", k.core));
  if (k.read) parts.push(w.tn("librarian.read", k.read));
  if (k.merges) parts.push(w.tn("librarian.merges", k.merges));
  if (k.fixes) parts.push(w.tn("librarian.fixes", k.fixes));
  if (k.states) parts.push(w.tn("librarian.states", k.states));
  if (k.failed?.length) parts.push(w.tn("librarian.failed", k.failed.length));
  const shelf = k.shelf === "me" ? w.t("memory.me") : k.shelf;
  return shelf + ": " + parts.join(", ");
}

// runSays is the title and the detail of a run, as the Inbox tells it.
export function runSays(r: LibrarianRun, w: Words): { title: string; detail: string } {
  const notes = r.shelves.reduce((n, k) => n + (k.keys?.length || 0) + (k.described?.length || 0) + (k.archived?.length || 0), 0);
  const asks = proposed(r);
  let title = notes ? w.tn("librarian.title", notes) : asks ? w.tn("librarian.onlyProposes", asks) : w.t("librarian.went");
  if (notes && asks) title += " · " + w.tn("librarian.titleProposes", asks);
  const detail = r.shelves.map((k) => shelfSays(k, w));
  if (r.held) detail.push(w.t("librarian.held", { why: r.held }));
  if (r.undone) detail.push(w.t("librarian.undone"));
  return { title, detail: detail.join(" · ") };
}
