import { useEffect, useLayoutEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { again, api, peek } from "~/data/api";
import { act, duplicateTask, onTasks } from "~/data/act";
import type { Loaded } from "~/data/live";
import { aliasOf, dayOf, dayPath, filterOf, historyAddress, historyPath, idOf, isRow, openDayOf, type History, type HistoryDay, type HistoryRow, type Kind } from "~/data/history";
import { locale, t } from "~/i18n";
import { historySeenKey, store, stored, useStoredOf } from "~/lib/stored";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { shortRepo } from "~/work/format";
import { copyAddress, onGitHub, type Action } from "./boardActions";
import { isPlace, type Around, type Beside, type Place } from "./beside";
import { useWatched } from "./useWatched";
import type { Standing } from "./StateIcon";
import { askSure } from "./askSure";

// What the page has besides its answer: how many pages of the days before were asked for, of which filter, what is unfolded,
// whether the filter and the month are open and how many times a day was chosen.
interface View {
  of: string;
  pages: number;
  unfolded: string[];
  filtering: boolean;
  month: boolean;
  went: number;
}

let view: View = { of: "", pages: 0, unfolded: [], filtering: false, month: false, went: 0 };
const watchers = new Set<() => void>();
function set(next: Partial<View>) {
  view = { ...view, ...next };
  watchers.forEach((w) => w());
}
const watch = (w: () => void) => {
  watchers.add(w);
  return () => void watchers.delete(w);
};
export const useView = () => useSyncExternalStore(watch, () => view);
export const showFilter = (filtering: boolean) => set({ filtering });
export const showMonth = (month: boolean) => set({ month });
export const unfold = (key: string) => set({ unfolded: view.unfolded.includes(key) ? view.unfolded.filter((k) => k !== key) : [...view.unfolded, key] });

// chooseDay chooses a day with the filter as it is. What waits for a release is not by day, and goes to it again.
export function chooseDay(day: string) {
  set({ went: view.went + 1 });
  navigate(historyAddress(filterOf(location.search), { day, work: query("work") }), true);
}

// A day comes as a date alone, which is the same one wherever it is read.
export const dateOf = (day: string) => new Date(day + "T00:00:00Z");
const long = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" });

const [weekday, dayMonth, dayMonthYear] = [
  { weekday: "long" } as const,
  { day: "numeric", month: "long" } as const,
  { day: "numeric", month: "long", year: "numeric" } as const,
].map((how) => new Intl.DateTimeFormat(locale, { ...how, timeZone: "UTC" }));
export const capital = (says: string) => says.charAt(0).toUpperCase() + says.slice(1);

const nearName = (day: string, today: string) => {
  const before = Math.round((dateOf(today).getTime() - dateOf(day).getTime()) / 86_400_000);
  return before === 0 || before === 1 ? t(before ? "prs.yesterday" : "prs.today") : "";
};

// dayName is a day in one go, by which one is today for kamar.
export const dayName = (day: string, today: string) => nearName(day, today) || capital(long.format(dateOf(day)));

// dayWords are a day as its heading has it: how it is called, and its date.
export function dayWords(day: string, today: string): [string, string] {
  const date = (day.slice(0, 4) === today.slice(0, 4) ? dayMonth : dayMonthYear).format(dateOf(day));
  return [nearName(day, today) || capital(weekday.format(dateOf(day))), date];
}

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const [ownWeekday, ownDate] = [new Intl.DateTimeFormat(locale, { weekday: "long" }), new Intl.DateTimeFormat(locale, { day: "numeric", month: "long" })];

// clockOf is an hour with what goes before it in a sentence.
export const clockOf = (at: Date) => t(at.getHours() === 1 ? "history.clock.one" : "history.clock", { hour: hour.format(at) });

// againSays is when what did not work out did, asked for again.
export function againSays(r: HistoryRow) {
  const [was, at] = [new Date(r.at), new Date(r.again!)];
  if (was.toDateString() === at.toDateString()) return t("history.again.at", { clock: clockOf(at) });
  return t("history.again.on", { day: ownDate.format(at) });
}

// The history opens on what ended since the user was last at it, up to a week. Who comes back before three hours is still
// at it, for what was new not to go as they read something else.
const stays = 3 * 3_600_000;
const week = 7 * 86_400_000;

interface Seen {
  since: number;
  last: number;
}

function seenBy(now: number): Seen {
  let seen: Partial<Seen> | undefined;
  try {
    seen = JSON.parse(stored(historySeenKey) || "{}") as Partial<Seen>;
  } catch {
    // What is kept is not of this.
  }
  if (!seen?.last) return { since: 0, last: now };
  return now - seen.last > stays ? { since: seen.last, last: seen.last } : { since: seen.since || 0, last: seen.last };
}

// useSince is since when what ended is new to the user, or 0 for one who had not been at the history.
export const useSince = () => useStoredOf(() => seenBy(Date.now()).since);

// useSeen notes that the user is at the history: as it opens, and then as they do something, since a window can be left
// open with nobody there.
export function useSeen() {
  const [, redraw] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    let noted = 0;
    const note = () => {
      const now = Date.now();
      if (now - noted < 30_000) return;
      noted = now;
      store(historySeenKey, JSON.stringify({ ...seenBy(now), last: now }));
    };
    note();
    const does = ["pointermove", "pointerdown", "keydown", "wheel", "focus"];
    does.forEach((what) => window.addEventListener(what, note, { passive: true }));
    // Left alone for long, what was new is no longer.
    const timer = window.setInterval(redraw, 60_000);
    return () => {
      does.forEach((what) => window.removeEventListener(what, note));
      window.clearInterval(timer);
    };
  }, []);
}

// sinceFrom is from when the page tells what is new, and sinceSays how it says it.
export const sinceFrom = (since: number, now = Date.now()) => since && Math.max(since, now - week);

export function sinceSays(since: number, now = new Date()) {
  if (!since) return t("history.since.today");
  const at = new Date(since);
  const days = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(since).setHours(0, 0, 0, 0)) / 86_400_000);
  if (days >= 7) return t("history.since.week");
  if ((days === 0 && at.getHours() < 5) || (days === 1 && at.getHours() >= 20)) return t("history.since.night");
  if (days === 0) return t("history.since.hour", { clock: clockOf(at) });
  return days === 1 ? t("history.since.yesterday", { clock: clockOf(at) }) : t("history.since.day", { day: ownWeekday.format(at) });
}

interface Older {
  paths: string[];
  days: HistoryDay[];
  more: boolean;
  state: "" | "loading" | "failed";
}

function olderOf(next: string | undefined, pages: number, address: string, project: string): Older {
  const out: Older = { paths: [], days: [], more: false, state: "" };
  while (next && out.paths.length < pages) {
    const path = historyPath(address, project, next);
    out.paths.push(path);
    const { data, error } = peek(path) as Loaded<History>;
    if (!data) return { ...out, more: true, state: error ? "failed" : "loading" };
    out.days.push(...data.days);
    next = data.next;
  }
  return { ...out, more: !!next };
}

export interface Shown {
  // of is what the days are of: the page with its filter and its project, or nothing while that comes.
  of: string;
  days: HistoryDay[];
  more: boolean;
  bringing: Older["state"];
  // reached says the days in the address are among those brought, or there are no more to bring.
  reached: boolean;
  // chosen is the day the page shows first, and one is that day alone, asked for when the days brought pass over it.
  chosen: string;
  one?: HistoryDay;
  // sections are the days as they are drawn, with what is new to the user first unless they chose what to see.
  sections: Section[];
}

export const todayOf = (data: History | undefined) => data?.recent?.at(-1)?.day ?? new Date().toISOString().slice(0, 10);

// dayIn is the day an address chooses, if any: the board says yesterday, which the history knows the day of.
export function dayIn(data: History | undefined, address: string) {
  const day = dayOf(address);
  if (day === "yesterday") return data?.recent?.at(-2)?.day || "";
  return /^\d{4}-\d\d-\d\d$/.test(day) && !Number.isNaN(dateOf(day).getTime()) && day <= todayOf(data) ? day : "";
}

// Section is what is new to the user, or what ended in a day. part says that some of the day is in what is new.
export interface Section {
  where: string;
  day?: HistoryDay;
  rows: HistoryRow[];
  part?: boolean;
}

export const isNarrowed = (address: string) => Object.keys(filterOf(address)).length > 0;

function sectionsOf(days: HistoryDay[], news: ((r: HistoryRow) => boolean) | undefined): Section[] {
  if (!news) return days.map((day) => ({ where: day.day, day, rows: day.rows }));
  const left = days.map((day) => ({ where: day.day, day, rows: day.rows.filter((r) => !news(r)) }));
  return [{ where: "new", rows: days.flatMap((d) => d.rows.filter(news)) }, ...left.filter((s) => s.rows.length).map((s) => ({ ...s, part: s.rows.length < s.day.rows.length }))];
}

// Arranged is how the rows of a section go: the versions, the works by project, the one with the most first, and what
// only happened. In each project what did not work out goes first.
export interface Arranged {
  releases: HistoryRow[];
  bands: { project: string; rows: HistoryRow[] }[];
  brain: HistoryRow[];
  flaky: HistoryRow[];
}

export function arranged(rows: HistoryRow[]): Arranged {
  const of = (type: HistoryRow["type"]) => rows.filter((r) => r.type === type);
  const bands = new Map<string, HistoryRow[]>();
  for (const r of rows.filter((x) => x.kind)) {
    const project = r.project || shortRepo(r.repo || "");
    bands.set(project, [...(bands.get(project) ?? []), r]);
  }
  const late = (r: HistoryRow) => (r.kind === "failed" ? 0 : 1);
  const all = [...bands].map(([project, its]) => ({ project, rows: its.sort((x, y) => late(x) - late(y) || Date.parse(y.at) - Date.parse(x.at)) }));
  return { releases: of("release"), bands: all.sort((x, y) => y.rows.length - x.rows.length), brain: of("brain"), flaky: of("flaky") };
}

// Sum is what some rows add up to, counted as kamar counts a day.
export interface Sum {
  works: number;
  alone: number;
  failed: number;
  kinds: Partial<Record<Kind, number>>;
  cost_usd?: number;
  unpriced: number;
}

export function sumOf(rows: HistoryRow[]): Sum {
  const sum: Sum = { works: 0, alone: 0, failed: 0, kinds: {}, unpriced: 0 };
  for (const r of rows) {
    if ((r.type !== "work" && r.type !== "pull") || r.bot || r.kind === "cancelled") continue;
    sum.works++;
    sum.kinds[r.kind!] = (sum.kinds[r.kind!] ?? 0) + 1;
    if (r.alone) sum.alone++;
    if (r.kind === "failed") sum.failed++;
    if (r.cost_usd !== undefined) sum.cost_usd = (sum.cost_usd ?? 0) + r.cost_usd;
    else if (r.type === "work") sum.unpriced++;
  }
  return sum;
}

// useDays are the days of the page and those before that were brought, and goes on bringing them up to the day in the
// address.
export function useDays(data: History | undefined, address: string, project: string): Shown {
  const { of, pages: asked } = useView();
  const key = historyPath(address, project);
  // While the answer of a filter comes, the page still has that of the one before, which has other days before it.
  const own = !!data && peek(key).data === data;
  const pages = own && of === key ? asked : 0;
  const [turn, redraw] = useReducer((n: number) => n + 1, 0);
  // turn says one of the pages has another answer.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const older = useMemo(() => olderOf(data?.next, pages, address, project), [data?.next, pages, address, project, turn]);
  // As a new day comes, those before are asked for from another one: what was shown stays until they are here.
  const had = useRef<{ key: string; days: HistoryDay[] }>({ key: "", days: [] });
  const days = useMemo(() => {
    const all = new Map<string, HistoryDay>();
    const kept = older.state && had.current.key === key ? had.current.days : [];
    for (const d of [...(data?.days ?? []), ...older.days, ...kept]) if (!all.has(d.day)) all.set(d.day, { ...d, rows: d.rows.map((r) => ({ ...r, day: d.day })) });
    return [...all.values()].sort((x, y) => y.day.localeCompare(x.day));
  }, [data?.days, older, key]);
  useEffect(() => {
    if (own && !older.state) had.current = { key, days };
  }, [own, key, days, older.state]);
  const asks = dayIn(data, address);
  const chosen = asks || todayOf(data);
  const since = sinceFrom(useSince());
  const news = !asks && !isNarrowed(address);
  // What is new may go back some days, by a clock that is not the browser's, and what is open may be of a day before the one
  // chosen.
  const from = news && since ? new Date(since - 43_200_000).toISOString().slice(0, 10) : "";
  const day = [asks, openDayOf(address), from].filter(Boolean).sort()[0];
  const more = pages ? older.more : !!data?.next;
  const reached = !day || (own && (!more || (days.at(-1)?.day ?? "9") <= day));
  // The answer says what the last two weeks add up to. A day before them that the filter leaves with nothing says it itself.
  const alone = own && reached && !data.releases && chosen < (data.recent?.[0]?.day ?? "") && !days.some((d) => d.day === chosen) ? dayPath(address, project, chosen) : "";
  const paths = useMemo(() => (alone ? [...older.paths, alone] : older.paths), [older.paths, alone]);
  useWatched(paths, redraw);
  const said = alone ? (peek(alone) as Loaded<History>).data : undefined;
  const today = todayOf(data);
  const sections = useMemo(() => sectionsOf(days, news ? (r) => (since ? Date.parse(r.at) > since : r.day === today) : undefined), [days, news, since, today]);
  const on = own && !reached;
  useEffect(() => {
    if (on && !older.state) set({ of: key, pages: pages + 1 });
  }, [on, older.state, key, pages]);
  return { of: own ? key : "", days, more, bringing: older.state, reached, chosen, one: said?.days.find((d) => d.day === chosen), sections };
}

// loadOlder brings more days, or asks again for those that did not come.
export function loadOlder(data: History, address: string, project: string) {
  const key = historyPath(address, project);
  const pages = view.of === key ? view.pages : 0;
  const { paths, state } = olderOf(data.next, pages, address, project);
  if (state === "failed") again(paths.at(-1)!);
  else if (!state) set({ of: key, pages: pages + 1 });
}

const standings: Record<Kind, Standing["state"]> = {
  production: "production",
  to_release: "merged",
  merged: "merged",
  failed: "failed",
  report: "report",
  cancelled: "cancelled",
  done: "done",
};
export const standingOfKind = (kind: Kind): Standing => ({ state: standings[kind], place: "done" });

function deleteWork(r: HistoryRow) {
  askSure({
    title: unmarked(r.title),
    says: t("history.delete"),
    yes: t("history.menu.delete"),
    run: async () => {
      if (isRow(r, query("work"))) navigate(historyAddress(filterOf(location.search), { day: query("day") }));
      await act(() => api(`/tasks/${r.task}/delete`, {}), { change: onTasks([r.task!], () => undefined), says: t("history.deleted"), sub: unmarked(r.title) });
    },
  });
}

// actionsOfRow are what the menu of a row has: only what can be done.
export function actionsOfRow(r: HistoryRow): Action[] {
  const out: Action[] = [];
  const id = idOf(r);
  if (r.url && (r.type === "work" || r.type === "pull")) out.push(onGitHub(r.url));
  if (id) out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(historyAddress({}, { work: id, day: dayOfThing(r) })) });
  if (r.type !== "work") return out;
  out.push({ does: "duplicate", label: "history.menu.duplicate", run: () => duplicateTask({ id: r.task!, task: r.title }, false) });
  out.push({ does: "delete", label: "history.menu.delete", run: () => deleteWork(r) });
  return out;
}

// dayOfThing is the day of what only the history has, for its address to find it again.
const dayOfThing = (r: HistoryRow) => (r.type === "flaky" || r.type === "brain" ? (r.day ?? r.at.slice(0, 10)) : undefined);

// onOf is the day the address of something says apart, when it needs one and it is not the one the address chooses.
const onOf = (day: string | undefined, chosen: string) => (day !== chosen ? day : undefined);

// foldOf is what folds the several times the brain or a guard did something, in a section.
export const foldOf = (where: string, type: "brain" | "flaky") => `${type}:${where}`;

// opensIn says whether what is open is among these rows, which are unfolded for it.
export const opensIn = (rows: HistoryRow[], id: string) => rows.some((r) => isRow(r, id));

// inOrder are the rows of a section one after another, as they are drawn. What is folded is passed over.
function inOrder({ where, rows }: Section, unfolded: string[], id: string): HistoryRow[] {
  const { releases, bands, brain, flaky } = arranged(rows);
  const quiet = (type: "brain" | "flaky", all: HistoryRow[]) => (all.length === 1 || unfolded.includes(foldOf(where, type)) || opensIn(all, id) ? all : []);
  return [...releases, ...bands.flatMap((b) => robotsOut(b.rows, unfolded, id)), ...quiet("brain", brain), ...quiet("flaky", flaky)];
}

const robotsOut = (rows: HistoryRow[], unfolded: string[], id: string) =>
  rows.flatMap((r) => (r.type !== "bots" ? [r] : unfolded.includes(r.key) || opensIn(r.pulls!, id) ? r.pulls! : []));

// useHistoryBeside is the history as the page something opens beside: J and K go through all the days brought, in the order
// they are drawn, and one of a day after the chosen, which is not in the page, chooses its own.
export function useHistoryBeside(data: History | undefined, { id, project, address }: Around): Beside {
  const { days, reached, more, bringing, chosen, sections } = useDays(data, address, project);
  const { unfolded } = useView();
  const filter = filterOf(address);
  const [day, of] = [dayOf(address), query("of")];
  const rows = data?.releases ? data.releases.flatMap((r) => robotsOut(r.rows, unfolded, id)) : sections.flatMap((s) => inOrder(s, unfolded, id));
  const placeOf = (r: HistoryRow): Place => ({
    id: idOf(r)!,
    alias: aliasOf(r),
    title: r.title,
    project: r.project,
    standing: r.kind && standingOfKind(r.kind),
    where: r.kind ? t(`history.kind.${r.kind}`) : undefined,
    actions: () => actionsOfRow(r),
    row: r,
    day: dayOfThing(r),
  });
  const after = data?.releases ? [] : days.filter((d) => d.day > chosen);
  const later = new Map(after.flatMap((d) => d.rows.flatMap((r) => r.pulls ?? [r]).map((r) => [idOf(r), d.day] as const)));
  const dayWith = (p: Place) => later.get(p.id) ?? day;
  const list = rows.map(placeOf);
  // The days before come as the user nears the last one: where the list is not seen, going down it does not bring them.
  const at = list.findIndex((p) => isPlace(p, id));
  const near = !data?.releases && more && !bringing && at >= 0 && at >= list.length - 2;
  useEffect(() => {
    if (near && data) loadOlder(data, address, project);
  }, [near, data, address, project, days]);
  // One that goes apart may be of a day that is not here.
  const apart = at < 0 ? data?.not_out?.find((r) => isRow(r, id)) : undefined;
  return {
    page: "history",
    known: !!data && reached,
    at: list[at] ?? (apart && placeOf(apart)),
    list,
    review: [],
    address: (p) => historyAddress(filter, { day: dayWith(p), work: p.id, on: onOf(p.day, dayWith(p)) }),
    closed: historyAddress(filter, { day, work: of }),
    seen: '[data-history] [data-row][aria-current="true"]',
  };
}

// openAt is where a row opens, with the filter and the day the page has.
export const openAt = (address: string, r: HistoryRow) => historyAddress(filterOf(address), { day: dayOf(address), work: idOf(r), on: onOf(dayOfThing(r), dayOf(address)) });

// useHold keeps what is being read where it is when something comes in above it, once the page was scrolled. It gives
// what to run as it scrolls. of is what is drawn, and another one is not held to where the one before was.
export function useHold(box: { current: HTMLElement | null }, drawn: unknown, of: string) {
  const at = useRef<{ key: string; top: number }>(undefined);
  const last = useRef({ drawn, of });
  const rows = () => [...(box.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])];
  const note = () => {
    at.current = undefined;
    const el = box.current;
    if (!el || el.scrollTop <= 0) return;
    const { top } = el.getBoundingClientRect();
    const row = rows().find((r) => r.getBoundingClientRect().bottom > top);
    if (row) at.current = { key: row.dataset.row!, top: row.getBoundingClientRect().top };
  };
  useLayoutEffect(() => {
    const was = at.current;
    const row = was && last.current.drawn !== drawn && last.current.of === of && rows().find((r) => r.dataset.row === was.key);
    if (row) box.current!.scrollTop += row.getBoundingClientRect().top - was.top;
    last.current = { drawn, of };
    note();
  });
  return note;
}
