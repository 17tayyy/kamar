import type { Change } from "~/data/live";
import type { AnyRun, ScheduleRun, When } from "~/data/work";
import type { Tone } from "~/components/work/Chip";
import { locale, t, tn } from "~/i18n";

export const week = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
const dayIndex: Record<string, number> = { sun: 0, mon: 1, tue: 2, wed: 3, thu: 4, fri: 5, sat: 6 };

// dayName is a day of the week in the reader's language, long, short or in a letter.
export function dayName(day: string, style: "long" | "short" | "narrow"): string {
  return new Date(2024, 0, 7 + dayIndex[day]).toLocaleDateString(locale, { weekday: style });
}

function listOf(items: string[]): string {
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(items);
}

// whenText says when a scheduled task comes due, in the reader's language.
export function whenText(w: When): string {
  switch (w.kind) {
    case "week": {
      const days = week.filter((d) => w.days?.includes(d));
      if (days.length === 7) return t("sched.when.daily", { at: w.at || "" });
      return t("sched.when.week", { days: listOf(days.map((d) => dayName(d, "long"))), at: w.at || "" });
    }
    case "month":
      return t("sched.when.month", { day: w.day || 1, at: w.at || "" });
    case "every": {
      const n = parseInt(w.every || "", 10) || 1;
      return tn(w.every?.endsWith("d") ? "sched.when.days" : "sched.when.hours", n);
    }
  }
}

// zoneOf is a time zone the browser knows, as the settings name it; none, the browser's own, when it knows no such zone.
function zoneOf(zone?: string): string | undefined {
  try {
    if (zone) new Intl.DateTimeFormat(undefined, { timeZone: zone });
    return zone;
  } catch {
    return undefined;
  }
}

const dayOf = (d: Date, timeZone?: string) => d.toLocaleDateString("en-CA", { timeZone });

// dayAt is a moment as a day and its time in the time zone of the settings: today, tomorrow, or the weekday and date.
export function dayAt(when: string, zone?: string): string {
  const timeZone = zoneOf(zone);
  const d = new Date(when);
  const now = new Date();
  const time = d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", timeZone });
  if (dayOf(d, timeZone) === dayOf(now, timeZone)) return t("sched.today", { time });
  if (dayOf(d, timeZone) === dayOf(new Date(now.getTime() + 24 * 3600 * 1000), timeZone)) return t("sched.tomorrow", { time });
  return d.toLocaleDateString(locale, { weekday: "short", day: "numeric", month: "short", timeZone }) + ", " + time;
}

type TaskRun = Pick<ScheduleRun, "task" | "state" | "start" | "pr_state">;

// taskState is where the task a run made stands: one that waits for the user's OK says so, as it does not start alone.
export function taskState(r: TaskRun): string {
  if (r.pr_state === "merged") return t("sched.run.merged");
  if (r.pr_state === "closed") return t("sched.run.closed");
  if (r.state === "removed") return t("start.removed").toLowerCase();
  if (r.state === "backlog" && r.start === "ask") return t("sched.run.asks");
  return t(`state.${r.state || "backlog"}`).toLowerCase();
}

export function taskTone(r: TaskRun): Tone {
  switch (r.state) {
    case "done":
      return r.pr_state === "closed" ? "red" : "green";
    case "failed":
    case "not_done":
      return "red";
    case "cancelled":
    case "removed":
      return "gray";
  }
  return "yellow";
}

// Said is a run in a line: its tone, what it says and, when it made a task or is about something on the web, where.
export interface Said {
  tone: Tone;
  text: string;
  task?: string;
  url?: string;
}

// runSays is how a run of a scheduled task went: the task it made and where that stands, or why it made none.
export function runSays(r: ScheduleRun): Said {
  if (!r.task) {
    const overlap = /^its task before, (\w+), is (.+) still$/.exec(r.skipped || "");
    return { tone: "gray", text: overlap ? t("sched.run.overlap", { id: overlap[1] }) : t("sched.run.none", { why: r.skipped || "" }), task: overlap?.[1] };
  }
  return { tone: taskTone(r), text: t("sched.run.task", { id: r.task, state: taskState(r) }), task: r.task };
}

export const afterRun = (r: AnyRun) => r.cursor;

// onOne changes a scheduled task or a guard wherever it shows, or takes it out of its list when to gives nothing.
export function onOne<T extends { id: string }>(list: "/schedules" | "/guards", id: string, to: (x: T) => T | undefined): Change {
  return (path, data) => {
    if (path === list && Array.isArray(data)) return (data as T[]).flatMap((x) => (x.id === id ? (to(x) ?? []) : x));
    return path === `${list}/${id}` ? (to(data as T) ?? data) : data;
  };
}
