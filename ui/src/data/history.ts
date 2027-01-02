import type { ShelfKept, TaskState } from "./work";
import type { BoardCard } from "./board";
import { pullWork } from "./whole";
import { workdayOf } from "./workday";

// The history as GET /history answers it. internal/api/history.go says what each field is.
export interface History {
  // recent are the last two weeks, the oldest first and today the last, and counts the numbers of the filters in them, with
  // how much is left to do once deployed where nothing waits for a release. The days before others come without them.
  recent?: HistoryHead[];
  counts?: Record<Exclude<Kind, "merged" | "done">, number> & { after_deploy?: number };
  // pulls is how many pull requests kamar keeps, of any day and those open.
  pulls?: number;
  days: HistoryDay[];
  next?: string;
  releases?: HistoryRelease[];
}

export interface HistoryHead {
  day: string;
  works: number;
  alone: number;
  failed: number;
  cost_usd?: number;
  // unpriced are the tasks whose cost is not known.
  unpriced?: number;
  // merged are its pull requests that went in, reviews those of others kamar reviewed, versions what was released, the last
  // first, and things all that happened in it.
  merged?: number;
  reports?: number;
  reviews?: number;
  versions?: string[];
  things?: number;
  worked?: number;
  additions?: number;
  deletions?: number;
  projects?: string[];
  // about is what an agent wrote the day was about, and top the title of what took the most.
  about?: string;
  top?: string;
}

// HistoryCalendar are the days with something from one to another. first is the day of the first thing in the history.
export interface HistoryCalendar {
  first: string;
  days: HistoryHead[];
}

// HistoryDay is a day with its rows. text is what an agent wrote of it, and asks says that the user can ask for it.
export interface HistoryDay extends HistoryHead {
  rows: HistoryRow[];
  text?: DayText;
  asks?: boolean;
}

// DayText is a day in some sentences, with its works by what they were about: the rows of each topic go by their keys.
export interface DayText {
  summary?: string;
  topics?: { name: string; rows: string[] }[];
  writing?: boolean;
  // error is why it could not be written, and why what kept every agent from running, when it was that.
  error?: string;
  why?: "plan" | "claude";
}

export type Kind = "production" | "to_release" | "merged" | "failed" | "report" | "cancelled" | "done";

export interface HistoryRow extends BoardCard {
  key: string;
  type: "work" | "pull" | "bots" | "page" | "release" | "review" | "flaky" | "guard" | "brain";
  kind?: Kind;
  at: string;
  // day is the one it ended in for kamar. It comes only with what waits for a release: any other row comes under its day,
  // which the page gives it.
  day?: string;
  state?: TaskState;
  why?: string;
  // again is when the pull request of the same work, asked for again, went in.
  again?: string;
  alone?: boolean;
  rounds?: number;
  additions?: number;
  deletions?: number;
  worked?: number;
  cost_usd?: number;
  pull?: string;
  url?: string;
  author?: string;
  // mine says the user opened it, or one of kamar's.
  mine?: boolean;
  bot?: boolean;
  pulls?: HistoryRow[];
  // page is the one it is, or the one a report published.
  page?: string;
  version?: number;
  changes?: number;
  // guard is the one that went off, outcome what it did and detail what failed.
  guard?: string;
  outcome?: string;
  detail?: string;
  // verdict and findings are what the review of a pull request said of it.
  verdict?: "merge" | "change" | "close";
  findings?: number;
  // short is the title an agent gave it as it wrote of its day, and schedule the scheduled task it is of.
  short?: string;
  schedule?: string;
  image?: { url: string };
  undone?: boolean;
  shelves?: ShelfKept[];
  held?: string;
}

export interface HistoryRelease {
  repo: string;
  project: string;
  // after is empty in a repository without releases, and since missing when nothing waits and there is only something to do.
  after: string;
  after_at?: string;
  since?: string;
  todo: { item: string; what: string }[];
  rows: HistoryRow[];
}

export const filters = ["production", "to_release", "failed", "report", "cancelled"] as const;
type Name = (typeof filters)[number];

// Filter lives in the address, with the day chosen and what is open. "all" looks through the days with nothing left out.
export interface Filter {
  filter?: Name | "all";
  q?: string;
  repo?: string;
}

const queryOf = (address: string) => new URLSearchParams(address.split("?")[1] ?? "");

export function filterOf(address: string): Filter {
  const all = queryOf(address);
  // All the pull requests have a filter of their own.
  if (all.has("pulls")) return {};
  const [name, q, repo] = [all.get("filter") as Name, all.get("q"), all.get("repo")];
  return { ...((filters.includes(name) || all.get("filter") === "all") && { filter: name }), ...(q && { q }), ...(repo && { repo }) };
}

// dayOf is the day an address chooses. The page of the brain links to what it did in a night with the date, and the history
// has it in its day: its key says when it was.
export function dayOf(address: string) {
  const all = queryOf(address);
  const day = all.get("day") || "";
  const at = Date.parse(/^brain:(.+)$/.exec(all.get("work") || "")?.[1] ?? "");
  return day && !all.has("on") && !Number.isNaN(at) ? workdayOf(at) : day;
}
export const openDayOf = (address: string) => queryOf(address).get("on") || "";

interface More {
  day?: string;
  work?: string;
  // on is the day of what is open, when only that finds it and it is not the one the address chooses.
  on?: string;
  // of is the release something was opened from, where closing it goes back.
  of?: string;
}

export function historyAddress(filter: Filter = {}, { day, work, on, of }: More = {}) {
  const all = new URLSearchParams(Object.entries({ ...filter, day, work, on, of }).filter(([, v]) => v) as [string, string][]);
  const text = all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":").replaceAll("%40", "@");
  return "/tasks" + (text && "?" + text);
}

export function historyPath(address: string, project: string, before = "") {
  const filter = filterOf(address);
  const all = new URLSearchParams({ ...filter, ...(filter.filter === "to_release" && { by: "repo" }), ...(project && { project }), ...(before && { before }) }).toString();
  return "/history" + (all && "?" + all);
}

// dayPath asks for one day alone, whole.
export const dayPath = (project: string, day: string) => "/history?" + new URLSearchParams({ ...(project && { project }), day }).toString();

export const calendarPath = (from: string, to: string, project: string) => "/history/calendar?" + new URLSearchParams({ from, to, ...(project && { project }) }).toString();

// What opens and is no work goes by its key, such as page:1a2b or release:acme/shop@v1.
export const isThing = (id: string) => /^(page|release|guard|brain):/.test(id);
export const releaseId = (repo: string, name: string) => `release:${repo}@${name}`;

export function releaseOf(id: string) {
  const [, repo = "", name = ""] = /^release:([^@]+)@(.+)$/.exec(id) ?? [];
  return { repo, name };
}

// idOf is what a row opens; the one of the robots' pull requests opens none, as it unfolds.
export function idOf(r: HistoryRow): string | undefined {
  if (r.type === "bots") return undefined;
  if (r.type === "work") return r.task;
  return r.type === "pull" || r.type === "review" ? pullWork(r.pull!) : r.key;
}

export const aliasOf = (r: HistoryRow) => (r.type === "work" && r.pull ? pullWork(r.pull) : undefined);
export const isRow = (r: HistoryRow, id: string) => !!id && (idOf(r) === id || aliasOf(r) === id);

// nameOf is what a row goes by: the title an agent gave it, that of its scheduled task or its own.
export const nameOf = (r: HistoryRow) => r.short || r.schedule || r.title;

const inHistory: TaskState[] = ["done", "failed", "not_done", "needs_human", "cancelled"];

// withTasks is the history once a change is made to these tasks: one deleted, or that goes on, is no longer in it.
export function withTasks(data: History, ids: string[], to: (id: string) => TaskState | undefined): History {
  const gone = new Set(ids.filter((id) => !inHistory.includes(to(id)!)));
  const left = <T extends { rows: HistoryRow[]; todo?: unknown[] }>(all: T[]) =>
    all.map((d) => ({ ...d, rows: d.rows.filter((r) => r.type !== "work" || !gone.has(r.task!)) })).filter((d) => d.rows.length || d.todo?.length);
  if (!gone.size) return data;
  return { ...data, days: left(data.days), releases: data.releases && left(data.releases) };
}
