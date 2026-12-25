import { aliasOf, idOf, type HistoryRow } from "~/data/history";
import { mondayOf, performanceAddress, viewOf, weekFrom, type Performance } from "~/data/performance";
import { t } from "~/i18n";
import { navigate, query } from "~/router";
import type { Around, Beside, Place } from "./beside";
import { isPlace } from "./beside";
import { actionsOfRow, standingOfKind } from "./historyView";

// goTo shows a week, with the repository and what is open as they are.
export function goTo(data: Performance, week: string) {
  navigate(performanceAddress({ ...viewOf(location.search), week: week === data.now ? undefined : week }, query("work")), true);
}

// step goes some weeks from the one asked for, which may not have come yet.
export function step(data: Performance, weeks: number) {
  const next = weekFrom(askedWeek(data, location.search), weeks);
  if (next <= data.now) goTo(data, next);
}

// askedWeek is the Monday of the week of the address, which may have any of its days, and today's for one still to come.
export function askedWeek(data: Performance, address: string) {
  const monday = mondayOf(viewOf(address).week ?? data.now);
  return monday && monday < data.now ? monday : data.now;
}

export function pickRepo(repo?: string) {
  navigate(performanceAddress({ ...viewOf(location.search), repo }, query("work")));
}

// actionsOfTop are what the menu of a costliest work has. Deleting one is for the history, which has it whatever it cost.
export const actionsOfTop = (r: HistoryRow) => actionsOfRow(r).filter((a) => a.does !== "delete");

// usePerformanceBeside is the page as the one something opens beside: J and K go through the works that cost the most.
export function usePerformanceBeside(data: Performance | undefined, { id, address }: Around): Beside {
  const list = (data?.top ?? []).map((r): Place => ({
    id: idOf(r)!,
    alias: aliasOf(r),
    title: r.title,
    project: r.project,
    standing: r.kind && standingOfKind(r.kind),
    where: t("perf.where"),
    actions: () => actionsOfTop(r),
    row: r,
  }));
  const view = viewOf(address);
  return {
    page: "performance",
    known: !!data,
    at: list.find((p) => isPlace(p, id)),
    list,
    review: [],
    address: (p) => performanceAddress(view, p.id),
    closed: performanceAddress(view),
    seen: '[data-performance] [data-row][aria-current="true"]',
  };
}
