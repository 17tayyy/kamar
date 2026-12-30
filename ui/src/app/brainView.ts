import { BookOpen, Palette, Scale, TriangleAlert, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { again, peek } from "~/data/api";
import {
  askOf,
  brainAddress,
  brainAsks,
  changeOf,
  noteWork,
  openOver,
  cardAsked,
  isVault,
  kindOf,
  noteIn,
  type BrainAsk,
  type BrainCard,
  type BrainPage,
  type BrainRow,
  type BrainVault,
  type Kind,
  type PastDay,
  type PastRow,
  type VaultNote,
} from "~/data/brainPage";
import { isHealth, type BrainHealth } from "~/data/brainHealth";
import type { Loaded } from "~/data/live";
import { locale, t } from "~/i18n";
import { isPlace, type Around, type Beside, type Place } from "./beside";
import { brainOpenKey, store, stored, useStored } from "~/lib/stored";
import { copyAddress } from "./boardActions";
import { useWatched } from "./useWatched";

export const kindLook: Record<Kind, { icon: LucideIcon; color: string; bar: string }> = {
  pitfall: { icon: TriangleAlert, color: "text-app-amber", bar: "bg-app-amber" },
  decision: { icon: Scale, color: "text-app-violet", bar: "bg-app-violet" },
  preference: { icon: Palette, color: "text-app-blue", bar: "bg-app-blue" },
  how: { icon: BookOpen, color: "text-app-green", bar: "bg-app-green" },
};

// graphOver says the graph is over the rest of the page, where there is no room for it beside.
let isOver = false;
export const graphOver = () => isOver;
export function showGraph(on: boolean) {
  if (isOver === on) return;
  isOver = on;
  watchers.forEach((w) => w());
}
export const useGraphOver = () => useSyncExternalStore(watch, graphOver);

// useTaken says the panel to teach it something is open, which takes the place of a note.
let isTaken = false;
export function takePlace() {
  isTaken = true;
  watchers.forEach((w) => w());
  return () => {
    isTaken = false;
    watchers.forEach((w) => w());
  };
}
export const useTaken = () => useSyncExternalStore(watch, () => isTaken);

export interface Folder {
  key: string;
  card: BrainCard;
  notes: VaultNote[];
  open: boolean;
}

const openIn = (kept: string) => kept.split("\n").filter(Boolean);
export function foldFolder(key: string, open: boolean) {
  const rest = openIn(stored(brainOpenKey)).filter((k) => k !== key);
  store(brainOpenKey, (open ? [...rest, key] : rest).join("\n"));
}

// foldersOf are the folders with the notes of the types that are on, the latest first. The one the address asks for goes
// alone and unfolded.
export function foldersOf(vault: BrainVault | undefined, { only, about }: BrainAsk, kept: string): Folder[] {
  if (!vault) return [];
  const open = openIn(kept);
  const folders = vault.cards.map((card): Folder => ({ key: cardAsked(card), card, notes: [], open: about === cardAsked(card) || open.includes(cardAsked(card)) }));
  for (const x of vault.items) if (!only || only.includes(kindOf(x.kind))) for (const i of x.in) folders[i].notes.push(x);
  return folders.filter((f) => f.notes.length && (!about || f.key === about));
}

export function useFolders(vault: BrainVault | undefined, { only, about }: BrainAsk): Folder[] {
  const kept = useStored(brainOpenKey);
  const on = only?.join();
  return useMemo(() => foldersOf(vault, { only, about }, kept), [vault, on, about, kept]);
}

// What the page has besides its answer: how many times more rows were asked for, of what, and whether the archived ones
// are unfolded.
interface View {
  of: string;
  more: number;
  archivedMore: number;
  unfolded: boolean;
}

let view: View = { of: "", more: 0, archivedMore: 0, unfolded: false };
const watchers = new Set<() => void>();
const watch = (w: () => void) => {
  watchers.add(w);
  return () => void watchers.delete(w);
};
function set(next: Partial<View>) {
  view = { ...view, ...next };
  watchers.forEach((w) => w());
}
// Of another search or filter, the page begins again.
const viewOf = (of: string): View => (view.of === of ? view : { of, more: 0, archivedMore: 0, unfolded: false });
export const unfoldArchived = (of: string) => set({ ...viewOf(of), unfolded: !viewOf(of).unfolded });

interface After {
  paths: string[];
  pages: BrainPage[];
  more: boolean;
  state: "" | "loading" | "failed";
}

function afterOf(next: string | undefined, n: number, address: string, project: string, archived: boolean): After {
  const out: After = { paths: [], pages: [], more: false, state: "" };
  while (next && out.paths.length < n) {
    const path = brainAsks(address, project, next, archived);
    out.paths.push(path);
    const { data, error } = peek(path) as Loaded<BrainPage>;
    if (!data) return { ...out, more: true, state: error ? "failed" : "loading" };
    out.pages.push(data);
    next = archived ? data.archived?.next : data.next;
  }
  return { ...out, more: !!next };
}

export interface Listed {
  // of is what the rows are of: the page with its filter and its project, or nothing while that comes.
  of: string;
  // found are those that answer some words, or those of a list.
  found?: BrainRow[];
  // past is what changed, by day, in the place of both.
  past?: PastDay[];
  more: boolean;
  bringing: After["state"];
  archived?: { notes: number; rows: BrainRow[]; more: boolean; bringing: After["state"]; unfolded: boolean };
}

// once leaves each note where it comes first: one that changes as the user goes down is in two of the answers.
function once<T extends { path: string }>(rows: T[], seen = new Set<string>()): T[] {
  return rows.filter((r) => !seen.has(r.path) && seen.add(r.path));
}

// pastJoined are the days of what changed, each line where it comes first: a night that goes on is in two of the answers.
function pastJoined(pages: PastDay[]): PastDay[] {
  const all = new Map<string, PastRow[]>();
  const seen = new Set<string>();
  for (const d of pages) all.set(d.day, [...(all.get(d.day) ?? []), ...d.rows.filter((r) => !seen.has(r.key) && seen.add(r.key))]);
  return [...all].map(([day, rows]) => ({ day, rows })).filter((d) => d.rows.length);
}

// useRows are the rows of the page and those after them that were brought.
export function useRows(data: BrainPage | undefined, address: string, project: string): Listed {
  useSyncExternalStore(watch, () => view);
  const key = brainAsks(address, project);
  // While the answer of a filter comes, the page still has that of the one before.
  const own = !!data && peek(key).data === data;
  const asked = own ? viewOf(key) : viewOf("");
  const [turn, redraw] = useReducer((n: number) => n + 1, 0);
  const next = data?.next;
  const nextArchived = data?.archived?.next;
  const live = useMemo(() => afterOf(next, asked.more, address, project, false), [next, asked.more, address, project, turn]);
  const archived = useMemo(() => afterOf(nextArchived, asked.archivedMore, address, project, true), [nextArchived, asked.archivedMore, address, project, turn]);
  useWatched(
    useMemo(() => [...live.paths, ...archived.paths], [live, archived]),
    redraw,
  );
  // When the first rows change, those after them are asked for from another place: what was shown stays until they come.
  const had = useRef<{ key: string; past: PastDay[]; rows: BrainRow[]; archived: BrainRow[] }>({ key: "", past: [], rows: [], archived: [] });
  const shown = useMemo(() => {
    const kept = had.current.key === key ? had.current : undefined;
    return {
      past: pastJoined([...(data?.past ?? []), ...live.pages.flatMap((p) => p.past ?? []), ...((live.state && kept?.past) || [])]),
      rows: once([...(data?.rows ?? []), ...live.pages.flatMap((p) => p.rows ?? []), ...((live.state && kept?.rows) || [])]),
      archived: once([...(data?.archived?.rows ?? []), ...archived.pages.flatMap((p) => p.archived?.rows ?? []), ...((archived.state && kept?.archived) || [])]),
    };
  }, [data, live, archived, key]);
  useEffect(() => {
    if (own && !live.state && !archived.state) had.current = { key, ...shown };
  }, [own, key, shown, live.state, archived.state]);
  return {
    of: own ? key : "",
    found: data?.rows && shown.rows,
    past: data?.past && shown.past,
    more: asked.more ? live.more : !!next,
    bringing: live.state,
    archived: data?.archived && {
      notes: data.archived.notes,
      rows: shown.archived,
      more: asked.archivedMore ? archived.more : !!nextArchived,
      bringing: archived.state,
      unfolded: asked.unfolded,
    },
  };
}

// loadMore brings more rows, or asks again for those that did not come.
export function loadMore(data: BrainPage, address: string, project: string, archived = false) {
  const now = viewOf(brainAsks(address, project));
  const n = archived ? now.archivedMore : now.more;
  const { paths, state } = afterOf(archived ? data.archived?.next : data.next, n, address, project, archived);
  if (state === "failed") again(paths.at(-1)!);
  else if (!state) set({ ...now, [archived ? "archivedMore" : "more"]: n + 1 });
}

const dayMs = 86_400_000;
// A day comes as a date alone, which is the same one wherever it is read.
const timeOf = (day: string) => Date.parse(day + "T00:00:00Z");
const month = new Intl.DateTimeFormat(locale, { month: "long", timeZone: "UTC" });
const weekday = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" });
const weekdayAndYear = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
const monthAndYear = new Intl.DateTimeFormat(locale, { month: "long", year: "numeric", timeZone: "UTC" });

function groupOf(day: string | undefined, today: string): { key: string; name: string } {
  if (!day) return { key: "before", name: t("knows.before") };
  const [at, now] = [timeOf(day), timeOf(today)];
  const ago = Math.round((now - at) / dayMs);
  if (ago <= 0) return { key: "today", name: t("prs.today") };
  if (ago === 1) return { key: "yesterday", name: t("prs.yesterday") };
  // A week begins on Monday.
  const monday = now - ((new Date(now).getUTCDay() + 6) % 7) * dayMs;
  if (at >= monday) return { key: "week", name: t("knows.thisWeek") };
  if (at >= monday - 7 * dayMs) return { key: "last", name: t("knows.lastWeek") };
  const says = (day.slice(0, 4) === today.slice(0, 4) ? month : monthAndYear).format(at);
  return { key: day.slice(0, 7), name: says.charAt(0).toUpperCase() + says.slice(1) };
}

// pastDayName is a day of what changed as its heading says it.
export function pastDayName(day: string, today: string): string {
  const { key, name } = groupOf(day, today);
  if (key === "today" || key === "yesterday") return name;
  const says = (day.slice(0, 4) === today.slice(0, 4) ? weekday : weekdayAndYear).format(timeOf(day));
  return says.charAt(0).toUpperCase() + says.slice(1);
}

export const rowAddress = (r: Pick<BrainRow, "path">, address: string) => brainAddress(askOf(address), { work: noteWork(r.path) });

// placeAt is where in a list what is open is: a note that changed more than once, at the change the address has.
export function placeAt(list: Place[], id: string, address: string): number {
  const change = changeOf(address);
  const at = change ? list.findIndex((p) => p.change === change && isPlace(p, id)) : -1;
  return at < 0 ? list.findIndex((p) => isPlace(p, id)) : at;
}

// useBrainBeside is the brain as the page something opens beside: J and K go through the notes as they are seen.
export function useBrainBeside(answer: BrainPage | BrainVault | BrainHealth | undefined, { id, project, address }: Around): Beside {
  const health = isHealth(answer) ? answer : undefined;
  const vault = isVault(answer) ? answer : undefined;
  const data = health || vault ? undefined : (answer as BrainPage | undefined);
  const folders = useFolders(vault, askOf(address));
  const { found, past, more, bringing, archived } = useRows(data, address, project);
  const rows = [...(found ?? []), ...(archived?.unfolded ? archived.rows : [])];
  // In the folders, the notes of those unfolded or, for one that is in none of them, those of its folder.
  const seen = once(folders.filter((f) => f.open).flatMap((f) => f.notes));
  const open = noteIn(address);
  const here = seen.some((x) => x.path === open) ? seen : (folders.find((f) => f.notes.some((x) => x.path === open))?.notes ?? []);
  const list: Place[] = vault
    ? here.map((x) => ({ id: noteWork(x.path), title: x.title }))
    : health
      ? health.fixed.map((n) => ({ id: noteWork(n.path), title: n.title, project: n.project }))
      : past
        ? past.flatMap((d) => d.rows).flatMap((r) => (r.path ? [{ id: noteWork(r.path), title: r.title ?? "", project: r.project, change: r.seq }] : []))
        : rows.map((r) => ({ id: noteWork(r.path), title: r.title, project: r.project }));
  const at = placeAt(list, id, address);
  // The rows after come as the user nears the last one: where the list is not seen, going down it does not bring them.
  const live = found?.length ?? list.length;
  const near = more && !bringing && at >= 0 && at < live && at >= live - 2;
  useEffect(() => {
    if (near && data) loadMore(data, address, project);
  }, [near, data, address, project]);
  return {
    page: "brain",
    known: !!answer,
    at: list[at],
    list,
    total: health || vault ? list.length : past ? data?.changes : data && data.notes + (archived?.unfolded ? archived.notes : 0),
    review: [],
    address: (p) => brainAddress(askOf(address), { work: p.id, change: p.change }),
    closed: brainAddress(askOf(address)),
    seen: health ? '[data-brain-health-page] [aria-current="true"]' : '[data-brain] [aria-current="true"]',
  };
}

export const noteActions = (path: string) => [{ does: "link" as const, label: "board.menu.link" as const, run: () => copyAddress(brainAddress({}, { work: noteWork(path) })) }];

// noteHere is where a link to a note opens it: over what is open beside the page the user is at.
export const noteHere = (ref: string, address: string) => openOver(noteWork(ref), address);
