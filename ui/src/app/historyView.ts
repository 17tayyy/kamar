import { useEffect, useLayoutEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { again, api, peek } from "~/data/api";
import { act, duplicateTask, onTasks } from "~/data/act";
import type { Loaded } from "~/data/live";
import { aliasOf, dayOf, filterOf, historyAddress, historyPath, idOf, isRow, type History, type HistoryDay, type HistoryRow, type Kind } from "~/data/history";
import { t } from "~/i18n";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { copyAddress, type Action } from "./boardActions";
import { isPlace, type Around, type Beside, type Place } from "./beside";
import { useWatched } from "./useWatched";
import type { Standing } from "./StateIcon";
import { askSure } from "./askSure";

// What the page has besides its answer: how many pages of the days before were asked for, of which filter, the robots'
// rows unfolded, whether the filter is open and how many times a day was pressed.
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

// goToDay goes to a day with the filter as it is; pressed again, it goes there again.
export function goToDay(day: string) {
  set({ went: view.went + 1 });
  navigate(historyAddress(filterOf(location.search), { day, work: query("work") }), true);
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
  // reached says the day in the address is among those brought, or there are no more to bring.
  reached: boolean;
}

// dayIn is the day an address goes to: the board says yesterday, which the history knows the day of.
export const dayIn = (data: History | undefined, address: string) => (dayOf(address) === "yesterday" ? data?.bars?.at(-2)?.day || "" : dayOf(address));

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
  useWatched(older.paths, redraw);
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
  const day = dayIn(data, address);
  const more = pages ? older.more : !!data?.next;
  const reached = !day || (own && (!more || (days.at(-1)?.day ?? "9") <= day));
  const on = own && !reached;
  useEffect(() => {
    if (on && !older.state) set({ of: key, pages: pages + 1 });
  }, [on, older.state, key, pages]);
  return { of: own ? key : "", days, more, bringing: older.state, reached };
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

// useHistoryBeside is the history as the page something opens beside: J and K go through all of it as it is seen.
export function useHistoryBeside(data: History | undefined, { id, project, address }: Around): Beside {
  const { days, reached, more, bringing } = useDays(data, address, project);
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
  const list = data?.releases ? data.releases.flatMap((r) => r.rows.map((x) => placeOf(x))) : days.flatMap((d) => d.rows.flatMap(rowsOf).map((r) => placeOf(r, d.day)));
  // The days before come as the user nears the last one: where the list is not seen, going down it does not bring them.
  const at = list.findIndex((p) => isPlace(p, id));
  const near = !data?.releases && more && !bringing && at >= 0 && at >= list.length - 2;
  useEffect(() => {
    if (near && data) loadOlder(data, address, project);
  }, [near, data, address, project, days]);
  return {
    page: "history",
    known: !!data && reached,
    at: list[at],
    list,
    review: [],
    address: (p) => historyAddress(filter, { day: p.day || day, work: p.id }),
    closed: historyAddress(filter, { day, work: of }),
    seen: '[data-history] [aria-current="true"]',
  };
}

// openAt is where a row opens, with the filter and the day the page has.
export const openAt = (address: string, r: HistoryRow, day?: string) => historyAddress(filterOf(address), { day: dayOfThing(r, day) || dayOf(address), work: idOf(r) });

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
