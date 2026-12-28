import type { NoteUtility } from "~/data/brain";
import { brainAddress, brainHome, changeWork, noteWork } from "~/data/brainPage";
import { isNotes } from "~/data/performance";
import { locale, t, type Key } from "~/i18n";

// brainPath is where the settings of before had the brain, which has a page of its own.
export const brainPath = "/settings/brain";

export const notePath = (path: string) => brainAddress({}, { work: noteWork(path) });
export const changePath = (seq: number) => brainAddress({ view: "changes" }, { work: changeWork(seq), change: seq });
const changesPath = () => brainAddress({ view: "changes" });

// healthPath is where how the brain stands is.
export const healthPath = () => brainAddress({ view: "health" });

// brainMoved is where an address of the brain in kamar's first web opens. A note by its name is one more note.
export function brainMoved(page: string, search: string): string {
  const q = new URLSearchParams(search);
  const note = q.get("note") || q.get("find");
  if (note) return notePath(note);
  const change = /^\/memory\/changes\/(\d+)$/.exec(page)?.[1];
  if (change) return changePath(Number(change));
  const part = page.split("/")[2];
  if (part === "history" || part === "changes") return changesPath();
  return ["corrections", "week", "skills"].includes(part) ? healthPath() : brainHome;
}

// notesMoved is where an address of the brain in the settings of before opens.
export function notesMoved(to: string): string {
  const [page, search = ""] = to.split("#")[0].split("?");
  if (page !== brainPath) return to;
  const q = new URLSearchParams(search);
  if (q.get("view") === "history") return Number(q.get("change")) ? changePath(Number(q.get("change"))) : changesPath();
  if (q.get("view") === "health") return healthPath();
  const note = q.get("note") || q.get("find");
  return note ? notePath(note) : brainHome;
}

// servingMoved is where the tab of how the notes serve opens, which is in the lists of the brain's page.
export const servingMoved = (to: string) => (isNotes(to.split("#")[0]) ? brainAddress({ by: "useful" }) : to);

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
export function linked(body: string, to = notePath) {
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
