import type { NoteUtility } from "~/data/brain";
import { askOf, brainAddress, brainHome, changeOf, changeWork, isNote, noteRef, noteWork } from "~/data/brainPage";
import { isNotes, notesAddress } from "~/data/performance";
import { locale, t, type Key } from "~/i18n";
import { newAppKey, stored } from "~/lib/stored";

// The brain is read in the settings: a note by its path, a change by its number, or a note by its name. The new app has a
// page of its own for all of it.
export const brainPath = "/settings/brain";

const isNew = () => stored(newAppKey) === "on";

export function notePath(path: string) {
  return isNew() ? brainAddress({}, { work: noteWork(path) }) : brainPath + "?view=notes&note=" + encodeURIComponent(path);
}

export function changePath(seq: number) {
  return isNew() ? brainAddress({ view: "changes" }, { work: changeWork(seq), change: seq }) : brainPath + "?view=history&change=" + seq;
}

const changesPath = () => (isNew() ? brainAddress({ view: "changes" }) : brainPath + "?view=history");

// healthPath is where how the brain stands is.
export const healthPath = (inNew = isNew()) => (inNew ? brainAddress({ view: "health" }) : brainPath + "?view=health");

// brainMoved is where an address of the brain in the web at / opens here.
export function brainMoved(page: string, search: string): string {
  const q = new URLSearchParams(search);
  const note = q.get("note");
  const find = q.get("find");
  if (note) return notePath(note);
  if (find) return findPath(find);
  const change = /^\/memory\/changes\/(\d+)$/.exec(page)?.[1];
  if (change) return changePath(Number(change));
  const part = page.split("/")[2];
  if (part === "history" || (part === "changes" && isNew())) return changesPath();
  const view = { corrections: "health", week: "health", skills: "health" }[part] || "";
  return view ? healthPath() : isNew() ? brainHome : brainPath;
}

// findPath opens a note by its name, or what a search of it finds when no note has it.
function findPath(name: string) {
  return isNew() ? brainAddress({}, { work: noteWork(name) }) : brainPath + "?view=notes&find=" + encodeURIComponent(name);
}

// notesMoved is where an address of the notes opens in the app that is on, which each has at its own.
export function notesMoved(to: string): string {
  const [page, search = ""] = to.split("#")[0].split("?");
  if (page === brainPath && isNew()) {
    const q = new URLSearchParams(search);
    if (q.get("view") === "history") return Number(q.get("change")) ? changePath(Number(q.get("change"))) : changesPath();
    if (q.get("view") === "health") return healthPath();
    const [note, find] = [q.get("note"), q.get("find")];
    return note ? notePath(note) : find ? findPath(find) : brainHome;
  }
  if (page !== brainHome || isNew()) return to;
  const change = changeOf(to);
  if (change) return changePath(change);
  const work = new URLSearchParams(search).get("work") || "";
  if (isNote(work)) return work.endsWith(".md") ? notePath(noteRef(work)) : findPath(noteRef(work));
  const { q, by, view } = askOf(to);
  if (view) return view === "health" ? healthPath() : changesPath();
  if (by) return notesAddress;
  return q ? findPath(q) : brainPath;
}

// servingMoved is where the tab of how the notes serve opens in the app that is on: the new one has them in the lists of
// the brain's page.
export function servingMoved(to: string): string {
  return isNew() && isNotes(to.split("#")[0]) ? brainAddress({ by: "useful" }) : to;
}

// reasonName is why a note a task learned was not kept or waits, in words. One this version does not know is said as
// kamar sent it.
export function reasonName(reason: string, why = ""): string {
  const key = ("learned.reason." + reason) as Key;
  const name = t(key);
  return name === key ? why || reason : name;
}

export function shelfName(id: string) {
  return id === "me" ? t("memory.me") : id;
}

export function kindName(kind: string) {
  const key = ("memory.kind." + kind) as Key;
  const said = t(key);
  return said === key ? kind : said;
}

// linked turns the brain's [[name]] links into links to those notes, at where to says.
export function linked(body: string, to = findPath) {
  return body.replace(/\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]/g, (_, name: string, label?: string) => `[${label || name}](${to(name.trim())})`);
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
