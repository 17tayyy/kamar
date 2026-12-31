import { useEffect } from "react";
import { answers } from "~/data/api";
import { aliasOf, idOf, type HistoryRow } from "~/data/history";
import {
  followed,
  fromOf,
  isAgent,
  mondayOf,
  performanceAddress,
  performancePath,
  viewOf,
  weekFrom,
  type AgentName,
  type AgentWork,
  type Performance,
  type SlowName,
  type View,
} from "~/data/performance";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { navigate, query, useAddress } from "~/router";
import type { Around, Beside, Place } from "./beside";
import { isPlace } from "./beside";
import { actionsOfRow } from "./historyView";
import { pullStanding, standingOfKind } from "./StateIcon";

// go changes some of what the address says of the page, and leaves open what is.
const go = (view: View, replace?: boolean) => navigate(performanceAddress({ ...viewOf(location.search), ...view }, query("work"), fromOf(location.search)), replace);

// goTo shows a week, with the repository and what is open as they are.
export const goTo = (data: Performance, week: string) => go({ week: week === data.now ? undefined : week }, true);

// unfold shows the works of a row of what slows kamar down, in the place of those of any other; with none, it folds it.
export const unfold = (slow?: SlowName) => go({ slow }, true);

// unfoldAgent shows what an agent did, in the place of any other; with none, it folds it.
export const unfoldAgent = (agent?: AgentName) => go({ agent }, true);

// useSlowGone takes the unfolded rows off the address once kamar answers that there is none, and not while the page still has
// what was there before.
export function useSlowGone(data: Performance) {
  const address = useAddress();
  const project = useStored(projectKey);
  const { slow, agent } = viewOf(address);
  const known = answers(performancePath(address, project), data);
  const gone = known && !!slow && !data.slow?.some((r) => r.row === slow);
  const agentGone = known && !!agent && !data.agents?.some((a) => a.agent === agent);
  useEffect(() => {
    if (gone || agentGone) go({ ...(gone && { slow: undefined }), ...(agentGone && { agent: undefined }) }, true);
  }, [gone, agentGone]);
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

export const pickRepo = (repo?: string) => go({ repo });

// actionsOfTop are what the menu of a work of the page has. Deleting one is for the history, which has it whatever it cost.
export const actionsOfTop = (r: HistoryRow) => actionsOfRow(r).filter((a) => a.does !== "delete");

// standingOf is how a row of the page stands: by how it ended or, for one of the open pull requests, by whose it is.
export const standingOf = (w: AgentWork) => (w.kind ? standingOfKind(w.kind) : w.brief && pullStanding({ state: "open", task: w.task, own: w.mine }));

// usePerformanceBeside is the page as the one something opens beside: J and K go through the list it was opened from, all of
// it, also what the page has yet to show.
export function usePerformanceBeside(data: Performance | undefined, { id, address }: Around): Beside {
  const { from, rows } = data ? followed(data, address) : { from: undefined, rows: [] };
  const list = rows.map((r): Place => ({
    id: idOf(r)!,
    alias: aliasOf(r),
    title: r.title,
    project: r.project,
    standing: standingOf(r),
    where: t(!from ? "perf.where" : isAgent(from) ? `perf.agent.${from}` : `perf.slow.where.${from}`),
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
    address: (p) => performanceAddress(view, p.id, from),
    closed: performanceAddress(view),
    seen: '[data-performance] [data-row][aria-current="true"]',
  };
}
