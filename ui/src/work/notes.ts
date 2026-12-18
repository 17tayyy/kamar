import type { NoteUtility } from "~/data/brain";
import { locale, t, type Key } from "~/i18n";

// The brain is read in the settings: a note by its path, a change by its number, or a note by its name.
export const brainPath = "/settings/brain";

export function notePath(path: string) {
  return brainPath + "?view=notes&note=" + encodeURIComponent(path);
}

export function changePath(seq: number) {
  return brainPath + "?view=history&change=" + seq;
}

// brainMoved is where an address of the brain in the web at / opens here.
export function brainMoved(page: string, search: string): string {
  const q = new URLSearchParams(search);
  const note = q.get("note");
  const find = q.get("find");
  if (note) return notePath(note);
  if (find) return brainPath + "?view=notes&find=" + encodeURIComponent(find);
  const change = /^\/memory\/changes\/(\d+)$/.exec(page)?.[1];
  if (change) return changePath(Number(change));
  const view = { history: "history", corrections: "health", week: "health", skills: "health" }[page.split("/")[2]] || "";
  return brainPath + (view ? "?view=" + view : "");
}

export function shelfName(id: string) {
  return id === "me" ? t("memory.me") : id;
}

export function kindName(kind: string) {
  const key = ("memory.kind." + kind) as Key;
  const said = t(key);
  return said === key ? kind : said;
}

// linked turns the brain's [[name]] links into links to those notes.
export function linked(body: string) {
  return body.replace(
    /\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]/g,
    (_, name: string, label?: string) => `[${label || name}](${brainPath}?view=notes&find=${encodeURIComponent(name.trim())})`,
  );
}

// findingText says what a check of the brain found, in the user's language when it knows how.
export function findingText(m: string): string {
  let x: RegExpExecArray | null;
  if (m === "links to a note that does not exist") return t("upkeep.m.link");
  if (m === "not found in the project's repos") return t("upkeep.m.notFound");
  if (m === "not found in Linear") return t("upkeep.m.noIssue");
  if (m.startsWith("commit is on no remote branch")) return t("upkeep.m.unpushed");
  if ((x = /^deleted or moved in (\S+) on (\S+), after the note was last updated on (\S+)$/.exec(m))) return t("upkeep.m.deleted", { commit: x[1], when: x[2], asOf: x[3] });
  if ((x = /^(.+) since (\S+), but the note says "(.*)"$/.exec(m))) return t("upkeep.m.closedSays", { state: x[1], when: x[2], word: x[3] });
  if ((x = /^(.+) on (\d{4}-\d\d-\d\d), after the note was last updated on (\S+)$/.exec(m))) return t("upkeep.m.closedAfter", { state: x[1], when: x[2], asOf: x[3] });
  if ((x = /^a spelling of the tag (\S+), which (\d+) notes use: use that one$/.exec(m))) return t("upkeep.m.tag", { tag: x[1], n: x[2] });
  if ((x = /^the note does not parse: (.*)$/.exec(m))) return t("upkeep.m.parse", { why: x[1] });
  if ((x = /^a task of kamar's said this note confused it(?:: (.*))?$/.exec(m))) return x[1] ? t("upkeep.m.confusedWhy", { why: x[1] }) : t("upkeep.m.confused");
  return m;
}

export function day(iso: string) {
  const d = new Date(iso);
  return d.toLocaleDateString(locale, { day: "numeric", month: "short", year: d.getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
}

// uses says what tasks and sessions did with a note, the older the less, in a line.
export function uses(u: NoteUtility): string {
  const said = (["helped", "confused", "unused", "repeated", "read", "shown"] as const).filter((k) => u[k] >= 0.05);
  return said.map((k) => t(`cb.use.${k}`, { n: Math.round(u[k] * 10) / 10 })).join(" · ");
}
