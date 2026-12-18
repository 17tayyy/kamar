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

// shelfSays is what the librarian did on a shelf, in a line. What it proposes is left out, as nobody has to see to it:
// the reviewer of the notes decides it.
export function shelfSays(k: ShelfKept, w: Words): string {
  const parts: string[] = [];
  if (k.keys?.length) parts.push(w.tn("librarian.keys", k.keys.length));
  if (k.described?.length) parts.push(w.tn("librarian.described", k.described.length));
  if (k.archived?.length) parts.push(w.tn("librarian.archived", k.archived.length));
  if (k.topics) parts.push(w.tn("librarian.topics", k.topics));
  if (k.core) parts.push(w.tn("librarian.core", k.core));
  if (k.read) parts.push(w.tn("librarian.read", k.read));
  if (k.failed?.length) parts.push(w.tn("librarian.failed", k.failed.length));
  const shelf = k.shelf === "me" ? w.t("memory.me") : k.shelf;
  return shelf + ": " + (parts.join(", ") || w.t("librarian.nothing"));
}

// runSays is the title and the detail of a run, as the Inbox tells it.
export function runSays(r: LibrarianRun, w: Words): { title: string; detail: string } {
  const notes = r.shelves.reduce((n, k) => n + (k.keys?.length || 0) + (k.described?.length || 0) + (k.archived?.length || 0), 0);
  const title = notes ? w.tn("librarian.title", notes) : w.t("librarian.went");
  const detail = r.shelves.map((k) => shelfSays(k, w));
  if (r.held) detail.push(w.t("librarian.held", { why: r.held }));
  if (r.undone) detail.push(w.t("librarian.undone"));
  return { title, detail: detail.join(" · ") };
}
