import { askOf, brainAddress, brainHome } from "./brainPage";
import type { Activity } from "~/components/work/PullActivity";
import { loaded, peek } from "./api";
import { workFrom } from "./auto";
import { goesIn, type Board, type BoardWait } from "./board";
import type { FrameData } from "./frame";
import { dayOf, filterOf, historyAddress } from "./history";
import type { Change } from "./live";
import { performanceAddress, viewOf } from "./performance";
import type { AutoMerge, TaskLine, TaskState, WaitsTurn } from "./work";
import { inboxHome, pullWork, workAddress, type Work } from "./whole";

// All the pull requests kamar keeps, as GET /prs answers them. internal/api/prs.go says what each field is.
export interface Prs {
  today: string;
  // counts are how many of each state pass the filter, whatever state is asked for.
  counts: Record<PrState, number>;
  open: PrRow[];
  // days are whole, the latest first, and more says there are others before them.
  days: { day: string; rows: PrRow[] }[];
  more?: boolean;
  repos: string[];
  authors: string[];
}

export const prStates = ["open", "merged", "closed"] as const;
export type PrState = (typeof prStates)[number];

export type Stayed = "moved" | "checks" | "stale" | "conflicts" | "review" | "behind" | "blocked";

export interface PrRow {
  pull: string;
  number: number;
  task?: string;
  title: string;
  // short is the title an agent gave it as it wrote of its day.
  short?: string;
  repo: string;
  project?: string;
  author?: string;
  url?: string;
  state?: "open" | "draft" | "merged" | "closed";
  head_sha?: string;
  additions: number;
  deletions: number;
  risk?: "high" | "medium" | "low";
  rounds?: number;
  worked?: number;
  cost_usd?: number;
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
  // counts says it waits for the user, unless it goes in on its own.
  counts?: boolean;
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

// idOf is the work a row opens, its task's or the pull request as owner/name/number, and aliasOf the other name it has.
export const idOf = (r: PrRow) => r.task || pullWork(r.pull);
export const aliasOf = (r: PrRow) => (r.task ? pullWork(r.pull) : undefined);
export const isRow = (r: PrRow, id: string) => !!id && (idOf(r) === id || aliasOf(r) === id);

// PrFilter lives in the address, with what is open. With no state it has them all.
export interface PrFilter {
  state?: PrState;
  q?: string;
  project?: string;
  repo?: string;
  author?: string;
}

const kinds = ["q", "project", "repo", "author"] as const;
export const isPrsNarrowed = (filter: PrFilter) => kinds.some((k) => filter[k]);

// prsOf is the filter of an address that shows all the pull requests, and nothing for any other.
export function prsOf(address: string): PrFilter | undefined {
  const all = new URLSearchParams(address.split("?")[1] ?? "");
  const shows = all.get("pulls");
  if (!shows) return undefined;
  const state = prStates.find((x) => x === shows);
  return { ...(state && { state }), ...Object.fromEntries(kinds.flatMap((k) => (all.get(k) ? [[k, all.get(k)!]] : []))) };
}

// prsPath asks for them, with at least so many of those that merged or closed.
export function prsPath({ project: of, ...filter }: PrFilter, project: string, rows?: number) {
  const all = new URLSearchParams({ ...filter, ...((project || of) && { project: project || of }), ...(rows && { rows: String(rows) }) }).toString();
  return "/prs" + (all && "?" + all);
}

// prsAddress is the list with a filter, or with a work open beside it.
export function prsAddress({ state, ...filter }: PrFilter = {}, { work, tab }: { work?: string; tab?: string } = {}) {
  const all = new URLSearchParams({ pulls: state ?? "all" });
  for (const [k, v] of Object.entries({ ...filter, work, tab })) if (v) all.set(k, v);
  return "/tasks?" + all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":");
}

// workHere opens a work beside the page the user is at.
export function workHere(id: string) {
  if (location.pathname === inboxHome) return workAddress(id, "waiting");
  const pulls = location.pathname === "/tasks" && prsOf(location.search);
  if (pulls) return prsAddress(pulls, { work: id });
  if (location.pathname === "/tasks") return historyAddress(filterOf(location.search), { day: dayOf(location.search), work: id });
  if (location.pathname === "/schedules") return workFrom(id, location.search);
  if (location.pathname === "/settings/performance") return performanceAddress(viewOf(location.search), id);
  if (location.pathname === brainHome) return brainAddress(askOf(location.search), { work: id, of: new URLSearchParams(location.search).getAll("of") });
  return workAddress(id);
}

// changed is the list with one of its rows as it is now. One that opens, merges or closes goes where it is then, as long as
// the list has those.
function changed(path: string, data: Prs, is: (r: PrRow) => boolean, to: (r: PrRow) => PrRow): Prs {
  const was = data.open.find(is) ?? data.days.flatMap((d) => d.rows).find(is);
  if (!was) return data;
  const row = to(was);
  const [from, now] = [stateOf(was), stateOf(row)];
  const put = (rows: PrRow[]) => rows.map((r) => (is(r) ? row : r));
  if (from === now) return { ...data, open: put(data.open), days: data.days.map((d) => (d.rows.some(is) ? { ...d, rows: put(d.rows) } : d)) };
  const without = (rows: PrRow[]) => rows.filter((r) => !is(r));
  const next: Prs = {
    ...data,
    counts: { ...data.counts, [from]: Math.max(0, data.counts[from] - 1), [now]: data.counts[now] + 1 },
    open: without(data.open),
    days: data.days.map((d) => ({ ...d, rows: without(d.rows) })).filter((d) => d.rows.length),
  };
  const asked = new URLSearchParams(path.split("?")[1] ?? "").get("state");
  if (asked && asked !== now) return next;
  if (now === "open") return { ...next, open: [row, ...next.open] };
  const [first, ...rest] = next.days;
  return { ...next, days: first?.day === data.today ? [{ ...first, rows: [row, ...first.rows] }, ...rest] : [{ day: data.today, rows: [row] }, ...next.days] };
}

const stateOf = (r: PrRow): PrState => (r.state === "merged" || r.state === "closed" ? r.state : "open");

// What the user does to a pull request, as it is seen before GitHub has it.
export type Did = "merged" | "waits" | "held" | "closed" | "reopened" | "undoing";

const goesOn = (state?: TaskState | "stopping") => !!state && ["running", "stopping", "queued", "waiting"].includes(state);

// countOf says whether a pull request waits for the user now, and whether it would once it is open and nobody merges it on
// its own, by whatever the app has of it: its line, itself open or its card.
function countOf(pull: string): { now: boolean; back: boolean } {
  for (const data of loaded<Prs>("/prs")) {
    const row = [...data.open, ...data.days.flatMap((d) => d.rows)].find((r) => r.pull === pull);
    // One that is over does not say whether it waited.
    if (row && stateOf(row) === "open") return { now: !!row.counts && !row.auto && !goesOn(row.task_state), back: !!row.counts };
    if (row) return { now: false, back: !!(row.task || row.mine || row.reverts) || !(row.robot || row.draft) };
  }
  const work = loaded<Work>("/work/").find((w) => w.pull?.pull === pull);
  if (work) {
    const at = goesOn(work.task?.state);
    return { now: !!work.counts && !work.auto && !at && (work.pull!.state === "open" || work.pull!.state === "draft"), back: !!work.counts && !at };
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
    if (path.split("?")[0] === "/prs") return changed(path, data as Prs, is, (r) => ({ ...r, undoing: true }));
    const work = path.startsWith("/work/") ? (data as Work) : undefined;
    return work?.pull?.pull === pull ? { ...work, pull: { ...work.pull, undoing: true } } : data;
  };

// did changes a pull request wherever it is seen: its list, the board, what is open of it and the number of the inbox.
export function did(pull: string, what: Did): Change {
  const is = (r: PrRow) => r.pull === pull;
  if (what === "undoing") return undoing(pull, is);
  const { now, back } = countOf(pull);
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
  const waits = what === "reopened" ? (board ? waited : back) : board ? !!card && left(card).some((w) => !goesIn(w)) : what === "held" && back;
  const state = what === "merged" ? "merged" : what === "closed" ? "closed" : "open";
  return (path, data) => {
    const page = path.split("?")[0];
    if (page === "/prs")
      return changed(path, data as Prs, is, (r) => {
        const at = new Date().toISOString();
        if (what === "merged") return { ...r, state, ...over, at, alone: false };
        if (what === "closed") return { ...r, state, ...over, at, draft: r.state === "draft" };
        if (what === "waits") return { ...r, ...unasked, auto: "user" };
        return { ...r, ...unasked, draft: undefined, counts: back, state: what !== "reopened" ? r.state : r.draft ? "draft" : "open" };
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
      return { ...frame, waiting: Math.max(0, frame.waiting + Number(waits) - Number(waited)) };
    }
    if (page.endsWith("/activity") && page === `/pulls/${pullWork(pull)}/activity`) {
      const a = data as Activity;
      return a.state ? { ...a, state: { ...a.state, state: state === "merged" ? "closed" : state, merged: state === "merged" } } : a;
    }
    return data;
  };
}

// withTasks is the list once a change is made to these tasks.
export function withTasks(path: string, data: Prs, ids: string[], to: (t: TaskLine) => TaskLine | undefined): Prs {
  let next = data;
  for (const id of ids)
    next = changed(
      path,
      next,
      (r) => r.task === id,
      (r) => {
        const state: TaskState = r.task_state ?? (r.stopped === "cancelled" ? "cancelled" : r.stopped ? "needs_human" : "done");
        const now = to({ id, state, repo: r.repo, task: r.title, created: "" });
        if (stateOf(r) !== "open" || !now) return r;
        if (now.state === "queued" || now.state === "stopping" || now.state === "running") return { ...r, task_state: now.state, stopped: undefined, auto: undefined };
        return now.state === "cancelled" && state !== "cancelled" ? { ...r, stopped: "cancelled", task_state: undefined } : r;
      },
    );
  return next;
}
