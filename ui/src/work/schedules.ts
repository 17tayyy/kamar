import type { Change } from "~/data/live";
import type { When } from "~/data/work";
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

// onOne changes a scheduled task or a guard wherever it shows, or takes it out of its list when to gives nothing.
export function onOne<T extends { id: string }>(list: "/schedules" | "/guards", id: string, to: (x: T) => T | undefined): Change {
  return (path, data) => {
    if (path === list && Array.isArray(data)) return (data as T[]).flatMap((x) => (x.id === id ? (to(x) ?? []) : x));
    return path === `${list}/${id}` ? (to(data as T) ?? data) : data;
  };
}
