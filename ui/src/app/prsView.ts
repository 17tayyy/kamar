import { useEffect, useMemo, useReducer, useRef, useSyncExternalStore } from "react";
import { again, peek, seldom, watchAll } from "~/data/api";
import type { Loaded } from "~/data/live";
import { aliasOf, filterOf, groups, idOf, isRow, ofProject, olderPath, prsAddress, type MergedPage, type PrGroup, type PrRow, type Prs } from "~/data/prs";
import { t, type Key } from "~/i18n";
import { copyAddress, type Action } from "./boardActions";
import type { Around, Beside, Place } from "./beside";
import { hold, landFrom } from "./land";
import { pullStanding, type Standing } from "./StateIcon";

// What the page of the pull requests has besides its answer: how far the days before were opened, and what is unfolded.
interface View {
  // from is the address of the first page of the older ones, after the last merged one of the page; those that come after
  // another are not of this list. pages is how many were asked for.
  from: string;
  pages: number;
  bots: boolean;
  filtering: boolean;
}

let view: View = { from: "", pages: 0, bots: false, filtering: false };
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
export const showBots = (bots: boolean) => set({ bots });
export const showFilter = (filtering: boolean) => set({ filtering });

const keyOf = (data: Prs, address: string, project: string) => {
  const last = data.merged.at(-1)?.pull;
  return last ? olderPath(address, project, last) : "";
};

interface Older {
  // paths are the pages there are and the one that comes, and more says there are others after them.
  paths: string[];
  rows: PrRow[];
  more?: boolean;
  state: "" | "loading" | "failed";
}

// olderOf are the merged ones of the days before, up to so many pages, each after the last one of the page before it.
function olderOf(from: string, pages: number, address: string, project: string): Older {
  const out: Older = { paths: [], rows: [], state: "" };
  let next = from;
  while (next && out.paths.length < pages) {
    out.paths.push(next);
    const { data, error } = peek(next) as Loaded<MergedPage>;
    if (!data) return { ...out, more: true, state: error ? "failed" : "loading" };
    out.rows.push(...data.merged);
    out.more = !!data.more;
    const last = data.merged.at(-1)?.pull;
    next = data.more && last ? olderPath(address, project, last) : "";
  }
  return out;
}

// useOlder keeps them up to date as the rest of the page, so that what the user does to one shows in it too.
function useOlder(from: string, pages: number, address: string, project: string): Older {
  const [turn, redraw] = useReducer((n: number) => n + 1, 0);
  // turn says one of the pages has another answer.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const older = useMemo(() => olderOf(from, pages, address, project), [from, pages, address, project, turn]);
  const watched = useRef(new Map<string, () => void>());
  // Each page is watched for as long as it is there, so that one more does not ask for all of them again.
  useEffect(() => {
    const all = watched.current;
    for (const path of older.paths) if (!all.has(path)) all.set(path, watchAll([path], seldom, redraw));
    for (const [path, stop] of all) {
      if (older.paths.includes(path)) continue;
      stop();
      all.delete(path);
    }
  }, [older.paths]);
  useEffect(() => {
    const all = watched.current;
    return () => {
      all.forEach((stop) => stop());
      all.clear();
    };
  }, []);
  return older;
}

// loadOlder brings the page of merged ones before the last there is, or asks again for the one that failed.
export function loadOlder(data: Prs, address: string, project: string) {
  const from = keyOf(data, address, project);
  const pages = view.from === from ? view.pages : 0;
  const { paths, more, state } = olderOf(from, pages, address, project);
  if (state === "failed") again(paths.at(-1)!);
  else if (from && !state && more !== false) set({ from, pages: pages + 1 });
}

export interface Shown extends Prs {
  // older says there are merged ones before those shown.
  before: boolean;
  bringing: Older["state"];
  unfolded: boolean;
}

// useShown is the page as it is seen: of the project of the bar, with the days before it brought. id is the open work.
export function useShown(all: Prs | undefined, address: string, project: string, id: string): Shown | undefined {
  const { from, pages, bots } = useView();
  const first = all ? keyOf(all, address, project) : "";
  const older = useOlder(first, from === first ? pages : 0, address, project);
  return useMemo(() => {
    if (!all) return undefined;
    const data = ofProject(all, project);
    const has = new Set(data.merged.map((r) => r.pull));
    return {
      ...data,
      merged: [...data.merged, ...older.rows.filter((r) => !has.has(r.pull))],
      before: older.more ?? !!all.more,
      bringing: older.state,
      unfolded: bots || data.bots.some((r) => isRow(r, id)),
    };
  }, [all, project, id, older, bots]);
}

export function standingOfRow(r: PrRow): Standing {
  if (r.task_state === "queued") return { state: "queued", place: "running" };
  if (r.task_state === "waiting") return { state: "asks", place: "waiting" };
  if (r.task_state) return { state: "running", place: "running", phase: r.phase || "setup" };
  return pullStanding({ state: r.state ?? "open", task: r.task, reverts: r.reverts, own: r.mine });
}

// actionsOfRow are what the menu of a row has: only what can be done.
export function actionsOfRow(r: PrRow): Action[] {
  const out: Action[] = [];
  if (r.pull && (r.state === "open" || r.state === "draft") && !r.task_state && !r.auto)
    out.push({
      does: "merge",
      label: "detail.merge",
      run: () =>
        landFrom({ pull: r.pull!, title: r.title, sha: r.head_sha, high: r.risk === "high", unsure: r.red || (!!r.checks && r.checks.passed < r.checks.of), pending: r.pending }),
    });
  if (r.pull && r.auto && !r.task_state) out.push({ does: "hold", label: "prs.hold", run: () => hold({ pull: r.pull!, title: r.title }) });
  if (r.url) out.push({ does: "github", label: "prs.github", run: () => window.open(r.url, "_blank", "noopener") });
  out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(prsAddress({}, { work: idOf(r) })) });
  return out;
}

const names: Record<PrGroup, Key> = {
  yours: "prs.yours",
  others: "prs.others",
  bots: "prs.others",
  working: "prs.working",
  merged: "prs.merged",
  closed: "prs.closed",
};

// usePrsBeside is the page of the pull requests as the one a work opens beside: J and K go through all of it as it is
// seen, or only through those that wait for the user while they go through them.
export function usePrsBeside(all: Prs | undefined, { id, reviewing, project, address }: Around): Beside {
  const data = useShown(all, address, project, id);
  const filter = filterOf(address);
  const placeOf = (r: PrRow, group: PrGroup): Place => ({
    id: idOf(r),
    alias: aliasOf(r),
    title: r.title,
    project: r.project,
    standing: standingOfRow(r),
    where: t(names[group]),
    actions: () => actionsOfRow(r),
  });
  const of = (group: PrGroup) => (data?.[group] ?? []).map((r) => placeOf(r, group));
  const list = groups.flatMap((g) => (g === "bots" && !data?.unfolded ? [] : of(g)));
  const review = of("yours");
  return {
    page: "pulls",
    known: !!data,
    at: list.find((p) => p.id === id || p.alias === id),
    list: reviewing ? review : list,
    review,
    address: (p, reviewing) => prsAddress(filter, { work: p.id, review: reviewing }),
    closed: prsAddress(filter),
    seen: '[data-prs] [aria-current="true"]',
  };
}
