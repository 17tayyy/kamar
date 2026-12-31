import { createContext, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { act, duplicateTask, onTasks } from "~/data/act";
import { again, api, often, peek, seldom, useData } from "~/data/api";
import { ofProject, waitedSince, type Board, type Placed } from "~/data/board";
import {
  aliasOf,
  calendarPath,
  dayOf,
  dayPath,
  filterOf,
  historyAddress,
  historyPath,
  idOf,
  isRow,
  nameOf,
  openDayOf,
  type History,
  type HistoryCalendar,
  type HistoryDay,
  type HistoryHead,
  type HistoryRow,
} from "~/data/history";
import type { Loaded } from "~/data/live";
import { aliasOf as aliasOfPull, idOf as idOfPull, prsAddress, type PrRow, type Prs } from "~/data/prs";
import { workOf } from "~/data/whole";
import { locale, t } from "~/i18n";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { askSure } from "./askSure";
import { boardPlace, isPlace, type Around, type Beside, type Place } from "./beside";
import { copyAddress, onGitHub, type Action } from "./boardActions";
import { keyOf } from "./BoardCard";
import { useAway, type Away } from "./historyAway";
import { awayBandsOf, bandsOf, inOrder, type Band } from "./historyBands";
import { useInbox } from "./inboxView";
import { historyRowOf, inList, placeOfPull, useAllPulls, type AllPulls } from "./prsView";
import { standingOfKind } from "./StateIcon";
import { useWatched } from "./useWatched";

// What the page has besides its answer: how many pages of the days before were asked for, of which filter, and of the list
// of the days, what is folded or unfolded, whether the filter and the month are open, and the row last pressed, with what
// it opened.
interface View {
  of: string;
  pages: number;
  listed: number;
  unfolded: string[];
  filtering: boolean;
  month: boolean;
  pressed: { key: string; work: string };
}

let view: View = { of: "", pages: 0, listed: 0, unfolded: [], filtering: false, month: false, pressed: { key: "", work: "" } };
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
export const pressRow = (key = "", work = "") => set({ pressed: { key, work } });
export const unfold = (key: string) => set({ unfolded: view.unfolded.includes(key) ? view.unfolded.filter((k) => k !== key) : [...view.unfolded, key] });

// awayDay is the day of an address that asks for what ended while the user was away.
export const awayDay = "new";

// chooseDay shows a day whole, out of any filter.
export const chooseDay = (day: string) => navigate(historyAddress({}, { day }));

// A day comes as a date alone, which is the same one wherever it is read.
export const dateOf = (day: string) => new Date(day + "T00:00:00Z");
export const daysAfter = (day: string, n: number) => new Date(dateOf(day).getTime() + n * 86_400_000).toISOString().slice(0, 10);

const [weekday, dayMonth, long, longWithYear] = [
  { weekday: "long" } as const,
  { day: "numeric", month: "long" } as const,
  { weekday: "long", day: "numeric", month: "long" } as const,
  { weekday: "long", day: "numeric", month: "long", year: "numeric" } as const,
].map((how) => new Intl.DateTimeFormat(locale, { ...how, timeZone: "UTC" }));
export const capital = (says: string) => says.charAt(0).toUpperCase() + says.slice(1);

const nearName = (day: string, today: string) => {
  const before = Math.round((dateOf(today).getTime() - dateOf(day).getTime()) / 86_400_000);
  return before === 0 || before === 1 ? t(before ? "prs.yesterday" : "prs.today") : "";
};

// dateName is the date of a day in full, and dayName how it is called, by which one is today for kamar.
export const dateName = (day: string, today: string) => capital((day.slice(0, 4) === today.slice(0, 4) ? long : longWithYear).format(dateOf(day)));
export const dayName = (day: string, today: string) => nearName(day, today) || dateName(day, today);

// dayWords are a day as a list has it: how it is called, and its date.
export const dayWords = (day: string, today: string): [string, string] => [nearName(day, today) || capital(weekday.format(dateOf(day))), dayMonth.format(dateOf(day))];

const ownDate = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long" });

// againSays is when what did not work out did, asked for again.
export function againSays(r: HistoryRow, clock: string) {
  const [was, at] = [new Date(r.at), new Date(r.again!)];
  return was.toDateString() === at.toDateString() ? t("history.again.at", { clock }) : t("history.again.on", { day: ownDate.format(at) });
}

export const todayOf = (data: History | undefined) => data?.recent?.at(-1)?.day ?? new Date().toISOString().slice(0, 10);

// dayIn is the day an address chooses, if any: the board says yesterday, which the history knows the day of.
export function dayIn(data: History | undefined, address: string) {
  const day = dayOf(address);
  if (day === "yesterday") return data?.recent?.at(-2)?.day || "";
  return /^\d{4}-\d\d-\d\d$/.test(day) && !Number.isNaN(dateOf(day).getTime()) && day <= todayOf(data) ? day : "";
}

export const isNarrowed = (address: string) => Object.keys(filterOf(address)).length > 0;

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

// Found is what a filter leaves of the days, with those before that were brought.
export interface Found {
  days: HistoryDay[];
  more: boolean;
  bringing: Older["state"];
  // reached says the day of what is open is among those brought, or there are no more to bring.
  reached: boolean;
}

// useFound goes on bringing the days before up to that of what is open.
function useFound(data: History | undefined, address: string, project: string): Found {
  const { of, pages: asked } = useView();
  const key = historyPath(address, project);
  const narrowed = isNarrowed(address);
  // While the answer of a filter comes, the page still has that of the one before, which has other days before it.
  const own = narrowed && !!data && peek(key).data === data;
  const pages = own && of === key ? asked : 0;
  const [turn, redraw] = useReducer((n: number) => n + 1, 0);
  // turn says one of the pages has another answer.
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
  const day = openDayOf(address);
  const more = pages ? older.more : !!data?.next;
  const reached = !day || (own && (!more || (days.at(-1)?.day ?? "9") <= day));
  useWatched(older.paths, redraw);
  const on = own && !reached;
  useEffect(() => {
    if (on && !older.state) set({ of: key, pages: pages + 1 });
  }, [on, older.state, key, pages]);
  return { days, more, bringing: older.state, reached };
}

// loadOlder brings more days, or asks again for those that did not come.
export function loadOlder(data: History, address: string, project: string) {
  const key = historyPath(address, project);
  const pages = view.of === key ? view.pages : 0;
  const { paths, state } = olderOf(data.next, pages, address, project);
  if (state === "failed") again(paths.at(-1)!);
  else if (!state) set({ of: key, pages: pages + 1 });
}

// Look is what the history shows beside its days.
export interface Look {
  // is says whether it is a day, what ended while the user was away, what a filter finds, what waits for a release or all the
  // pull requests.
  is: "day" | "new" | "found" | "waits" | "pulls";
  // day is the one it shows, with what it adds up to as soon as that is known, whole once its rows are here, and why
  // they are not.
  day: string;
  head?: HistoryHead;
  whole?: HistoryDay;
  failed?: { why: string; retry: () => void };
  // rows are those shown, and bands how they go; news is what ended while the user was away, when something did.
  rows: HistoryRow[];
  bands: Band[];
  away: Away;
  news: boolean;
  waits: Placed[];
  found: Found;
  pulls?: AllPulls;
}

const nothing: HistoryRow[] = [];

export function useLook(data: History | undefined, address: string, project: string): Look {
  const found = useFound(data, address, project);
  const pulls = useAllPulls(address, project);
  const away = useAway();
  const board = useData<Board>("/board", seldom).data;
  const waits = useInbox(useMemo(() => board && ofProject(board, project), [board, project]));
  const plain = historyPath("", project);
  // With a filter on, or while the answer without it comes, what there is is what kamar last said of it all.
  const all = !isNarrowed(address) && data && peek(historyPath(address, project)).data === data ? data : (peek(plain).data as History | undefined);
  const { since, came } = away;
  const ended = useMemo(
    () => (since && all ? all.days.flatMap((d) => d.rows.filter((r) => Date.parse(r.at) > since && Date.parse(r.at) <= came).map((r) => ({ ...r, day: d.day }))) : nothing),
    [all, since, came],
  );
  const news = since > 0 && (ended.length > 0 || waits.some((p) => waitedSince(p) > since));
  const asks = dayIn(data, address);
  const is = pulls ? "pulls" : data?.releases ? "waits" : isNarrowed(address) ? "found" : !asks && (news || dayOf(address) === awayDay) ? "new" : "day";
  // With no day in the address it is the last one with something.
  const day = asks || all?.days[0]?.day || todayOf(data);
  const here = is === "day" ? all?.days.find((d) => d.day === day) : undefined;
  const path = is === "day" && data && !here ? dayPath(project, day) : null;
  const asked = useData<History>(path, seldom);
  const its = here ?? asked.data?.days.find((d) => d.day === day);
  const whole = useMemo(() => its && { ...its, rows: its.rows.map((r) => ({ ...r, day: its.day })) }, [its]);
  // Its text comes in a few seconds, with the user looking.
  useData<History>(whole?.text?.writing ? path : null, often);
  const rows = is === "new" ? ended : (whole?.rows ?? nothing);
  const bands = useMemo(() => (is === "new" ? awayBandsOf(rows) : bandsOf(rows, whole?.text?.topics)), [is, rows, whole?.text]);
  return {
    is,
    day,
    head: whole ?? data?.recent?.find((d) => d.day === day),
    whole,
    failed: path && asked.error && !whole ? { why: asked.error, retry: () => again(path) } : undefined,
    rows,
    bands,
    away,
    news,
    waits,
    found,
    pulls,
  };
}

// leftOnly is how much is left to do once deployed when no pull request waits for a release, and toReleaseName how that list
// is called: by what waits, or else by what is left to do.
export const leftOnly = (counts: History["counts"]) => (counts?.to_release ? 0 : (counts?.after_deploy ?? 0));
export const toReleaseName = (counts: History["counts"]) => t(leftOnly(counts) ? "history.todo" : "history.filter.to_release");

// The list has the last two weeks, which came with the page, and the days before in pages of six weeks.
const page = 42;

export interface Listed {
  // heads are the days with something, the latest first, and today.
  heads: HistoryHead[];
  more: boolean;
  bringing: Older["state"];
  load: () => void;
}

// useListed are the days of the list, down to the one shown.
export function useListed(data: History, project: string, day: string): Listed {
  const { listed } = useView();
  const [turn, redraw] = useReducer((n: number) => n + 1, 0);
  const oldest = data.recent?.[0]?.day ?? todayOf(data);
  const pages = Math.max(listed, day < oldest ? Math.ceil((dateOf(oldest).getTime() - dateOf(day).getTime()) / 86_400_000 / page) : 0);
  const paths = useMemo(
    () => Array.from({ length: pages }, (_, i) => calendarPath(daysAfter(oldest, -page * (i + 1)), daysAfter(oldest, -page * i - 1), project)),
    [pages, oldest, project],
  );
  useWatched(paths, redraw);
  return useMemo(() => {
    const got = paths.map((p) => peek(p) as Loaded<HistoryCalendar>);
    const today = todayOf(data);
    const recent = (data.recent ?? []).filter((d) => d.things || d.works || d.day === today).reverse();
    const last = got.at(-1);
    return {
      heads: [...recent, ...got.flatMap((g) => [...(g.data?.days ?? [])].reverse())],
      more: !last?.data || last.data.first < daysAfter(oldest, -page * paths.length),
      bringing: !last || last.data ? "" : last.error ? "failed" : "loading",
      load: () => (last?.error && !last.data ? again(paths.at(-1)!) : (!last || last.data) && set({ listed: paths.length + 1 })),
    };
    // turn says one of the pages has another answer.
  }, [data, paths, oldest, turn]);
}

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

// pageOf is where the page of a report opens, with the filter and the day the page has.
export const pageOf = (address: string, r: HistoryRow) => historyAddress(filterOf(address), { day: dayOf(address), work: "page:" + r.page });

// actionsOfRow are what the menu of a row has: only what can be done.
export function actionsOfRow(r: HistoryRow): Action[] {
  const out: Action[] = [];
  const id = idOf(r);
  if (r.url && (r.type === "work" || r.type === "pull")) out.push(onGitHub(r.url));
  if (id) out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(historyAddress({}, { work: id, day: dayOfThing(r) })) });
  if (r.type !== "work") return out;
  if (r.page) out.unshift({ does: "page", label: "history.menu.page", run: () => navigate(pageOf(location.pathname + location.search, r)) });
  out.push({ does: "duplicate", label: "history.menu.duplicate", run: () => duplicateTask({ id: r.task!, task: r.title }, false) });
  out.push({ does: "delete", label: "history.menu.delete", run: () => deleteWork(r) });
  return out;
}

// dayOfThing is the day of what only the history has, for its address to find it again.
const dayOfThing = (r: HistoryRow) => (r.type === "flaky" || r.type === "guard" || r.type === "brain" ? r.day : undefined);

// onOf is the day the address of something says apart, when it needs one and it is not the one the address chooses.
const onOf = (day: string | undefined, chosen: string) => (day !== chosen ? day : undefined);

const robotsOut = (rows: HistoryRow[], unfolded: string[], id: string) =>
  rows.flatMap((r) => (r.type !== "bots" ? [r] : unfolded.includes(r.key) || r.pulls!.some((p) => isRow(p, id)) ? r.pulls! : []));

// waitsShut is noted while what waits for the user is folded.
export const waitsShut = "shut:new:waits";

// isAside says that what waits is neither a work nor a pull request, as with a repository to set up: only the inbox has it.
export const isAside = (p: Placed) => !!workOf(p)?.startsWith("wait:");

const noPulls: Prs = { today: "", counts: { open: 0, merged: 0, closed: 0 }, open: [], days: [], repos: [], authors: [] };

// Drawn is a row or a card of the page, by its key and what it opens.
interface Drawn {
  key: string;
  id: string;
  alias?: string;
  row?: HistoryRow;
  placed?: Placed;
  pull?: PrRow;
}

export const waitKey = (p: Placed) => "wait:" + keyOf(p);

// drawnOf are those of the page that open, in their order. Of several that open the same, such as the review of a pull
// request and the pull request, there is only the one pressed, or else the first.
function drawnOf(look: Look, data: History | undefined, { unfolded, pressed }: View, id: string): Drawn[] {
  const rows =
    look.is === "waits"
      ? data!.releases!.flatMap((r) => robotsOut(r.rows, unfolded, id))
      : look.is === "found"
        ? look.found.days.flatMap((d) => inOrder(d.day, bandsOf(d.rows), unfolded, id))
        : look.is === "pulls"
          ? []
          : inOrder(look.is === "day" ? look.day : "new", look.bands, unfolded, id);
  const waits = look.is === "new" && !unfolded.includes(waitsShut) ? look.waits.filter((p) => workOf(p) && !isAside(p)) : [];
  const pulls = look.pulls ? inList(look.pulls.data ?? noPulls, unfolded, id) : [];
  const all: Drawn[] = [
    ...pulls.map((p) => ({ key: historyRowOf(p).key, id: idOfPull(p), alias: aliasOfPull(p), pull: p })),
    ...waits.map((p) => ({ key: waitKey(p), id: workOf(p)!, placed: p })),
    ...rows.map((r) => ({ key: r.key, id: idOf(r)!, alias: aliasOf(r), row: r })),
  ];
  const ids = (d: Drawn) => [d.id, ...(d.alias ? [d.alias] : [])];
  const first = new Map<string, Drawn>();
  const note = (d: Drawn) => ids(d).forEach((is) => first.set(is, d));
  const last = pressed.work === id && all.find((d) => d.key === pressed.key);
  if (last) note(last);
  return all.filter((d) => {
    const same = ids(d).flatMap((is) => first.get(is) ?? [])[0];
    if (!same) note(d);
    return !same || same === d;
  });
}

// Marked is the key of the row that is open, for one alone to say so.
export const Marked = createContext("");

export function useMarked(look: Look, data: History | undefined, id: string) {
  const view = useView();
  useEffect(() => {
    // What was pressed counts until something else opens.
    if (view.pressed.key && view.pressed.work !== id) pressRow();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  return useMemo(() => (id && drawnOf(look, data, view, id).find((d) => d.id === id || d.alias === id)?.key) || "", [look, data, view, id]);
}

// useHistoryBeside is the history as the page something opens beside: J and K go through what it shows, in the order it is
// drawn.
export function useHistoryBeside(data: History | undefined, { id, project, address, frame }: Around): Beside {
  const look = useLook(data, address, project);
  const board = useData<Board>("/board", seldom).data;
  const view = useView();
  const { found, pulls } = look;
  const [filter, day, of] = [filterOf(address), dayOf(address), query("of")];
  const placeOf = (r: HistoryRow): Place => ({
    id: idOf(r)!,
    alias: aliasOf(r),
    title: nameOf(r),
    project: r.project,
    standing: r.kind && standingOfKind(r.kind),
    where: r.kind ? t(`history.kind.${r.kind}`) : undefined,
    actions: () => actionsOfRow(r),
    row: r,
    day: dayOfThing(r),
  });
  const list = drawnOf(look, data, view, id).map((d) => (d.pull ? placeOfPull(d.pull) : d.row ? placeOf(d.row) : boardPlace(d.placed!, board!, frame)));
  // The days before come as the user nears the last one: where the list is not seen, going down it does not bring them.
  const at = list.findIndex((p) => isPlace(p, id));
  const near = at >= 0 && at >= list.length - 2 && (pulls ? !!pulls.data?.more && !pulls.bringing : look.is === "found" && found.more && !found.bringing);
  const loadPulls = pulls?.load;
  useEffect(() => {
    if (!near) return;
    if (loadPulls) loadPulls();
    else if (data) loadOlder(data, address, project);
    // Asked for once for each answer, and not as the page is drawn again.
  }, [near, data, address, project, found.days, pulls?.data]);
  // What only the history has, in a day that is not the one shown.
  const on = openDayOf(address);
  const brought = on && at < 0 ? data?.days.find((d) => d.day === on) : undefined;
  const apart = useData<History>(on && at < 0 && data && !brought ? dayPath(project, on) : null, seldom);
  const row = at < 0 ? (brought ? [brought] : (apart.data?.days ?? [])).flatMap((d) => d.rows.map((r) => ({ ...r, day: d.day }))).find((r) => isRow(r, id)) : undefined;
  if (pulls)
    return {
      page: "history",
      known: !!pulls.data || !!pulls.failed,
      at: list[at],
      list,
      review: [],
      address: (p) => prsAddress(pulls.filter, { work: p.id }),
      closed: prsAddress(pulls.filter),
      seen: '[data-history] [data-row][aria-current="true"]',
    };
  const known = look.is === "found" ? found.reached : look.is !== "day" || !!look.whole || !!look.failed;
  return {
    page: "history",
    known: !!data && known && (!on || at >= 0 || !!brought || !!apart.data || !!apart.error),
    at: list[at] ?? (row && placeOf(row)),
    list,
    review: [],
    address: (p) => historyAddress(filter, { day, work: p.id, on: onOf(p.day, day) }),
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
