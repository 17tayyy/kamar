import { askOf, brainAddress, brainHome } from "./brainPage";
import type { Activity } from "~/components/work/PullActivity";
import { loaded, peek } from "./api";
import { workFrom } from "./auto";
import { goesIn, type Board, type BoardWait } from "./board";
import type { FrameData } from "./frame";
import { dayOf, filterOf as historyFilter, historyAddress } from "./history";
import type { Change } from "./live";
import { performanceAddress, viewOf } from "./performance";
import type { AutoMerge, TaskLine, TaskState, WaitsTurn } from "./work";
import { inboxHome, pullWork, workAddress, type Work } from "./whole";

// The page of the pull requests of the new app, as GET /prs answers it whole. internal/api/prs.go says what each field is.
export interface Prs {
  yours: PrRow[];
  others: PrRow[];
  bots: PrRow[];
  working: PrRow[];
  merged: PrRow[];
  recent: number;
  more?: boolean;
  // closed are the last ones closed without merging, and closed_all how many there are.
  closed?: PrRow[];
  closed_all?: number;
  repos: string[];
  authors: string[];
}

export type Stayed = "moved" | "checks" | "stale" | "conflicts" | "review" | "behind" | "blocked";

export interface PrRow {
  pull?: string;
  number?: number;
  task?: string;
  title: string;
  repo: string;
  project?: string;
  author?: string;
  url?: string;
  state?: "open" | "draft" | "merged" | "closed";
  head_sha?: string;
  additions: number;
  deletions: number;
  risk?: "high" | "medium" | "low";
  overlaps?: number[];
  summary?: string;
  misses?: AutoMerge["missing"][number];
  checks?: { passed: number; of: number };
  red?: boolean;
  pending?: boolean;
  auto?: "user" | "kamar";
  // stayed is why one to merge once its checks passed did not go in, and marked says it still does on its own once it can.
  stayed?: Stayed;
  marked?: boolean;
  // waits_turn says it waits for its turn to catch up with its base, with nothing for the user to do.
  waits_turn?: WaitsTurn;
  // draft says a closed one was a draft, as it is again once it is reopened.
  draft?: boolean;
  mine?: boolean;
  robot?: boolean;
  stopped?: "failed" | "cancelled";
  why?: string;
  task_state?: "running" | "stopping" | "queued" | "waiting";
  phase?: TaskLine["phase"];
  round?: number;
  alone?: boolean;
  ships?: "production" | "pending";
  reverts?: number;
  reverted_by?: number;
  // undoing says kamar is making the pull request that undoes it, as the user has just asked.
  undoing?: boolean;
  at?: string;
}

// The groups in the order they are seen.
export const groups = ["yours", "others", "bots", "working", "merged", "closed"] as const;
export type PrGroup = (typeof groups)[number];

// idOf is the work a row opens, its task's or the pull request as owner/name/number, and aliasOf the other name it has.
export const idOf = (r: PrRow) => r.task || pullWork(r.pull!);
export const aliasOf = (r: PrRow) => (r.task && r.pull ? pullWork(r.pull) : undefined);
export const isRow = (r: PrRow, id: string) => !!id && (idOf(r) === id || aliasOf(r) === id);

// The filter lives in the address, so that Back and a link keep it.
export const filterKeys = ["q", "repo", "author", "closed"] as const;
export type Filter = Partial<Record<(typeof filterKeys)[number], string>>;

export function filterOf(address: string): Filter {
  const all = new URLSearchParams(address.split("?")[1] ?? "");
  return Object.fromEntries(filterKeys.flatMap((k) => (all.get(k) ? [[k, all.get(k)!]] : [])));
}

const asked = (filter: Filter, project: string, more: Record<string, string> = {}) => {
  const all = new URLSearchParams({ ...filter, ...(project && { project }), ...more }).toString();
  return all && "?" + all;
};

// MergedPage are merged ones of the days before those of the page.
export type MergedPage = Pick<Prs, "merged" | "more">;

export const prsPath = (address: string, project: string) => "/prs" + asked(filterOf(address), project);
export function olderPath(address: string, project: string, before: string) {
  const { closed: _, ...filter } = filterOf(address);
  return "/prs/merged" + asked(filter, project, { before });
}

// prsAddress is the page with a filter, or with a work open beside it.
export function prsAddress(filter: Filter, more: { work?: string; review?: boolean; tab?: string } = {}) {
  const all = new URLSearchParams(Object.entries(filter).filter(([, v]) => v) as [string, string][]);
  if (more.work) all.set("work", more.work);
  if (more.review) all.set("review", "1");
  if (more.tab) all.set("tab", more.tab);
  const text = all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":");
  return "/pulls" + (text && "?" + text);
}

// moreClosed is the page with one more page of the closed ones.
export const moreClosed = (filter: Filter, work?: string) => prsAddress({ ...filter, closed: String(Number(filter.closed) + 1) }, { work });

// workHere opens a work beside the page the user is at.
export function workHere(id: string) {
  if (location.pathname === inboxHome) return workAddress(id, "waiting");
  if (location.pathname === "/tasks") return historyAddress(historyFilter(location.search), { day: dayOf(location.search), work: id });
  if (location.pathname === "/schedules") return workFrom(id, location.search);
  if (location.pathname === "/settings/performance") return performanceAddress(viewOf(location.search), id);
  if (location.pathname === brainHome) return brainAddress(askOf(location.search), { work: id, of: new URLSearchParams(location.search).getAll("of") });
  return location.pathname === "/pulls" ? prsAddress(filterOf(location.search), { work: id }) : workAddress(id);
}

// ofProject is the page with only what is of a project, or all of it without one.
export function ofProject(data: Prs, project: string): Prs {
  if (!project) return data;
  const next = { ...data };
  for (const g of groups) if (next[g]) next[g] = next[g]!.filter((r) => r.project === project);
  return {
    ...next,
    recent: next.merged === data.merged ? data.recent : Math.min(data.recent, next.merged.length),
    closed_all: next.closed?.length === data.closed?.length ? data.closed_all : next.closed?.length,
  };
}

// homeOf is the group of an open pull request that nobody merges on its own.
function homeOf(r: PrRow): PrGroup {
  if (r.task_state || r.waits_turn) return "working";
  if (r.task || r.reverts || r.mine) return "yours";
  return r.robot ? "bots" : "others";
}

const without = (rows: PrRow[] | undefined, is: (r: PrRow) => boolean) => (rows?.some(is) ? rows.filter((r) => !is(r)) : rows);

// moved puts a row in another group, first or last, as what changed of it says; with no group it leaves.
function moved(data: Prs, is: (r: PrRow) => boolean, to: (r: PrRow) => { group?: PrGroup; row: PrRow; last?: boolean }): Prs {
  const from = groups.find((g) => data[g]?.some(is));
  if (!from) return data;
  const { group, row, last } = to(data[from]!.find(is)!);
  if (group === from) return { ...data, [from]: data[from]!.map((r) => (is(r) ? row : r)) };
  const next = { ...data } as Prs;
  for (const g of groups) if (next[g]) next[g] = without(next[g], is)!;
  if (from === "merged") next.recent = Math.max(0, next.recent - 1);
  if (group === "merged") next.recent++;
  if (next.closed_all !== undefined) next.closed_all += Number(group === "closed") - Number(from === "closed");
  if (!group || !next[group]) return next;
  return { ...next, [group]: last ? [...next[group]!, row] : [row, ...next[group]!] };
}

// What the user does to a pull request, as it is seen before GitHub has it.
export type Did = "merged" | "waits" | "held" | "closed" | "reopened" | "undoing";

const inBar = (r: PrRow, group?: PrGroup) => group === "yours" || (group === "others" && r.state !== "draft" && !r.draft);

// countOf says whether the bar counts a pull request now, and whether it would once it is open and nobody merges it on its
// own, by whatever the app has of it: its line, itself open or its card.
function countOf(pull: string): { now: boolean; back: boolean } {
  const is = (r: PrRow) => r.pull === pull;
  for (const data of loaded<Prs>("/prs")) {
    const group = groups.find((g) => data[g]?.some(is));
    const row = group && data[group]!.find(is)!;
    if (row) return { now: inBar(row, group), back: inBar(row, homeOf(row)) };
  }
  const work = loaded<Work>("/work/").find((w) => w.pull?.pull === pull);
  if (work) {
    const goesOn = !!work.task && ["running", "stopping", "queued", "waiting"].includes(work.task.state);
    return { now: !!work.counts && !work.auto && !goesOn && (work.pull!.state === "open" || work.pull!.state === "draft"), back: !!work.counts && !goesOn };
  }
  const card = loaded<Board>("/board").flatMap((b) => b.waiting.filter((w) => w.kind === "pull" && w.pull?.pull === pull))[0];
  return { now: !!card?.pull?.counts && !card.pull.auto, back: !!card?.pull?.counts };
}

// unasked is what one nobody is to merge on its own has of it.
const unasked = { auto: undefined, stayed: undefined, marked: undefined };
// over is what one that is merged or closed no longer has.
const over = { ...unasked, waits_turn: undefined };

// undoing marks a merged one that kamar is undoing: it stays where it is, and cannot be undone twice.
const undoing =
  (pull: string, is: (r: PrRow) => boolean): Change =>
  (path, data) => {
    if (["/prs", "/prs/merged"].includes(path.split("?")[0])) return moved(data as Prs, is, (r) => ({ group: "merged", row: { ...r, undoing: true } }));
    const work = path.startsWith("/work/") ? (data as Work) : undefined;
    return work?.pull?.pull === pull ? { ...work, pull: { ...work.pull, undoing: true } } : data;
  };

// did changes a pull request wherever it is seen: its page, the board, what is open of it and the numbers of the bar.
export function did(pull: string, what: Did): Change {
  const is = (r: PrRow) => r.pull === pull;
  if (what === "undoing") return undoing(pull, is);
  const { now, back } = countOf(pull);
  const counted = Number((what === "held" || what === "reopened") && back) - Number(now);
  const board = peek("/board").data as Board | undefined;
  const card = board?.waiting.find((w) => w.pull?.pull === pull);
  const auto = what === "waits" ? ("user" as const) : undefined;
  // left is what its card is then: a question of its task still waits once it is merged or closed.
  const left = (w: BoardWait): BoardWait[] => {
    if (what !== "merged" && what !== "closed") return [{ ...w, pull: { ...w.pull!, auto } }];
    return w.kind === "pull" ? [] : [{ ...w, pull: undefined }];
  };
  // waited and waits say whether the board counts it among what waits for the user, before and after.
  const waited = board ? !!card && !goesIn(card) : now;
  const waits = what === "reopened" ? waited : board ? !!card && left(card).some((w) => !goesIn(w)) : what === "held" && back;
  const state = what === "merged" ? "merged" : what === "closed" ? "closed" : "open";
  return (path, data) => {
    const page = path.split("?")[0];
    if (page === "/prs")
      return moved(data as Prs, is, (r) => {
        if (what === "merged") return { group: "merged", row: { ...r, state, ...over, at: new Date().toISOString(), alone: false } };
        if (what === "closed") return { group: "closed", row: { ...r, state, ...over, draft: r.state === "draft" } };
        if (what === "waits") return { group: "working", row: { ...r, ...unasked, auto: "user" }, last: true };
        const row: PrRow = { ...r, ...unasked, draft: undefined, state: what !== "reopened" ? r.state : r.draft ? "draft" : "open" };
        return { group: homeOf(row), row };
      });
    if (page.startsWith("/work/")) {
      const work = data as Work;
      if (work.pull?.pull !== pull) return data;
      if (what === "waits" || what === "held") return { ...work, ...unasked, auto: what === "waits" ? "user" : undefined };
      return { ...work, ...unasked, pull: { ...work.pull, state, ...(what !== "reopened" && { waits_turn: undefined }) } };
    }
    if (page === "/board" && what !== "reopened") {
      const b = data as Board;
      return { ...b, waiting: b.waiting.flatMap((w) => (w.pull?.pull === pull ? left(w) : [w])) };
    }
    if (page === "/frame") {
      const frame = data as FrameData;
      return { ...frame, waiting: Math.max(0, frame.waiting + Number(waits) - Number(waited)), pulls: Math.max(0, frame.pulls + counted) };
    }
    if (page.endsWith("/activity") && page === `/pulls/${pullWork(pull)}/activity`) {
      const a = data as Activity;
      return a.state ? { ...a, state: { ...a.state, state: state === "merged" ? "closed" : state, merged: state === "merged" } } : a;
    }
    return data;
  };
}

// withTasks is the page once a change is made to these tasks: one that goes on is among those kamar goes on with.
export function withTasks(data: Prs, ids: string[], to: (t: TaskLine) => TaskLine | undefined): Prs {
  let next = data;
  for (const id of ids)
    next = moved(
      next,
      (r) => r.task === id,
      (r) => {
        const state: TaskState = r.task_state ?? (r.stopped === "cancelled" ? "cancelled" : r.stopped ? "needs_human" : "done");
        const now = to({ id, state, repo: r.repo, task: r.title, created: "" });
        if (!now) return { row: r };
        if (now.state === "queued" || now.state === "stopping" || now.state === "running")
          return { group: "working", row: { ...r, task_state: now.state, stopped: undefined, auto: undefined } };
        if (now.state === "cancelled" && state !== "cancelled")
          return r.pull ? { group: "yours", row: { ...r, stopped: "cancelled", task_state: undefined }, last: true } : { row: r };
        return { group: groups.find((g) => next[g]?.includes(r)), row: r };
      },
    );
  return next;
}
