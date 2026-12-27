import type { Change } from "./live";
import type { FrameData } from "./frame";
import type { AlertFix, Guard, GuardKind, Schedule, When } from "./work";
import { onOne } from "~/work/schedules";

// What kamar does on its own, as GET /auto answers it. internal/api/auto.go says what each field is.
export interface Auto {
  today: string;
  turns: string;
  week: AutoDay[];
  schedules: AutoSchedule[];
  guards: AutoGuard[];
  options: AutoOptions;
}

export interface AutoOptions {
  repos: { repo: string; project?: string }[];
  machines: string[];
  trackers: string[];
  kinds: { kind: GuardKind; start: AutoGuard["start"]; cap?: number; days?: number }[];
}

export interface Moment {
  at: string;
  // day and hour are those of kamar's zone, as 2026-01-31 and 09:00.
  day: string;
  hour: string;
}

export interface AutoDay {
  day: string;
  due: AutoDue[];
}

export interface AutoDue extends Moment {
  schedule: string;
  every?: string;
  run?: AutoRun;
}

export type Bar = "good" | "nothing" | "flaky" | "going" | "bad";
export type How =
  | "report"
  | "pull"
  | "done"
  | "told"
  | "unchanged"
  | "overlap"
  | "billing"
  | "cancelled"
  | "closed"
  | "removed"
  | "capped"
  | "flaky"
  | "running"
  | "queued"
  | "asks"
  | "question"
  | "waiting"
  | "failed"
  | "unmade";

export interface AutoRun extends Moment {
  key: string;
  bar: Bar;
  how: How;
  says?: string;
  why?: string;
  merged?: boolean;
  hand?: boolean;
  repo?: string;
  subject?: string;
  errors?: number;
  task?: string;
  pull?: string;
  url?: string;
}

export interface AutoSchedule {
  id: string;
  name: string;
  repo: string;
  project?: string;
  text: string;
  when: When;
  start: "auto" | "ask";
  machine?: string;
  report?: boolean;
  on: boolean;
  next?: Moment;
  busy?: { task: string; how: "running" | "queued" | "asks" };
  runs: AutoRun[];
}

export interface AutoGuard {
  id: string;
  name: string;
  kind: GuardKind;
  repos: string[];
  projects: string[];
  start: "auto" | "ask" | "notify";
  cap?: number;
  machine?: string;
  on: boolean;
  source?: string;
  days?: number;
  // source is the repository whose key it lacks, when it is known.
  stopped?: { key: string; fix: AlertFix; why: string; times: number; since: Moment; source?: string };
  problem?: string;
  runs: AutoRun[];
  waiting?: AutoRun[];
}

// AutoItem is a scheduled task or a guard, by what tells them apart.
export type AutoItem = { is: "schedule"; of: AutoSchedule } | { is: "watch"; of: AutoGuard };

// What is open goes by schedule:<id> or watch:<id>: guard:<n> is a time one went off, in the history.
// new is one that is not there yet, before it is said which of the two it is, and then schedule:new or watch:new.
export const isAuto = (id: string) => /^(schedule|watch):|^new$/.test(id);
export const isNew = (id: string) => /^((schedule|watch):)?new$/.test(id);
export const idOf = ({ is, of }: AutoItem) => `${is}:${of.id}`;

export const itemsOf = (data: Auto): AutoItem[] => [...data.schedules.map((of): AutoItem => ({ is: "schedule", of })), ...data.guards.map((of): AutoItem => ({ is: "watch", of }))];

// ofProject is the page with only what is of a project, or all of it without one. A guard of every repository is of all.
export function ofProject(data: Auto, project: string): Auto {
  if (!project) return data;
  const schedules = data.schedules.filter((s) => s.project === project);
  const mine = new Set(schedules.map((s) => s.id));
  return {
    ...data,
    schedules,
    guards: data.guards.filter((g) => !g.repos.length || g.projects.includes(project)),
    week: data.week.map((d) => ({ ...d, due: d.due.filter((e) => mine.has(e.schedule)) })),
  };
}

// autoAddress is the page with something open beside it; of is what a work was opened from, where closing it goes back.
export function autoAddress({ work, of }: { work?: string; of?: string } = {}) {
  const all = new URLSearchParams(Object.entries({ work, of }).filter(([, v]) => v) as [string, string][]);
  const text = all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":");
  return "/schedules" + (text && "?" + text);
}

// workFrom opens a work from what is open on the page, or from what the one open was opened from.
export function workFrom(work: string, search: string) {
  const all = new URLSearchParams(search);
  const now = all.get("work") || "";
  return autoAddress({ work, of: isAuto(now) ? now : all.get("of") || undefined });
}

// autoMoved is where the addresses of before open: those of the two pages, of one of each and of a new one.
export function autoMoved(address: string): string | undefined {
  const [, page, search = ""] = /^\/(schedules|guards)(?:\?(.*))?$/.exec(address) || [];
  if (!page) return undefined;
  const id = new URLSearchParams(search).get("open");
  if (id) return autoAddress({ work: (page === "schedules" ? "schedule:" : "watch:") + id });
  return page === "guards" ? autoAddress() : undefined;
}

// onAuto changes one wherever it shows, or takes it out when to gives nothing.
export function onAuto(item: AutoItem, to: (x: AutoItem["of"]) => AutoItem["of"] | undefined): Change {
  const list = item.is === "schedule" ? "schedules" : "guards";
  const { id } = item.of;
  const before = onOne<Schedule | Guard>(`/${list}`, id, (x) => {
    const next = to(item.of);
    return next && { ...x, name: next.name, on: next.on };
  });
  return (path, data) => {
    if (path === "/auto") {
      const all = data as Auto;
      const next = { ...all, [list]: (all[list] as AutoItem["of"][]).flatMap((x) => (x.id === id ? (to(x) ?? []) : x)) } as Auto;
      const off = !next.schedules.some((s) => s.id === id && s.on);
      return item.is === "schedule" && off ? { ...next, week: all.week.map((d) => ({ ...d, due: d.due.filter((e) => e.schedule !== id) })) } : next;
    }
    if (path === "/frame" && item.is === "watch" && item.of.stopped && !(to(item.of) as AutoGuard | undefined)?.stopped) {
      const frame = data as FrameData;
      return { ...frame, stopped: Math.max(0, (frame.stopped || 0) - 1) };
    }
    return before(path, data);
  };
}
