import { useMemo, useSyncExternalStore } from "react";
import { api } from "~/data/api";
import { aliasOf, filterOf, groups, idOf, isRow, ofProject, olderPath, prsAddress, type PrGroup, type PrRow, type Prs } from "~/data/prs";
import { t, type Key } from "~/i18n";
import { copyAddress, type Action } from "./boardActions";
import type { Around, Beside, Place } from "./beside";
import { hold, landFrom } from "./land";
import { pullStanding, type Standing } from "./StateIcon";

// What the page of the pull requests has besides its answer: the days before it brought, and what is unfolded.
interface View {
  // from is the last merged one of the page, after which the older ones come; those of another are not of this list.
  from: string;
  older: PrRow[];
  more?: boolean;
  state: "" | "loading" | "failed";
  bots: boolean;
  filtering: boolean;
}

const none: View = { from: "", older: [], state: "", bots: false, filtering: false };
let view = none;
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
export const forgetView = () => set(none);

const keyOf = (data: Prs, address: string, project: string) => {
  const last = data.merged.at(-1)?.pull;
  return last ? olderPath(address, project, last) : "";
};

// loadOlder brings the page of merged ones before the last there is.
export async function loadOlder(data: Prs, address: string, project: string) {
  const from = keyOf(data, address, project);
  const same = view.from === from;
  if (!from || (same && (view.state === "loading" || view.more === false))) return;
  const older = same ? view.older : [];
  set({ from, older, state: "loading", more: same ? view.more : undefined });
  try {
    const next = await api<{ merged: PrRow[]; more?: boolean }>(older.length ? olderPath(address, project, older.at(-1)!.pull!) : from);
    if (view.from !== from) return;
    const has = new Set(older.map((r) => r.pull));
    set({ older: [...older, ...next.merged.filter((r) => !has.has(r.pull))], more: !!next.more, state: "" });
  } catch {
    if (view.from === from) set({ state: "failed" });
  }
}

export interface Shown extends Prs {
  // older says there are merged ones before those shown.
  before: boolean;
  bringing: View["state"];
  unfolded: boolean;
}

// useShown is the page as it is seen: of the project of the bar, with the days before it brought. id is the open work.
export function useShown(all: Prs | undefined, address: string, project: string, id: string): Shown | undefined {
  const { from, older, more, state, bots } = useView();
  return useMemo(() => {
    if (!all) return undefined;
    const data = ofProject(all, project);
    const same = from === keyOf(all, address, project);
    const has = new Set(data.merged.map((r) => r.pull));
    return {
      ...data,
      merged: same ? [...data.merged, ...older.filter((r) => !has.has(r.pull))] : data.merged,
      before: same && more !== undefined ? more : !!all.more,
      bringing: same ? state : "",
      unfolded: bots || data.bots.some((r) => isRow(r, id)),
    };
  }, [all, address, project, id, from, older, more, state, bots]);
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
