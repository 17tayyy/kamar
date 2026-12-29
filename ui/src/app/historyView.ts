import { useEffect, useLayoutEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { again, api, peek } from "~/data/api";
import { act, duplicateTask, onTasks } from "~/data/act";
import type { Loaded } from "~/data/live";
import {
  aliasOf,
  dayOf,
  dayPath,
  filterOf,
  historyAddress,
  historyPath,
  idOf,
  isRow,
  openDayOf,
  type History,
  type HistoryDay,
  type HistoryRow,
  type HistoryStrip,
  type Kind,
} from "~/data/history";
import { locale, t } from "~/i18n";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { shortRepo } from "~/work/format";
import { copyAddress, type Action } from "./boardActions";
import { isPlace, type Around, type Beside, type Place } from "./beside";
import { useWatched } from "./useWatched";
import type { Standing } from "./StateIcon";
import { askSure } from "./askSure";

// What the page has besides its answer: how many pages of the days before were asked for, of which filter, the robots'
// rows unfolded, whether the filter is open and how many times a day was chosen.
interface View {
  of: string;
  pages: number;
  unfolded: string[];
  filtering: boolean;
  went: number;
}

let view: View = { of: "", pages: 0, unfolded: [], filtering: false, went: 0 };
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
export const unfold = (key: string) => set({ unfolded: view.unfolded.includes(key) ? view.unfolded.filter((k) => k !== key) : [...view.unfolded, key] });

// chooseDay chooses a day with the filter as it is. What waits for a release is not by day, and goes to it again.
export function chooseDay(day: string) {
  set({ went: view.went + 1 });
  navigate(historyAddress(filterOf(location.search), { day, work: query("work") }), true);
}

// A day comes as a date alone, which is the same one wherever it is read.
export const dateOf = (day: string) => new Date(day + "T00:00:00Z");
const long = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" });

// dayName is a day as its heading says it, by which one is today for kamar.
export function dayName(day: string, today: string) {
  const before = Math.round((dateOf(today).getTime() - dateOf(day).getTime()) / 86_400_000);
  if (before === 0 || before === 1) return t(before ? "prs.yesterday" : "prs.today");
  const says = long.format(dateOf(day));
  return says.charAt(0).toUpperCase() + says.slice(1);
}

type Drawn = Record<string, HistoryStrip[]>;

interface Older {
  paths: string[];
  days: HistoryDay[];
  drawn: Drawn;
  more: boolean;
  state: "" | "loading" | "failed";
}

function olderOf(next: string | undefined, pages: number, address: string, project: string): Older {
  const out: Older = { paths: [], days: [], drawn: {}, more: false, state: "" };
  while (next && out.paths.length < pages) {
    const path = historyPath(address, project, next);
    out.paths.push(path);
    const { data, error } = peek(path) as Loaded<History>;
    if (!data) return { ...out, more: true, state: error ? "failed" : "loading" };
    out.days.push(...data.days);
    out.drawn = { ...data.drawn, ...out.drawn };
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
  drawn: Drawn;
}

export const todayOf = (data: History | undefined) => data?.bars?.at(-1)?.day ?? new Date().toISOString().slice(0, 10);

// dayIn is the day an address chooses, if any: the board says yesterday, which the history knows the day of.
export function dayIn(data: History | undefined, address: string) {
  const day = dayOf(address);
  if (day === "yesterday") return data?.bars?.at(-2)?.day || "";
  return /^\d{4}-\d\d-\d\d$/.test(day) && !Number.isNaN(dateOf(day).getTime()) && day <= todayOf(data) ? day : "";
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
    for (const d of [...(data?.days ?? []), ...older.days, ...kept]) if (!all.has(d.day)) all.set(d.day, d);
    return [...all.values()].sort((x, y) => y.day.localeCompare(x.day));
  }, [data?.days, older, key]);
  useEffect(() => {
    if (own && !older.state) had.current = { key, days };
  }, [own, key, days, older.state]);
  const asks = dayIn(data, address);
  const chosen = asks || todayOf(data);
  // What is open may be of a day before the one chosen.
  const day = [asks, openDayOf(address)].filter(Boolean).sort()[0];
  const more = pages ? older.more : !!data?.next;
  const reached = !day || (own && (!more || (days.at(-1)?.day ?? "9") <= day));
  // The bars say what the last two weeks add up to. A day before them that the filter leaves with nothing says it itself.
  const alone = own && reached && !data.releases && chosen < (data.bars?.[0]?.day ?? "") && !days.some((d) => d.day === chosen) ? dayPath(address, project, chosen) : "";
  const paths = useMemo(() => (alone ? [...older.paths, alone] : older.paths), [older.paths, alone]);
  useWatched(paths, redraw);
  const said = alone ? (peek(alone) as Loaded<History>).data : undefined;
  const drawn = useMemo(() => ({ ...older.drawn, ...said?.drawn, ...data?.drawn }), [older.drawn, said, data?.drawn]);
  const on = own && !reached;
  useEffect(() => {
    if (on && !older.state) set({ of: key, pages: pages + 1 });
  }, [on, older.state, key, pages]);
  return { of: own ? key : "", days, more, bringing: older.state, reached, chosen, one: said?.days.find((d) => d.day === chosen), drawn };
}

// loadOlder brings more days, or asks again for those that did not come.
export function loadOlder(data: History, address: string, project: string) {
  const key = historyPath(address, project);
  const pages = view.of === key ? view.pages : 0;
  const { paths, state } = olderOf(data.next, pages, address, project);
  if (state === "failed") again(paths.at(-1)!);
  else if (!state) set({ of: key, pages: pages + 1 });
}

// DrawnProject is a project in the drawing of a day: its strips, each in the first line where it fits, and how many lines they take.
export interface DrawnProject {
  name: string;
  strips: { strip: HistoryStrip; line: number }[];
  lines: number;
}

export const dayMinutes = 1_440;
// least is how many minutes a strip takes at least, for the shortest ones to be seen. touch is how many it has for a finger
// to press it: 24 px of the narrowest drawing.
export const least = 14;
export const touch = 54;

// spanOf is from when to when a strip goes, with at least so many minutes and inside its day.
export function spanOf(s: HistoryStrip, room: number) {
  const from = Math.min(s.from, dayMinutes - room);
  return { from, to: Math.max(s.to, from + room) };
}

// drawnBy puts the strips of a day by project, in the order of the bar, each with its room to itself.
export function drawnBy(strips: HistoryStrip[], order: string[], room = least): DrawnProject[] {
  const out = new Map<string, DrawnProject & { ends: number[] }>();
  const place = (name: string) => (order.includes(name) ? order.indexOf(name) : order.length);
  for (const strip of [...strips].sort((x, y) => x.from - y.from || y.to - x.to)) {
    const name = strip.project || shortRepo(strip.repo || "");
    const all = out.get(name) ?? { name, strips: [], lines: 0, ends: [] };
    out.set(name, all);
    const { from, to } = spanOf(strip, room);
    const free = all.ends.findIndex((end) => end <= from);
    const line = free < 0 ? all.ends.length : free;
    all.ends[line] = to;
    all.strips.push({ strip, line });
    all.lines = all.ends.length;
  }
  return [...out.values()].sort((x, y) => place(x.name) - place(y.name) || x.name.localeCompare(y.name)).map(({ ends: _, ...p }) => p);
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
export function actionsOfRow(r: HistoryRow, day?: string): Action[] {
  const out: Action[] = [];
  const id = idOf(r);
  if (r.url && (r.type === "work" || r.type === "pull")) out.push({ does: "github", label: "prs.github", run: () => window.open(r.url, "_blank", "noopener") });
  if (id) out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(historyAddress({}, { work: id, day: dayOfThing(r, day) })) });
  if (r.type !== "work") return out;
  out.push({ does: "duplicate", label: "history.menu.duplicate", run: () => duplicateTask({ id: r.task!, task: r.title }, false) });
  out.push({ does: "delete", label: "history.menu.delete", run: () => deleteWork(r) });
  return out;
}

// dayOfThing is the day of what only the history has, for its address to find it again.
const dayOfThing = (r: HistoryRow, day?: string) => (r.type === "flaky" || r.type === "brain" ? (day ?? r.at.slice(0, 10)) : undefined);

// onOf is the day the address of something says apart, when it needs one and it is not the one the address chooses.
const onOf = (day: string | undefined, chosen: string) => (day !== chosen ? day : undefined);

// useHistoryBeside is the history as the page something opens beside: J and K go through all the days brought, and one of a
// day after the chosen, which is not in the page, chooses its own.
export function useHistoryBeside(data: History | undefined, { id, project, address }: Around): Beside {
  const { days, reached, more, bringing, chosen, drawn } = useDays(data, address, project);
  const { unfolded } = useView();
  const filter = filterOf(address);
  const [day, of] = [dayOf(address), query("of")];
  const rowsOf = (r: HistoryRow) => (r.type !== "bots" ? [r] : unfolded.includes(r.key) || r.pulls!.some((p) => isRow(p, id)) ? r.pulls! : []);
  const placeOf = (r: HistoryRow, at?: string): Place => ({
    id: idOf(r)!,
    alias: aliasOf(r),
    title: r.title,
    project: r.project,
    standing: r.kind && standingOfKind(r.kind),
    where: r.kind ? t(`history.kind.${r.kind}`) : undefined,
    actions: () => actionsOfRow(r, at),
    row: r,
    day: dayOfThing(r, at),
  });
  const later = new Map(days.filter((d) => !data?.releases && d.day > chosen).flatMap((d) => d.rows.flatMap(rowsOf).map((r) => [idOf(r), d.day] as const)));
  const dayWith = (p: Place) => later.get(p.id) ?? day;
  const list = data?.releases ? data.releases.flatMap((r) => r.rows.map((x) => placeOf(x))) : days.flatMap((d) => d.rows.flatMap(rowsOf).map((r) => placeOf(r, d.day)));
  // The days before come as the user nears the last one: where the list is not seen, going down it does not bring them.
  const at = list.findIndex((p) => isPlace(p, id));
  const near = !data?.releases && more && !bringing && at >= 0 && at >= list.length - 2;
  useEffect(() => {
    if (near && data) loadOlder(data, address, project);
  }, [near, data, address, project, days]);
  // One opened from the drawing may count in a day that is not here.
  const strip = at < 0 ? drawn[chosen]?.find((s) => s.task === id) : undefined;
  return {
    page: "history",
    known: !!data && reached,
    at: list[at] ?? (strip && { id, title: strip.title, project: strip.project, standing: standingOfKind(strip.kind), where: t(`history.kind.${strip.kind}`) }),
    list,
    review: [],
    address: (p) => historyAddress(filter, { day: dayWith(p), work: p.id, on: onOf(p.day, dayWith(p)) }),
    closed: historyAddress(filter, { day, work: of }),
    seen: '[data-history] [data-row][aria-current="true"]',
  };
}

// openAt is where a row opens, with the filter and the day the page has.
export const openAt = (address: string, r: HistoryRow, day?: string) =>
  historyAddress(filterOf(address), { day: dayOf(address), work: idOf(r), on: onOf(dayOfThing(r, day), dayOf(address)) });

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
